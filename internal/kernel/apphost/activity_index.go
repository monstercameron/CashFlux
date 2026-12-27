// SPDX-License-Identifier: MIT

package apphost

import (
	"context"
	"sync/atomic"
	"time"

	"github.com/monstercameron/CashFlux/internal/auditlog"
	"github.com/monstercameron/CashFlux/internal/kernel/activity"
	"github.com/monstercameron/CashFlux/internal/store"
)

type storeHistoryIndex struct {
	s           *store.SQLiteStore
	backfilling atomic.Bool
}

func newStoreHistoryIndex(s *store.SQLiteStore) activity.HistoryIndex {
	if s == nil {
		return nil
	}
	return &storeHistoryIndex{s: s}
}

func (i *storeHistoryIndex) Status(ctx context.Context) (activity.IndexStatus, error) {
	st, err := i.s.AuditIndexStatus(ctx)
	return activity.IndexStatus{Ready: st.Ready, Total: st.Total, Indexed: st.Indexed}, err
}

func (i *storeHistoryIndex) Step(ctx context.Context, budget time.Duration) (activity.IndexStatus, error) {
	if budget <= 0 {
		// Non-blocking background kickoff from Page while still building.
		i.startBackfill()
		return i.Status(ctx)
	}
	st, err := i.s.StepAuditIndex(ctx, budget)
	return activity.IndexStatus{Ready: st.Ready, Total: st.Total, Indexed: st.Indexed}, err
}

func (i *storeHistoryIndex) startBackfill() {
	if !i.backfilling.CompareAndSwap(false, true) {
		return
	}
	go func() {
		defer i.backfilling.Store(false)
		ctx := context.Background()
		for {
			st, err := i.s.StepAuditIndex(ctx, 15*time.Millisecond)
			if err != nil || st.Ready {
				return
			}
			// Yield to the browser event loop / scheduler between chunks.
			timer := time.NewTimer(time.Millisecond)
			<-timer.C
		}
	}()
}

func (i *storeHistoryIndex) Page(ctx context.Context, loc *time.Location, before *activity.Cursor, limit int) ([]auditlog.Entry, *activity.Cursor, bool, error) {
	var cur *store.AuditCursor
	if before != nil {
		cur = &store.AuditCursor{AtSec: before.AtSec, AtNsec: before.AtNsec, ID: before.ID}
	}
	entries, next, hasMore, err := i.s.AuditIndexPageInZone(ctx, loc, cur, limit)
	var outNext *activity.Cursor
	if next != nil {
		outNext = &activity.Cursor{AtSec: next.AtSec, AtNsec: next.AtNsec, ID: next.ID}
	}
	return entries, outNext, hasMore, err
}

func (i *storeHistoryIndex) Trail(ctx context.Context, entries []auditlog.Entry) ([]auditlog.Entry, error) {
	return i.s.AuditIndexTrail(ctx, entries)
}

func (i *storeHistoryIndex) Counts(ctx context.Context, days []activity.DayRange) (activity.IndexCounts, error) {
	ranges := make([]store.AuditDayRange, len(days))
	for idx, d := range days {
		ranges[idx] = store.AuditDayRange{StartSec: d.StartSec, EndSec: d.EndSec, DateSec: d.DateSec, HasDate: d.HasDate}
	}
	got, err := i.s.AuditIndexCounts(ctx, ranges)
	if err != nil {
		return activity.IndexCounts{}, err
	}
	out := activity.IndexCounts{Total: got.Total, Days: make([]activity.IndexDay, len(got.Days))}
	for idx, d := range got.Days {
		rows := make([]activity.IndexRow, len(d.Rows))
		for j, r := range d.Rows {
			rows[j] = activity.IndexRow{
				ID: r.ID, AtSec: r.AtSec, AtNsec: r.AtNsec, MemberID: r.MemberID, MemberName: r.MemberName,
				Actor: r.Actor, Command: r.Command, Action: r.Action, Cause: r.Cause, Needs: r.Needs,
				HasUndoes: r.HasUndoes, EntityType: r.EntityType, EntityID: r.EntityID, Count: r.Count,
			}
		}
		out.Days[idx] = activity.IndexDay{Rows: rows}
	}
	return out, nil
}
