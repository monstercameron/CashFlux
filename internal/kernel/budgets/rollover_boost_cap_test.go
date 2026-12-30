// SPDX-License-Identifier: MIT

package budgets_test

import (
	"reflect"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
)

// cappedRolloverFixture builds a household with a $100/month capped rollover budget
// (RolloverCapPeriods = 1, started Jan 1, 2026) that spent $50 in February, leaving
// $150 carry-out into March. With the 1-period cap, March carries in $100 and has
// $200 available before any March boost.
func cappedRolloverFixture(t *testing.T, extra ...domain.Budget) (*kerneltest.Fixture, budgets.API) {
	t.Helper()
	b := limit("food", 10000)
	b.Rollover = true
	b.RolloverCapPeriods = 1
	b.RolloverStart = date(time.January, 1)
	b.EffectiveFrom = date(time.January, 1)
	all := append([]domain.Budget{b}, extra...)
	f, api := small(t, all...)
	kerneltest.Seed(t, f, kernel.Transactions, spend("feb-spend", "food", date(time.February, 10), 5000))
	l := line(t, page(t, api, budgets.View{}), "food")
	if l.CarriedIn.Amount != 10000 || l.Limit.Amount != 20000 {
		t.Fatalf("seed setup: carriedIn=%d limit=%d, want 10000/20000", l.CarriedIn.Amount, l.Limit.Amount)
	}
	return f, api
}

func TestAdjustAllThisPeriodOnCappedRolloverMatchesPreviewAndUndoes(t *testing.T) {
	for _, tc := range []struct {
		name       string
		hundredths int
		wantAfter  int64
	}{
		{"-20% previews and saves $160", -2000, 16000},
		{"-50% previews and saves $100", -5000, 10000},
		{"+20% previews and saves $240", 2000, 24000},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f, api := cappedRolloverFixture(t)
			beforeDump := f.Store.Dump()

			adj := budgets.Adjustment{Hundredths: tc.hundredths}
			prev, err := api.AdjustPreview(t.Context(), adj)
			if err != nil {
				t.Fatalf("AdjustPreview: %v", err)
			}
			if len(prev.Changes) != 1 || prev.Changes[0].Before.Amount != 20000 || prev.Changes[0].After.Amount != tc.wantAfter {
				t.Fatalf("preview = %+v, want 20000 -> %d", prev.Changes, tc.wantAfter)
			}
			adj.Stamps = prev.Stamps
			done, err := api.AdjustAll(t.Context(), adj)
			if err != nil {
				t.Fatalf("AdjustAll: %v", err)
			}
			after := line(t, page(t, api, budgets.View{}), "food")
			if after.CarriedIn.Amount != 10000 || after.Limit.Amount != tc.wantAfter {
				t.Fatalf("saved carriedIn=%d limit=%d, want 10000/%d", after.CarriedIn.Amount, after.Limit.Amount, tc.wantAfter)
			}
			if _, err := f.Undo(t.Context(), done.Receipt); err != nil {
				t.Fatalf("Undo: %v", err)
			}
			if !reflect.DeepEqual(beforeDump, f.Store.Dump()) {
				t.Fatal("Undo did not restore exact store state")
			}
			undone := line(t, page(t, api, budgets.View{}), "food")
			if undone.CarriedIn.Amount != 10000 || undone.Limit.Amount != 20000 {
				t.Fatalf("after undo carriedIn=%d limit=%d, want 10000/20000", undone.CarriedIn.Amount, undone.Limit.Amount)
			}
		})
	}
}

