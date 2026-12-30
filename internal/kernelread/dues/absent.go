// SPDX-License-Identifier: MIT

package dues

import (
	"cmp"
	"maps"
	"slices"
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
	if err != nil || (state != Overdue && state != Open) || p.Day.After(b.arrivalsUntil()) {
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

// arrivalsUntil returns the last payday to check against entered deposits. It always covers
// DateWindowDays past Today and extends to cover eligible future-dated deposits (bounded by
// arrivedDays) so deposits entered ahead settle their scheduled income instead of double-counting.
func (b Book) arrivalsUntil() time.Time {
	until := b.Today.AddDate(0, 0, billmatch.DateWindowDays)
	if len(b.future) == 0 {
		return until
	}
	limit := b.Today.AddDate(0, 0, arrivedDays)
	for _, at := range b.future {
		t := &b.Transactions[at]
		if !isPayTxn(t) {
			continue
		}
		day := dateutil.CalendarDayUTC(t.Date)
		if !day.Before(limit) {
			return limit
		}
		if end := day.AddDate(0, 0, billmatch.DateWindowDays); end.After(until) {
			until = end
		}
	}
	if until.After(limit) {
		return limit
	}
	return until
}

// isPayTxn reports whether a transaction can count as pay for an income occurrence.
func isPayTxn(t *domain.Transaction) bool {
	return t.Amount.IsPositive() && !t.IsTransfer() && !t.IsMoneyBack() && !t.OnlyCorrects() && t.Source != domain.TxnSourceRecurring
}

// sameIncome reports whether a deposit matches an income by resolved payee or non-empty category.
// Used beyond DateWindowDays so unrelated future deposits cannot swallow a scheduled income.
func sameIncome(item domain.Recurring, t billmatch.Txn, names *payeealias.Resolver) bool {
	if billmatch.PayeeMatch(names.Resolve(item.Label), t.Payee) {
		return true
	}
	return item.CategoryID != "" && item.CategoryID == t.CategoryID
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
	near := b.Today.AddDate(0, 0, billmatch.DateWindowDays)
	until := b.arrivalsUntil()
	var nearOpen, allOpen []billmatch.Occurrence
	var farOpen map[string][]billmatch.Occurrence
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
			occ := billmatch.Occurrence{RecurringID: item.ID, DueDate: p.Scheduled, Day: p.Day, Payee: names.Resolve(item.Label),
				CategoryID: item.CategoryID, AmountMinor: amount.Amount, Currency: amount.Currency}
			allOpen = append(allOpen, occ)
			if !p.Day.After(near) {
				nearOpen = append(nearOpen, occ)
				continue
			}
			if farOpen == nil {
				farOpen = map[string][]billmatch.Occurrence{}
			}
			farOpen[item.ID] = append(farOpen[item.ID], occ)
		}
	}
	b.came.of, b.came.known = nil, true
	if len(allOpen) == 0 {
		return nil, nil
	}
	// Include entered deposits up to DateWindowDays past the last checked payday so
	// future-dated paychecks settle their scheduled occurrence instead of double-counting.
	// Match by payee name across both near and far paydays first so a same-category deposit
	// never steals another income's named paycheck.
	txns := b.cameIn(from, until.AddDate(0, 0, billmatch.DateWindowDays), names)
	out := billmatch.ArrivedByPayee(allOpen, txns)
	used := make(map[string]bool, len(out))
	for _, txnID := range out {
		used[txnID] = true
	}
	if len(nearOpen) > 0 {
		out = matchRemaining(out, used, nearOpen, txns, nil)
	}
	if len(farOpen) > 0 {
		out = b.farArrivals(farOpen, txns, out, used, names)
	}
	b.came.of = out
	return b.came.of, nil
}

// farArrivals matches remaining paydays beyond DateWindowDays only against unused deposits whose
// payee or category identifies the same income.
func (b Book) farArrivals(farOpen map[string][]billmatch.Occurrence, txns []billmatch.Txn, out map[string]string, used map[string]bool, names *payeealias.Resolver) map[string]string {
	for _, id := range slices.Sorted(maps.Keys(farOpen)) {
		item := b.items[id]
		out = matchRemaining(out, used, farOpen[id], txns, func(t billmatch.Txn) bool {
			return sameIncome(item, t, names)
		})
	}
	return out
}

func matchRemaining(out map[string]string, used map[string]bool, open []billmatch.Occurrence, txns []billmatch.Txn, keep func(billmatch.Txn) bool) map[string]string {
	var left []billmatch.Occurrence
	for _, occ := range open {
		if _, ok := out[billmatch.Key(occ.RecurringID, occ.DueDate)]; !ok {
			left = append(left, occ)
		}
	}
	if len(left) == 0 {
		return out
	}
	var pool []billmatch.Txn
	for _, t := range txns {
		if used[t.ID] || (keep != nil && !keep(t)) {
			continue
		}
		pool = append(pool, t)
	}
	if len(pool) == 0 {
		return out
	}
	for key, txnID := range billmatch.Arrived(left, pool) {
		if out == nil {
			out = map[string]string{}
		}
		out[key] = txnID
		used[txnID] = true
	}
	return out
}

// cameIn lists the money that came in (or is already entered) between from and until and can be pay.
// What the app booked is the pay of its own due date.
func (b Book) cameIn(from, until time.Time, names *payeealias.Resolver) []billmatch.Txn {
	from = from.AddDate(0, 0, -billmatch.DateWindowDays)
	var out []billmatch.Txn
	for i := range b.Transactions {
		t := &b.Transactions[i]
		if !isPayTxn(t) {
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
