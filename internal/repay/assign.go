// SPDX-License-Identifier: MIT

package repay

import (
	"cmp"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/money"
)

// share is what was given to one due date.
type share struct {
	// own is in the currency of the debt, and paid in code, that of what the due date asks for.
	own, paid int64
	code      string
	// noRate says that a payment in it was made when no exchange rate for code was known, and unknown that nobody
	// knows what it is worth.
	noRate, unknown bool
	last            time.Time // the day of the last payment that was given to it
	pieces          []piece   // the payments that were given to it
}

// in returns the amount in the currency of the bill, or else of the debt.
func (s share) in(code string) int64 {
	if s.code == code && code != "" {
		return s.paid
	}
	return s.own
}

// monthShare is what was given to all due dates of a month.
type monthShare struct {
	own    int64
	inDays int64 // the part of own that came in the days on which Payments.On counts it
	paidOn time.Time
	by     string  // the payment that completed the payment of the debt in it (completes)
	pieces []piece // all payments that were given to it, by day
	parts  []share // by the place of the due date in the month
}

// ids are those payments, each once.
func (m *monthShare) ids() []string {
	var out []string
	for _, x := range m.pieces {
		if n := len(out); n == 0 || out[n-1] != x.id {
			out = append(out, x.id)
		}
	}
	return out
}

// before is the part of own that was paid before a day.
func (m *monthShare) before(day time.Time) (own int64) {
	for _, x := range m.pieces {
		if x.day.Before(day) {
			own += x.own // not more than m.own
		}
	}
	return own
}

// piece is a payment, or what is left of it.
type piece struct {
	move
	own int64 // in the currency of the debt
	// left is the same in code, exactly. Without a code nothing was taken off in another currency yet.
	left int64
	code string
}

// assigning gives every payment to due dates, once and the oldest first.
type assigning struct {
	p     *Payments
	queue []piece // the payments that say nothing about their due date, by day
	named []piece // the others
	got   map[time.Time]*monthShare
	// passed has the due date of each payment that came in the days of the one before, which was paid.
	passed map[string]time.Time
	// open says of a month whether something was missing for it when the first late money came.
	open map[time.Time]bool
	// moves are all of them by day, and after what they and those behind them did to the balance.
	moves []move
	after []int64
	// Incremental cursor state after run(), used by extend and to skip settled earlier months.
	months  []time.Time
	known   []shared
	at      int
	oldest  int
	over    time.Time
	lastDay time.Time
}

// allocate gives every payment to due dates and keeps the result. It is the one answer to the question which due date a
// payment of a debt is for, whatever bills pay the debt:
//
//  1. A payment that the app booked for a due date is given to that one, whenever it was made.
//  2. Money up to the payment with which somebody marked an older due date as paid makes up what is missing for that one.
//     The mark itself does not say which payment it is about: whoever pays for March and marks April as paid the same day
//     did not pay April twice.
//  3. Older due dates come first that a bill still lists, however late, and each gets what it lacks. The payment of a
//     debt that no bill stands for is only asked for until the next one is due, so it gets late money until then.
//  4. The rest is for the month in whose days it came, for its due dates in the order of their days. When all of them are
//     paid it is for the month after it, unless the statement of that one is not closed yet, or nobody knows what the
//     due date asks for. No payment goes further ahead: what is too much for its month is something extra on the debt.
//
// The days of a month begin when those of the month before are over, GraceDays after its last due date, and never later
// than its own first one (Payments.begins).
func (p *Payments) allocate() (map[time.Time]monthShare, error) {
	_, err := p.allocateSnap()
	if err != nil {
		return nil, err
	}
	return p.alloc, nil
}

func (p *Payments) allocateSnap() (*assigning, error) {
	p.allocMu.Lock()
	defer p.allocMu.Unlock()
	if p.allocReady {
		return p.snap, nil
	}
	a := &assigning{p: p, got: map[time.Time]*monthShare{}, passed: map[string]time.Time{}, open: map[time.Time]bool{}}
	if err := a.run(); err != nil {
		return nil, err
	}
	p.alloc = make(map[time.Time]monthShare, len(a.got))
	for due, got := range a.got {
		if got.own > 0 {
			p.alloc[due] = *got
		}
	}
	p.passed, p.snap, p.allocReady = a.passed, a, true
	return a, nil
}

