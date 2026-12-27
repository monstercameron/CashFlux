// SPDX-License-Identifier: MIT

package activity_test

import (
	"context"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/auditlog"
	"github.com/monstercameron/CashFlux/internal/kernel/activity"
)

type fakeHistoryIndex struct {
	status  activity.IndexStatus
	entries []auditlog.Entry
	counts  activity.IndexCounts
	stepped bool
}

func (f *fakeHistoryIndex) Status(context.Context) (activity.IndexStatus, error) {
	return f.status, nil
}

func (f *fakeHistoryIndex) Step(context.Context, time.Duration) (activity.IndexStatus, error) {
	f.stepped = true
	return f.status, nil
}

func (f *fakeHistoryIndex) Page(_ context.Context, _ *time.Location, before *activity.Cursor, limit int) ([]auditlog.Entry, *activity.Cursor, bool, error) {
	start := 0
	if before != nil {
		for i, e := range f.entries {
			if e.ID == before.ID {
				start = i + 1
				break
			}
		}
	}
	if start >= len(f.entries) {
		return nil, nil, false, nil
	}
	end := min(start+limit, len(f.entries))
	hasMore := end < len(f.entries)
	var next *activity.Cursor
	if hasMore {
		last := f.entries[end-1]
		next = &activity.Cursor{AtSec: last.At.UTC().Unix(), AtNsec: int64(last.At.UTC().Nanosecond()), ID: last.ID}
	}
	return f.entries[start:end], next, hasMore, nil
}

func (f *fakeHistoryIndex) Trail(context.Context, []auditlog.Entry) ([]auditlog.Entry, error) {
	return f.entries, nil
}

func (f *fakeHistoryIndex) Counts(context.Context, []activity.DayRange) (activity.IndexCounts, error) {
	return f.counts, nil
}

func TestIndexedActivityPath(t *testing.T) {
	f := newFixture(t)
	now := f.Kernel.Now()
	d0 := now.UTC()
	d1 := d0.AddDate(0, 0, -1)
	entries := []auditlog.Entry{
		{ID: "e1", At: d0, Action: "added", EntityType: "transaction", EntityID: "t1", Actor: "Priya", MemberID: "member-owner", Command: "transactions.add"},
		{ID: "e2", At: d0.Add(-time.Minute), Action: "updated", EntityType: "transaction", EntityID: "t1", Actor: "Priya", MemberID: "member-owner", Command: "transactions.edit"},
		{ID: "e3", At: d1, Action: "added", EntityType: "account", EntityID: "checking", Actor: "Alex", MemberID: "member-admin", Command: "accounts.add"},
	}
	idx := &fakeHistoryIndex{
		status:  activity.IndexStatus{Ready: true, Total: 3, Indexed: 3},
		entries: entries,
		counts: activity.IndexCounts{
			Total: 3,
			Days: []activity.IndexDay{
				{Rows: []activity.IndexRow{
					{ID: "e1", AtSec: d0.Unix(), Action: "added", EntityType: "transaction", EntityID: "t1", MemberID: "member-owner", Count: 1},
					{ID: "e2", AtSec: d0.Add(-time.Minute).Unix(), Action: "updated", EntityType: "transaction", EntityID: "t1", MemberID: "member-owner", Count: 1},
				}},
				{Rows: []activity.IndexRow{
					{ID: "e3", AtSec: d1.Unix(), Action: "added", EntityType: "account", EntityID: "checking", MemberID: "member-admin", Count: 1},
				}},
			},
		},
	}

	api := activity.NewWithIndex(f.Kernel, idx)
	// Limit 1 must still complete the whole first day (e1 + e2) without splitting it.
	page, err := api.Page(t.Context(), activity.View{Limit: 1})
	if err != nil {
		t.Fatalf("Page (ready index): %v", err)
	}
	if len(page.Days) != 1 || len(page.Days[0].Changes) != 2 {
		t.Fatalf("expected full first day (2 changes), got %+v", page.Days)
	}
	if !page.HasOlder || page.Next == nil || page.Matching != 3 || page.Partial {
		t.Fatalf("unexpected paging metadata: hasOlder=%v next=%+v matching=%d partial=%v", page.HasOlder, page.Next, page.Matching, page.Partial)
	}

	// Not-ready small history triggers Step and falls back to full scan.
	idx.status = activity.IndexStatus{Ready: false, Total: 3, Indexed: 1}
	idx.stepped = false
	if _, err := api.Page(t.Context(), activity.View{}); err != nil {
		t.Fatalf("Page (small fallback): %v", err)
	}
	if !idx.stepped {
		t.Fatal("expected Step to be triggered when index is not ready")
	}

	// Not-ready large history uses partial index path.
	idx.status = activity.IndexStatus{Ready: false, Total: 5000, Indexed: 100}
	partialPage, err := api.Page(t.Context(), activity.View{Limit: 2})
	if err != nil {
		t.Fatalf("Page (partial large): %v", err)
	}
	if !partialPage.Partial || !partialPage.HasOlder {
		t.Fatalf("expected Partial=true HasOlder=true, got %+v", partialPage)
	}
}
