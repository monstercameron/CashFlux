// SPDX-License-Identifier: MIT

package budgeting

import (
	"fmt"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// waitsFor is how many days before a period the interest on a debt is still looked for: half a year of bills can be late.
// With fewer days a bill gives back less, and never too much: see short_memory in CashFlux.BillParts.
const waitsFor = 26 * 7

// before returns the first day of the period of a budget before the one that begins on a day.
func before(p domain.Period, start time.Time) time.Time {
	switch p {
	case domain.PeriodWeekly:
		return start.AddDate(0, 0, -7)
	case domain.PeriodBiweekly:
		return start.AddDate(0, 0, -14)
	case domain.PeriodSemimonthly:
		if start.Day() > 15 {
			return dateutil.MonthStart(start)
		}
		return dateutil.AddMonths(dateutil.MonthStart(start), -1).AddDate(0, 0, 15)
	case domain.PeriodQuarterly:
		return dateutil.AddMonths(start, -3)
	case domain.PeriodYearly:
		return dateutil.AddMonths(start, -12)
	}
	return dateutil.AddMonths(start, -1)
}

// after returns the first day of the period of a budget after the one that begins on a day.
func after(p domain.Period, start time.Time) time.Time {
	switch p {
	case domain.PeriodWeekly:
		return start.AddDate(0, 0, 7)
	case domain.PeriodBiweekly:
		return start.AddDate(0, 0, 14)
	case domain.PeriodSemimonthly:
		if start.Day() <= 15 {
			return dateutil.MonthStart(start).AddDate(0, 0, 15)
		}
		return dateutil.AddMonths(dateutil.MonthStart(start), 1)
	case domain.PeriodQuarterly:
		return dateutil.AddMonths(start, 3)
	case domain.PeriodYearly:
		return dateutil.AddMonths(start, 12)
	}
	return dateutil.AddMonths(start, 1)
}

// shorterThanAMonth says of a budget that the interest of a month, its bill and the payment can lie in different periods.
func shorterThanAMonth(p domain.Period) bool {
	return p == domain.PeriodWeekly || p == domain.PeriodBiweekly || p == domain.PeriodSemimonthly
}

// waiting is the interest and fees on a debt that the periods of a budget before start had in what was spent, and that no
// payment in them gave back: a week without the bill, or a month whose bill is late. The next payment covers them, or both
// periods would count them. See waiting in CashFlux.BillParts.
func (one billCounter) waiting(debt domain.Account, recurrings []domain.Recurring, known Known, byID map[string]domain.Account, start time.Time, code string, rates currency.Rates) (openInterest, error) {
	if known.Earlier == nil {
		return openInterest{}, nil
	}
	starts, oldest := []time.Time{before(one.budget.Period, start)}, start.AddDate(0, 0, -waitsFor)
	for next := before(one.budget.Period, starts[0]); !next.Before(oldest); next = before(one.budget.Period, next) {
		starts = append(starts, next)
	}
	slices.Reverse(starts)
	booked := known.Earlier(starts[0], start, func(t *domain.Transaction) bool { return t.AccountID == debt.ID && !t.IsTransfer() })
	if whole, err := one.interestOf(debt, booked, known.Categories, starts[0], start, code, rates); err != nil || whole == 0 {
		return openInterest{}, err
	}
	return one.through(debt, openInterest{}, starts, start, recurrings, known, byID, code, rates)
}

// openAtEnd is what is left at the end of several periods, looked at as one, of the interest that waited at their start and that was
// charged in them. A payment does not give back what is charged in a later period, or the whole would count less than its
// periods. There is nothing to find out for a single period.
func (one billCounter) openAtEnd(debt domain.Account, waiting openInterest, start, end time.Time, recurrings []domain.Recurring, known Known, byID map[string]domain.Account, code string, rates currency.Rates) (left openInterest, several bool, err error) {
	if known.Earlier == nil || !after(one.budget.Period, start).Before(end) {
		return openInterest{}, false, nil
	}
	var starts []time.Time
	for first := start; first.Before(end); first = after(one.budget.Period, first) {
		starts = append(starts, first)
	}
	left, err = one.through(debt, waiting, starts, end, recurrings, known, byID, code, rates)
	return left, true, err
}

// through follows the interest on a debt through the periods that begin on some days, the last one to before end, and returns what no
// payment in them gave back.
func (one billCounter) through(debt domain.Account, left openInterest, starts []time.Time, end time.Time, recurrings []domain.Recurring, known Known, byID map[string]domain.Account, code string, rates currency.Rates) (openInterest, error) {
	known = known.near(starts[0], end)
	for i, first := range starts {
		until := end
		if i+1 < len(starts) {
			until = starts[i+1]
		}
		from, active := ActiveRange(one.budget, first, until)
		if !active {
			continue
		}
		posted := WithWorth(known.Earlier(from, until, nil), code, rates)
		charged, err := one.interestToCover(debt, recurrings, posted, known, from, until, code, rates)
		if err == nil {
			left, err = left.and(charged)
		}
		if err != nil {
			return openInterest{}, err
		}
		if left == (openInterest{}) {
			continue
		}
		claimed := make([]bool, len(posted))
		for _, r := range recurrings {
			if !one.counts(r) || r.Amount.IsZero() || r.Smooths() {
				continue
			}
			bill, err := one.paidIn(r, recurrings, posted, claimed, known, byID, from, until, code, rates)
			if err != nil {
				return openInterest{}, fmt.Errorf("interest on debt %q that waits for its bill: %w", debt.ID, err)
			}
			if bill.debt.id == debt.ID {
				left.cover(bill.towards, bill.beyond)
			}
		}
		beyond, err := beyondBills(one.budget, debt.ID, posted, known, code, rates)
		if err != nil {
			return openInterest{}, err
		}
		left.cover(beyond, 0)
	}
	return left, nil
}

// beyondBills adds up what the transfers to a debt paid beyond its bills and what it asks for itself. No bill is open then, so it pays the interest first
// that was more than them.
func beyondBills(budget domain.Budget, debtID string, posted []domain.Transaction, known Known, code string, rates currency.Rates) (int64, error) {
	given, err := known.told()
	if err != nil {
		return 0, err
	}
	total := int64(0)
	for _, t := range posted {
		paid, told := given[t.ID]
		if !told || paid.Later || t.TransferAccountID != debtID || !t.CountsInReports() || !ownsTransactionScope(budget, t) {
			continue
		}
		rest := paid.Came - paid.Itself
		for _, part := range paid.Bills {
			rest -= part // together no more than what came
		}
		part, err := partOf(t, rest, paid.Came, posted, code, rates)
		if err == nil {
			total, err = money.Add(total, part)
		}
		if err != nil {
			return 0, fmt.Errorf("what was paid on debt %q beyond its bills: %w", debtID, err)
		}
	}
	return total, nil
}

// near returns the same with only the entries of the months from start to before end, so that they are looked for once.
func (k Known) near(start, end time.Time) Known {
	rows := k.Earlier(dateutil.MonthStart(start), end, nil)
	k.Earlier = EarlierIn(rows)
	return k
}

// paidIn is payBill for the budget. A card gets no more than its bill, and in a budget by the week or by two weeks its payment
// and the due date of the bill can lie in two periods: neither would count it. So the payments of a month count there against
// what the month asks for, as in a budget by the month, each on its day.
func (one billCounter) paidIn(r domain.Recurring, recurrings []domain.Recurring, posted []domain.Transaction, claimed []bool, known Known, byID map[string]domain.Account, start, end time.Time, code string, rates currency.Rates) (billPaid, error) {
	out, err := payBill(one.budget, recurrings, posted, claimed, known, byID, r, start, end, code, rates)
	if err != nil || !out.debt.card || known.Given != nil || known.Earlier == nil || !shorterThanAMonth(one.budget.Period) {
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
			rows := known.Earlier(from, day, nil)
			got, err := payBill(one.budget, recurrings, rows, make([]bool, len(rows)), known, byID, r, from, next, code, rates)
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