func (a *assigning) run() error {
	first, last, err := a.read()
	if err != nil || first.IsZero() {
		return err
	}
	for _, x := range a.named {
		if err := a.toNamed(x); err != nil {
			return err
		}
	}
	months, err := a.monthsOf(first, last)
	if err != nil {
		return err
	}
	// Every payment looks at all months up to months[at], so each is read once, and so is over, when the next one begins.
	a.months, a.at, a.known, a.over = months, 0, make([]shared, 0, len(months)), time.Time{}
	for _, x := range a.queue {
		if err := a.assignOne(x); err != nil {
			return err
		}
	}
	return nil
}

func (a *assigning) assignOne(x piece) error {
	var err error
	for ; a.at+1 < len(a.months); a.at, a.over = a.at+1, (time.Time{}) {
		if a.over.IsZero() {
			if a.over, err = a.p.begins(a.months[a.at+1]); err != nil {
				return err
			}
		}
		if x.day.Before(a.over) {
			break
		}
	}
	for len(a.known) <= a.at {
		m, got, err := a.share(a.months[len(a.known)])
		if err != nil {
			return err
		}
		a.known = append(a.known, shared{m, got})
	}
	if x, err = a.older(a.known, x); err == nil && x.own > 0 {
		err = a.current(a.months[a.at], x)
	}
	if err == nil && x.day.After(a.lastDay) {
		a.lastDay = x.day
	}
	return err
}

// read sorts the payments, the largest of a day first because nobody knows their order, and returns the first and the
// last day of one, or of the due date it was booked for.
func (a *assigning) read() (first, last time.Time, err error) {
	p := a.p
	a.moves = slices.Clone(p.moves)
	slices.SortFunc(a.moves, func(x, y move) int {
		return cmp.Or(x.day.Compare(y.day), cmp.Compare(y.pay, x.pay), cmp.Compare(x.id, y.id))
	})
	for _, m := range a.moves {
		if m.pay <= 0 || m.day.IsZero() || dateutil.Mistyped(m.day) {
			continue
		}
		day, x := m.day, piece{move: m, own: m.pay}
		if booked, ok := p.names[m.id]; ok {
			a.named, day = append(a.named, x), ofDebt(p.account, booked.named)
		} else {
			a.queue = append(a.queue, x)
		}
		if first.IsZero() || day.Before(first) {
			first = day
		}
		last = later(last, day)
	}
	a.after = make([]int64, len(a.moves)+1)
	for i := len(a.moves) - 1; i >= 0; i-- {
		if a.after[i], err = money.Add(a.after[i+1], a.moves[i].in); err != nil {
			return first, last, err
		}
	}
	return first, last, nil
}

// monthsOf returns the payment days from the first month that can get a payment to the one after the last.
func (a *assigning) monthsOf(first, last time.Time) ([]time.Time, error) {
	day := dayOf(a.p.account)
	from := previous(day, previous(day, bills.NextDue(day, first))) // a bill can be due later in the month than the debt
	for back, n := previous(day, from), 0; n < longBehind; back, n = previous(day, back), n+1 {
		found := !a.p.listedFrom.IsZero() && Months(a.p.listedFrom, back) >= 0 // nothing may have been paid for years
		if !found {
			var err error
			if found, err = a.p.settledLater(back); err != nil {
				return nil, err
			}
		}
		if found {
			from, n = back, 0
		}
	}
	var out []time.Time
	for end := a.p.next(bills.NextDue(day, last)); !from.After(end); from = a.p.next(from) {
		out = append(out, from)
	}
	return out, nil
}

// shared is a month with what it got until now.
type shared struct {
	month
	got *monthShare
}

// share is what a month got until now.
func (a *assigning) share(due time.Time) (month, *monthShare, error) {
	m, err := a.p.month(due)
	if err != nil {
		return m, nil, err
	}
	if a.got[due] == nil {
		got := &monthShare{parts: make([]share, len(m.asks))}
		for i, asks := range m.asks {
			got.parts[i].code = asks.upTo.Currency
		}
		a.got[due] = got
	}
	return m, a.got[due], nil
}

// toNamed gives a payment to the due date that the app booked it for.
func (a *assigning) toNamed(x piece) error {
	name := a.p.names[x.id]
	due := ofDebt(a.p.account, name.named)
	m, got, err := a.share(due)
	if err != nil {
		return err
	}
	if i := m.find(a.p.account.ID, name.bill, name.named); i >= 0 {
		if err := a.add(&got.parts[i], x); err != nil {
			return err
		}
	}
	inDays := !x.day.Before(a.p.opens(due)) && !x.day.After(due.AddDate(0, 0, GraceDays))
	if err := a.count(m, got, x, inDays); err != nil {
		return err
	}
	if x.day.After(a.lastDay) {
		a.lastDay = x.day
	}
	return nil
}

