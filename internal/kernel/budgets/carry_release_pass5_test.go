// SPDX-License-Identifier: MIT

package budgets_test

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/settings"
)

func seedPass5House(t *testing.T, now time.Time, method budgets.Method) (*kerneltest.Fixture, budgets.API) {
	t.Helper()
	f := kerneltest.New(t)
	f.Clock.Set(now)
	api := budgets.New(f.Kernel)
	st := settings.Settings{BaseCurrency: "USD"}
	if _, err := f.Do(t.Context(), kernel.Command{Name: "test.settings", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		return kernel.PutSettings(tx, st)
	}}); err != nil {
		t.Fatal(err)
	}
	kerneltest.Seed(t, f, kernel.Categories,
		domain.Category{ID: "fun", Name: "Fun", Kind: domain.KindExpense},
		domain.Category{ID: "save", Name: "Emergency", Kind: domain.KindExpense},
	)
	kerneltest.Seed(t, f, kernel.Accounts,
		domain.Account{ID: "chk", Name: "Checking", Type: domain.TypeChecking, Class: domain.ClassAsset, Currency: "USD", OwnerID: budgets.Shared, Scope: domain.ScopeShared, OpeningBalance: usd(50_000_00)},
	)
	if _, err := api.SetMethod(t.Context(), method); err != nil {
		t.Fatal(err)
	}
	if _, err := api.SetIncome(t.Context(), budgets.Income{Kind: budgets.FixedIncome, Fixed: usd(4000_00)}); err != nil {
		t.Fatal(err)
	}
	if _, err := api.SetPoolLeftover(t.Context(), true); err != nil {
		t.Fatal(err)
	}
	return f, api
}

// F1: Weekly CapCarry in week 2 followed by StopCarry or Remove in week 3 of the same month
// must release only the capped $600.00, not double-release the legacy CapCarry entry (+$1,500 phantom).
func TestCarryReleasePass5_F1_WeeklyCapCarryThenStopOrDeleteSameMonth(t *testing.T) {
	for _, tc := range []struct {
		name   string
		remove bool
	}{
		{"cap in wk2 then stop carry in wk3", false},
		{"cap in wk2 then delete in wk3", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dec10 := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
			dec17 := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
			dec28 := time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)
			jan10 := time.Date(2027, 1, 10, 12, 0, 0, 0, time.UTC)

			f, api := seedPass5House(t, dec10, budgets.ZeroBased)
			if _, err := api.Add(t.Context(), budgets.Draft{
				ID: "fun", Name: "Fun", CategoryIDs: []string{"fun"}, OwnerID: budgets.Shared,
				Period: budgets.Weekly, Amount: usd(300_00), Day: time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC),
				CarryOver: true,
			}); err != nil {
				t.Fatal(err)
			}
			// Week 2 (Dec 10): cap carry to 2 periods (writes EffectiveMonth=zero).
			fm, err := api.Form(t.Context(), "fun", dec10)
			if err != nil {
				t.Fatal(err)
			}
			fm.Draft.CarryPeriods = 2
			if _, err := api.Edit(t.Context(), budgets.Edit{Draft: fm.Draft, Stamp: fm.Stamp}); err != nil {
				t.Fatal(err)
			}

			// Week 3 (Dec 17): fun carries $600.00 (2 weeks x $300); ALL = $4,600.00.
			f.Clock.Set(dec17)
			st, err := kernel.Query(t.Context(), f.Kernel, kernel.Settings)
			if err != nil {
				t.Fatal(err)
			}
			rates := st.RatesIn("USD")
			decV := carryMonthView(2026, 12, "")
			before := page(t, api, decV)
			beforeAll := allJobsBase(t, before, rates)
			if beforeAll != usd(4600_00) {
				t.Fatalf("before wk3 action: ALL=%v, want $4,600.00 (CarriedIn=%v)", beforeAll, before.CarriedIn.Amount)
			}

			fm, err = api.Form(t.Context(), "fun", dec17)
			if err != nil {
				t.Fatal(err)
			}
			beforeDump := f.Store.Dump()
			var rec kernel.Receipt
			if tc.remove {
				rec, err = api.Remove(t.Context(), "fun", fm.Stamp)
			} else {
				fm.Draft.CarryOver = false
				rec, err = api.Edit(t.Context(), budgets.Edit{Draft: fm.Draft, Stamp: fm.Stamp})
			}
			if err != nil {
				t.Fatal(err)
			}

			for _, when := range []time.Time{dec17, dec28, jan10} {
				f.Clock.Set(when)
				after := page(t, api, decV)
				afterAll := allJobsBase(t, after, rates)
				if afterAll != beforeAll {
					t.Errorf("on %s: ALL=%v, want %v (CarriedIn=%v)", when.Format(time.DateOnly), afterAll, beforeAll, after.CarriedIn.Amount)
				}
				if when.Equal(dec17) && after.CarriedIn.Amount != usd(600_00) {
					t.Errorf("on %s: CarriedIn=%v, want $600.00", when.Format(time.DateOnly), after.CarriedIn.Amount)
				}
			}

			f.Clock.Set(dec17)
			if _, err := f.Undo(t.Context(), rec); err != nil {
				t.Fatal(err)
			}
			if got := f.Store.Dump(); len(got) != len(beforeDump) {
				t.Errorf("Undo dump len mismatch: %d != %d", len(got), len(beforeDump))
			}
		})
	}
}

