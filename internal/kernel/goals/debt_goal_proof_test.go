// SPDX-License-Identifier: MIT

package goals

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/goalplan"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

// Regression test for Defect 1: a partial debt goal charges interest on the full debt principal,
// not only on the goal target. $20,000 debt at 24% APR paying $300/mo toward a $5,000 goal never
// reaches its target because monthly interest (~$400) exceeds $300.
func TestPartialDebtGoalNeverReachesWhenPaymentBelowFullDebtInterest(t *testing.T) {
	apr := 24.0
	card := loan("card", "High APR card", 20000_00)
	card.InterestRateAPR = &apr
	goal := wish("partial", time.Time{})
	goal.Name = "Pay down $5,000 of card"
	goal.AccountID = "card"
	goal.TargetAmount = usd(5000_00)
	goal.MonthlyContribution = usd(300_00)
	goal.CreatedAt = on(2026, 3, 1)

	f, area := household(t, goal)
	kerneltest.Seed(t, f, kernel.Accounts, card)

	row := rowOf(t, area, "partial")
	if !row.Finish.IsZero() {
		t.Errorf("partial debt goal ($20k@24%%, $5k goal, $300/mo) reported finish %v, want zero (never)", row.Finish)
	}
}

// Regression test for Defect 1 + Defect 3: a target-dated partial debt goal asks for the exact
// monthly payment over the full debt balance so monthly ask and finish month agree to the cent.
func TestPartialDebtGoalTargetDateAgreesWithFinishMonth(t *testing.T) {
	apr := 24.0
	card := loan("card", "High APR card", 20000_00)
	card.InterestRateAPR = &apr
	goal := wish("partial", on(2027, 3, 1)) // 12 months from 2026-03-18
	goal.Name = "Pay down $5,000 of card"
	goal.AccountID = "card"
	goal.TargetAmount = usd(5000_00)
	goal.CreatedAt = on(2026, 3, 1)

	f, area := household(t, goal)
	kerneltest.Seed(t, f, kernel.Accounts, card)

	row := rowOf(t, area, "partial")
	rate, err := goalplan.DebtMonthlyRate(apr)
	ok(t, err)
	const first = 400_00 // a month of interest is booked with the payment of March
	wantAsk, err := goalplan.LeastDebt(20000_00+first, 5000_00+first, 12, rate)
	ok(t, err)
	if row.Monthly == nil || row.Monthly.Amount != wantAsk {
		t.Fatalf("partial debt monthly = %v, want %d", row.Monthly, wantAsk)
	}
	if row.Standing != OnTrack || !row.Finish.Equal(on(2027, 2, 1)) {
		t.Errorf("standing=%v finish=%v, want OnTrack and 2027-02-01", row.Standing, row.Finish)
	}
	outcome, err := area.Outcome(t.Context(), OutcomeAsk{GoalID: "partial", Monthly: some(wantAsk - 1)})
	ok(t, err)
	if !outcome.Finish.IsZero() && !outcome.Finish.After(on(2027, 2, 1)) {
		t.Errorf("1 cent less (%d) still finished by %v", wantAsk-1, outcome.Finish)
	}
}

// Regression test for Defect 2: non-amortizing debts that overflow int64 never get a fake finish date.
func TestNonAmortizingDebtGoalNeverGetsFakeFinishDate(t *testing.T) {
	for _, tc := range []struct {
		name    string
		balance int64
		apr     float64
		payment int64
	}{
		{"10k@36%/100", 10000_00, 36.0, 100_00},
		{"50k@29.99%/500", 50000_00, 29.99, 500_00},
	} {
		t.Run(tc.name, func(t *testing.T) {
			apr := tc.apr
			debt := loan("debt", tc.name, tc.balance)
			debt.InterestRateAPR = &apr
			goal := wish("payoff", time.Time{})
			goal.Name = "Pay off " + tc.name
			goal.AccountID = "debt"
			goal.TargetAmount = usd(tc.balance)
			goal.MonthlyContribution = usd(tc.payment)
			goal.CreatedAt = on(2026, 3, 1)

			f, area := household(t, goal)
			kerneltest.Seed(t, f, kernel.Accounts, debt)

			row := rowOf(t, area, "payoff")
			if !row.Finish.IsZero() {
				t.Errorf("%s: got fake finish date %v, want zero (never)", tc.name, row.Finish)
			}
		})
	}
}

// Regression test for Defect 3: a high-APR (30%) full debt goal asks for the exact minimum monthly
// payment so it finishes in the exact target month rather than overshooting by 2.5% and finishing early.
func TestHighAPRDebtGoalAskMatchesFinishMonthToTheCent(t *testing.T) {
	apr := 30.0
	card := loan("card", "Store card", 10000_00)
	card.InterestRateAPR = &apr
	goal := wish("payoff", on(2028, 3, 1)) // 24 months: Mar 2026 .. Feb 2028
	goal.Name = "Pay off store card"
	goal.AccountID = "card"
	goal.TargetAmount = usd(10000_00)
	goal.CreatedAt = on(2026, 3, 1)

	f, area := household(t, goal)
	kerneltest.Seed(t, f, kernel.Accounts, card)

	row := rowOf(t, area, "payoff")
	rate, err := goalplan.DebtMonthlyRate(apr)
	ok(t, err)
	const first = 250_00 // a month of interest is booked with the payment of March
	wantAsk, err := goalplan.LeastDebt(10000_00+first, 10000_00+first, 24, rate)
	ok(t, err)
	if row.Monthly == nil || row.Monthly.Amount != wantAsk {
		t.Fatalf("monthly = %v, want LeastDebt %d", row.Monthly, wantAsk)
	}
	if !row.Finish.Equal(on(2028, 2, 1)) {
		t.Errorf("finish = %v, want 2028-02-01", row.Finish)
	}
	outcome, err := area.Outcome(t.Context(), OutcomeAsk{GoalID: "payoff", Monthly: some(wantAsk - 1)})
	ok(t, err)
	if !outcome.Finish.Equal(on(2028, 3, 1)) {
		t.Errorf("1 cent less finished %v, want 2028-03-01", outcome.Finish)
	}
}
