// SPDX-License-Identifier: MIT

package repay

import (
	"slices"
	"strings"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// Charge is what is still to be charged on a debt this month, in its currency: what of the payments takes nothing off the debt.
type Charge struct {
	Interest money.Money
	// Taxes are those, and the insurance, that belong to this month, and Ahead those of a later due date next to them: a payment
	// that comes when the days of the next one have begun can pay both.
	Taxes, Ahead money.Money
	// Before are such ones that are booked already. They are owed, and their months bring none.
	Before money.Money
}

// Charges returns the interest, taxes and insurance that the app would book on a loan when an amount is paid on it today, and
// nothing when this month has them already. A card is charged by its bank, whatever is paid: see BankCharge.
func (h Household) Charges(debt domain.Account, amount money.Money) (Charge, error) {
	zero := money.Zero(debt.Currency)
	out := Charge{zero, zero, zero, zero}
	if !debt.IsInstallment() {
		var err error
		out.Interest.Amount, err = h.BankCharge(debt)
		return out, err
	}
	if !amount.IsPositive() || amount.Currency != debt.Currency {
		return out, nil
	}
	today := dateutil.CalendarDayUTC(h.Today)
	rows := slices.DeleteFunc(slices.Clone(h.Rows(debt.ID)), func(row domain.Transaction) bool {
		return dateutil.CalendarDayUTC(row.Date).After(today)
	})
	after, _, err := h.paying(debt, rows, planned{day: today}, amount.Amount, 0)
	if err != nil {
		return Charge{}, err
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
			to := &out.Interest.Amount
			if strings.HasPrefix(row.ID, IncludedPrefix) {
				to = &out.Taxes.Amount
			}
			if *to, err = money.Add(*to, charged); err != nil {
				return Charge{}, err
			}
		}
	}
	if out.Before.Amount, err = h.taxesAhead(debt, rows); err != nil {
		return Charge{}, err
	}
	all, err := h.taxesAhead(debt, after)
	if err != nil {
		return Charge{}, err
	}
	out.Ahead.Amount = max(all-out.Before.Amount, 0)
	out.Interest.Amount, out.Taxes.Amount = max(out.Interest.Amount, 0), max(out.Taxes.Amount-out.Ahead.Amount, 0)
	return out, nil
}

// taxesAhead are the taxes and insurance that are booked for due dates after this month, next to those of another due date. The
// first one of a month is no such: when a due date is paid early each time, every month still has its own.
func (h Household) taxesAhead(debt domain.Account, rows []domain.Transaction) (sum int64, err error) {
	if !hasIncluded(debt) {
		return 0, nil
	}
	book, month := NewBook(debt, rows, h.now()).AskedBy(&h), dateutil.MonthStart(dateutil.CalendarDayUTC(h.Today))
	paid, err := book.paidDues()
	for _, p := range paid {
		if err == nil && p.nth > 0 && p.entry != "" && dateutil.MonthStart(p.due).After(month) {
			sum, err = money.Sub(sum, book.Stated(book.Rows[book.Find(p.entry)]))
		}
	}
	return sum, err
}
