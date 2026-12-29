// SPDX-License-Identifier: MIT

package dues

import (
	"cmp"
	"time"

	"github.com/monstercameron/CashFlux/internal/billmatch"
	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/payeealias"
)

const (
	// absentDays is how long pay that did not come is mentioned. After that it is history, and a reminder of it
	// would stay for ever.
	absentDays = 45
	// arrivedDays is how far back the pay of an income is looked for among the transactions.
	arrivedDays = 366
)

// Absent lists the income that was due and has not come in, the earliest first. It is the one answer to that for
// Bills, Home and Notifications. An income stays open until somebody says that it came or that it did not, but most
// people only enter their pay: what came in around its day counts too, see billmatch.Arrived. So it is absent once
// those days are over.
func (b Book) Absent() ([]Due, error) {
	var out []Due
	last := b.Today.AddDate(0, 0, -billmatch.DateWindowDays-1)
	for _, item := range b.Items {
		if item.Paused || !item.Amount.IsPositive() {
			continue
		}
		for _, p := range item.OpenPayments(b.Today.AddDate(0, 0, -absentDays), last) {
			if !item.CreatedAt.IsZero() && p.Day.Before(dateutil.CalendarDayUTC(item.CreatedAt)) {
				continue // Nobody waited for it here.
			}
			d, err := b.incomeOn(item, p)
			if err != nil {
				return nil, err
			}
			if d.State == Overdue {
				out = append(out, d)
			}
		}
	}
	byDay(out)
	return out, nil
}

// incomeOn is one due date of an income with what is known about it. One that nobody has dealt with is settled when
// the pay came in.
func (b Book) incomeOn(item domain.Recurring, p domain.Payment) (Due, error) {
	state, err := b.state(bills.Bill{}, item, p)
	if err != nil {
		return Due{}, err
	}
	d, err := b.income(item, p, state)
	if err != nil || (state != Overdue && state != Open) || p.Day.After(b.Today.AddDate(0, 0, billmatch.DateWindowDays)) {
		return d, err
	}
	came, err := b.arrivals()
	if err != nil {
		return d, err
	}
	if t, ok := b.Payment(came[billmatch.Key(item.ID, p.Scheduled)]); ok {
		d.State, d.TransactionID, d.Paid, d.PaidOn = Settled, t.ID, &t.Amount, dateutil.CalendarDayUTC(t.Date)
	}
	return d, nil
}

// arrivals returns the transactions that are the pay of an income that nobody has dealt with, by billmatch.Key.
func (b Book) arrivals() (map[string]string, error) {
	if b.came.known {
		return b.came.of, nil
	}
	aliases, err := kernel.List(b.r, kernel.PayeeAliases)
	if err != nil {
		return nil, err
	}
	names, from := payeealias.NewResolver(aliases), b.Today.AddDate(0, 0, -arrivedDays)
	until := b.Today.AddDate(0, 0, billmatch.DateWindowDays)
	var open []billmatch.Occurrence
	for _, item := range b.items {
		if item.Paused || !item.Amount.IsPositive() {
			continue
		}
		for _, p := range item.OpenPayments(from, until) {
			state, err := b.state(bills.Bill{}, item, p)
			if err != nil {
				return nil, err
			}
			if state != Overdue && state != Open {
				continue
			}
			amount := item.AmountOn(p.Scheduled)
			open = append(open, billmatch.Occurrence{RecurringID: item.ID, DueDate: p.Scheduled, Day: p.Day, Payee: names.Resolve(item.Label),
				CategoryID: item.CategoryID, AmountMinor: amount.Amount, Currency: amount.Currency})
		}
	}
	b.came.of, b.came.known = nil, true
	if len(open) > 0 {
		// Include entered deposits up to DateWindowDays past the last checked payday so
		// future-dated paychecks settle their scheduled occurrence instead of double-counting.
		b.came.of = billmatch.Arrived(open, b.cameIn(from, until.AddDate(0, 0, billmatch.DateWindowDays), names))
	}
	return b.came.of, nil
}

// cameIn lists the money that came in (or is already entered) between from and until and can be pay.
// What the app booked is the pay of its own due date.
func (b Book) cameIn(from, until time.Time, names *payeealias.Resolver) []billmatch.Txn {
	from = from.AddDate(0, 0, -billmatch.DateWindowDays)
	var out []billmatch.Txn
	for i := range b.Transactions {
		t := &b.Transactions[i]
		if !t.Amount.IsPositive() || t.IsTransfer() || t.IsMoneyBack() || t.OnlyCorrects() || t.Source == domain.TxnSourceRecurring {
			continue
		}
		if day := dateutil.CalendarDayUTC(t.Date); day.Before(from) || day.After(until) {
			continue
		}
		out = append(out, billmatch.Txn{ID: t.ID, Date: t.Date, Payee: names.Resolve(cmp.Or(t.Payee, t.Desc)), CategoryID: t.CategoryID,
			AmountMinor: t.Amount.Amount, Currency: t.Amount.Currency})
	}
	return out
}
