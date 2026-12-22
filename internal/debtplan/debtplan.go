// SPDX-License-Identifier: MIT

// Package debtplan models paying a debt every two weeks, and says what the household's accounts owe
// (FP-T3c).
//
// "Biweekly payments pay your mortgage off years early" is true, and the reason is duller than it
// sounds: twenty-six half-payments is thirteen monthly payments, not twelve. The
// gain comes from paying MORE, not from paying more often — and a household that
// believes otherwise will happily switch to biweekly on a card that charges a fee
// for it and wonder why nothing changed.
package debtplan

import (
	"time"

	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/payoff"
)

// PeriodsPerYear is how many payments a biweekly schedule makes.
//
// Twenty-six, because a year holds 26 fortnights — which is 13 monthly payments'
// worth, not 12. That single extra payment is the entire effect.
const PeriodsPerYear = 26

// Biweekly is what switching to fortnightly payments does.
type Biweekly struct {
	// MonthlyMonths and BiweeklyMonths are how long each schedule takes, in
	// months.
	MonthlyMonths, BiweeklyMonths int
	// MonthsSaved is the difference, never negative.
	MonthsSaved int
	// MonthlyInterestMinor and BiweeklyInterestMinor are the total interest each
	// schedule pays.
	MonthlyInterestMinor, BiweeklyInterestMinor int64
	// InterestSavedMinor is what the switch saves.
	InterestSavedMinor int64
	// ExtraPerYearMinor is the extra money the switch actually costs each year —
	// one whole monthly payment.
	//
	// Reported prominently because it is the mechanism, and hiding it makes the
	// saving look like a free lunch. Somebody who cannot afford a thirteenth
	// payment cannot afford this plan, and should find that out here rather than
	// three months in.
	ExtraPerYearMinor int64
	// HalfPaymentMinor is what each fortnightly payment would be.
	HalfPaymentMinor int64
}

// SimulateBiweekly compares a monthly schedule against a fortnightly one, with the first payment on
// start.
//
// The fortnightly schedule is modelled as the monthly one plus a twelfth of a payment every month,
// to the nearest minor unit. Lenders credit biweekly payments in different ways; what they have in
// common is a thirteenth payment each year.
//
// Reports ok=false rather than a zero result when the loan cannot be modelled: no balance, no term,
// or a rate or an amount that cannot be calculated with.
func SimulateBiweekly(balanceMinor int64, aprPct float64, termMonths int, start time.Time) (Biweekly, bool) {
	if balanceMinor <= 0 || termMonths <= 0 || aprPct < 0 {
		return Biweekly{}, false
	}
	loan := payoff.Loan{Balance: balanceMinor, APRPercent: aprPct, Term: termMonths, First: start}
	monthly, err := payoff.Amortize(loan)
	if err != nil || !monthly.Clears {
		return Biweekly{}, false
	}
	loan.Extra, err = money.MulDiv(monthly.Payment, 1, 12, money.RoundHalfAwayFromZero)
	if err != nil || loan.Extra <= 0 {
		return Biweekly{}, false
	}
	fast, err := payoff.Amortize(loan)
	if err != nil || !fast.Clears {
		return Biweekly{}, false
	}
	return Biweekly{
		MonthlyMonths:         len(monthly.Rows),
		BiweeklyMonths:        len(fast.Rows),
		MonthsSaved:           len(monthly.Rows) - len(fast.Rows),
		MonthlyInterestMinor:  monthly.Interest,
		BiweeklyInterestMinor: fast.Interest,
		InterestSavedMinor:    monthly.Interest - fast.Interest,
		ExtraPerYearMinor:     monthly.Payment,
		HalfPaymentMinor:      monthly.Payment/2 + monthly.Payment%2,
	}, true
}

// Debt is what an account owes, in the household's base currency.
type Debt struct {
	ID           string
	Name         string
	BalanceMinor int64
	APRPct       float64
	// MinPaymentMinor is what is paid each month. Zero means unknown.
	MinPaymentMinor int64
}
