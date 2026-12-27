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

// paymentShare is what was given to one due date.
type paymentShare struct {
	// own is in the currency of the debt, and paid in code, that of the bill of the household.
	own, paid int64
	code      string
	// noRate says that a payment in it was made when no exchange rate for code was known, and unknown that nobody
	// knows what it is worth.
	noRate, unknown bool

	inDays int64 // the part of own that came in the days on which Payments.On counts it
	paidOn time.Time
	last   time.Time // the day of the last payment that was given to it
	by     string    // the payment with which it got the whole payment that is saved for the debt
	ids    []string  // all payments that were given to it
}

// in returns the amount in the currency of the bill, or else of the debt.
func (s paymentShare) in(code string) int64 {
	if s.code == code && code != "" {
		return s.paid
	}
	return s.own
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
	named map[time.Time][]move
	got   map[time.Time]*paymentShare
	// passed has the due date of each payment that came in the days of the one before, which was paid.
	passed map[string]time.Time
	// moves are all of them by day, and after what they and those behind them did to the balance.
	moves []move
	after []int64
	at    int
}

// allocate gives every payment to due dates and keeps the result.
//
// Between consecutive due dates d(k) and d(k+1), days partition into three disjoint bands:
//  1. [d(k), d(k)+GraceDays]: for d(k), inside On(d(k)) (eligible for PaidOn).
//  2. [d(k)+GraceDays+1, opens(d(k+1))-1]: exclusively for d(k), late (not eligible for PaidOn).
//  3. [opens(d(k+1)), d(k+1)-1]: overlap zone — fills what is still missing for d(k) first (late,
//     not eligible for PaidOn), and only the remainder goes to d(k+1) (eligible for PaidOn).
//
// Once a due date is paid, what comes next in its days is for the one after it, unless the statement of that one
// is not closed yet, or nobody knows what the due date asks for. No payment goes further ahead. What the payment that completes a due date is too much stays
// with it, and so does what comes when the one after it is paid as well: that is something extra on the debt. A
// payment that the app booked for a due date is given to that one, whenever it was made.
func (p *Payments) allocate() (map[time.Time]paymentShare, error) {
	p.allocMu.Lock()
	defer p.allocMu.Unlock()
	if p.allocReady {
		return p.alloc, nil
	}
	a := assigning{p: p, named: map[time.Time][]move{}, got: map[time.Time]*paymentShare{}, passed: map[string]time.Time{}}
	if err := a.run(); err != nil {
		return nil, err
	}
	p.alloc = make(map[time.Time]paymentShare, len(a.got))
	for due, share := range a.got {
		if share.own > 0 {
			p.alloc[due] = *share
		}
	}
	p.passed, p.allocReady = a.passed, true
	return p.alloc, nil
}

// share is what a due date got until now.
func (a *assigning) share(due time.Time) *paymentShare {
	if a.got[due] == nil {
		nothing := a.p.nothing(due)
		a.got[due] = &nothing
	}
	return a.got[due]
}

func (a *assigning) run() error {
	first, last, err := a.read()
	if err != nil || first.IsZero() {
		return err
	}
	p := a.p
	for due, named := range a.named {
		for _, m := range named {
			inDays := !m.day.Before(p.opens(due)) && !m.day.After(due.AddDate(0, 0, GraceDays))
			if err := a.give(due, a.share(due), piece{move: m, own: m.pay}, inDays); err != nil {
				return err
			}
		}
	}
	day := dayOf(p.account)
	d := previous(day, bills.NextDue(day, first))
	for back, n := previous(day, d), 0; n < longBehind; back, n = previous(day, back), n+1 {
		if on, err := p.paidLater(back); err != nil {
			return err
		} else if !on.IsZero() {
			d = back
		}
	}
	for end := bills.NextDue(day, last); !d.After(end); d = p.next(d) {
		if err := a.due(d); err != nil {
			return err
		}
	}
	return nil
}

