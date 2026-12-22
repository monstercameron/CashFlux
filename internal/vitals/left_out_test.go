// SPDX-License-Identifier: MIT

package vitals

import (
	"slices"
	"testing"
)

// A rate nobody entered is not a rate of 0%: such a debt stays out of the
// horizon and out of the average rate, and is named.
func TestADebtWithoutARateIsNamedAndNotCountedAtZero(t *testing.T) {
	card := Debt{Name: "Card", BalanceMinor: 500000, AprPercent: 22, MinPaymentMinor: 15000, InPayoff: true}
	open := Debt{Name: "Store card", BalanceMinor: 500000, RateUnknown: true, MinPaymentMinor: 15000, InPayoff: true}

	alone := Evaluate(Inputs{Debts: []Debt{open}})
	if alone.PayoffApplicable || !slices.Equal(alone.PayoffLeftOut, []string{"Store card"}) {
		t.Errorf("only an unknown rate: horizon of %d months, left out %v", alone.PayoffMonths, alone.PayoffLeftOut)
	}
	if alone.WeightedAprTone != ToneNone || alone.WeightedAprPercent != 0 {
		t.Errorf("only an unknown rate: average rate %v (%q), want none", alone.WeightedAprPercent, alone.WeightedAprTone)
	}

	both := Evaluate(Inputs{Debts: []Debt{card, open}})
	if both.PayoffMonths != 52 {
		t.Errorf("horizon = %d months, want the 52 of the card at 22%%", both.PayoffMonths)
	}
	if both.WeightedAprPercent != 22 || !slices.Equal(both.RateLeftOut, []string{"Store card"}) {
		t.Errorf("average rate = %v%% without %v, want 22%% without the store card", both.WeightedAprPercent, both.RateLeftOut)
	}
	if both.TotalDebtMinor != 1000000 || both.MinPaymentsMinor != 30000 {
		t.Errorf("total %d and minimums %d must still count both", both.TotalDebtMinor, both.MinPaymentsMinor)
	}
}

func TestADebtWithoutAMinimumIsNamed(t *testing.T) {
	r := Evaluate(Inputs{Debts: []Debt{
		{Name: "Card", BalanceMinor: 500000, AprPercent: 22, MinPaymentMinor: 15000, InPayoff: true},
		{Name: "Loan", BalanceMinor: 100000, AprPercent: 5, InPayoff: true},
		{Name: "Free loan", BalanceMinor: 100000, MinPaymentMinor: 10000, InPayoff: true},
	}})
	if r.PayoffNeverClears || r.PayoffMonths == 0 || !slices.Equal(r.PayoffLeftOut, []string{"Loan"}) {
		t.Errorf("never=%v months=%d left out %v", r.PayoffNeverClears, r.PayoffMonths, r.PayoffLeftOut)
	}
	if len(r.RateLeftOut) != 0 {
		t.Errorf("an entered rate of 0%% counts, but %v was left out", r.RateLeftOut)
	}
}
