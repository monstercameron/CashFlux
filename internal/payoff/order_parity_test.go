// SPDX-License-Identifier: MIT

package payoff

import (
	"fmt"
	"math/rand/v2"
	"reflect"
	"sort"
	"testing"

	"github.com/monstercameron/CashFlux/internal/money"
)

// refBefore is the order of two debts in the currency of the plan.
func refBefore(s Strategy, a, b Debt) bool {
	higher, smaller := a.AprPercent > b.AprPercent, a.Balance < b.Balance
	if s == Avalanche {
		return higher || a.AprPercent == b.AprPercent && smaller
	}
	return smaller || a.Balance == b.Balance && higher
}

// refPayMonth runs payMonth with sort.SliceStable as the reference ordering before the insertion-sort change.
func refPayMonth(debts []owing, budget int64, strategy Strategy, month int) (int64, error) {
	least := int64(0)
	for i := range debts {
		d := &debts[i]
		interest, err := d.rate.Of(d.Balance, money.RoundHalfAwayFromZero)
		if err == nil {
			d.Balance, err = money.Add(d.Balance, interest)
		}
		if err == nil {
			d.row = DebtMonth{Interest: interest, Least: d.minimum(month)}
			d.outcome.Interest, err = money.Add(d.outcome.Interest, interest)
		}
		if err != nil {
			return 0, err
		}
		if least, err = money.Add(least, d.due(month)); err != nil {
			return 0, err
		}
	}
	budget = max(budget, least)
	order := make([]int, len(debts))
	for i := range debts {
		order[i] = i
		pay := min(debts[i].due(month), budget)
		budget -= pay
		if err := debts[i].pay(pay); err != nil {
			return 0, err
		}
	}
	sort.SliceStable(order, func(i, j int) bool { return refBefore(strategy, debts[order[i]].Debt, debts[order[j]].Debt) })
	var owed int64
	for _, i := range order {
		pay := min(debts[i].Balance, budget)
		budget -= pay
		err := debts[i].pay(pay)
		if err == nil {
			owed, err = money.Add(owed, debts[i].Balance)
		}
		if err != nil {
			return 0, err
		}
	}
	return owed, nil
}

func refBuildPlan(debts []Debt, extra int64, strategy Strategy) (Plan, bool, error) {
	r, err := newRun(debts, extra, strategy)
	if err != nil {
		return Plan{}, false, err
	}
	if len(r.active) == 0 {
		return Plan{}, true, nil
	}
	if r.budget <= 0 {
		return Plan{}, false, nil
	}
	var plan Plan
	for r.month < MaxPaymentMonths && r.owed > 0 {
		r.month++
		budget := r.budget
		if r.month == 1 {
			if budget, err = r.opening(); err != nil {
				return Plan{}, false, err
			}
		}
		owed, err := refPayMonth(r.active, budget, r.strategy, r.month)
		if err != nil {
			return Plan{}, false, err
		}
		for i := range r.active {
			d := &r.active[i]
			if d.outcome.Month > 0 {
				continue
			}
			d.row.Left = d.Balance
			d.outcome.Rows = append(d.outcome.Rows, d.row)
			if d.Balance == 0 {
				d.outcome.Month = r.month
				plan.Order = append(plan.Order, d.Name)
				plan.ClearedMonths = append(plan.ClearedMonths, r.month)
			}
		}
		r.owed = owed
		plan.Months = r.month
		plan.Schedule = append(plan.Schedule, r.owed)
	}
	if r.owed > 0 {
		return Plan{}, false, nil
	}
	for _, d := range r.active {
		plan.TotalInterest += d.outcome.Interest
		plan.TotalPaid += d.outcome.Paid
		plan.Debts = append(plan.Debts, d.outcome)
	}
	return plan, true, nil
}

func TestInsertionSortOrderMatchesSliceStableTiesAnd200Debts(t *testing.T) {
	// Identical rates and identical balances (strict stability check on input order).
	tied := []Debt{
		{ID: "d1", Name: "First", Balance: 1000_00, AprPercent: 18.0, MinPayment: 50_00},
		{ID: "d2", Name: "Second", Balance: 1000_00, AprPercent: 18.0, MinPayment: 50_00},
		{ID: "d3", Name: "Third", Balance: 1000_00, AprPercent: 18.0, MinPayment: 50_00},
		{ID: "d4", Name: "Fourth", Balance: 500_00, AprPercent: 18.0, MinPayment: 25_00},
		{ID: "d5", Name: "Fifth", Balance: 500_00, AprPercent: 18.0, MinPayment: 25_00},
		{ID: "d6", Name: "Sixth", Balance: 1000_00, AprPercent: 12.0, MinPayment: 50_00},
		{ID: "d7", Name: "Seventh", Balance: 1000_00, AprPercent: 12.0, MinPayment: 50_00},
	}
	for _, strat := range []Strategy{Avalanche, Snowball} {
		for _, extra := range []int64{0, 250_00, 1000_00} {
			got, gotOK, gotErr := BuildPlanChecked(tied, extra, strat)
			want, wantOK, wantErr := refBuildPlan(tied, extra, strat)
			if gotErr != nil || wantErr != nil || gotOK != wantOK || !reflect.DeepEqual(got, want) {
				t.Fatalf("tied strat=%d extra=%d mismatch: ok=(%v,%v) err=(%v,%v)", strat, extra, gotOK, wantOK, gotErr, wantErr)
			}
		}
	}

	// 200 debts with intentional APR and balance ties, varying minimums, and Ahead amounts.
	rng := rand.New(rand.NewPCG(200, 99))
	aprs := []float64{0, 5.5, 12, 12, 18.99, 24.99, 24.99}
	balances := []int64{500_00, 1000_00, 1000_00, 2500_00, 5000_00}
	many := make([]Debt, 200)
	for i := range many {
		bal := balances[rng.IntN(len(balances))]
		apr := aprs[rng.IntN(len(aprs))]
		minPay := max(25_00, bal/20)
		ahead := int64(0)
		if i%10 == 0 {
			ahead = minPay / 2
		}
		many[i] = Debt{
			ID:         fmt.Sprintf("id-%03d", i),
			Name:       fmt.Sprintf("Debt %03d", i),
			Balance:    bal,
			AprPercent: apr,
			MinPayment: minPay,
			Ahead:      ahead,
		}
	}
	for _, strat := range []Strategy{Avalanche, Snowball} {
		got, gotOK, gotErr := BuildPlanChecked(many, 5000_00, strat)
		want, wantOK, wantErr := refBuildPlan(many, 5000_00, strat)
		if gotErr != nil || wantErr != nil || !gotOK || !wantOK {
			t.Fatalf("200 debts strat=%d failed: ok=(%v,%v) err=(%v,%v)", strat, gotOK, wantOK, gotErr, wantErr)
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("200 debts strat=%d plan mismatch vs sort.SliceStable reference", strat)
		}
	}
}
