// SPDX-License-Identifier: MIT

package budgeting

import (
	"fmt"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// waitsFor is how many days before a period the interest on a debt is still looked for. The bill of a month pays for it
// within that time. With fewer days a bill gives back less, and never too much: see short_memory in CashFlux.BillParts.
const waitsFor = 8 * 7

// periodDays are the days of the periods in which the interest on a debt and the bill that pays it can lie apart. A month
// and everything longer has a bill of its own for the interest in it.
func periodDays(p domain.Period) int {
	switch p {
	case domain.PeriodWeekly:
		return 7
	case domain.PeriodBiweekly:
		return 14
	}
	return 0
}

// waiting is the interest and fees on a debt that the periods of a budget before start had in what was spent, and that no
// payment in them gave back. The next bill covers them, or a week with the interest and a later one with the bill would
// both count it. See waiting in CashFlux.BillParts.
func (one billCounter) waiting(debt domain.Account, recurrings []domain.Recurring, known Known, byID map[string]domain.Account, start time.Time, code string, rates currency.Rates) (int64, error) {
	days := periodDays(one.budget.Period)
	if days == 0 || known.Earlier == nil {
		return 0, nil
	}
	known = known.near(start.AddDate(0, 0, -waitsFor), start)
	left := int64(0)
	for ago := waitsFor; ago > 0; ago -= days {
		from, active := ActiveRange(one.budget, start.AddDate(0, 0, -ago), start.AddDate(0, 0, days-ago))
		if !active {
			continue
		}
		until := start.AddDate(0, 0, days-ago)
		posted := transactionsInPeriod(known.Earlier(start.AddDate(0, 0, -ago), until), from, until)
		charged, err := one.interestOf(debt, posted, known.Categories, from, until, code, rates)
		if err == nil {
			left, err = money.Add(left, charged)
		}
		if err != nil {
			return 0, err
		}
		if left == 0 {
			continue
		}
		claimed := make([]bool, len(posted))
		for _, r := range recurrings {
			if !one.counts(r) || r.Amount.IsZero() || r.Smooths() {
				continue
			}
			bill, err := one.paidIn(r, recurrings, posted, claimed, known, byID, from, until, code, rates)
			if err != nil {
				return 0, fmt.Errorf("interest on debt %q that waits for its bill: %w", debt.ID, err)
			}
			if bill.debt.id == debt.ID {
				left = max(left-bill.towards, 0)
			}
		}
	}
	return left, nil
}

// near returns the same with only the entries of the months from start to before end, so that they are looked for once.
func (k Known) near(start, end time.Time) Known {
	rows := k.Earlier(dateutil.MonthStart(start), end)
	k.Earlier = func(start, end time.Time) []domain.Transaction { return transactionsInPeriod(rows, start, end) }
	return k
}

// paidIn is payBill for the budget. A card gets no more than its bill, and in a budget by the week or by two weeks its payment
// and the due date of the bill can lie in two periods: neither would count it. So the payments of a month count there against
// what the month asks for, as in a budget by the month, each on its day.
func (one billCounter) paidIn(r domain.Recurring, recurrings []domain.Recurring, posted []domain.Transaction, claimed []bool, known Known, byID map[string]domain.Account, start, end time.Time, code string, rates currency.Rates) (billPaid, error) {
	out, err := payBill(one.budget, recurrings, posted, claimed, known.Accounts, byID, r, start, end, code, rates)
	if err != nil || !out.debt.card || known.Earlier == nil || periodDays(one.budget.Period) == 0 {
		return out, err
	}
	known = known.near(start, end)
	towards := int64(0)
	for month := dateutil.MonthStart(start); month.Before(end); month = dateutil.AddMonths(month, 1) {
		next := dateutil.AddMonths(month, 1)
		from, active := ActiveRange(one.budget, month, next)
		if !active {
			continue
		}
		upTo := func(day time.Time) (int64, error) {
			if !day.After(from) {
				return 0, nil
			}
			rows := transactionsInPeriod(known.Earlier(from, day), from, day)
			got, err := payBill(one.budget, recurrings, rows, make([]bool, len(rows)), known.Accounts, byID, r, from, next, code, rates)
			return got.towards, err
		}
		before, err := upTo(start)
		if err != nil {
			return out, err
		}
		after, err := upTo(earliest(end, next))
		if err != nil {
			return out, err
		}
		towards += after - before // together no more than the payments
	}
	out.byTransfer, out.towards = out.byTransfer-out.towards+towards, towards
	return out, nil
}
