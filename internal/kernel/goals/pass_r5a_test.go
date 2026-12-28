// SPDX-License-Identifier: MIT

package goals

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/goalplan"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/payoff"
	"github.com/monstercameron/CashFlux/internal/repay"
)

func TestDebtGoalIncludesInterestInPayoffAndMonthlyNeeded(t *testing.T) {
	apr := 6.0
	const balance int64 = 10000_00
	const payment int64 = 200_00

	// Payoff with 6% APR takes longer than 50 months (0% APR).
	sched, err := payoff.Amortize(payoff.Loan{
		Balance: balance, APRPercent: apr, Payment: payment, First: on(2026, 3, 1),
	})
	ok(t, err)
	if !sched.Clears {
		t.Fatal("expected loan to clear")
	}
	wantMonths := len(sched.Rows)
	if wantMonths <= 50 {
		t.Fatalf("expected interest-bearing loan to take >50 months, got %d", wantMonths)
	}

	// Goal path with DebtAPR must take more than 50 months and agree closely with Amortize.
	balances, reached, err := goalplan.Path(goalplan.Saver{
		Target:  balance,
		First:   payment,
		Monthly: payment,
		DebtAPR: apr,
	})
	ok(t, err)
	if !reached {
		t.Fatal("expected goal path with APR to reach target")
	}
	if len(balances) <= 50 {
		t.Errorf("goal path ignored interest: got %d months, want >50 (amortize=%d)", len(balances), wantMonths)
	}
	if diff := len(balances) - wantMonths; diff < -1 || diff > 1 {
		t.Errorf("goal path months = %d, amortize = %d (want within 1 month)", len(balances), wantMonths)
	}

	// A payment that does not cover monthly interest must never reach or overflow.
	_, reached, err = goalplan.Path(goalplan.Saver{
		Target:  balance,
		First:   10_00,
		Monthly: 10_00,
		DebtAPR: 24.0,
	})
	ok(t, err)
	if reached {
		t.Error("expected underpaying high-APR debt goal to never reach target")
	}

	// Target-dated debt goal computes monthly needed via goalplan.LeastDebt so ask and finish month agree.
	car := loan("car", "Car loan", balance)
	car.InterestRateAPR = &apr
	goal := wish("payoff", on(2028, 3, 1))
	goal.Name = "Pay off car loan"
	goal.AccountID = "car"
	goal.TargetAmount = usd(balance)
	goal.CreatedAt = on(2026, 3, 1)
	f, area := household(t, goal)
	kerneltest.Seed(t, f, kernel.Accounts, car)
	row := rowOf(t, area, "payoff")
	months := goalplan.MonthsLeft(on(2026, 3, 18), on(2028, 3, 1))
	rate, err := goalplan.DebtMonthlyRate(apr)
	ok(t, err)
	first, err := repay.Interest(balance, apr, 1) // is booked with the payment of March
	ok(t, err)
	wantAsk, err := goalplan.LeastDebt(balance+first, balance+first, months, rate)
	ok(t, err)
	if row.Monthly == nil || row.Monthly.Amount != wantAsk {
		t.Errorf("debt goal monthly = %v, want LeastDebt %d", row.Monthly, wantAsk)
	}
	if !row.Finish.Equal(on(2028, 2, 1)) {
		t.Errorf("debt goal finish = %v, want 2028-02-01", row.Finish)
	}
}
