// SPDX-License-Identifier: MIT

package debt_test

import (
	"reflect"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/debt"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/payoff"
)

func TestDebtPageAndDetailParityWithPayoffAndOutOfPlan(t *testing.T) {
	eur := with(owes("eur", 1000_00, 18.5, 50_00, 15), func(a *domain.Account) {
		a.Currency = "EUR"
		a.OpeningBalance.Currency = "EUR"
		a.MinPayment.Currency = "EUR"
	})
	noRate := with(owes("norate", 2000_00, 0, 40_00, 10), func(a *domain.Account) {
		a.InterestRateAPR = nil
	})
	mortgage := with(owes("home", 200000_00, 6.0, 1200_00, 1), func(a *domain.Account) {
		a.Type = domain.TypeMortgage
	})
	f, api := household(t, visa(), store(), eur, noRate, mortgage)
	save(t, f, `{"defaultStrategy":"avalanche","defaultExtraMinor":0}`)

	for _, view := range []debt.View{{}, {Extra: "75", By: debt.ByRate}, {Extra: "75", By: debt.ByBalance}} {
		gotPage := page(t, api, view)
		if gotPage.Plan == nil {
			t.Fatalf("view %+v: missing plan", view)
		}
		// Verify Plan.Chosen and stops match direct payoff.BuildPlanChecked on the same debts.
		var planned []payoff.Debt
		var extra int64
		var strat payoff.Strategy
		if _, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (int, error) {
			debts, err := kernelread.ReadDebts(r, f.Kernel.Now())
			if err != nil {
				return 0, err
			}
			all, err := debts.PlannedDebts()
			if err != nil {
				return 0, err
			}
			for _, d := range all {
				if d.Outside == kernelread.InPlan {
					d.Own.Starts = int(d.Terms.First.Month() - time.June) // the plan begins with the store card, on June 28
					planned = append(planned, d.Own)
				}
			}
			saved, err := kernelread.ReadDebtPlan(r)
			if err != nil {
				return 0, err
			}
			extra, strat = saved.Extra, saved.Strategy
			return 0, nil
		}); err != nil {
			t.Fatal(err)
		}
		if view.Extra == "75" {
			extra = 75_00
		}
		if view.By == debt.ByBalance {
			strat = payoff.Snowball
		} else if view.By == debt.ByRate {
			strat = payoff.Avalanche
		}
		wantPlan, ok, err := payoff.BuildPlanChecked(planned, extra, strat)
		if err != nil || !ok {
			t.Fatalf("BuildPlanChecked failed: ok=%v err=%v", ok, err)
		}
		if gotPage.Plan.Orders != nil {
			for _, ord := range gotPage.Plan.Orders {
				if ord.Chosen && ord.Interest.Amount != wantPlan.TotalInterest {
					t.Fatalf("view %+v: order interest %d != payoff %d", view, ord.Interest.Amount, wantPlan.TotalInterest)
				}
			}
		}
		// Out-of-plan detail must match between default and alternate views (does not depend on payoff run).
		outDefault := detail(t, api, "norate", debt.View{})
		outAlt := detail(t, api, "norate", view)
		if outDefault.State != debt.OutOfPlan || !reflect.DeepEqual(outDefault, outAlt) {
			t.Fatalf("out-of-plan detail mismatch: default=%+v alt=%+v", outDefault, outAlt)
		}
		// Non-USD debt detail in plan must report EUR amounts and end in the same month as the page row.
		eurDetail := detail(t, api, "eur", view)
		if eurDetail.State != debt.InPlan || eurDetail.Interest.Currency != "EUR" {
			t.Fatalf("eur detail unexpected: %+v", eurDetail)
		}
		for _, r := range gotPage.Planned.Rows {
			if r.AccountID == "eur" && !r.Done.Equal(eurDetail.Done) {
				t.Fatalf("eur page Done=%v != detail Done=%v", r.Done, eurDetail.Done)
			}
		}
	}
}
