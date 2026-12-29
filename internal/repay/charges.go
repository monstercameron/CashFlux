// SPDX-License-Identifier: MIT

package repay

import (
	"strings"
	"time"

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
	cKey := chargesKey{accountID: debt.ID, dueDay: debt.DueDayOfMonth, amount: amount.Amount, currency: amount.Currency}
	if h.cache != nil {
		h.cache.mu.Lock()
		cached := h.cache.charges[cKey]
		h.cache.mu.Unlock()
		if cached != nil && sameDebtTerms(cached.account, &debt) {
			return cached.charge, nil
		}
	}
	today := dateutil.CalendarDayUTC(h.Today)
	rows := rowsThrough(h.Rows(debt.ID), today)
	beforePlan, err := h.baseDuePlan(debt, rows, true)
	if err != nil {
		return Charge{}, err
	}
	after, afterPlan, _, err := h.payingWithPlan(debt, rows, planned{day: today}, amount.Amount, 0, beforePlan)
	if err != nil {
		return Charge{}, err
	}
	book := newReadBook(debt, nil, h.now())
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
	taxBefore, err := h.taxesAhead(debt, rows)
	if err != nil {
		return Charge{}, err
	}
	taxAfter, err := h.taxesAhead(debt, after)
	if err != nil {
		return Charge{}, err
	}
	intBefore, err := h.interestAheadPlan(debt, rows, beforePlan)
	if err != nil {
		return Charge{}, err
	}
	intAfter, err := h.interestAheadPlan(debt, after, afterPlan)
	if err != nil {
		return Charge{}, err
	}
	taxAhead := max(taxAfter-taxBefore, 0)
	intAhead := max(intAfter-intBefore, 0)
	if out.Before.Amount, err = money.Add(taxBefore, intBefore); err != nil {
		return Charge{}, err
	}
	if out.Ahead.Amount, err = money.Add(taxAhead, intAhead); err != nil {
		return Charge{}, err
	}
	out.Interest.Amount = max(out.Interest.Amount-intAhead, 0)
	out.Taxes.Amount = max(out.Taxes.Amount-taxAhead, 0)
	if h.cache != nil {
		interned := h.cache.monthsCache.internAccount(debt)
		h.cache.mu.Lock()
		h.cache.charges[cKey] = &cachedCharge{account: interned, charge: out}
		h.cache.mu.Unlock()
	}
	return out, nil
}

// interestAheadPlan is the interest booked for due dates after this month, next to an earlier due date paid in this month.
// Mirrors taxesAhead: when a due date is paid early each time, the first payment of a month still counts in full.
func (h Household) interestAheadPlan(debt domain.Account, rows []domain.Transaction, existing *duePlan) (sum int64, err error) {
	if debt.DueDayOfMonth <= 0 {
		return 0, nil
	}
	month := dateutil.MonthStart(dateutil.CalendarDayUTC(h.Today))
	plan := existing
	if plan == nil {
		book := newReadBook(debt, rows, h.now()).AskedBy(&h)
		if plan, err = book.newDuePlan(); err != nil {
			return 0, err
		}
	}
	book := plan.book
	seen := 0
	for i, a := range plan.anchors {
		if !dateutil.MonthStart(dateutil.CalendarDayUTC(a.payment.Date)).Equal(month) {
			continue
		}
		if a.entry != "" && dateutil.MonthStart(a.due).After(month) {
			booked := -book.Stated(book.Rows[plan.findRow(a.entry)])
			if seen > 0 {
				if sum, err = money.Add(sum, booked); err != nil {
					return 0, err
				}
			} else if !a.firstDue.IsZero() && !dateutil.MonthStart(a.firstDue).After(month) {
				// One payment covers both a due date in/before this month and one after it: only the later due date is ahead.
				part, err := plan.interestUpToMonth(i, month)
				if err != nil {
					return 0, err
				}
				if sum, err = money.Add(sum, max(booked-part, 0)); err != nil {
					return 0, err
				}
			}
		}
		seen++
	}
	return sum, nil
}

func (p *duePlan) interestUpToMonth(idx int, month time.Time) (int64, error) {
	missed, own := p.dueDatesAt(idx)
	if !own {
		return 0, nil
	}
	owed, err := p.owedBefore(idx, "")
	if err != nil {
		return 0, err
	}
	var rates []float64 // float: as the account stores them
	for _, due := range missed {
		if !dateutil.MonthStart(due).After(month) {
			rates = append(rates, p.book.Account.RateAPROnOrZero(due))
		}
	}
	return InterestAt(owed, rates)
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
