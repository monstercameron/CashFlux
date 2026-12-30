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

// runsOf returns the times of a debt, the earliest first. There is one for each day on which a bill of it stopped or went on
// again, and the one that goes on.
func (h Household) runsOf(debt domain.Account) []run {
	now := run{home: h, debt: debt, paying: h.payingBills(debt)}
	var stopped []stopping
	var turns []time.Time
	for _, item := range slices.Concat(h.Items, h.Past.Removed) {
		one := stopping{item, item.Stops()}
		if len(one.stops) == 0 || !item.Amount.IsNegative() || !h.mayHavePaid(one, debt) {
			continue
		}
		stopped = append(stopped, one)
		for _, stop := range one.stops {
			turns = append(turns, stop.From)
			if !stop.GoesOn.IsZero() {
				turns = append(turns, stop.GoesOn)
			}
		}
	}
	slices.SortFunc(turns, time.Time.Compare)
	var out []run
	paid := map[string]bool{}
	for _, day := range slices.CompactFunc(turns, time.Time.Equal) {
		if then, ok := h.before(day, debt, stopped, paid); ok {
			out = append(out, then)
		}
	}
	return append(out, now)
}

// stopping is a bill that stopped at least once.
type stopping struct {
	domain.Recurring
	stops []domain.Stop
}

func (s stopping) stopsOn(day time.Time) bool {
	return slices.ContainsFunc(s.stops, func(one domain.Stop) bool { return one.From.Equal(day) })
}

// ranOn reports whether the bill ran on a day.
func (s stopping) ranOn(day time.Time) bool {
	return !slices.ContainsFunc(s.stops, func(one domain.Stop) bool { return one.Has(day) })
}

// mayHavePaid reports whether a bill that stopped can have been one of a debt: it is linked to it or has its name, or it
// was as large as the payment of the debt itself (see stands).
func (h Household) mayHavePaid(item stopping, debt domain.Account) bool {
	if to, ok := txnclassify.DebtPaidBy(item.Recurring, h.Accounts); ok {
		return to.ID == debt.ID
	}
	return item.PaysAccountID == "" && !item.PaysNoDebt && hasBill(debt) && item.Cadence == domain.CadenceMonthly &&
		slices.ContainsFunc(item.stops, func(stop domain.Stop) bool { return sizeOf(item.Amount) == leastOn(debt, stop.From) })
}

// before returns the time of a debt that ended on a day, when one of its bills stopped or went on then. paid has the bills
// of which a time before says that they paid it.
func (h Household) before(day time.Time, debt domain.Account, stopped []stopping, paid map[string]bool) (run, bool) {
	accounts := h.Past.Accounts
	if accounts == nil {
		accounts = h.Accounts
	}
	then := run{last: day.AddDate(0, 0, -1), home: h, debt: debt}
	items := slices.Clone(h.Items)
	ended := map[string]bool{}
	for _, one := range stopped {
		item := one.Recurring
		ended[item.ID] = one.stopsOn(day)
		at := slices.IndexFunc(items, func(other domain.Recurring) bool { return other.ID == item.ID })
		ran := one.ranOn(then.last)
		if item.Paused = !ran; ran {
			item.CancelledOn, item.RemovedOn = time.Time{}, time.Time{}
		}
		if at >= 0 {
			items[at] = item
		} else if ran {
			items = append(items, item)
		}
	}
	if !h.begins(day, debt, stopped, ended) {
		then.last = day
	}
	then.home.Items = slices.DeleteFunc(items, func(item domain.Recurring) bool {
		return !item.CreatedAt.IsZero() && !dateutil.CalendarDayUTC(item.CreatedAt).Before(day) && !ended[item.ID]
	})
	then.home.Accounts, then.home.Lent = WithBills(accounts, then.home.Items, h.Rates)
	if h.cache != nil {
		then.home = then.home.Remembering()
	}
	if as, ok := domain.AccountByID(then.home.Accounts, debt.ID); ok {
		then.debt = as
	}
	then.paying = then.home.payingBills(then.debt)
	turned := slices.ContainsFunc(stopped, func(one stopping) bool {
		return paid[one.ID] && slices.ContainsFunc(one.stops, func(s domain.Stop) bool { return s.GoesOn.Equal(day) })
	})
	for _, item := range then.paying {
		if ended[item.ID] {
			paid[item.ID], turned = true, true
		}
	}
	return then, turned
}

// begins reports whether a bill of a debt was added on a day, or went on then. The day is not one of the time before it then.
func (h Household) begins(day time.Time, debt domain.Account, stopped []stopping, ended map[string]bool) bool {
	return slices.ContainsFunc(stopped, func(one stopping) bool { return !ended[one.ID] && bills.Began(one.Recurring, one.stops, day) }) ||
		slices.ContainsFunc(h.payingBills(debt), func(item domain.Recurring) bool { return !ended[item.ID] && bills.Began(item, nil, day) })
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