// F5: In Envelope mode, deleting a first-period quarterly/yearly budget (RolloverStart == period start)
// and then leaving Envelope mode in the same month must keep the $600.00 released carry.
func TestCarryReleasePass5_F5_EnvelopeQuarterlyFirstPeriodDeleteThenLeaveEnvelopes(t *testing.T) {
	dec10 := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	dec12 := time.Date(2026, 12, 12, 12, 0, 0, 0, time.UTC)
	jan10 := time.Date(2027, 1, 10, 12, 0, 0, 0, time.UTC)

	f, api := seedPass5House(t, dec10, budgets.Envelope)
	if _, err := api.Add(t.Context(), budgets.Draft{
		ID: "fun", Name: "Fun", CategoryIDs: []string{"fun"}, OwnerID: budgets.Shared,
		Period: budgets.Quarterly, Amount: usd(900_00), Day: time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC),
	}); err != nil {
		t.Fatal(err)
	}
	decV := carryMonthView(2026, 12, "")
	fm, err := api.Form(t.Context(), "fun", dec10)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := api.Remove(t.Context(), "fun", fm.Stamp); err != nil {
		t.Fatal(err)
	}
	afterDel := page(t, api, decV)
	if afterDel.CarriedIn.Amount != usd(600_00) {
		t.Fatalf("after delete in Envelope: CarriedIn=%v, want $600.00", afterDel.CarriedIn.Amount)
	}

	f.Clock.Set(dec12)
	if _, err := api.SetMethod(t.Context(), budgets.ZeroBased); err != nil {
		t.Fatal(err)
	}
	for _, when := range []time.Time{dec12, jan10} {
		f.Clock.Set(when)
		afterLeave := page(t, api, decV)
		if afterLeave.CarriedIn.Amount != usd(600_00) {
			t.Errorf("on %s after leaving Envelope: CarriedIn=%v, want $600.00 (Unassigned=%v)",
				when.Format(time.DateOnly), afterLeave.CarriedIn.Amount, afterLeave.Unassigned)
		}
	}
}

// F6: Switching a carrying weekly saving budget to spending in Dec week 1 must NOT leak
// Nov's $1,200 saving carry as spendable carry, and stopping carry or deleting in Dec week 2
// must release Dec week 1's $300 spending carry (ALL stays $4,300.00).
func TestCarryReleasePass5_F6_WeeklySaveToSpendThenStopOrDelete(t *testing.T) {
	for _, tc := range []struct {
		name   string
		remove bool
	}{
		{"save->spend wk1 then stop carry wk2", false},
		{"save->spend wk1 then delete wk2", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dec2 := time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)
			dec10 := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
			dec20 := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)

			f, api := seedPass5House(t, dec2, budgets.ZeroBased)
			if _, err := api.Add(t.Context(), budgets.Draft{
				ID: "em", Name: "Emergency", CategoryIDs: []string{"save"}, OwnerID: budgets.Shared,
				Period: budgets.Weekly, Amount: usd(300_00), Day: time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC),
				CarryOver: true, Saving: true,
			}); err != nil {
				t.Fatal(err)
			}
			// Dec 2 (week 1): switch Saving -> Spending while keeping CarryOver = true.
			fm, err := api.Form(t.Context(), "em", dec2)
			if err != nil {
				t.Fatal(err)
			}
			fm.Draft.Saving = false
			if _, err := api.Edit(t.Context(), budgets.Edit{Draft: fm.Draft, Stamp: fm.Stamp}); err != nil {
				t.Fatal(err)
			}

			// Dec 10 (week 2): only Dec week 1's $300 spending carry enters week 2 (NOT Nov's $1,200 saving carry).
			f.Clock.Set(dec10)
			st, err := kernel.Query(t.Context(), f.Kernel, kernel.Settings)
			if err != nil {
				t.Fatal(err)
			}
			rates := st.RatesIn("USD")
			decV := carryMonthView(2026, 12, "")
			before := page(t, api, decV)
			beforeAll := allJobsBase(t, before, rates)
			var emCarry = before.Budgets[0].CarriedIn
			if emCarry != usd(300_00) {
				t.Errorf("before wk2 action: em.CarriedIn=%v, want $300.00 (no Nov saving carry leak)", emCarry)
			}
			if beforeAll != usd(4300_00) {
				t.Errorf("before wk2 action: ALL=%v, want $4,300.00", beforeAll)
			}

			fm, err = api.Form(t.Context(), "em", dec10)
			if err != nil {
				t.Fatal(err)
			}
			if tc.remove {
				if _, err := api.Remove(t.Context(), "em", fm.Stamp); err != nil {
					t.Fatal(err)
				}
			} else {
				fm.Draft.CarryOver = false
				if _, err := api.Edit(t.Context(), budgets.Edit{Draft: fm.Draft, Stamp: fm.Stamp}); err != nil {
					t.Fatal(err)
				}
			}

			for _, when := range []time.Time{dec10, dec20} {
				f.Clock.Set(when)
				after := page(t, api, decV)
				afterAll := allJobsBase(t, after, rates)
				if afterAll != beforeAll {
					t.Errorf("on %s after wk2 action: ALL=%v, want %v (CarriedIn=%v)",
						when.Format(time.DateOnly), afterAll, beforeAll, after.CarriedIn.Amount)
				}
				if when.Equal(dec10) && after.CarriedIn.Amount != usd(300_00) {
					t.Errorf("on %s after wk2 action: CarriedIn=%v, want $300.00",
						when.Format(time.DateOnly), after.CarriedIn.Amount)
				}
			}
		})
	}
}