// read sorts the payments, the largest of a day first because nobody knows their order, and returns the first and the last day of one, or of the due date it was booked for.
func (a *assigning) read() (first, last time.Time, err error) {
	p := a.p
	a.moves = slices.Clone(p.moves)
	slices.SortFunc(a.moves, func(x, y move) int {
		return cmp.Or(x.day.Compare(y.day), cmp.Compare(y.pay, x.pay), cmp.Compare(x.id, y.id))
	})
	for _, m := range a.moves {
		if m.pay <= 0 {
			continue
		}
		day := m.day
		if due, ok := p.names[m.id]; ok {
			a.named[due] = append(a.named[due], m)
			day = due
		} else {
			a.queue = append(a.queue, piece{move: m, own: m.pay})
		}
		if first.IsZero() || day.Before(first) {
			first = day
		}
		if day.After(last) {
			last = day
		}
	}
	a.after = make([]int64, len(a.moves)+1)
	for i := len(a.moves) - 1; i >= 0; i-- {
		if a.after[i], err = money.Add(a.after[i+1], a.moves[i].in); err != nil {
			return first, last, err
		}
	}
	return first, last, nil
}

// due gives the payments up to the next due date.
func (a *assigning) due(d time.Time) error {
	p, cur := a.p, a.share(d)
	nextDue, graceEnd := p.next(d), d.AddDate(0, 0, GraceDays)
	for opens := p.opens(nextDue); len(a.queue) > 0 && a.queue[0].day.Before(opens); a.queue = a.queue[1:] {
		x := a.queue[0]
		var err error
		if x.day.After(graceEnd) {
			err = a.give(d, cur, x, false)
		} else {
			err = a.inDays(d, x)
		}
		if err != nil {
			return err
		}
	}
	if len(a.queue) > 0 && a.queue[0].day.Before(nextDue) {
		late, err := a.wantsLate(d, *cur)
		if err != nil {
			return err
		}
		for ; len(a.queue) > 0 && a.queue[0].day.Before(nextDue); a.queue = a.queue[1:] {
			x := a.queue[0]
			if late.wants && (late.until.IsZero() || !x.day.After(late.until)) {
				if x, err = a.fill(d, cur, x, late.upTo); err != nil {
					return err
				}
			}
			if x.own > 0 {
				if err := a.inDays(nextDue, x); err != nil {
					return err
				}
			}
		}
	}
	// Money of the day on which d was settled, when the next one was due already. Without this it would count
	// for the due date in whose days it came, and one payment would settle two.
	on, err := p.paidLater(d)
	if err != nil {
		return err
	}
	for i := range a.queue {
		if !on.IsZero() && a.queue[i].day.Equal(on) {
			if a.queue[i], err = a.fill(d, cur, a.queue[i], p.comesTo(d)); err != nil {
				return err
			}
		}
	}
	a.queue = slices.DeleteFunc(a.queue, func(x piece) bool { return x.own <= 0 })
	return nil
}

// inDays gives a payment that came in the days of a due date to that one, or to the next one when it was paid
// before. For taxes and insurance only parts go there, and never so many that they pay it without a payment in its
// own days: a whole payment on top is something extra for the lender.
func (a *assigning) inDays(d time.Time, x piece) error {
	if next := a.p.next(d); a.p.closed(next, x.day) {
		full, err := a.full(d, *a.share(d), x.day)
		if err != nil {
			return err
		}
		if full && a.p.onlyOwn {
			full = a.share(next).own < a.p.least(next)-x.own
		}
		if full {
			a.passed[x.id] = next
			d = next
		}
	}
	return a.give(d, a.share(d), x, true)
}

// give adds a payment to what a due date got.
func (a *assigning) give(d time.Time, s *paymentShare, x piece, inDays bool) error {
	least := a.p.least(d)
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
	s.last, s.ids = later(s.last, x.day), append(s.ids, x.id)
	if inDays {
		s.inDays += x.own // not more than own
		if s.paidOn.IsZero() && s.inDays >= least {
			s.paidOn = x.day
		}
	}
	if s.by == "" && s.own >= least {
		s.by = x.id
	}
	return nil
}

// fill gives a due date as much of a payment as it lacks up to an amount, and returns the rest. An amount of
// zero is any payment at all.
func (a *assigning) fill(d time.Time, s *paymentShare, x piece, upTo money.Money) (rest piece, err error) {
	nothing := piece{move: x.move}
	if upTo.Amount == 0 {
		if s.own > 0 {
			return x, nil
		}
		return nothing, a.give(d, s, x, false)
	}
	lacks := upTo.Amount - s.in(upTo.Currency)
	if lacks <= 0 {
		return x, nil
	}
	value, err := a.p.worth(x, upTo.Currency)
	if err != nil {
		return x, err
	}
	if !value.known { // only the smallest payment of the lender says when it is enough
		return a.fill(d, s, x, money.New(a.p.least(d), a.p.account.Currency))
	}
	worth := value.amount
	if worth <= lacks {
		return nothing, a.give(d, s, x, false)
	}
	taken := piece{move: x.move, own: lacks}
	rest = x
	if upTo.Currency != a.p.account.Currency {
		if taken.own, err = money.MulDiv(x.own, lacks, worth, money.RoundHalfAwayFromZero); err != nil {
			return x, err
		}
		taken.left, taken.code, rest.left, rest.code = lacks, upTo.Currency, worth-lacks, upTo.Currency
	} else if x.code != "" {
		if taken.left, err = money.MulDiv(x.left, lacks, x.own, money.RoundHalfAwayFromZero); err != nil {
			return x, err
		}
		taken.code, rest.left = x.code, x.left-taken.left
	}
	rest.own = x.own - taken.own
	return rest, a.give(d, s, taken, false)
}

