// SPDX-License-Identifier: MIT

package repay

import (
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// EachMonth returns what is paid on a debt each month: what the bills of the household for it come to when that
// reaches the payment of the debt, and else that payment. The payment is the one that is saved, or without one
// the one that follows from the payments that are left of the term, with the taxes and insurance it contains. It
// is zero when nobody knows one. byBills says which of them it is, so that a small bill for something extra never
// takes the place of the payment.
//
// stated is the balance at the end of today as a person reads it, and month what the bills come to, in the
// currency of the debt.
func EachMonth(account domain.Account, stated int64, today time.Time, month money.Money) (each money.Money, byBills bool, err error) {
	each = account.MinPayment
	least := each.Amount
	if least <= 0 {
		first, day := Next(account, today)
		terms, _, err := OfSummary(account, stated, Includes(account), Open{Due: first, Day: day})
		if err != nil {
			return each, false, err
		}
		if terms.WorkedOut {
			if least, err = money.Add(terms.Payment, Includes(account)); err != nil {
				return each, false, err
			}
			each = money.New(least, account.Currency)
			// A bill that is a few cents short, because a payment was rounded or came late, is still the
			// payment: with it the term ends at most one payment later.
			if short, err := money.Mul(least-min(month.Amount, least), int64(terms.Left)); err == nil && short < least {
				least = month.Amount - 1
			}
		}
	}
	if month.Amount > least {
		return month, true, nil
	}
	return each, false, nil
}

// Includes is the part of the monthly payment of a debt that pays for something else, or zero.
func Includes(account domain.Account) int64 {
	if account.PaymentIncludes == nil {
		return 0
	}
	return max(0, account.PaymentIncludes.Amount)
}
