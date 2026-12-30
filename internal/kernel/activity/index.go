// SPDX-License-Identifier: MIT

package activity

import (
	"cmp"
	"context"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/auditlog"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/kernel"
)

// smallExactHistoryLimit is up to how many changes all of them are read while the index is not ready.
const smallExactHistoryLimit = 2_000

// Cursor identifies a position in time-ordered history paging so newly added entries never repeat
// or skip a row while paging.
type Cursor struct {
	AtSec  int64
	AtNsec int64
	ID     string
}

// IndexStatus reports the completeness of the derived time-ordered history index.
type IndexStatus struct {
	Ready   bool
	Total   int64
	Indexed int64
}

// DayRange is a half-open UTC unix-second interval [StartSec, EndSec) for one local calendar day,
// plus DateSec (midnight UTC of that calendar day) for legacy date-only entries.
type DayRange struct {
	StartSec int64
	EndSec   int64
	DateSec  int64
	HasDate  bool
}

// IndexRow holds the metadata needed to compute exact Opening and Lately counts without loading
// full history JSON records.
type IndexRow struct {
	ID         string
	AtSec      int64
	AtNsec     int64
	MemberID   string
	MemberName string
	Actor      string
	Command    string
	Action     string
	Cause      string
	Needs      string
	HasUndoes  bool
	EntityType string
	EntityID   string
	Count      int
}

// IndexDay holds the metadata rows for one calendar day.
type IndexDay struct {
	Rows []IndexRow
}

// IndexCounts holds the exact total and per-day metadata rows from the derived index.
type IndexCounts struct {
	Total int
	Days  []IndexDay
}

// HistoryIndex is the optional derived time-ordered history index backed by SQLiteStore.
type HistoryIndex interface {
	Status(ctx context.Context) (IndexStatus, error)
	Step(ctx context.Context, budget time.Duration) (IndexStatus, error)
	Page(ctx context.Context, loc *time.Location, before *Cursor, limit int) ([]auditlog.Entry, *Cursor, bool, error)
	Trail(ctx context.Context, entries []auditlog.Entry) ([]auditlog.Entry, error)
	Counts(ctx context.Context, days []DayRange) (IndexCounts, error)
}

// NewWithIndex returns the activity area backed by an optional derived HistoryIndex.
func NewWithIndex(k *kernel.Kernel, idx HistoryIndex) API { return service{k: k, index: idx} }

// isUnfiltered reports whether a view chooses all changes, whatever part of them it asks for.
func isUnfiltered(view View) bool {
	view.Limit, view.Before = 0, nil
	return view == View{}
}

func (s service) pageFromIndex(ctx context.Context, view View) (Page, bool, error) {
	if s.index == nil || !isUnfiltered(view) {
		return Page{}, false, nil
	}
	st, err := s.index.Status(ctx)
	if err != nil {
		return Page{}, false, nil
	}
	if !st.Ready {
		// Trigger non-blocking chunked backfill in the background.
		_, _ = s.index.Step(ctx, 0)
	}
	if !st.Ready && st.Total <= smallExactHistoryLimit {
		return Page{}, false, nil
	}
	now := s.k.Now()
	limit := cmp.Or(view.Limit, usualLimit)
	dayClock := &household{now: now, today: dateutil.CalendarDayUTC(now)}
	entries, next, hasMore, err := s.index.Page(ctx, now.Location(), view.Before, limit)
	if err != nil {
		return Page{}, true, err
	}
	entries, next, hasMore, err = s.completeLastDay(ctx, dayClock, entries, next, hasMore)
	if err != nil {
		return Page{}, true, err
	}
	extra, err := s.index.Trail(ctx, entries)
	if err != nil {
		return Page{}, true, err
	}
	trailEntries := append(slices.Clone(entries), extra...)
	auditlog.Sort(trailEntries)
	out, h, err := s.renderIndexPage(ctx, now, entries, trailEntries, next, hasMore, st)
	if err != nil {
		return Page{}, true, err
	}
	if err := s.fillIndexCounts(ctx, h, view, entries, &out); err != nil {
		return Page{}, true, err
	}
	return out, true, nil
}

