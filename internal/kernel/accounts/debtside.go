// SPDX-License-Identifier: MIT

package accounts

import "github.com/monstercameron/CashFlux/internal/money"

// DebtSide says on which side of zero a debt stands.
type DebtSide string

// The sides of a debt.
const (
	StillOwed   DebtSide = "owed"
	NothingOwed DebtSide = "nothing"
	// PaidTooMuch is money that the household has there.
	PaidTooMuch DebtSide = "credit"
)

// DebtSideOf reads the balance of a debt, in which money owed is negative.
func DebtSideOf(balance money.Money) DebtSide {
	switch {
	case balance.IsNegative():
		return StillOwed
	case balance.IsZero():
		return NothingOwed
	}
	return PaidTooMuch
}

// Side is where the debt stood on the day, or empty for an account that is no debt.
func (b Balance) Side() DebtSide {
	if !b.Debt {
		return ""
	}
	return DebtSideOf(b.Now)
}

// Side is where the debt stands today, or empty for an account that is no debt.
func (c Check) Side() DebtSide {
	if !c.Debt {
		return ""
	}
	return DebtSideOf(c.Shown)
}