// older gives a payment to the months before the one in whose days it came, which is the last of these, and returns what is
// left of it.
func (a *assigning) older(months []shared, x piece) (piece, error) {
	last := len(months) - 1
	now := months[last].month
	for i := a.oldest; i < last; i++ {
		if assignStepHook != nil {
			assignStepHook()
		}
		m, got, after := months[i].month, months[i].got, months[i+1].month
		var err error
		lately := false
		if i == last-1 && x.day.Before(now.first()) {
			if lately, err = a.wantsLate(m, got, now, x); err != nil {
				return x, err
			}
		}
		for k := range m.asks {
			if x.own <= 0 {
				break
			}
			wants := m.asks[k].settledLater(x.day, a.p.account.ID, after) && a.p.paidOnDay(m.asks[k], m.asks[k].on) || lately && !m.asks[k].itself && (len(m.asks) == 1 || a.takes(m.asks[k], false, x.day))
			if !wants {
				if wants = m.asks[k].kept && !m.asks[k].itself; wants {
					if wants, err = a.owedBefore(x.day); err != nil {
						return x, err
					}
				}
			}
			if wants {
				if x, err = a.fill(m.due, m, got, k, x); err != nil {
					return x, err
				}
			}
		}
		if x.own <= 0 {
			break
		}
	}
	for a.oldest < last-1 && a.doneOlder(months[a.oldest], months[a.oldest+1].month, x.day) {
		a.oldest++
	}
	return x, nil
}

// takes reports whether a due date is open for a payment of a day, when a month has several. One that the app is going
// to book gets no other payment. One that was marked as paid gets the money up to the payment that settled it, or
// what was entered in its days when it was marked without one. nothing says that it got none at all: then that payment was
// needed for an older one, and the next money is for it.
func (a *assigning) takes(asks ask, nothing bool, day time.Time) bool {
	switch {
	case asks.skipped:
		return !asks.passedOver(day)
	case asks.itself || asks.marked && asks.on.IsZero():
		return false
	case !asks.marked:
		return true
	case a.p.paidOnDay(asks, asks.on):
		return nothing || !day.After(asks.on)
	default:
		return !day.After(asks.day.AddDate(0, 0, GraceDays))
	}
}

// owedBefore reports whether something was owed before the payments of a day, as far as that is known.
func (a *assigning) owedBefore(day time.Time) (bool, error) {
	if !a.p.known {
		return true, nil
	}
	at, _ := slices.BinarySearchFunc(a.moves, day, func(m move, day time.Time) int {
		if m.day.Before(day) {
			return -1
		}
		return 1
	})
	owed, err := money.Add(a.p.owed, a.after[at])
	return err == nil && owed > 0, err
}

// current gives a payment that came in the days of a month to that one, or to the next one when it was paid before.
// For taxes and insurance only parts go there, and never so many that they pay it without a payment in its own days: a
// whole payment on top is something extra for the lender.
func (a *assigning) current(due time.Time, x piece) error {
	m, got, err := a.share(due)
	if err != nil {
		return err
	}
	if x.day.After(m.last().AddDate(0, 0, GraceDays)) { // its statement is closed, and that of the next one is not
		return a.give(due, m, got, x, false)
	}
	if next := a.p.next(due); a.p.closed(next, x.day) && a.full(m, got, x.day) {
		after, ahead, err := a.share(next)
		if err != nil {
			return err
		}
		begins, err := a.p.begins(next)
		if err != nil {
			return err
		}
		passedOver := !slices.ContainsFunc(after.asks, func(asks ask) bool { return !asks.passedOver(x.day) })
		if !passedOver && (!a.p.onlyOwn || ahead.before(begins) < a.p.least(next)-x.own) {
			a.passed[x.id] = next
			due, m, got = next, after, ahead
		}
	}
	return a.give(due, m, got, x, true)
}

// give gives all of a payment to a month: to its due dates in the order of their days what each lacks, the one first
// that was marked as paid with it. What is too much stays with the last of them.
func (a *assigning) give(due time.Time, m month, got *monthShare, x piece, inDays bool) error {
	if err := a.pour(due, m, got, x); err != nil {
		return err
	}
	return a.count(m, got, x, inDays)
}

