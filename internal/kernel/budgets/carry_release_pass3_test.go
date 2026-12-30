// SPDX-License-Identifier: MIT

package budgets_test

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

func TestCarryReleasePass3(t *testing.T) {
	t.Run("R2 weekly stopped Dec 2 stays released on Dec 14 and Jan 10", func(t *testing.T) {
		now := time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)
		f, api, _ := seedCarryHouse(t, now, budgets.ZeroBased, true, true, 100_00, "USD", budgets.Weekly)
		fm, err := api.Form(t.Context(), "fun", now)
		if err != nil {
			t.Fatal(err)
		}
		fm.Draft.CarryOver = false
		if _, err := api.Edit(t.Context(), budgets.Edit{Draft: fm.Draft, Stamp: fm.Stamp}); err != nil {
			t.Fatal(err)
		}
		for _, check := range []time.Time{
			now,
			time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC),
			time.Date(2027, 1, 10, 12, 0, 0, 0, time.UTC),
		} {
			f.Clock.Set(check)
			dec := page(t, api, carryMonthView(2026, 12, ""))
			if dec.CarriedIn.Amount != usd(1100_00) {
				t.Errorf("on %s: December CarriedIn = %v, want $1,100.00", check.Format(time.DateOnly), dec.CarriedIn.Amount)
			}
		}
	})

	for _, tc := range []struct {
		name string
		act  func(t *testing.T, api budgets.API, now time.Time)
	}{
		{"saving then remove", func(t *testing.T, api budgets.API, now time.Time) {
			fm, err := api.Form(t.Context(), "fun", now)
			if err != nil {
				t.Fatal(err)
			}
			fm.Draft.Saving = true
			if _, err := api.Edit(t.Context(), budgets.Edit{Draft: fm.Draft, Stamp: fm.Stamp}); err != nil {
				t.Fatal(err)
			}
			fm, err = api.Form(t.Context(), "fun", now)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := api.Remove(t.Context(), "fun", fm.Stamp); err != nil {
				t.Fatal(err)
			}
		}},
		{"saving then stop", func(t *testing.T, api budgets.API, now time.Time) {
			fm, err := api.Form(t.Context(), "fun", now)
			if err != nil {
				t.Fatal(err)
			}
			fm.Draft.Saving = true
			if _, err := api.Edit(t.Context(), budgets.Edit{Draft: fm.Draft, Stamp: fm.Stamp}); err != nil {
				t.Fatal(err)
			}
			fm, err = api.Form(t.Context(), "fun", now)
			if err != nil {
				t.Fatal(err)
			}
			fm.Draft.CarryOver = false
			if _, err := api.Edit(t.Context(), budgets.Edit{Draft: fm.Draft, Stamp: fm.Stamp}); err != nil {
				t.Fatal(err)
			}
		}},
		{"stop then saving", func(t *testing.T, api budgets.API, now time.Time) {
			fm, err := api.Form(t.Context(), "fun", now)
			if err != nil {
				t.Fatal(err)
			}
			fm.Draft.CarryOver = false
			if _, err := api.Edit(t.Context(), budgets.Edit{Draft: fm.Draft, Stamp: fm.Stamp}); err != nil {
				t.Fatal(err)
			}
			fm, err = api.Form(t.Context(), "fun", now)
			if err != nil {
				t.Fatal(err)
			}
			fm.Draft.Saving = true
			if _, err := api.Edit(t.Context(), budgets.Edit{Draft: fm.Draft, Stamp: fm.Stamp}); err != nil {
				t.Fatal(err)
			}
		}},
	} {
		t.Run("R3 "+tc.name, func(t *testing.T) {
			now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
			_, api, rates := seedCarryHouse(t, now, budgets.ZeroBased, true, true, 100_00, "USD", budgets.Monthly)
			before := page(t, api, carryMonthView(2026, 12, ""))
			wantAll, err := allJobsBase(t, before, rates).Add(before.Saved.Amount)
			if err != nil {
				t.Fatal(err)
			}
			tc.act(t, api, now)
			after := page(t, api, carryMonthView(2026, 12, ""))
			gotAll, err := allJobsBase(t, after, rates).Add(after.Saved.Amount)
			if err != nil {
				t.Fatal(err)
			}
			if gotAll != wantAll {
				t.Errorf("ALL+saved = %v, want %v (CarriedIn=%v, Unassigned=%v)", gotAll, wantAll, after.CarriedIn.Amount, *after.Unassigned)
			}
			if after.CarriedIn.Amount != usd(200_00) {
				t.Errorf("CarriedIn = %v, want $200.00", after.CarriedIn.Amount)
			}
		})
	}

	t.Run("R5 quarterly deleted Dec 10 releases only what remained entering Dec", func(t *testing.T) {
		now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
		f, api, _ := seedCarryHouse(t, now, budgets.ZeroBased, true, false, 100_00, "USD", budgets.Monthly)
		for _, id := range []string{"food", "fun", "trip"} {
			fm, err := api.Form(t.Context(), id, now)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := api.RemoveWithHistory(t.Context(), id, fm.Stamp); err != nil {
				t.Fatal(err)
			}
		}
		d := func(m time.Month, day int) time.Time { return time.Date(2026, m, day, 0, 0, 0, 0, time.UTC) }
		kerneltest.Seed(t, f, kernel.Transactions,
			domain.Transaction{ID: "q3-fun", AccountID: "chk", CategoryID: "fun", Date: d(8, 5), Amount: usd(-700_00)},
			domain.Transaction{ID: "oct-fun", AccountID: "chk", CategoryID: "fun", Date: d(10, 5), Amount: usd(-500_00)},
			domain.Transaction{ID: "nov-fun", AccountID: "chk", CategoryID: "fun", Date: d(11, 5), Amount: usd(-500_00)},
			domain.Transaction{ID: "oct-food", AccountID: "chk", CategoryID: "food", Date: d(10, 5), Amount: usd(-300_00)},
			domain.Transaction{ID: "nov-food", AccountID: "chk", CategoryID: "food", Date: d(11, 5), Amount: usd(-300_00)},
		)
		if _, err := api.Add(t.Context(), budgets.Draft{ID: "food", CategoryIDs: []string{"food"}, OwnerID: budgets.Shared, Period: budgets.Monthly, Amount: usd(300_00), Day: d(7, 1)}); err != nil {
			t.Fatal(err)
		}
		if _, err := api.Add(t.Context(), budgets.Draft{ID: "fun", CategoryIDs: []string{"fun"}, OwnerID: budgets.Shared, Period: budgets.Quarterly, Amount: usd(900_00), Day: d(7, 1), CarryOver: true}); err != nil {
			t.Fatal(err)
		}
		fm, err := api.Form(t.Context(), "fun", now)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := api.Remove(t.Context(), "fun", fm.Stamp); err != nil {
			t.Fatal(err)
		}
		dec := page(t, api, carryMonthView(2026, 12, ""))
		if dec.CarriedIn.Amount != usd(-200_00) {
			t.Errorf("December CarriedIn = %v, want -$200.00", dec.CarriedIn.Amount)
		}
		if dec.Unassigned == nil || *dec.Unassigned != usd(1500_00) {
			t.Errorf("December Unassigned = %v, want $1,500.00", dec.Unassigned)
		}
	})
}
