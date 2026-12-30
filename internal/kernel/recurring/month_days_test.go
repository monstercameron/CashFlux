// SPDX-License-Identifier: MIT

package recurring

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
)

var lastAndFifteenth = domain.MonthDays{15, domain.LastDayOfMonth}

// TestPayOnTheFifteenthAndTheLastDay goes from the bank's rows to the item: the pay was offered as "every two
// weeks", two paychecks a year too many, and an item for it jumped to the 1st and the 15th (#923).
func TestPayOnTheFifteenthAndTheLastDay(t *testing.T) {
	f, api := setup(t)
	// The 15th of February and of March and the last day of January and of February were on a weekend.
	paid := []time.Time{day(1, 15), day(1, 30), day(2, 13), day(2, 27), day(3, 13)}
	paid = append([]time.Time{time.Date(2025, 12, 15, 0, 0, 0, 0, time.UTC), time.Date(2025, 12, 31, 0, 0, 0, 0, time.UTC)}, paid...)
	for i, on := range paid {
		kerneltest.Seed(t, f, kernel.Transactions, domain.Transaction{ID: fmt.Sprint("pay", i), AccountID: "chk", Date: on,
			Payee: "ACME PAYROLL", Amount: usd(250000), Source: domain.TxnSourceImported})
	}
	review, err := api.Review(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(review.Found) != 1 {
		t.Fatalf("%+v", review)
	}
	pay := review.Found[0]
	if pay.Cadence != domain.CadenceSemimonthly || pay.MonthDays != lastAndFifteenth || pay.Count != len(paid) {
		t.Fatalf("found %+v", pay)
	}
	receipt, err := api.Track(t.Context(), pay.Charge("pay"))
	if err != nil {
		t.Fatal(err)
	}
	got := item(t, f, "pay")
	if !got.NextDue.Equal(day(3, 31)) || got.MonthDays != lastAndFifteenth {
		t.Fatalf("tracked %+v", got)
	}
	found := links(t, f)
	for i, due := range []string{"2025-12-15", "2025-12-31", "2026-01-15", "2026-01-31", "2026-02-15", "2026-02-28", "2026-03-15"} {
		if found["pay|"+due] != fmt.Sprint("pay", i) {
			t.Errorf("the pay due on %s came with %q: %v", due, found["pay|"+due], found)
		}
	}
	page, err := api.Page(t.Context(), View{})
	if err != nil {
		t.Fatal(err)
	}
	if i := slices.IndexFunc(page.Items, func(i Item) bool { return i.ID == "pay" }); i < 0 || *page.Items[i].Year != usd(24*250000) {
		t.Errorf("a year of it: %+v", page.Items)
	}
	if _, err := f.Undo(t.Context(), receipt); err != nil || len(kerneltest.All(t, f, kernel.Recurring)) != 0 || len(links(t, f)) != 0 {
		t.Errorf("undo: %v, %v", err, links(t, f))
	}
}

func TestTheTwoDaysOfAnItem(t *testing.T) {
	twice := func(next time.Time, days domain.MonthDays) Draft {
		return Draft{ID: "gym", Name: "Gym", Amount: usd(-3000), Cadence: domain.CadenceSemimonthly, NextDue: next, MonthDays: days, AccountID: "chk"}
	}
	for name, c := range map[string]struct {
		in   Draft
		want domain.MonthDays
		then []time.Time
	}{
		"nobody chose, on the 1st":  {twice(day(4, 1), domain.MonthDays{}), domain.MonthDays{}, []time.Time{day(4, 15), day(5, 1)}},
		"nobody chose, on the 25th": {twice(day(3, 25), domain.MonthDays{}), domain.MonthDays{10, 25}, []time.Time{day(4, 10), day(4, 25)}},
		"nobody chose, at the end":  {twice(day(3, 31), domain.MonthDays{}), lastAndFifteenth, []time.Time{day(4, 15), day(4, 30), day(5, 15), day(5, 31)}},
		"the 1st and the 15th":      {twice(day(4, 1), domain.MonthDays{1, 15}), domain.MonthDays{}, []time.Time{day(4, 15), day(5, 1)}},
		"the later one first":       {twice(day(3, 20), domain.MonthDays{20, 5}), domain.MonthDays{5, 20}, []time.Time{day(4, 5), day(4, 20)}},
	} {
		f, api := setup(t)
		if _, err := api.Add(t.Context(), c.in); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		got := item(t, f, "gym")
		if got.MonthDays != c.want {
			t.Errorf("%s: %v", name, got.MonthDays)
		}
		for _, due := range c.then {
			if got = got.Advance(); !got.NextDue.Equal(due) {
				t.Errorf("%s: %v, want %v", name, got.NextDue, due)
			}
		}
	}
	_, api := setup(t)
	_, err := api.Add(t.Context(), twice(day(3, 20), domain.MonthDays{20, 20}))
	refused(t, err, ProblemMonthDays)
	_, err = api.Add(t.Context(), twice(day(3, 20), domain.MonthDays{28, 31}))
	refused(t, err, ProblemMonthDays)
	_, err = api.Add(t.Context(), twice(day(3, 21), domain.MonthDays{5, 20}))
	refused(t, err, ProblemNotThatDay)
}

// TestEditingTheTwoDays keeps an item from before the days could be chosen as it is, until somebody chooses them.
func TestEditingTheTwoDays(t *testing.T) {
	old := bill("gym", day(3, 25))
	old.Cadence = domain.CadenceSemimonthly
	f, api := setup(t, old)
	edit := func(change func(*Form)) (kernel.Receipt, error) {
		form, err := api.Form(t.Context(), "gym")
		if err != nil {
			t.Fatal(err)
		}
		change(&form)
		return api.Edit(t.Context(), form)
	}
	form, err := api.Form(t.Context(), "gym")
	if err != nil || form.MonthDays != (domain.MonthDays{1, 15}) {
		t.Fatalf("%v, %v", form.MonthDays, err)
	}
	if _, err := edit(func(f *Form) { f.Amount = money.New(-4000, "USD") }); err != nil {
		t.Fatal(err)
	}
	before := item(t, f, "gym")
	if before.MonthDays != (domain.MonthDays{}) || !before.NextDue.Equal(day(3, 25)) {
		t.Fatalf("another amount changed the days: %+v", before)
	}
	receipt, err := edit(func(f *Form) { f.MonthDays = domain.MonthDays{10, 25} })
	if err != nil {
		t.Fatal(err)
	}
	if got := item(t, f, "gym"); got.MonthDays != (domain.MonthDays{10, 25}) || !got.Advance().NextDue.Equal(day(4, 10)) {
		t.Errorf("chose the 10th and the 25th: %+v", got)
	}
	if _, err := f.Undo(t.Context(), receipt); err != nil || item(t, f, "gym").MonthDays != (domain.MonthDays{}) {
		t.Errorf("undo: %v, %v", err, item(t, f, "gym").MonthDays)
	}
	if _, err := edit(func(f *Form) { f.MonthDays = domain.MonthDays{10, 25} }); err != nil {
		t.Fatal(err)
	}
	_, err = edit(func(f *Form) { f.NextDue = day(4, 11) })
	refused(t, err, ProblemNotThatDay)
	if _, err := edit(func(f *Form) { f.Cadence = domain.CadenceMonthly }); err != nil || item(t, f, "gym").MonthDays != (domain.MonthDays{}) {
		t.Errorf("a monthly item keeps two days: %v, %v", err, item(t, f, "gym").MonthDays)
	}
}

// TestTrackAtTheEndOfAShortMonth: a bill of the 31st that was charged on February 28 is due on March 31.
func TestTrackAtTheEndOfAShortMonth(t *testing.T) {
	f, api := setup(t)
	if _, err := api.Track(t.Context(), Charge{ID: "rent", Name: "Rent", Amount: usd(-90000), Cadence: domain.CadenceMonthly, Day: 31, LastSeen: day(2, 28), AccountID: "chk"}); err != nil {
		t.Fatal(err)
	}
	if got := item(t, f, "rent"); !got.NextDue.Equal(day(3, 31)) || !got.Advance().Advance().NextDue.Equal(day(5, 31)) {
		t.Errorf("%+v", got)
	}
}
