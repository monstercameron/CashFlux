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

func isUnfiltered(view View) bool {
	return view.MemberID == "" &&
		view.Record.ID == "" &&
		view.Search == "" &&
		view.Group == Everything &&
		view.Source == AnySource &&
		view.Days == 0 &&
		view.Day.IsZero()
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
	if !st.Ready && (st.Total <= smallExactHistoryLimit || view.ExactCounts) {
		// Small histories or explicit ExactCounts requests fall back to the exact full scan.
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
	if err := s.fillIndexCounts(ctx, h, now, view, entries, &out); err != nil {
		return Page{}, true, err
	}
	return out, true, nil
}

func (s service) renderIndexPage(ctx context.Context, now time.Time, entries, trailEntries []entry, next *Cursor, hasMore bool, st IndexStatus) (Page, *household, error) {
	type result struct {
		page Page
		h    *household
	}
	got, err := kernel.Query(ctx, s.k, func(r kernel.Reader) (result, error) {
		h, err := s.loadIndexHousehold(r, now, entries, trailEntries)
		if err != nil {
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

func (s service) loadIndexHousehold(r kernel.Reader, now time.Time, entries, trailEntries []entry) (*household, error) {
	// Load only small lookup tables (never kernel.History).
	hh := &household{
		r: r, allows: s.k.Allows, who: s.k.Actor(), now: now, today: dateutil.CalendarDayUTC(now),
		entries: trailEntries,
		trail:   auditlog.NewTrail(trailEntries),
		names:   make(map[string]map[string]string),
	}
	members, err := kernel.List(r, kernel.Members)
	if err != nil {
		return nil, err
	}
	hh.names[kernel.Members.Table()] = make(map[string]string, len(members))
	for _, member := range members {
		hh.names[kernel.Members.Table()][member.ID] = member.Name
		hh.members = append(hh.members, hh.person(member.ID, ""))
	}
	if hh.accounts, err = kernel.ByID(r, kernel.Accounts); err != nil {
		return nil, err
	}
	hh.names[kernel.Accounts.Table()] = make(map[string]string, len(hh.accounts))
	for id, account := range hh.accounts {
		hh.names[kernel.Accounts.Table()][id] = account.Name
	}
	categories, err := kernel.List(r, kernel.Categories)
	if err != nil {
		return nil, err
	}
	hh.names[kernel.Categories.Table()] = make(map[string]string, len(categories))
	for _, category := range categories {
		hh.names[kernel.Categories.Table()][category.ID] = category.Name
	}
	return hh, hh.readLinksFor(trailEntries)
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

func (s service) fillIndexCounts(ctx context.Context, h *household, now time.Time, view View, entries []entry, out *Page) error {
	ranges := make([]DayRange, latelyDays)
	for i := range latelyDays {
		offset := i + 1 - latelyDays
		d := h.today.AddDate(0, 0, offset)
		start := dateutil.DayBegins(now, offset)
		end := dateutil.DayBegins(now, offset+1)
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
		} else if top, _, _, err := s.index.Page(ctx, now.Location(), nil, 1); err == nil && len(top) > 0 {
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
			addTallyN(&t, h, e, n)
			if i == latelyDays-1 {
				addTallyN(&opening.today, h, e, n)
			}
		}
		out.Lately[i] = DayCount{
			Day:   h.today.AddDate(0, 0, i+1-latelyDays),
			Count: t.count,
			Mine:  t.sureMine(),
		}
	}
	out.Opening = opening.openingFromIndex(counts.Total)
	return nil
}

func addTallyN(t *tally, h *household, e entry, n int) {
	t.count += n
	by := h.by(e)
	if by.You {
		t.mine += n
	}
	if byPerson(source(e)) && (by == Person{} || h.who.MemberID == "") {
		t.unsigned += n
	}
	if t.makers == nil {
		t.makers = make(map[Person]bool)
	}
	t.makers[by] = true
}

func (c *counter) openingFromIndex(total int) Opening {
	today := c.today
	out := Opening{Count: today.count, Mine: today.mine, LastDay: c.lastDay}
	switch {
	case total == 0:
		return Opening{}
	case today.count == 0:
		out.Case = Quiet
	case today.mine == today.count:
		out.Case = OnlyYou
	case len(today.makers) == 1 && !today.makers[Person{}]:
		out.Case = OnlyOne
		for out.Person = range today.makers {
		}
	case today.unsigned > 0:
		out.Case, out.Mine = Unsigned, 0
	case today.mine > 0:
		out.Case = Mixed
	default:
		out.Case = Others
	}
	return out
}