func TestPeriodBoostMovesOnCappedRolloverDoNotMoveCap(t *testing.T) {
	t.Run("Raise this period", func(t *testing.T) {
		f, api := cappedRolloverFixture(t)
		rec, err := api.Raise(t.Context(), budgets.Raise{
			ID: "food", Stamp: form(t, api, "food", time.Time{}).Stamp, Amount: usd(4000),
		})
		if err != nil {
			t.Fatalf("Raise: %v", err)
		}
		l := line(t, page(t, api, budgets.View{}), "food")
		if l.CarriedIn.Amount != 10000 || l.Limit.Amount != 24000 {
			t.Fatalf("after Raise: carriedIn=%d limit=%d, want 10000/24000", l.CarriedIn.Amount, l.Limit.Amount)
		}
		if _, err := f.Undo(t.Context(), rec); err != nil {
			t.Fatal(err)
		}
		if l := line(t, page(t, api, budgets.View{}), "food"); l.Limit.Amount != 20000 {
			t.Fatalf("after Undo Raise: limit=%d, want 20000", l.Limit.Amount)
		}
	})

	t.Run("Cover from and into capped rollover", func(t *testing.T) {
		other := limit("dining", 10000)
		f, api := cappedRolloverFixture(t, other)
		kerneltest.Seed(t, f, kernel.Transactions, spend("mar-dining", "dining", date(time.March, 5), 13000))
		offer, err := api.CoverOffer(t.Context(), budgets.CoverAsk{To: map[string]money.Money{"dining": usd(3000)}})
		if err != nil {
			t.Fatalf("CoverOffer: %v", err)
		}
		rec, err := api.Cover(t.Context(), budgets.Cover{Moves: offer.Moves})
		if err != nil {
			t.Fatalf("Cover: %v", err)
		}
		p := page(t, api, budgets.View{})
		foodLine, diningLine := line(t, p, "food"), line(t, p, "dining")
		if foodLine.CarriedIn.Amount != 10000 || foodLine.Limit.Amount != 17000 || diningLine.Limit.Amount != 13000 {
			t.Fatalf("after Cover from food: food=(carry %d, lim %d) dining=(lim %d), want 10000/17000 and 13000",
				foodLine.CarriedIn.Amount, foodLine.Limit.Amount, diningLine.Limit.Amount)
		}
		if _, err := f.Undo(t.Context(), rec); err != nil {
			t.Fatal(err)
		}
		// Now cover INTO capped rollover from dining.
		kerneltest.Seed(t, f, kernel.Transactions, spend("mar-food", "food", date(time.March, 6), 23000))
		f2, api2 := cappedRolloverFixture(t, limit("fun", 10000))
		rec2, err := api2.Cover(t.Context(), budgets.Cover{Moves: []budgets.Move{{
			ToID:  "food",
			Stamp: form(t, api2, "food", time.Time{}).Stamp,
			From:  map[string]money.Money{"fun": usd(3000)},
		}}})
		if err != nil {
			t.Fatalf("Cover into food: %v", err)
		}
		p2 := page(t, api2, budgets.View{})
		if l := line(t, p2, "food"); l.CarriedIn.Amount != 10000 || l.Limit.Amount != 23000 {
			t.Fatalf("after Cover into food: carriedIn=%d limit=%d, want 10000/23000", l.CarriedIn.Amount, l.Limit.Amount)
		}
		if _, err := f2.Undo(t.Context(), rec2); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("Release leaves exact zero", func(t *testing.T) {
		f, api := cappedRolloverFixture(t)
		kerneltest.Seed(t, f, kernel.Transactions, spend("mar-food", "food", date(time.March, 5), 12000))
		rec, err := api.Release(t.Context(), "food", form(t, api, "food", time.Time{}).Stamp, time.Time{})
		if err != nil {
			t.Fatalf("Release: %v", err)
		}
		l := line(t, page(t, api, budgets.View{}), "food")
		if l.CarriedIn.Amount != 10000 || l.Limit.Amount != 12000 || l.Left.Amount != 0 {
			t.Fatalf("after Release: carriedIn=%d limit=%d left=%d, want 10000/12000/0", l.CarriedIn.Amount, l.Limit.Amount, l.Left.Amount)
		}
		if _, err := f.Undo(t.Context(), rec); err != nil {
			t.Fatal(err)
		}
	})
}

func TestStandingCoverCopyRaisesAndLaterCarryOnCappedRollover(t *testing.T) {
	t.Run("Standing cover from capped rollover", func(t *testing.T) {
		dest := limit("dining", 10000)
		dest.RecurringCover = &domain.RecurringCover{
			AmountMinor: 3000,
			Sources:     []domain.CoverShare{{BudgetID: "food", Weight: 1}},
		}
		f, api := cappedRolloverFixture(t, dest)
		rec, err := api.ApplyStandingCovers(t.Context())
		if err != nil {
			t.Fatalf("ApplyStandingCovers: %v", err)
		}
		p := page(t, api, budgets.View{})
		if fl := line(t, p, "food"); fl.CarriedIn.Amount != 10000 || fl.Limit.Amount != 17000 {
			t.Fatalf("standing cover source: carriedIn=%d limit=%d, want 10000/17000", fl.CarriedIn.Amount, fl.Limit.Amount)
		}
		if dl := line(t, p, "dining"); dl.Limit.Amount != 13000 {
			t.Fatalf("standing cover dest: limit=%d, want 13000", dl.Limit.Amount)
		}
		if _, err := f.Undo(t.Context(), rec); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("CopyRaises into capped rollover", func(t *testing.T) {
		f, api := cappedRolloverFixture(t)
		feb := date(time.February, 10)
		if _, err := api.Raise(t.Context(), budgets.Raise{
			ID: "food", Stamp: form(t, api, "food", feb).Stamp, Day: feb, Amount: usd(3000),
		}); err != nil {
			t.Fatalf("Raise Feb: %v", err)
		}
		rec, err := api.CopyRaises(t.Context(), feb, []string{"food"})
		if err != nil {
			t.Fatalf("CopyRaises: %v", err)
		}
		l := line(t, page(t, api, budgets.View{}), "food")
		if l.CarriedIn.Amount != 10000 || l.Limit.Amount != 23000 {
			t.Fatalf("after CopyRaises: carriedIn=%d limit=%d, want 10000/23000", l.CarriedIn.Amount, l.Limit.Amount)
		}
		if _, err := f.Undo(t.Context(), rec); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("Later period carry stays right", func(t *testing.T) {
		f, api := cappedRolloverFixture(t)
		adj := budgets.Adjustment{Hundredths: -2000}
		prev, err := api.AdjustPreview(t.Context(), adj)
		if err != nil {
			t.Fatal(err)
		}
		adj.Stamps = prev.Stamps
		if _, err := api.AdjustAll(t.Context(), adj); err != nil {
			t.Fatal(err)
		}
		// March has $160 available. With $0 spent, April carries in min($160, $100) = $100 -> $200.
		aprView := budgets.View{From: date(time.April, 1), To: date(time.April, 30)}
		if l := line(t, page(t, api, aprView), "food"); l.CarriedIn.Amount != 10000 || l.Limit.Amount != 20000 {
			t.Fatalf("April ($0 Mar spend): carriedIn=%d limit=%d, want 10000/20000", l.CarriedIn.Amount, l.Limit.Amount)
		}
		// With $100 spent in March, March carry-out is $60 -> April carries in $60 -> $160.
		kerneltest.Seed(t, f, kernel.Transactions, spend("mar-spend", "food", date(time.March, 12), 10000))
		if l := line(t, page(t, api, aprView), "food"); l.CarriedIn.Amount != 6000 || l.Limit.Amount != 16000 {
			t.Fatalf("April ($100 Mar spend): carriedIn=%d limit=%d, want 6000/16000", l.CarriedIn.Amount, l.Limit.Amount)
		}
	})
}
