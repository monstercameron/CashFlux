// SPDX-License-Identifier: MIT

package apphost

import (
	"io"
	"reflect"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/accountedit"
	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/device"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/activity"
	"github.com/monstercameron/CashFlux/internal/kernel/categories"
	"github.com/monstercameron/CashFlux/internal/kernel/events"
	"github.com/monstercameron/CashFlux/internal/kernel/household"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/money"
)

func finishAuditIndex(t *testing.T, app *appstate.App) {
	t.Helper()
	for {
		st, err := app.Store().StepAuditIndex(t.Context(), 100*time.Millisecond)
		if err != nil {
			t.Fatal(err)
		}
		if st.Ready {
			return
		}
	}
}

func collectIndexedChanges(t *testing.T, svc activity.API, limit int) []activity.Change {
	t.Helper()
	var out []activity.Change
	var before *activity.Cursor
	for range 30 {
		p, err := svc.Page(t.Context(), activity.View{Limit: limit, Before: before})
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range p.Days {
			out = append(out, d.Changes...)
		}
		if !p.HasOlder || p.Next == nil {
			break
		}
		before = p.Next
	}
	return out
}

func newActivityIndexHost(t *testing.T, clock func() time.Time) (*appstate.App, *Host) {
	t.Helper()
	ctx := t.Context()
	app, err := appstate.New(io.Discard, false)
	if err != nil {
		t.Fatal(err)
	}
	app.SetClock(clock)
	dev := new(household.Memory)
	host, err := New(app, Options{Device: dev, Settings: device.New(app, device.Options{})})
	if err != nil {
		t.Fatal(err)
	}
	_, _ = host.Household.AddPerson(ctx, household.PersonDraft{ID: "m1", Name: "Alice", Role: domain.RoleOwner})
	_ = dev.Choose("m1")
	_, _ = host.Categories.Add(ctx, categories.Draft{ID: "c-food", Name: "Food", Kind: categories.Spending})
	_, _ = host.Accounts.Add(ctx, accounts.Draft{
		ID:      "a-chk",
		Details: accountedit.Details{Name: "Checking", Type: domain.TypeChecking, Currency: "USD", OwnerID: domain.GroupOwnerID},
		Start:   &accounts.Start{Amount: money.New(2000_00, "USD")},
	})
	return app, host
}

// TestActivityIndexMatchesFullScanAcrossPages verifies that indexed Activity produces the exact
// same Change entries (State, Undone, Kind, Name, Fields, Records) as full scan across pages for
// undone entries, redone entries, reversals whose targets are on older pages, linked events, and
// cross-page deletes.
func TestActivityIndexMatchesFullScanAcrossPages(t *testing.T) {
	ctx := t.Context()
	curNow := time.Date(2026, time.April, 1, 12, 0, 0, 0, time.UTC)
	app, host := newActivityIndexHost(t, func() time.Time { return curNow })

	amt := money.New(15_00, "USD")
	recUndone, err := host.Transactions.Add(ctx, transactions.Draft{
		ID: "tx-undone", AccountID: "a-chk", CategoryID: "c-food", Payee: "AprilOne",
		Day: time.Date(2026, time.April, 1, 0, 0, 0, 0, time.UTC), Amount: &amt,
	})
	if err != nil {
		t.Fatal(err)
	}
	recRedone, err := host.Transactions.Add(ctx, transactions.Draft{
		ID: "tx-redone", AccountID: "a-chk", CategoryID: "c-food", Payee: "AprilOneKeep",
		Day: time.Date(2026, time.April, 1, 0, 0, 0, 0, time.UTC), Amount: &amt,
	})
	if err != nil {
		t.Fatal(err)
	}
	day1 := time.Date(2026, time.April, 1, 0, 0, 0, 0, time.UTC)
	if _, err := host.Events.Add(ctx, events.Draft{ID: "ev-1", Name: "Trip", FirstDay: day1}); err != nil {
		t.Fatal(err)
	}
	for i := range 10 {
		curNow = time.Date(2026, time.April, 2+i/3, 10+i, 0, 0, 0, time.UTC)
		small := money.New(5_00, "USD")
		if _, err := host.Transactions.Add(ctx, transactions.Draft{
			ID: "tx-later-" + string(rune('a'+i)), AccountID: "a-chk", CategoryID: "c-food", Payee: "Later",
			Day: time.Date(2026, time.April, 2+i/3, 0, 0, 0, 0, time.UTC), Amount: &small,
		}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := host.Events.SetTagged(ctx, "ev-1", "tx-later-a", true); err != nil {
		t.Fatal(err)
	}
	curNow = time.Date(2026, time.April, 10, 12, 0, 0, 0, time.UTC)
	if _, err := host.Kernel.Undo(ctx, recUndone); err != nil {
		t.Fatal(err)
	}
	undoRedone, err := host.Kernel.Undo(ctx, recRedone)
	if err != nil {
		t.Fatal(err)
	}
	curNow = time.Date(2026, time.April, 11, 12, 0, 0, 0, time.UTC)
	if _, err := host.Kernel.Undo(ctx, undoRedone); err != nil {
		t.Fatal(err)
	}
	// Delete an earlier transaction from page 2 on a newer page so leftBy must reconstruct its fields.
	refs, err := host.Transactions.Refs(ctx, []string{"tx-later-b"})
	if err != nil || len(refs) != 1 {
		t.Fatalf("Refs(tx-later-b): %v, %v", refs, err)
	}
	if _, err := host.Transactions.Remove(ctx, refs); err != nil {
		t.Fatal(err)
	}
	finishAuditIndex(t, app)

	fullPage, err := activity.New(host.Kernel).Page(ctx, activity.View{Limit: 100})
	if err != nil {
		t.Fatal(err)
	}
	var want []activity.Change
	for _, d := range fullPage.Days {
		want = append(want, d.Changes...)
	}
	got := collectIndexedChanges(t, host.Activity, 2)
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("indexed Activity pages disagree with full scan:\ngot  (%d): %+v\nwant (%d): %+v", len(got), got, len(want), want)
	}
}