// pour is give for the due dates of the month.
func (a *assigning) pour(due time.Time, m month, got *monthShare, x piece) error {
	if len(m.asks) == 1 {
		return a.add(&got.parts[0], x)
	}
	last := -1
	for _, chosen := range []bool{true, false} {
		for k, asks := range m.asks {
			if (asks.marked && asks.on.Equal(x.day)) != chosen || !a.takes(asks, got.parts[k].own <= 0, x.day) {
				continue
			}
			last = max(last, k)
			taken, rest, err := a.split(due, x, asks.amount, got.parts[k])
			if err != nil {
				return err
			}
			if taken.own > 0 {
				if err := a.add(&got.parts[k], taken); err != nil {
					return err
				}
			}
			if x = rest; x.own <= 0 {
				return nil
			}
		}
	}
	if last < 0 {
		return nil
	}
	return a.add(&got.parts[last], x)
}

// fill gives a due date as much of a payment as it lacks, and returns the rest.
func (a *assigning) fill(due time.Time, m month, got *monthShare, k int, x piece) (piece, error) {
	taken, rest, err := a.split(due, x, m.asks[k].upTo, got.parts[k])
	if err != nil || taken.own <= 0 {
		return rest, err
	}
	if err := a.add(&got.parts[k], taken); err != nil {
		return rest, err
	}
	return rest, a.count(m, got, taken, false)
}

// completes reports whether a month has the payment of the debt: what is saved for it, or all that the bills ask for that
// stand for it, when those are a little less.
func (a *assigning) completes(m month, got *monthShare) bool {
	if got.own >= a.p.least(m.due) {
		return true
	}
	bills := false
	for k, asks := range m.asks {
		if asks.extra || asks.bill == a.p.account.ID {
			continue
		}
		if bills = true; !a.p.pays(m.due, got.parts[k], asks.amount) {
			return false
		}
	}
	return bills
}

// count adds a payment to what a month got in the currency of the debt, once its due dates have it.
func (a *assigning) count(m month, got *monthShare, x piece, inDays bool) (err error) {
	least := a.p.least(m.due)
	if got.own, err = money.Add(got.own, x.own); err != nil {
		return err
	}
	// One that the app booked is counted first, but may have come later. Keep the same same-day
	// order as read() (largest payment first, then id) so got.by and share.ids never depend on UUID order.
	at, _ := slices.BinarySearchFunc(got.pieces, x, func(y, x piece) int {
		return cmp.Or(y.day.Compare(x.day), cmp.Compare(x.pay, y.pay), cmp.Compare(y.id, x.id))
	})
	got.pieces = slices.Insert(got.pieces, at, x)
	if inDays {
		got.inDays += x.own // not more than own
		if got.paidOn.IsZero() && got.inDays >= least {
			got.paidOn = x.day
		}
	}
	if got.by == "" && a.completes(m, got) {
		got.by = got.pieces[len(got.pieces)-1].id
		for own, i := int64(0), 0; i < len(got.pieces); i++ {
			if own += got.pieces[i].own; own >= least { // not more than got.own
				got.by = got.pieces[i].id
				break
			}
		}
	}
	return nil
}

// add adds a payment to what a due date got.
func (a *assigning) add(s *share, x piece) error {
	paid, err := a.p.worth(x, s.code)
	if err != nil {
		return err
	}
	if s.own, err = money.Add(s.own, x.own); err != nil {
		return err
	}
	if s.paid, err = money.Add(s.paid, paid.amount); err != nil {
		return err
	}
	s.noRate, s.unknown = s.noRate || !paid.always, s.unknown || !paid.known
	s.last, s.pieces = later(s.last, x.day), append(s.pieces, x)
	return nil
}

// split takes as much of a payment as a due date lacks up to an amount, and returns the rest. An amount of zero is
// any payment at all.
func (a *assigning) split(due time.Time, x piece, upTo money.Money, got share) (taken, rest piece, err error) {
	nothing := piece{move: x.move}
	if upTo.Amount == 0 {
		if got.own > 0 {
			return nothing, x, nil
		}
		return x, nothing, nil
	}
	lacks := upTo.Amount - got.in(upTo.Currency)
	if lacks <= 0 {
		return nothing, x, nil
	}
	value, err := a.p.worth(x, upTo.Currency)
	if err != nil {
		return nothing, x, err
	}
	if !value.known { // only the smallest payment of the lender says when it is enough
		return a.split(due, x, money.New(a.p.least(due), a.p.account.Currency), got)
	}
	worth := value.amount
	if worth <= lacks {
		return x, nothing, nil
	}
	taken, rest = piece{move: x.move, own: lacks}, x
	if upTo.Currency != a.p.account.Currency {
		if taken.own, err = money.MulDiv(x.own, lacks, worth, money.RoundHalfAwayFromZero); err != nil {
			return nothing, x, err
		}
		taken.left, taken.code, rest.left, rest.code = lacks, upTo.Currency, worth-lacks, upTo.Currency
	} else if x.code != "" {
		if taken.left, err = money.MulDiv(x.left, lacks, x.own, money.RoundHalfAwayFromZero); err != nil {
			return nothing, x, err
		}
		taken.code, rest.left = x.code, x.left-taken.left
	}
	rest.own = x.own - taken.own
	return taken, rest, nil
}

