// SPDX-License-Identifier: MIT

package activity_test

import (
	"reflect"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/auditlog"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/activity"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
)

// What earlier versions recorded as texts is shown with the same names and values as everything else.
func TestDetailsOfEarlierVersions(t *testing.T) {
	f := newFixture(t)
	day := time.Date(2026, 3, 2, 0, 0, 0, 0, time.UTC)
	kerneltest.Seed(t, f.Fixture, kernel.Transactions,
		domain.Transaction{ID: "coffee", AccountID: "checking", Date: day, Payee: "Cafe", Amount: usd(-450)},
		domain.Transaction{ID: "charge", AccountID: "visa", Date: day, Payee: "Shop", Amount: usd(2000)})
	changed := func(id, kind, record string, details ...auditlog.FieldChange) auditlog.Entry {
		return auditlog.Entry{ID: id, At: f.Now(), Actor: "user", Action: "updated", EntityType: kind, EntityID: record, Summary: "Updated something", Details: details}
	}
	kerneltest.Seed(t, f.Fixture, kernel.History,
		changed("texts", "transaction", "coffee",
			auditlog.FieldChange{Field: "amount", Before: `{"Amount":-400,"Currency":"USD"}`, After: `{"Amount":-450,"Currency":"USD"}`},
			auditlog.FieldChange{Field: "categoryId", Before: "—", After: "Food"},
			auditlog.FieldChange{Field: "cleared", Before: "no", After: "yes"},
			auditlog.FieldChange{Field: "date", Before: "2026-03-01T00:00:00Z", After: "2026-03-02T00:00:00Z"},
			auditlog.FieldChange{Field: "excludeFromReports", Before: "—", After: "yes"},
			auditlog.FieldChange{Field: "splits", Before: "—", After: `[{"amount":1}]`},
			auditlog.FieldChange{Field: "source", Before: "a", After: "b"}),
		changed("debt", "transaction", "charge", auditlog.FieldChange{Field: "amount", Before: `{"Amount":1000,"Currency":"USD"}`, After: `{"Amount":2000,"Currency":"USD"}`}),
		changed("gone", "transaction", "removed", auditlog.FieldChange{Field: "amount", Before: `{"Amount":1000,"Currency":"USD"}`, After: `{"Amount":2000,"Currency":"USD"}`}),
		changed("rate", "account", "visa", auditlog.FieldChange{Field: "interestRateApr", Before: "19.99", After: "21.5"}),
		changed("other", "data", "", auditlog.FieldChange{Field: "amount", Before: "1", After: "2"}))

	percent := func(stored float64) money.Rate {
		rate, err := money.Percent(stored)
		if err != nil {
			t.Fatal(err)
		}
		return rate
	}
	for id, want := range map[string]struct {
		fields []activity.Field
		others int
	}{
		"texts": {[]activity.Field{
			{Key: activity.FieldAmount, Now: usd(-450), Before: usd(-400)},
			{Key: activity.FieldDay, Now: day, Before: day.AddDate(0, 0, -1)},
			{Key: activity.FieldCategory, Now: "Food"},
			{Key: activity.FieldCleared, Now: true, Before: false},
			{Key: activity.FieldInReports, Now: false, Before: true},
		}, 2},
		// Money owed is stored the other way around here, and a page shows what was spent as negative.
		"debt": {[]activity.Field{{Key: activity.FieldAmount, Now: usd(-2000), Before: usd(-1000)}}, 0},
		// Nobody can say which way around the amount of a transaction that is gone was stored.
		"gone":  {nil, 1},
		"rate":  {[]activity.Field{{Key: activity.FieldRate, Now: percent(21.5), Before: percent(19.99)}}, 0},
		"other": {nil, 1},
	} {
		got, err := f.area.Change(t.Context(), id)
		if err != nil {
			t.Fatal(err)
		}
		if got.Change.State != activity.EarlierVersion || got.OtherFields != want.others || got.Change.FieldCount != len(want.fields) || !reflect.DeepEqual(got.Fields, want.fields) {
			t.Errorf("%s: got %+v and %d others (%s), want %+v and %d", id, got.Fields, got.OtherFields, got.Change.State, want.fields, want.others)
		}
	}
}

// An earlier version could undo its own changes, and then they are not offered as something that
// still holds.
func TestUndoneByAnEarlierVersion(t *testing.T) {
	f := newFixture(t)
	kerneltest.Seed(t, f.Fixture, kernel.History,
		auditlog.Entry{ID: "old", At: f.Now(), Actor: "user", Action: "updated", EntityType: "budget", Summary: "Updated a budget"},
		auditlog.Entry{ID: "undo", At: f.Now().Add(time.Minute), Actor: "user", Action: auditlog.ActionUndone, Undoes: []string{"old"}, EntityType: "budget", Summary: "Updated a budget"})
	got, err := f.area.Change(t.Context(), "old")
	if err != nil {
		t.Fatal(err)
	}
	if got.Change.State != activity.UndoneForGood || got.Change.Undone == nil {
		t.Errorf("got %+v", got.Change)
	}
	if plan := f.plan("old"); plan.Blocked != activity.Unavailable {
		t.Errorf("got %+v", plan)
	}
}
