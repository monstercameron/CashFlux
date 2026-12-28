// SPDX-License-Identifier: MIT

package repay

import (
	"slices"
	"strings"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// Charges returns the interest, taxes and insurance that the app would book on a loan when an amount is paid on it today:
// what of that payment takes nothing off the debt. It is nothing for a debt that its bank charges, such as a card,
// and when this month has them already.
func (h Household) Charges(debt domain.Account, amount money.Money) (interest, taxes money.Money, err error) {
	interest, taxes = money.Zero(debt.Currency), money.Zero(debt.Currency)
	if !debt.IsInstallment() || !amount.IsPositive() || amount.Currency != debt.Currency {
		return interest, taxes, nil
	}
	today := dateutil.CalendarDayUTC(h.Today)
	rows := slices.DeleteFunc(slices.Clone(h.Rows(debt.ID)), func(row domain.Transaction) bool {
		return dateutil.CalendarDayUTC(row.Date).After(today)
	})
	after, _, err := h.paying(debt, rows, planned{day: today}, amount.Amount, 0)
	if err != nil {
		return interest, taxes, err
	}
	book := NewBook(debt, nil, h.now())
	for sign, list := range [][]domain.Transaction{rows, after} {
		for _, row := range list {
			if row.AccountID != debt.ID || !IsShare(debt.ID, row.ID) {
				continue
			}
			charged := book.Stated(row) // below zero
			if sign == 1 {
				charged = -charged
			}
			to := &interest.Amount
			if strings.HasPrefix(row.ID, IncludedPrefix) {
				to = &taxes.Amount
			}
			if *to, err = money.Add(*to, charged); err != nil {
				return interest, taxes, err
			}
		}
	}
	interest.Amount, taxes.Amount = max(interest.Amount, 0), max(taxes.Amount, 0)
	return interest, taxes, nil
}
