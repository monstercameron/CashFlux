// SPDX-License-Identifier: MIT

package repay

import (
	"cmp"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// The taxes and insurance of a loan are an entry of their own for every due date that got its regular payment, whole
// or in parts. It is booked with the payment that completes the due date, under the month of that payment, and what
// is booked stays booked: a new amount counts for the due dates after it (domain.Account.IncludesOn).
//
// formal/loans/TaxesPerDue.tla specifies this for payments in parts, late, ahead and on top, and for two devices.

// secondSuffix follows the month in the id of a second entry for taxes and insurance in it. Two regular payments
// can fall in one month, such as those of April 3 on March 30 and of March 3 on that day, and each contains
// them. A third one, as when the one of February was late, has a number after it. The first one keeps the id that
// it always had. Interest needs no second entry: it is charged for the months since the payment before.
const secondSuffix = "-next"

// includedKey is what follows the loan in the id of the nth entry of a month, counted from zero.
func includedKey(month string, n int) string {
	switch n {
	case 0:
		return month
	case 1:
		return month + secondSuffix
	default:
		return month + secondSuffix + "-" + strconv.Itoa(n)
	}
}

// monthOfKey is the month of an entry, without the mark of a second one.
func monthOfKey(key string) string {
	month, _, _ := strings.Cut(key, secondSuffix)
	return month
}

// shareRank orders keys of the same month: 0 for canonical, 1 for "-next", n for "-next-n".
func shareRank(key string) int {
	_, rest, suffixed := strings.Cut(key, secondSuffix)
	if !suffixed {
		return 0
	}
	if rest == "" {
		return 1
	}
	if num, ok := strings.CutPrefix(rest, "-"); ok {
		if n, err := strconv.Atoi(num); err == nil && n >= 2 {
			return n
		}
	}
	return 1 << 30
}

// dueKey says which due date it is. again is for a second whole payment in its days.
type dueKey struct {
	due   time.Time
	again bool
}

// paidDue is a due date that got its regular payment.
type paidDue struct {
	dueKey
	// by is the payment that completed it, and nth how many due dates were completed in the same month before.
	by  domain.Transaction
	nth int
	// last says that it did so because it paid the loan off, and not because it was enough.
	last bool
	// from are the payments that were given to it.
	from []domain.Transaction
	// entry is the id of the entry for its taxes and insurance, or empty.
	entry string
}

// includedEntry reports whether an entry is one for taxes and insurance of this loan, and returns what follows the
// loan in its id.
func (b *Book) includedEntry(row domain.Transaction) (key string, ok bool) {
	return strings.CutPrefix(row.ID, IncludedPrefix+b.Account.ID+"-")
}

// paidDues returns the due dates that got their regular payment, in order. Which payment is for which due date is
// decided as everywhere (Payments.allocate), with one difference: a whole payment in the days of a due date that is
// paid already is something extra here, because the lender takes taxes and insurance once for each due date and not
// for what is paid on top. A part counts for the next due date, which has them with the payment that completes it in
// its own days. A loan without a payment day has one due date in each calendar month.
//
// Somebody who pays once a month on any day can have two payments in the days of one due date, though. So a month
// with a whole payment always has one that contains them: when the due date was paid with the second one of the
// month before, this one is something extra, and else both contain them.
//
// The regular payment is the one that was saved on that day, or at least what it contains. One that has its entry
// already counts as regular when it was so once: households raised their payment before the old ones were kept. The
// last payment of a loan is a whole one when it pays all that is owed with its interest and these on top.
func (b *Book) paidDues() ([]paidDue, error) {
	var pays []domain.Transaction
	var entries []string // by id
	for _, row := range b.Rows {
		if b.IsPayment(&row) {
			pays = append(pays, row)
		} else if _, ok := b.includedEntry(row); ok {
			entries = append(entries, row.ID)
		}
	}
	if len(pays) == 0 || len(entries) == 0 && !hasIncluded(b.Account) {
		return nil, nil
	}
	slices.SortFunc(pays, ComparePayments)
	slices.Sort(entries)
	shares, err := b.shares(pays, entries)
	if err != nil {
		return nil, err
	}
	var out []paidDue
	extra := map[string][]extraPayment{} // by month
	for i, share := range shares {
		others := alsoOn(b, shares[:i])
		completes := func(row domain.Transaction) bool { // it has its taxes with another due date
			return slices.ContainsFunc(out, func(p paidDue) bool { return p.by.ID == row.ID })
		}
		paid := paidDue{dueKey: dueKey{due: share.due}}
		for _, id := range share.ids {
			paid.from = append(paid.from, b.Rows[b.Find(id)])
		}
		at := slices.IndexFunc(paid.from, func(row domain.Transaction) bool {
			return row.ID == share.by || !completes(row) && b.isLast(row, b.includedOn(share.due), others(row))
		})
		if at < 0 {
			continue
		}
		paid.by, paid.last = paid.from[at], paid.from[at].ID != share.by
		for _, row := range paid.from[at+1:] {
			extra[MonthOf(row.Date)] = append(extra[MonthOf(row.Date)], extraPayment{row, share.due, share.least})
		}
		paid.from = paid.from[:at+1]
		out = append(out, paid)
	}
	count(out)
	if out, err = b.monthly(out, extra); err != nil {
		return nil, err
	}
	b.claim(out, entries)
	return out, nil
}

// alsoOn returns how many due dates other payments of the day of one completed.
func alsoOn(b *Book, shares []dueShare) func(row domain.Transaction) int {
	return func(row domain.Transaction) int {
		n := 0
		for _, share := range shares {
			if share.by != "" && share.by != row.ID && sameDay(b.Rows[b.Find(share.by)], row) {
				n++
			}
		}
		return n
	}
}

// extraPayment is one in the days of a due date that was paid already, which asks for least.
type extraPayment struct {
	domain.Transaction
	due   time.Time
	least int64
}

// count numbers the due dates that were completed in one month, by the day of the payment, and those of one day in their own
// order: the id of a payment says nothing.
func count(paid []paidDue) {
	months := map[string]int{}
	slices.SortStableFunc(paid, func(x, y paidDue) int {
		return cmp.Or(dateutil.CalendarDayUTC(x.by.Date).Compare(dateutil.CalendarDayUTC(y.by.Date)), x.due.Compare(y.due))
	})
	for i := range paid {
		month := MonthOf(paid[i].by.Date)
		paid[i].nth = months[month]
		months[month]++
	}
}

// monthly gives a month in which a whole payment was made, but no due date completed, one of its own, unless the due
// date had the second payment of a month.
func (b *Book) monthly(paid []paidDue, extra map[string][]extraPayment) ([]paidDue, error) {
	for _, month := range slices.Sorted(maps.Keys(extra)) {
		if slices.ContainsFunc(paid, func(p paidDue) bool { return MonthOf(p.by.Date) == month }) {
			continue
		}
		rows, sum := extra[month], int64(0)
		slices.SortFunc(rows, func(x, y extraPayment) int { return ComparePayments(x.Transaction, y.Transaction) })
		for i, row := range rows {
			var err error
			if sum, err = money.Add(sum, b.Stated(row.Transaction)); err != nil {
				return nil, err
			}
			if sum < row.least {
				continue
			}
			whole := paidDue{dueKey: dueKey{due: row.due, again: true}, by: row.Transaction}
			for _, part := range rows[:i+1] {
				whole.from = append(whole.from, part.Transaction)
			}
			if !slices.ContainsFunc(paid, func(p paidDue) bool { return p.due.Equal(row.due) && p.nth > 0 }) {
				paid = append(paid, whole)
				count(paid)
			}
			break
		}
	}
	return paid, nil
}

// claim finds the entry of each due date: first the ones with the day of the payment that completed it, then those
// with the day of another payment for it, and then one of that month.
func (b *Book) claim(paid []paidDue, entries []string) {
	taken := map[string]bool{}
	for _, fits := range []func(p paidDue, entry domain.Transaction, month string) bool{
		func(p paidDue, entry domain.Transaction, _ string) bool { return sameDay(entry, p.by) },
		func(p paidDue, entry domain.Transaction, _ string) bool {
			return slices.ContainsFunc(p.from, func(row domain.Transaction) bool { return sameDay(entry, row) })
		},
		func(p paidDue, _ domain.Transaction, month string) bool { return month == MonthOf(p.by.Date) },
	} {
		for i := range paid {
			for _, id := range entries {
				entry := b.Rows[b.Find(id)]
				if key, _ := b.includedEntry(entry); paid[i].entry == "" && !taken[id] && fits(paid[i], entry, monthOfKey(key)) {
					paid[i].entry, taken[id] = id, true
				}
			}
		}
	}
}

func sameDay(x, y domain.Transaction) bool {
	return dateutil.CalendarDayUTC(x.Date).Equal(dateutil.CalendarDayUTC(y.Date))
}

// HasIncluded reports whether a payment of a loan contains taxes and insurance, or did once.
func HasIncluded(account domain.Account) bool { return hasIncluded(account) }

func hasIncluded(account domain.Account) bool {
	return Includes(account) > 0 || slices.ContainsFunc(account.PastPayments, func(past domain.PastPayment) bool {
		return past.Includes != nil && past.Includes.IsPositive()
	})
}

// includedOn is what the payment of a due date contains for taxes and insurance.
func (b *Book) includedOn(due time.Time) int64 {
	if part := b.Account.IncludesOn(due); part != nil {
		return max(0, part.Amount)
	}
	return 0
}

// dueShare is what a due date got.
type dueShare struct {
	due time.Time
	ids []string // of the payments
	by  string   // the one that completed it, or empty
	// least is what completes it.
	least int64
}

// shares gives the payments, which are in order, to due dates.
func (b *Book) shares(pays []domain.Transaction, entries []string) ([]dueShare, error) {
	account := b.Account
	atLeast := func(payment money.Money, part *money.Money) money.Money {
		if part != nil {
			payment.Amount = max(payment.Amount, part.Amount)
		}
		return money.New(payment.Amount, account.Currency)
	}
	account.PastPayments = slices.Clone(account.PastPayments)
	for i, past := range account.PastPayments {
		account.PastPayments[i].Amount = atLeast(past.Amount, past.Includes)
	}
	account.MinPayment = atLeast(account.MinPayment, account.PaymentIncludes)
	dueOf := func(row domain.Transaction) time.Time {
		return dateutil.MonthStart(dateutil.CalendarDayUTC(row.Date))
	}
	if account.DueDayOfMonth > 0 {
		var err error
		p, days := b.payments(account, pays), map[string]time.Time{}
		for _, row := range pays {
			if days[row.ID], err = p.dueOf(row); err != nil {
				return nil, err
			}
		}
		dueOf = func(row domain.Transaction) time.Time { return days[row.ID] }
	}
	out, err := b.give(account, pays, dueOf, nil)
	if err != nil {
		return nil, err
	}
	regular, err := b.once(account, pays, entries, out, dueOf)
	if err != nil || len(regular) == 0 {
		return out, err
	}
	return b.give(account, pays, dueOf, regular)
}

// give is shares with due dates whose regular payment was another one.
func (b *Book) give(account domain.Account, pays []domain.Transaction, dueOf func(domain.Transaction) time.Time, regular map[time.Time]int64) ([]dueShare, error) {
	if account.DueDayOfMonth <= 0 {
		return b.byMonth(&Payments{account: account, regular: regular}, pays, dueOf)
	}
	p := b.payments(account, pays)
	p.regular = regular
	alloc, err := p.allocate()
	if err != nil {
		return nil, err
	}
	var out []dueShare
	for due, share := range alloc {
		out = append(out, dueShare{due: due, ids: share.ids(), by: share.by, least: p.least(due)})
	}
	slices.SortFunc(out, func(x, y dueShare) int { return x.due.Compare(y.due) })
	return out, nil
}

// payments are the payments of the loan with the due dates that they can be for: those that the household is asked for.
func (b *Book) payments(account domain.Account, pays []domain.Transaction) *Payments {
	p := &Payments{account: account, onlyOwn: true, confirmed: b.confirmations}
	for _, row := range pays {
		p.moves = append(p.moves, move{id: row.ID, day: dateutil.CalendarDayUTC(row.Date), in: b.Stated(row), pay: b.Stated(row)})
	}
	p.first = p.moves[0].day
	for _, row := range b.Rows { // the records of the loan begin with any entry, as on the pages
		if row.Date.IsZero() || dateutil.Mistyped(row.Date) {
			continue
		}
		if at := dateutil.CalendarDayUTC(row.Date); at.Before(p.first) {
			p.first = at
		}
	}
	if b.home != nil {
		b.home.asks(p, account, b.Rows)
	}
	return p
}

// once finds the due dates whose payment was regular once: it has its entry, and is less than what is saved now,
// but not less than half. A part that others complete is none, nor is one on the day on which a due date was
// completed or the loan paid off: the entry is of that. Nor is one that came when nothing was owed.
func (b *Book) once(account domain.Account, pays []domain.Transaction, entries []string, given []dueShare, dueOf func(domain.Transaction) time.Time) (map[time.Time]int64, error) {
	sums, regular := map[time.Time]int64{}, map[time.Time]int64{}
	for _, row := range pays {
		due, paid := dueOf(row), b.Stated(row)
		least := leastOn(account, due)
		var err error
		if sums[due], err = money.Add(sums[due], paid); err != nil {
			return nil, err
		}
		if sums[due] >= least || paid < least-paid || b.lowered[row.ID] || slices.ContainsFunc(given, func(share dueShare) bool { return share.by != "" && sameDay(b.Rows[b.Find(share.by)], row) }) {
			continue
		}
		others := alsoOn(b, given)(row)
		_, owed, err := b.owedBefore(row, others)
		if err != nil {
			return nil, err
		}
		if owed > 0 && !b.isLast(row, b.includedOn(due), others) && slices.ContainsFunc(entries, func(id string) bool {
			entry := b.Rows[b.Find(id)]
			return sameDay(entry, row) && b.Stated(entry) < 0
		}) {
			regular[due] = paid
		}
	}
	return regular, nil
}

// dueOf is the due date in whose days a payment falls.
func (p *Payments) dueOf(row domain.Transaction) (time.Time, error) {
	at, day := dateutil.CalendarDayUTC(row.Date), p.account.DueDayOfMonth
	due := p.next(bills.NextDue(day, at)) // a bill can begin the days of a month before the debt does
	for range 3 {
		begins, err := p.begins(due)
		if err != nil || !at.Before(begins) {
			return due, err
		}
		due = previous(day, due)
	}
	return due, nil
}

// byMonth is shares for a loan without a payment day.
func (b *Book) byMonth(p *Payments, pays []domain.Transaction, dueOf func(domain.Transaction) time.Time) ([]dueShare, error) {
	var out []dueShare
	paid := int64(0)
	for _, row := range pays {
		due := dueOf(row)
		if n := len(out); n == 0 || !out[n-1].due.Equal(due) {
			out, paid = append(out, dueShare{due: due}), 0
		}
		last := &out[len(out)-1]
		if last.by != "" {
			continue // something extra
		}
		last.ids = append(last.ids, row.ID)
		var err error
		if paid, err = money.Add(paid, b.Stated(row)); err != nil {
			return nil, err
		}
		// Everything in a month has the terms of the day on which it was paid.
		if least := leastOn(p.account, row.Date); paid >= least || p.regular[due] > 0 && paid >= p.regular[due] {
			last.by = row.ID
		}
	}
	return out, nil
}

// IncludedFor returns the taxes and insurance that are booked for a due date.
func (b *Book) IncludedFor(due time.Time) (int64, error) {
	paid, err := b.paidDues()
	if err != nil {
		return 0, err
	}
	for _, p := range paid {
		if p.due.Equal(dateutil.CalendarDayUTC(due)) && p.entry != "" {
			return -b.Stated(b.Rows[b.Find(p.entry)]), nil
		}
	}
	return 0, nil
}