// full reports whether nothing is left to pay for a month before a payment of a day in its days: its due dates got what
// they ask for, or somebody marked them as paid with an earlier payment.
func (a *assigning) full(m month, got *monthShare, day time.Time) bool {
	if !slices.ContainsFunc(m.asks, func(asks ask) bool { return !asks.itself }) {
		return false // the app is still going to pay it, so this is something extra
	}
	if len(m.asks) > 1 {
		for k, asks := range m.asks {
			if a.takes(asks, got.parts[k].own <= 0, day) && !a.p.pays(m.due, got.parts[k], asks.amount) {
				return false
			}
		}
		return true
	}
	asks := m.asks[0]
	if asks.passedOver(day) {
		return true
	}
	if asks.upTo.Amount > 0 && a.p.pays(m.due, got.parts[0], asks.upTo) { // without an amount nobody knows whether more is for the next one
		return true
	}
	return got.own > 0 && asks.marked && a.p.paidOnDay(asks, asks.on) && day.After(asks.on)
}

// wantsLate reports whether the month before the one in whose days a payment came still needs it, as long as nothing
// of that one is due yet. Nothing is missing when it is already met, unjudged
// because records start too late, or nothing was owed when its window opened. One that was marked as paid
// with a payment, by the app or by a person on the day of one, gets the money up to that day, because that is
// what paid it: without it a late payment paid its own due date and the next one, and so did the parts before
// the last one. When there was no payment on that day it was paid otherwise. All money is free for the next due date
// then, so that marking one ends a shift. So does confirming what is owed (Payments.judge).
//
// One before the bill of the household begins, or that it passed over, is listed nowhere. A payment from before
// the bill was added is for it when it got none and the next due date is not nearer: somebody who pays on the
// 10th what is due on the 15th was not 26 days late. What is paid later is ahead for the next one.
//
// formal/recurring/Rest.tla specifies what is left of a bill that is paid in parts, late or ahead.
func (a *assigning) wantsLate(m month, got *monthShare, next month, x piece) (bool, error) {
	p := a.p
	if m.marked() {
		if !slices.ContainsFunc(m.asks, func(asks ask) bool { return p.paidOnDay(asks, asks.on) && !x.day.After(asks.on) }) {
			return false, nil
		}
	}
	if p.confirmedSince(m, x.day) {
		return false, nil
	}
	if m.before {
		until := m.first().AddDate(0, 0, dateutil.DaysBetween(m.first(), next.first())/2)
		if added := m.added.AddDate(0, 0, -1); !m.added.IsZero() && added.Before(until) {
			until = added
		}
		if x.day.After(until) {
			return false, nil
		}
	}
	if _, asked := a.open[m.due]; !asked {
		var err error
		if a.open[m.due], err = a.wasOpen(m, got); err != nil {
			return false, err
		}
	}
	return a.open[m.due], nil
}

// wasOpen reports whether something is missing for a month as far as the records tell.
func (a *assigning) wasOpen(m month, got *monthShare) (bool, error) {
	p := a.p
	if len(m.asks) == 1 && p.pays(m.due, got.parts[0], m.asks[0].amount) {
		return false, nil
	}
	begins, err := p.begins(m.due)
	if err != nil {
		return false, err
	}
	known := slices.ContainsFunc(m.asks, func(asks ask) bool { return asks.known || asks.marked })
	if got.own == 0 && !known && !m.before && (p.first.IsZero() || !p.first.Before(begins)) {
		return false, nil
	}
	return a.owedBefore(begins)
}

func later(a, b time.Time) time.Time {
	if b.After(a) {
		return b
	}
	return a
}

// longBehind is how many due dates before the first one that is listed, or that a payment settled, are looked at for another that a payment
// settled.
const longBehind = 24