// full reports whether nothing is left to pay for a due date before a payment of a day in its days: it got what
// it asks for, or somebody marked it as paid with an earlier payment.
func (a *assigning) full(d time.Time, got paymentShare, day time.Time) (bool, error) {
	p := a.p
	asks := p.asks(d)
	if p.unlisted(d) {
		asks = p.comesTo(d)
	}
	if asks.Amount > 0 && p.pays(d, got, asks) { // without an amount nobody knows whether more is for the next one
		return true, nil
	}
	if got.own == 0 || p.settled == nil || p.dealtOn == nil {
		return false, nil
	}
	marked, err := p.settled(d)
	if err != nil || !marked {
		return false, err
	}
	until, err := p.dealtOn(d)
	return p.paidOnDay(d, until) && day.After(until), err
}

// lateMoney is what a due date still wants of the money that comes in the days of the next one.
type lateMoney struct {
	wants bool
	upTo  money.Money
	until time.Time // zero without a limit
}

// wantsLate reports whether due still needs late money from the overlap zone before the next due
// date, and up to which day when that is limited. Nothing is missing when it is already met, unjudged
// because records start too late, or nothing was owed when its window opened. One that was marked as paid
// with a payment, by the app or by a person on the day of one, gets the money up to that day, because that is
// what paid it: without it a late payment paid its own due date and the next one, and so did the parts before
// the last one. It asks for what the bill came to then, as far as that is known. When there was
// no payment on that day it was paid otherwise. All money is free for the next due date then, so that marking one
// ends a shift.
//
// One before the bill of the household begins, or that it passed over, is listed nowhere. A payment from before
// the bill was added is for it when it got none and the next due date is not nearer: somebody who pays on the
// 10th what is due on the 15th was not 26 days late. What is paid later is ahead for the next one.
//
// formal/recurring/Rest.tla specifies what is left of a bill that is paid in parts, late or ahead.
func (a *assigning) wantsLate(due time.Time, given paymentShare) (late lateMoney, err error) {
	p := a.p
	from := p.opens(due)
	marked := false
	if p.settled != nil {
		if marked, err = p.settled(due); err != nil {
			return late, err
		}
		if marked && p.dealtOn != nil {
			if late.until, err = p.dealtOn(due); err != nil {
				return late, err
			}
		}
		if marked && !p.paidOnDay(due, late.until) {
			return late, nil
		}
	}
	unlisted := p.unlisted(due)
	late.upTo = p.asks(due)
	if unlisted && marked {
		late.upTo = p.comesTo(due)
	}
	if p.pays(due, given, late.upTo) {
		return late, nil
	}
	if unlisted = unlisted && !marked; unlisted {
		late.upTo = p.comesTo(due)
		late.until = due.AddDate(0, 0, dateutil.DaysBetween(due, p.next(due))/2)
		if added := p.bill.added.AddDate(0, 0, -1); !p.bill.added.IsZero() && added.Before(late.until) {
			late.until = added
		}
	}
	hasKnownDue := !p.knownFrom.IsZero() && !due.Before(p.knownFrom)
	if given.own == 0 && !hasKnownDue && !marked && !unlisted && (p.first.IsZero() || !p.first.Before(from)) {
		return late, nil
	}
	for a.at < len(a.moves) && a.moves[a.at].day.Before(from) {
		a.at++
	}
	if p.known {
		owedThen, err := money.Add(p.owed, a.after[a.at])
		if err != nil || owedThen <= 0 {
			return late, err
		}
	}
	late.wants = true
	return late, nil
}

func later(a, b time.Time) time.Time {
	if b.After(a) {
		return b
	}
	return a
}

// longBehind is how many due dates before the first payment are looked at for one that it settled.
const longBehind = 24
