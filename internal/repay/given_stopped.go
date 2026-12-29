// SPDX-License-Identifier: MIT

package repay

import (
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/txnclassify"
)

// Past is what Given has to know besides to say what was paid for a bill before it stopped.
type Past struct {
	// Accounts are those of the household as somebody saved them, before WithBills.
	Accounts []domain.Account
	// Removed are the bills that somebody removed. No page lists them.
	Removed []domain.Recurring
}

// run is a time in which the same bills paid a debt, up to its last day, with the household as it was then. The one that
// goes on has no last day.
type run struct {
	last   time.Time
	home   Household
	debt   domain.Account
	paying []domain.Recurring
}

// runsOf returns the times of a debt, the earliest first. There is one for each day on which a bill of it stopped, and
// the one that goes on.
func (h Household) runsOf(debt domain.Account) []run {
	now := run{home: h, debt: debt, paying: h.payingBills(debt)}
	var stopped []domain.Recurring
	for _, item := range slices.Concat(h.Items, h.Past.Removed) {
		if !bills.StoppedOn(item).IsZero() && item.Amount.IsNegative() && h.mayHavePaid(item, debt) {
			stopped = append(stopped, item)
		}
	}
	var out []run
	for len(stopped) > 0 {
		day := bills.StoppedOn(slices.MinFunc(stopped, func(a, b domain.Recurring) int { return bills.StoppedOn(a).Compare(bills.StoppedOn(b)) }))
		if then, ok := h.before(day, debt, stopped); ok {
			out = append(out, then)
		}
		stopped = slices.DeleteFunc(stopped, func(item domain.Recurring) bool { return !bills.StoppedOn(item).After(day) })
	}
	return append(out, now)
}

// mayHavePaid reports whether a bill that has stopped can have been one of a debt: it is linked to it or has its name, or it
// was as large as the payment of the debt itself (see stands).
func (h Household) mayHavePaid(item domain.Recurring, debt domain.Account) bool {
	if to, ok := txnclassify.DebtPaidBy(item, h.Accounts); ok {
		return to.ID == debt.ID
	}
	return item.PaysAccountID == "" && !item.PaysNoDebt && hasBill(debt) && item.Cadence == domain.CadenceMonthly &&
		sizeOf(item.Amount) == leastOn(debt, bills.StoppedOn(item))
}

// before returns the time of a debt that ended on a day, when one of its bills stopped then.
func (h Household) before(day time.Time, debt domain.Account, stopped []domain.Recurring) (run, bool) {
	accounts := h.Past.Accounts
	if accounts == nil {
		accounts = h.Accounts
	}
	ended := map[string]bool{}
	items := slices.Clone(h.Items)
	for _, item := range stopped {
		ended[item.ID] = bills.StoppedOn(item).Equal(day)
		item.CancelledOn, item.RemovedOn = time.Time{}, time.Time{}
		if at := slices.IndexFunc(items, func(other domain.Recurring) bool { return other.ID == item.ID }); at >= 0 {
			items[at] = item
		} else {
			items = append(items, item)
		}
	}
	added := func(item domain.Recurring) time.Time { return dateutil.CalendarDayUTC(item.CreatedAt) }
	then := run{last: day, home: h, debt: debt}
	goOn := h.payingBills(debt)
	for _, item := range items { // another one was added in its place
		if !item.CreatedAt.IsZero() && added(item).Equal(day) && !ended[item.ID] && slices.ContainsFunc(goOn, func(other domain.Recurring) bool { return other.ID == item.ID }) {
			then.last = day.AddDate(0, 0, -1)
		}
	}
	then.home.Items = slices.DeleteFunc(items, func(item domain.Recurring) bool {
		return !item.CreatedAt.IsZero() && !added(item).Before(day) && !ended[item.ID]
	})
	then.home.Accounts, then.home.Lent = WithBills(accounts, then.home.Items, h.Rates)
	if h.cache != nil {
		then.home = then.home.Remembering()
	}
	if as, ok := domain.AccountByID(then.home.Accounts, debt.ID); ok {
		then.debt = as
	}
	then.paying = then.home.payingBills(then.debt)
	return then, slices.ContainsFunc(then.paying, func(item domain.Recurring) bool { return ended[item.ID] })
}

// runInflows returns the payments on a debt, each with what it did for the bills of its time.
func runInflows(runs []run) ([]inflow, error) {
	var out []inflow
	from := time.Time{}
	for _, one := range runs {
		list, err := one.home.inflows(one.debt, one.paying)
		if err != nil {
			return nil, err
		}
		for _, x := range list {
			if x.day.After(from) && (one.last.IsZero() || !x.day.After(one.last)) {
				out = append(out, x)
			}
		}
		from = later(from, one.last)
	}
	return out, nil
}

// inBudget reports whether one of the bills is in a budget.
func (r run) inBudget() bool {
	return slices.ContainsFunc(r.paying, func(item domain.Recurring) bool { return item.CategoryID != "" })
}

// lender is a debt that can pay another one. billed says that it has a bill itself that is in a budget, and before has the
// times that are over.
type lender struct {
	billed bool
	before []run
}

func lenderOf(runs []run) lender {
	last := len(runs) - 1
	return lender{runs[last].inBudget(), runs[:last]}
}

// billedOn is billed as it was on a day.
func (l lender) billedOn(day time.Time) bool {
	if at := slices.IndexFunc(l.before, func(one run) bool { return !day.After(one.last) }); at >= 0 {
		return l.before[at].inBudget()
	}
	return l.billed
}
