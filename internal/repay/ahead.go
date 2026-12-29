// SPDX-License-Identifier: MIT

package repay

import (
	"cmp"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/ledger"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/reconcile"
)

// OnTheirDays returns what each of the open bills of a debt asks for when its day comes, once transfers of days to come
// are booked. It lets the days pass: each bill is asked with the rule for real payments (Payments.allocate) on its own
// day, and paid then as somebody pays it on Bills, before the next one is looked at. So whatever a transfer does to the
// bills in the end is what is expected of it.
//
// account is the debt as it is saved, without what WithBills adds. open are its bills by day, each with all that it asks
// for whatever was paid, and added the entries of the transfers to the debt on both sides. On one day the app
// first books the bills that it books by itself and then the transfers. What is left is paid by somebody after that.
func (h Household) OnTheirDays(account domain.Account, open []bills.Bill, added []domain.Transaction) ([]money.Money, error) {
	rows, out := h.Rows(account.ID), make([]money.Money, len(open))
	h, added = h.sending(account, added)
	ways, order := make([]planned, len(open)), make([]int, len(open))
	for i, bill := range open {
		out[i], order[i] = money.Zero(bill.Amount.Currency), i
		var err error
		if ways[i], err = h.planned(bill); err != nil {
			return nil, err
		}
		ways[i].day = later(ways[i].day, dateutil.CalendarDayUTC(h.Today))
	}
	slices.SortStableFunc(order, func(x, y int) int {
		return cmp.Or(ways[x].day.Compare(ways[y].day), first(ways[x].itself, ways[y].itself))
	})
	var plan *duePlan
	var planReady bool
	ensurePlan := func() error {
		if planReady {
			return nil
		}
		var err error
		plan, err = h.baseDuePlan(account, rows, false)
		planReady = err == nil
		return err
	}
	for pos, i := range order {
		bill, way := open[i], ways[i]
		if len(added) > 0 {
			day := dateutil.CalendarDayUTC(added[0].Date)
			if !day.After(way.day) && !(way.itself && day.Equal(way.day)) {
				if err := ensurePlan(); err != nil {
					return nil, err
				}
				var err error
				if rows, added, plan, err = h.arrived(account, rows, added, way, plan); err != nil {
					return nil, err
				}
			}
		}
		then := h.on(way.day, account, rows)
		if done, err := then.Settled(bill.AccountID, bill.Named()); err != nil {
			return nil, err
		} else if done {
			continue
		}
		var err error
		if out[i], err = then.Rest(bill); err != nil {
			return nil, err
		}
		if pos == len(order)-1 {
			break // no later bill needs this payment simulated
		}
		pays, known, err := then.in(out[i], account.Currency)
		if err != nil {
			return nil, err
		}
		if !known || !pays.IsPositive() {
			continue // nobody knows how much of the debt it pays
		}
		if err := ensurePlan(); err != nil {
			return nil, err
		}
		_, way.itself = bills.RecurringIDFromAccount(bill.AccountID) // the payment of a bill names its due date, whoever books it
		if rows, plan, _, err = then.payingWithPlan(account, rows, way, pays.Amount, i, plan); err != nil {
			return nil, err
		}
		h = h.after(way).goneOn(way)
	}
	return out, nil
}

// sending is the household with what leaves other accounts for a debt, because a bill in their currency is paid with that. It
// returns the entries of the debt itself apart, by day.
func (h Household) sending(account domain.Account, added []domain.Transaction) (Household, []domain.Transaction) {
	var arriving []domain.Transaction
	leaving := map[string][]domain.Transaction{}
	for _, row := range added {
		if row.AccountID == account.ID {
			arriving = append(arriving, row)
		} else {
			leaving[row.AccountID] = append(leaving[row.AccountID], row)
		}
	}
	slices.SortStableFunc(arriving, func(x, y domain.Transaction) int { return x.Date.Compare(y.Date) })
	if len(leaving) == 0 {
		return h, arriving
	}
	known := h.Rows
	prevCache := h.cache
	h.Rows = func(id string) []domain.Transaction {
		if len(leaving[id]) == 0 {
			return known(id)
		}
		return slices.Concat(known(id), leaving[id])
	}
	if prevCache != nil {
		h = h.Remembering()
		h.cache.monthsCache = prevCache.monthsCache
	}
	return h, arriving
}

