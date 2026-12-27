// SPDX-License-Identifier: MIT

package repay

import (
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/payoff"
)

// PaidAhead is how many months before the one of an open due date had their payment in an earlier month.
// Interest is booked with a payment, for the months since the one before it. So a payment of March 30 for
// April 3 leaves April without interest, and the payment of May 3 is charged for both. A month with the
// lender's own charge owes none.
//
// It says so from the payments and not from the ids of booked entries: those have the month in which was
// paid, and March 3 and March 30 share one.
//
// rows are the entries of the loan and the expenses that were linked to it. A due date that was paid with
// such an expense never lowered this loan, so ok is false when the last payment is one, and when there is none.
// It is false as well when that payment is from before interest was an entry of its own (Book.Missing): what is
// owed lacks the interest of its month then.
func (p *Payments) PaidAhead(book *Book, rows []domain.Transaction, open time.Time) (months int, ok bool, err error) {
	last := time.Time{}
	for _, row := range book.Rows {
		if at := dateutil.CalendarDayUTC(row.Date); book.IsPayment(&row) && !at.After(p.today) && at.After(last) {
			last = at
		}
	}
	if last.IsZero() || slices.ContainsFunc(rows, func(row domain.Transaction) bool {
		at := dateutil.CalendarDayUTC(row.Date)
		return row.AccountID != p.account.ID && at.After(last) && !at.After(p.today)
	}) {
		return 0, false, nil
	}
	if charged, err := book.hasInterest(last); err != nil || !charged {
		return 0, false, err
	}
	since := last
	if book.Confirmed.After(since) {
		since = book.Confirmed
	}
	day := dayOf(p.account)
	for due := previous(day, open); Months(since, due) > 0; due = previous(day, due) {
		done, err := p.Done(due)
		if err != nil {
			return 0, false, err
		}
		paid, err := p.given(due)
		if err != nil {
			return 0, false, err
		}
		if !done || paid.own == 0 {
			continue
		}
		apr, _ := book.Account.RateAPROn(due)
		month, err := Interest(p.owed, apr, 1)
		if err != nil {
			return 0, false, err
		}
		if !book.Charged(due, -month) {
			months++
		}
	}
	return months, true, nil
}

// hasInterest reports whether the interest of the month in which a payment was made is part of what is owed:
// as an entry, as the lender's own charge, or because the debt was confirmed after it.
func (b *Book) hasInterest(paid time.Time) (bool, error) {
	if !paid.After(b.Confirmed) || b.Find(ShareID(InterestPrefix, b.Account.ID, paid)) >= 0 {
		return true, nil
	}
	month := MonthOf(paid)
	first, ok := b.Anchor(InterestPart, month)
	if !ok {
		return false, nil
	}
	amount, err := b.Interest(first)
	return amount > 0 && b.Charged(paid, -amount), err
}

// PassedPlan is OfPlan for a debt that is also charged for a number of months before the one of first,
// because their payments were made earlier.
func PassedPlan(account domain.Account, stated, includes int64, first time.Time, day, months int) (Terms, payoff.Schedule, error) {
	out, plan, _, err := passed(account, stated, includes, first, day, months, true)
	return out, plan, err
}

// PassedSummary is PassedPlan with the payoff summary, without allocating per-month schedule rows.
func PassedSummary(account domain.Account, stated, includes int64, first time.Time, day, months int) (Terms, payoff.Summary, error) {
	out, _, sum, err := passed(account, stated, includes, first, day, months, false)
	return out, sum, err
}

func passed(account domain.Account, stated, includes int64, first time.Time, day, months int, keepRows bool) (Terms, payoff.Schedule, payoff.Summary, error) {
	apr, _ := account.RateAPROn(first)
	if months <= 0 || stated >= 0 || apr <= 0 {
		return of(account, stated, includes, first, day, keepRows)
	}
	owed, err := money.Neg(stated)
	if err != nil {
		return Terms{}, payoff.Schedule{}, payoff.Summary{}, err
	}
	interest, err := Interest(owed, apr, months)
	if err != nil {
		return Terms{}, payoff.Schedule{}, payoff.Summary{}, err
	}
	return with(account, stated, includes, first, day, interest, keepRows)
}

// with are the terms of a debt that is owed some interest on top, which is charged with the first payment.
func with(account domain.Account, stated, includes int64, first time.Time, day int, interest int64, keepRows bool) (Terms, payoff.Schedule, payoff.Summary, error) {
	owing, err := money.Sub(stated, interest)
	if err != nil {
		return Terms{}, payoff.Schedule{}, payoff.Summary{}, err
	}
	out, plan, sum, err := of(account, owing, includes, first, day, keepRows)
	if err != nil {
		return out, plan, sum, err
	}
	out.Owed, out.Passed = out.Owed-interest, interest
	if keepRows && len(plan.Rows) > 0 {
		plan.Rows[0].InterestMinor += interest
		plan.Rows[0].PrincipalMinor -= interest
		plan.Interest, err = money.Add(plan.Interest, interest)
	}
	if !keepRows && sum.Months > 0 {
		sum.Interest, err = money.Add(sum.Interest, interest)
	}
	return out, plan, sum, err
}
