// SPDX-License-Identifier: MIT

package budgets_test

import (
	"reflect"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

// On 10 March somebody adds a budget of $500 that begins in a later period, changes it to $600, plans $700 for
// two periods after that and raises its first period by $50. "Start now" moves the first day to March: every
// period until the $700 has $600. The zero that the change to $600 had recorded for the period before the old
// first day used to count from then on.
func TestStartNowKeepsWhatWasChangedBeforeABudgetBegan(t *testing.T) {
	day := func(m time.Month, d int) time.Time { return time.Date(2026, m, d, 0, 0, 0, 0, time.UTC) }
	for _, tt := range []struct {
		period        budgets.Period
		begins, later time.Time
		starts        time.Time // the period with 1 March
	}{
		{budgets.Weekly, day(4, 5), day(4, 19), day(3, 1)},
		{budgets.EveryTwoWeeks, day(4, 5), day(5, 3), day(2, 22)},
		{budgets.TwiceAMonth, day(4, 16), day(5, 16), day(3, 1)},
		{budgets.Monthly, day(5, 1), day(7, 1), day(3, 1)},
		{budgets.Quarterly, day(7, 1), day(12, 32), day(1, 1)},
		{budgets.Yearly, day(12, 32), time.Date(2029, 1, 1, 0, 0, 0, 0, time.UTC), day(1, 1)},
	} {
		for _, method := range []budgets.Method{budgets.ZeroBased, budgets.Envelope} {
			t.Run(string(tt.period)+"/"+string(method), func(t *testing.T) {
				f := kerneltest.New(t)
				f.Clock.Set(day(3, 10))
				kerneltest.Seed(t, f, kernel.Categories, domain.Category{ID: "food", Name: "Food", Kind: domain.KindExpense})
				api := budgets.New(f.Kernel)
				if _, err := api.SetMethod(t.Context(), method); err != nil {
					t.Fatal(err)
				}
				if _, err := api.Add(t.Context(), budgets.Draft{ID: "b", Name: "Food", OwnerID: budgets.Shared, CategoryIDs: []string{"food"}, Period: tt.period, Amount: usd(50000), Day: tt.begins}); err != nil {
					t.Fatal(err)
				}
				set := func(amount int64, from time.Time) {
					t.Helper()
					was := form(t, api, "b", from)
					was.Draft.Amount, was.Draft.Day = usd(amount), from
					if _, err := api.Edit(t.Context(), budgets.Edit{Draft: was.Draft, Stamp: was.Stamp}); err != nil {
						t.Fatal(err)
					}
				}
				set(60000, tt.begins)
				set(70000, tt.later)
				first := form(t, api, "b", tt.begins)
				if _, err := api.Raise(t.Context(), budgets.Raise{ID: "b", Stamp: first.Stamp, Day: tt.begins, Amount: usd(5000)}); err != nil {
					t.Fatal(err)
				}

				before := f.Store.Dump()
				done, err := api.StartNow(t.Context(), day(3, 1))
				if err != nil {
					t.Fatal(err)
				}
				after := f.Store.Dump()
				got := stored(t, f, "b")
				if !got.EffectiveFrom.Equal(tt.starts) || !got.RolloverStart.Equal(got.EffectiveFrom) {
					t.Errorf("begins on %s and carries over from %s, want %s", got.EffectiveFrom, got.RolloverStart, tt.starts)
				}
				for at := day(3, 1); !at.After(tt.later); at = at.AddDate(0, 0, 1) {
					want := usd(60000)
					if !budgeting.AmountStart(domain.Budget{Period: domain.Period(tt.period)}, at, time.Sunday, time.Time{}).Before(tt.later) {
						want = usd(70000)
					}
					if has := form(t, api, "b", at).Amount; has != want {
						t.Fatalf("on %s it allows %v, want %v; recorded: %v", at.Format(time.DateOnly), has, want, got.LimitHistory)
					}
					if at.Year() > 2026 {
						at = at.AddDate(0, 0, 60)
					}
				}
				if boosts := got.PeriodBoosts; len(boosts) != 1 {
					t.Errorf("raises: %v, want the one of %s", boosts, tt.begins.Format(time.DateOnly))
				}

				back, err := f.Undo(t.Context(), done)
				if err != nil || !reflect.DeepEqual(before, f.Store.Dump()) {
					t.Fatalf("Undo is not exact: %v", err)
				}
				if _, err := f.Undo(t.Context(), back); err != nil || !reflect.DeepEqual(after, f.Store.Dump()) {
					t.Fatalf("Redo is not exact: %v", err)
				}
			})
		}
	}
}