// first compares two things of which those that are true come first.
func first(x, y bool) int {
	switch {
	case x == y:
		return 0
	case x:
		return -1
	}
	return 1
}

// arrived books the transfers that are there before a bill is paid, each with the interest that is charged by its day.
// It returns those that come later as well.
func (h Household) arrived(account domain.Account, rows, added []domain.Transaction, way planned, plan *duePlan) (with, later []domain.Transaction, nextPlan *duePlan, err error) {
	nextPlan = plan
	for len(added) > 0 {
		day := dateutil.CalendarDayUTC(added[0].Date)
		if day.After(way.day) || way.itself && day.Equal(way.day) {
			break
		}
		then := h.on(day, account, rows)
		if rows, nextPlan, err = previewAddedWithPlan(account, rows, added[:1], then.now(), &then, &then, nextPlan); err != nil {
			return nil, nil, nil, err
		}
		added = added[1:]
	}
	return rows, added, nextPlan, nil
}

// on is the household on a day to come, when these are the entries of one of its debts.
func (h Household) on(day time.Time, account domain.Account, rows []domain.Transaction) Household {
	out, today := h, dateutil.CalendarDayUTC(h.Today)
	out.Today, out.Now = day, h.now().AddDate(0, 0, dateutil.DaysBetween(today, day))
	out.Accounts = slices.Clone(h.Accounts)
	for i := range out.Accounts {
		if out.Accounts[i].ID == account.ID {
			out.Accounts[i] = account
		}
	}
	out.Accounts, out.Lent = WithBills(out.Accounts, h.Items, h.Rates)
	out.Rows = func(id string) []domain.Transaction {
		if id == account.ID {
			return rows
		}
		return h.Rows(id)
	}
	out.Stated = func(a domain.Account) (int64, bool) {
		if _, known := h.Stated(a); !known || a.ID != account.ID {
			return h.Stated(a)
		}
		stored, err := ledger.BalanceThrough(account, rows, day)
		return reconcile.Stated(stored.Amount, reconcile.ConventionFor(account)), err == nil
	}
	out = out.Remembering()
	if h.cache != nil && h.cache.monthsCache != nil && out.Lent[account.ID] == h.Lent[account.ID] {
		orig, okOrig := domain.AccountByID(h.Accounts, account.ID)
		next, okNext := domain.AccountByID(out.Accounts, account.ID)
		if okOrig == okNext && (!okOrig || sameDebtTerms(&orig, &next)) {
			out.cache.monthsCache = h.cache.monthsCache
		}
	}
	return out
}

// goneOn is the household once a bill that was paid is saved with its next due date.
func (h Household) goneOn(way planned) Household {
	id, repeats := bills.RecurringIDFromAccount(way.bill.AccountID)
	at := slices.IndexFunc(h.Items, func(item domain.Recurring) bool { return repeats && item.ID == id })
	if at < 0 || !dateutil.CalendarDayUTC(h.Items[at].NextDue).Equal(dateutil.CalendarDayUTC(way.bill.Named())) {
		return h // something earlier is still open
	}
	item := h.Items[at].Advance()
	for n := 0; n < maxPassed && !item.Ended(item.NextDue); n++ {
		if done, err := h.Dealt(way.bill.AccountID, item.NextDue); err != nil || !done {
			break
		}
		item = item.Advance()
	}
	prevCache := h.cache
	h.Items = slices.Clone(h.Items)
	h.Items[at] = item
	out := h.Remembering()
	if prevCache != nil {
		out.cache.monthsCache = prevCache.monthsCache.copyBefore(way.bill.Named(), false)
	}
	return out
}
