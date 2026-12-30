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

// shorterThanAMonth says of a budget that the interest of a month, its bill and the payment can lie in different periods.
func shorterThanAMonth(p domain.Period) bool {
	return p == domain.PeriodWeekly || p == domain.PeriodBiweekly || p == domain.PeriodSemimonthly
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
