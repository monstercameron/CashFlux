// SPDX-License-Identifier: MIT

package bills

import (
	"slices"
	"sync"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
)

// pastPayers works Payers out for a month from before something changed.
type pastPayers struct {
	accounts []domain.Account
	items    []domain.Recurring
	rates    currency.Rates
	last     time.Time // the last day on which an amount or a rate held that is another one now
	mu       sync.Mutex
	months   map[time.Time]Payers
}

// pastOf returns nil when nothing changed that says which bills stand for which debts.
func pastOf(now Payers, accounts []domain.Account, items []domain.Recurring, rates currency.Rates) *pastPayers {
	last := time.Time{}
	until := func(day time.Time) {
		if day = dateutil.CalendarDayUTC(day); day.After(last) {
			last = day
		}
	}
	for i := range accounts {
		if n := len(accounts[i].PastPayments); n > 0 {
			until(accounts[i].PastPayments[n-1].Until)
		}
	}
	foreign := false
	for i := range items {
		if n := len(items[i].PastAmounts); n > 0 {
			until(items[i].PastAmounts[n-1].Until)
		}
		debt, pays := now.debts[items[i].ID]
		foreign = foreign || pays && debt.Currency != items[i].Amount.Currency
	}
	if n := len(rates.Past); foreign && n > 0 {
		until(rates.Past[n-1].Until)
	}
	if last.IsZero() {
		return nil
	}
	return &pastPayers{accounts: accounts, items: items, rates: rates, last: last, months: map[time.Time]Payers{}}
}

// In returns what stood for the payments of debts in the month of a day, with the amounts and exchange rates that
// held when they were due. A new amount or rate says nothing about a month that is over.
func (p Payers) In(day time.Time) Payers {
	past := p.past
	month := dateutil.MonthStart(dateutil.CalendarDayUTC(day))
	if past == nil || month.After(past.last) {
		return p
	}
	past.mu.Lock()
	defer past.mu.Unlock()
	if then, ok := past.months[month]; ok {
		return then
	}
	accounts, items := AsIn(past.accounts, past.items, month)
	then := payersOf(accounts, items, func(debt domain.Account, items []domain.Recurring) bool { return past.stood(month, debt, items) })
	past.months[month] = then
	return then
}

// stood reports whether bills came to the payment of a debt in a month, by what held on its payment day or on that
// of one of them: when something changed between the two, what was paid before that stays paid.
func (past *pastPayers) stood(month time.Time, debt domain.Account, items []domain.Recurring) bool {
	days := []time.Time{dueIn(month, debt.DueDayOfMonth)}
	for _, item := range items {
		days = append(days, paymentIn(item, month))
	}
	return meant(items, debt, past.rates) || slices.ContainsFunc(days, func(day time.Time) bool {
		return slices.ContainsFunc(past.rates.On(day), func(rates currency.Rates) bool {
			return reaches(items, debt.PaymentOn(day), rates)
		})
	})
}

func dueIn(month time.Time, day int) time.Time {
	if day <= 0 {
		return month
	}
	return NextDue(day, month)
}

// paymentIn is the first payment of an item in a month, or the first day of the month without one.
func paymentIn(item domain.Recurring, month time.Time) time.Time {
	if payments := item.DueDates(month, dateutil.AddMonths(month, 1).AddDate(0, 0, -1)); len(payments) > 0 {
		return payments[0]
	}
	return month
}

// Same reports whether two are one: nothing changed between them.
func (p Payers) Same(other Payers) bool { return p.past == other.past }

// AsIn returns accounts and bills as they were in the month of a day: each debt with the monthly payment of its
// payment day in that month, and each bill with the amount of its first payment in it.
func AsIn(accounts []domain.Account, items []domain.Recurring, day time.Time) ([]domain.Account, []domain.Recurring) {
	accounts, items = slices.Clone(accounts), slices.Clone(items)
	month := dateutil.MonthStart(dateutil.CalendarDayUTC(day))
	for i := range accounts {
		if len(accounts[i].PastPayments) > 0 {
			due := dueIn(month, accounts[i].DueDayOfMonth)
			accounts[i].MinPayment, accounts[i].PaymentIncludes = accounts[i].PaymentOn(due), accounts[i].IncludesOn(due)
		}
	}
	for i := range items {
		if len(items[i].PastAmounts) > 0 {
			items[i] = items[i].For(paymentIn(items[i], month))
		}
	}
	return accounts, items
}