// renderIndexPage draws the changes on one page of the index. It never reads the whole history: that is
// what the index is for.
func (s service) renderIndexPage(ctx context.Context, now time.Time, entries, trailEntries []entry, next *Cursor, hasMore bool, st IndexStatus) (Page, *household, error) {
	type result struct {
		page Page
		h    *household
	}
	got, err := kernel.Query(ctx, s.k, func(r kernel.Reader) (result, error) {
		h := s.household(r, now)
		h.entries, h.trail = trailEntries, auditlog.NewTrail(trailEntries)
		if err := h.lookUp(); err != nil {
			return result{}, err
		}
		out := Page{
			Today:    h.today,
			CanEdit:  s.k.Allows(kernel.EditRecords),
			Members:  h.members,
			Next:     next,
			HasOlder: hasMore || (!st.Ready && st.Indexed < st.Total),
			Partial:  !st.Ready,
		}
		for _, e := range entries {
			day, last := h.day(e), len(out.Days)-1
			if last < 0 || !out.Days[last].Day.Equal(day) {
				out.Days = append(out.Days, Day{Day: day})
				last++
			}
			change, err := h.change(e)
			if err != nil {
				return result{}, err
			}
			out.Days[last].Changes = append(out.Days[last].Changes, change)
		}
		return result{page: out, h: h}, nil
	})
	return got.page, got.h, err
}

// completeLastDay never cuts the last displayed day in half when more rows exist.
func (s service) completeLastDay(ctx context.Context, h *household, entries []entry, next *Cursor, hasMore bool) ([]entry, *Cursor, bool, error) {
	if !hasMore || len(entries) == 0 {
		return entries, next, hasMore, nil
	}
	lastDay := h.day(entries[len(entries)-1])
	loc := h.now.Location()
	for hasMore {
		more, moreNext, moreHas, err := s.index.Page(ctx, loc, next, 25)
		if err != nil {
			return nil, nil, false, err
		}
		if len(more) == 0 {
			return entries, next, false, nil
		}
		cut := false
		for i, e := range more {
			if !h.day(e).Equal(lastDay) {
				cut = true
				break
			}
			entries = append(entries, e)
			next = entryCursor(e, h)
			if i == len(more)-1 {
				next = moreNext
			}
		}
		hasMore = moreHas || cut
		if cut {
			break
		}
	}
	return entries, next, hasMore, nil
}

func entryCursor(e entry, h *household) *Cursor {
	if e.Command == "" && !e.At.IsZero() && e.At.UTC().Equal(dateutil.CalendarDayUTC(e.At.UTC())) {
		d := e.At.UTC()
		begins := dateutil.DayBegins(time.Date(d.Year(), d.Month(), d.Day(), 12, 0, 0, 0, h.now.Location()), 0)
		return &Cursor{AtSec: begins.UTC().Unix(), AtNsec: -1, ID: e.ID}
	}
	utc := e.At.UTC()
	return &Cursor{AtSec: utc.Unix(), AtNsec: int64(utc.Nanosecond()), ID: e.ID}
}

func (s service) fillIndexCounts(ctx context.Context, h *household, view View, entries []entry, out *Page) error {
	ranges := make([]DayRange, latelyDays)
	for i := range latelyDays {
		offset := i + 1 - latelyDays
		d := h.today.AddDate(0, 0, offset)
		start := dateutil.DayBegins(h.now, offset)
		end := dateutil.DayBegins(h.now, offset+1)
		ranges[i] = DayRange{
			StartSec: start.UTC().Unix(),
			EndSec:   end.UTC().Unix(),
			DateSec:  d.UTC().Unix(),
			HasDate:  true,
		}
	}
	counts, err := s.index.Counts(ctx, ranges)
	if err != nil {
		return err
	}
	out.Matching = counts.Total
	out.Lately = make([]DayCount, latelyDays)
	opening := counter{h: h}
	if counts.Total > 0 {
		opening.all = counts.Total
		if len(entries) > 0 && view.Before == nil {
			opening.lastDay = h.day(entries[0])
		} else if top, _, _, err := s.index.Page(ctx, h.now.Location(), nil, 1); err == nil && len(top) > 0 {
			opening.lastDay = h.day(top[0])
		}
	}
	for i, dayRows := range counts.Days {
		var t tally
		for _, r := range dayRows.Rows {
			n := max(r.Count, 1)
			e := entry{
				ID:         r.ID,
				At:         time.Unix(r.AtSec, r.AtNsec).UTC(),
				MemberID:   r.MemberID,
				MemberName: r.MemberName,
				Actor:      r.Actor,
				Command:    r.Command,
				Action:     r.Action,
				Cause:      r.Cause,
				Needs:      r.Needs,
				EntityType: r.EntityType,
				EntityID:   r.EntityID,
			}
			if r.HasUndoes {
				e.Undoes = []string{"_"}
			}
			t.add(h, e, n)
			if i == latelyDays-1 {
				opening.today.add(h, e, n)
			}
		}
		out.Lately[i] = DayCount{
			Day:   h.today.AddDate(0, 0, i+1-latelyDays),
			Count: t.count,
			Mine:  t.sureMine(),
		}
	}
	out.Opening = opening.opening(view, "", counts.Total)
	return nil
}
