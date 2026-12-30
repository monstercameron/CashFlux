// SPDX-License-Identifier: MIT

package planning

import (
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
)

// CheckTried refuses an amount that cannot be tried because it is not above zero. None at all is fine: then nothing is
// tried. field is where a form shows the problem.
func CheckTried(field string, amount *money.Money) error {
	var problems kernel.Problems
	if amount != nil && !amount.IsPositive() {
		problems.Add(field, ProblemAmountZero)
	}
	return problems.Err()
}

// PaysDebts reports that payments to debts take something out of a month. It is false as well when Debts puts back
// interest that was spent and not paid.
func (p Pace) PaysDebts() bool { return p.Debts != nil && p.Debts.IsPositive() }

// OnlyDebts reports that a month would leave something if there were no debts to pay.
func (p Pace) OnlyDebts() bool { return p.PaysDebts() && p.Before.IsPositive() }

// SaveBy reports whether a goal would help to buy it, and the month to save until, which is zero when no month is
// known.
func (p Purchase) SaveBy() (month time.Time, helps bool) {
	switch p.State {
	case PurchaseLater, PurchaseNever, PurchaseNotNow:
	default:
		return time.Time{}, false
	}
	if p.By.IsZero() {
		return p.Month, true
	}
	return p.By, true
}

// Suggested is what the household kept in a year, offered as what it adds while nothing is added; nil otherwise.
func (r Retirement) Suggested() *money.Money {
	if r.Used.Added != nil && !r.Used.Added.IsZero() {
		return nil
	}
	return r.KeptYear
}
