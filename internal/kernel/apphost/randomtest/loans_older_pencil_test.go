// SPDX-License-Identifier: MIT

package randomtest

import (
	"cmp"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/repay"
)

// olderPencil works out by itself what a loan with entries of an older version is charged. It knows the payments, the
// entries that the older version booked with the months that each of them was charged for, and the first day on which
// something was changed since. Nothing of internal/repay is asked but the days of grace.
type olderPencil struct {
	day              int // of the month, on which the loan is due
	least, apr       int64
	opening          int64
	confirmed, first time.Time // the day on which what is owed was confirmed, or zero, and the first due date of the history
	paid             []sentPayment
	// older are the entries of the older version that nothing was changed before, and those that were matched.
	older []olderEntry
	// since is the first day that a change of today's app touched. From then on every due date is charged by itself.
	since time.Time
	// silent are the due dates that the older version charged nothing for because the month of their payment had an entry
	// already. As long as it has, the next payment that is charged pays for them.
	silent map[time.Time]bool
	// served are the due dates whose entry of the older version came with another payment than the first one.
	served map[time.Time]bool
	// named has the due date of a payment that the app booked for a bill. It counts for that one, whatever came before.
	named map[string]time.Time
	// booked says how many entries a day had before the last change.
	booked map[time.Time]int
}

// olderEntry is an entry for interest that stays as it is, and how many months it was charged for.
type olderEntry struct {
	id      string
	day     time.Time
	amount  int64
	months  int
	matched bool
}

// charged is one entry as the pencil wants it.
type charged struct {
	day    time.Time
	amount int64
}

// interestOf is a number of months at a whole yearly rate, to the nearest cent.
func interestOf(owed, apr int64, months int) int64 {
	if owed <= 0 {
		return 0
	}
	return (2*owed*apr*int64(months) + 1200) / 2400
}

func (p *olderPencil) next(due time.Time) time.Time { return dueIn(due.Year(), due.Month()+1, p.day) }
func (p *olderPencil) prev(due time.Time) time.Time { return dueIn(due.Year(), due.Month()-1, p.day) }

// begins is the first day of a due date: when the days of grace of the one before are over.
func (p *olderPencil) begins(due time.Time) time.Time {
	if from := p.prev(due).AddDate(0, 0, repay.GraceDays+1); from.Before(due) {
		return from
	}
	return due
}

// carrier is a payment that is the first one for some due dates, the latest of them last.
type carrier struct {
	sentPayment
	dues []time.Time
	// others are the days of the other payments for those due dates.
	others []time.Time
	// here is what came for them on the day of the payment.
	here int64
}

// sorted are the payments by day, the largest of a day first.
func (p *olderPencil) sorted() []sentPayment {
	list := slices.Clone(p.paid)
	slices.SortFunc(list, func(x, y sentPayment) int {
		return cmp.Or(x.day.Compare(y.day), cmp.Compare(y.amount, x.amount), cmp.Compare(x.id, y.id))
	})
	return list
}

// carriers gives every payment to its due dates, and returns the first payment of each. A payment is for the due date in
// whose days it comes. What is missing for the one before comes first, until the next one is due. One that comes when
// its own due date is paid counts for the amount of the next one, and is something extra for its own.
func (p *olderPencil) carriers() []carrier {
	type part struct {
		sentPayment
		own int64
	}
	list := p.sorted()
	got, of, open := map[time.Time]int64{}, map[time.Time][]part{}, map[time.Time]bool{}
	for _, x := range list {
		if due, is := p.named[x.id]; is {
			got[due] += x.amount
		}
	}
	for _, x := range list {
		if due, is := p.named[x.id]; is {
			of[due] = append(of[due], part{x, x.amount})
			continue
		}
		due := dueIn(x.day.Year(), x.day.Month(), 1).AddDate(0, 2, 0)
		for due = dueIn(due.Year(), due.Month(), p.day); x.day.Before(p.begins(due)); due = p.prev(due) {
		}
		rest, before := x.amount, p.prev(due)
		if x.day.Before(due) && !(before.Before(p.confirmed) && p.confirmed.Before(x.day)) {
			if _, asked := open[before]; !asked {
				known := !p.confirmed.IsZero() && !before.Before(p.confirmed)
				open[before] = got[before] < p.least && (got[before] > 0 || known || p.firstDay().Before(p.begins(before)))
			}
			if late := min(rest, p.least-got[before]); open[before] && late > 0 {
				got[before] += late
				rest -= late
				of[before] = append(of[before], part{x, late})
			}
		}
		if rest <= 0 {
			continue
		}
		counts := due
		if got[due] >= p.least {
			counts = p.next(due)
		}
		got[counts] += rest
		of[due] = append(of[due], part{x, rest})
	}
	var out []carrier
	for due := p.prev(p.prev(p.first)); !due.After(list[len(list)-1].day.AddDate(0, 2, 0)); due = p.next(due) {
		parts := of[due]
		if len(parts) == 0 {
			continue
		}
		at := slices.IndexFunc(out, func(c carrier) bool { return c.id == parts[0].id })
		if at < 0 {
			at, out = len(out), append(out, carrier{sentPayment: parts[0].sentPayment})
		}
		c := &out[at]
		c.dues = append(c.dues, due)
		for _, x := range parts {
			if x.day.Equal(c.day) {
				c.here += x.own
			}
			if x.id != c.id {
				c.others = append(c.others, x.day)
			}
		}
	}
	slices.SortStableFunc(out, func(x, y carrier) int { return x.day.Compare(y.day) })
	return out
}

// firstDay is the first day of which there is a record: a payment, or an entry that was matched.
func (p *olderPencil) firstDay() time.Time {
	first := p.paid[0].day
	for _, x := range p.paid {
		if x.day.Before(first) {
			first = x.day
		}
	}
	for _, e := range p.older {
		if e.matched && e.day.Before(first) {
			first = e.day
		}
	}
	return first
}

// entries returns what is booked for interest. Every due date that is reached is charged once. An entry of the older
// version stands for the due dates up to the one of its payment. When it was charged for more months than that, it stands
// for the next ones as well.
func (p *olderPencil) entries() []charged {
	var out []charged
	for _, e := range p.older {
		out = append(out, charged{e.day, e.amount})
	}
	if len(p.paid) > 0 {
		out = append(out, p.newer()...)
	}
	p.booked = map[time.Time]int{}
	for _, e := range out {
		p.booked[e.day]++
	}
	return out
}

// newer returns the entries that are not those of the older version.
func (p *olderPencil) newer() []charged {
	carriers := p.carriers()
	done, taken := map[time.Time]bool{}, map[string]bool{}
	mine := make([]*olderEntry, len(carriers))
	take := func(i int, day time.Time) {
		if at := slices.IndexFunc(p.older, func(e olderEntry) bool { return !taken[e.id] && e.day.Equal(day) }); mine[i] == nil && at >= 0 {
			mine[i], taken[p.older[at].id] = &p.older[at], true
		}
	}
	for i, c := range carriers {
		take(i, c.day)
	}
	on := map[time.Time]int{}
	for i, c := range carriers {
		on[c.day]++
		for _, day := range c.others {
			if p.booked[c.day] < on[c.day] { // else it has its own
				take(i, day)
			}
			if p.since.IsZero() && mine[i] != nil && !mine[i].day.Equal(c.day) {
				p.served[c.dues[len(c.dues)-1]] = true
			}
		}
	}
	start := p.start(carriers)
	// ahead charges the next due dates from one on for months that an entry was charged for on top.
	ahead := func(due time.Time, months int) {
		for due = later(due, start); months > 0; due = p.next(due) {
			if !done[due] {
				done[due] = true
				months--
			}
		}
	}
	var out []charged
	silent := map[time.Time]bool{}
	defer func() { p.silent = silent }()
	for i, c := range carriers {
		for _, e := range p.older { // of a payment that is no first one for anything
			if !taken[e.id] && e.day.Before(c.day) {
				taken[e.id] = true
				ahead(start, e.months)
			}
		}
		last := c.dues[len(c.dues)-1]
		var open []time.Time
		for due := start; !due.After(last); due = p.next(due) {
			if !done[due] && (due.Equal(last) || !due.After(c.day)) {
				open = append(open, due)
			}
		}
		if last.Before(start) && !done[last] && !last.Before(p.confirmed) {
			open = append(open, last)
		}
		if done[last] {
			open = nil
		}
		if mine[i] == nil && (p.since.IsZero() || c.day.Before(p.since) && !p.served[last] || p.silent[last] && p.monthHas(c.day, out)) {
			silent[last] = p.silent[last] || p.since.IsZero() && len(open) > 0
			continue
		}
		for _, due := range open {
			done[due] = true
		}
		if mine[i] != nil {
			ahead(p.next(last), mine[i].months-len(open))
			continue
		}
		if amount := interestOf(p.owedAt(carriers, mine, out, i), p.apr, len(open)); amount > 0 {
			out = append(out, charged{c.day, amount})
		}
	}
	return out
}

// servedOn reports whether the first payment for a due date came on a day, and its entry of the older version with a
// later one. When that one is changed, the interest goes to the first one.
func (p *olderPencil) servedOn(day time.Time) bool {
	return slices.ContainsFunc(p.carriers(), func(c carrier) bool { return c.day.Equal(day) && p.served[c.dues[len(c.dues)-1]] })
}

// monthHas reports whether there is an entry in the month of a day, up to that day.
func (p *olderPencil) monthHas(day time.Time, newer []charged) bool {
	has := func(on time.Time) bool { return !on.After(day) && on.Format("2006-01") == day.Format("2006-01") }
	return slices.ContainsFunc(p.older, func(e olderEntry) bool { return has(e.day) }) || slices.ContainsFunc(newer, func(e charged) bool { return has(e.day) })
}

// start is the first due date that costs interest: the one after what is owed was confirmed, or else that of the first
// payment.
func (p *olderPencil) start(carriers []carrier) time.Time {
	if p.confirmed.IsZero() {
		return carriers[0].dues[0]
	}
	due := dueIn(p.confirmed.Year(), p.confirmed.Month(), p.day)
	if !due.After(p.confirmed) {
		due = p.next(due)
	}
	return due
}

func later(x, y time.Time) time.Time {
	if y.After(x) {
		return y
	}
	return x
}

// owedAt is what is owed when a carrier comes: before its day, and after the payments of its day that came for earlier
// due dates with their interest. newer are the entries before it.
func (p *olderPencil) owedAt(carriers []carrier, mine []*olderEntry, newer []charged, at int) int64 {
	day := carriers[at].day
	owed := p.owed(day, newer)
	for i, c := range carriers[:at] {
		if c.day.Equal(day) {
			owed -= c.here
		}
		if mine[i] != nil && mine[i].day.Equal(day) {
			owed += mine[i].amount
		}
	}
	for _, e := range newer {
		if e.day.Equal(day) {
			owed += e.amount
		}
	}
	return owed
}

// owed is what is owed before a day.
func (p *olderPencil) owed(day time.Time, newer []charged) int64 {
	owed := p.opening
	for _, x := range p.paid {
		if x.day.Before(day) {
			owed -= x.amount
		}
	}
	for _, e := range p.older {
		if e.day.Before(day) {
			owed += e.amount
		}
	}
	for _, e := range newer {
		if e.day.Before(day) {
			owed += e.amount
		}
	}
	return owed
}

// touch notes that something was changed on a day. What the older version booked since then is worked out anew, unless it
// was matched with a statement.
func (p *olderPencil) touch(day time.Time) {
	if p.since.IsZero() || day.Before(p.since) {
		p.since = day
	}
	p.older = slices.DeleteFunc(slices.Clone(p.older), func(e olderEntry) bool { return !e.matched && !e.day.Before(p.since) })
}

// bookAsMain books the payments the way that the version on main does: one entry for each calendar month with a payment,
// on the first one of that month and with its name, for the calendar months since the payment before it.
func (p *olderPencil) bookAsMain() {
	before, month := p.confirmed, ""
	for _, x := range p.sorted() {
		if name := x.day.Format("2006-01"); name != month {
			months := 1
			if !before.IsZero() {
				months = max(1, (x.day.Year()-before.Year())*12+int(x.day.Month())-int(before.Month()))
			}
			p.bookOlder(name, x.day, months)
			month = name
		}
		before = x.day
	}
}

// bookByDue books one entry for the due dates of a payment with the name of the month of the payment, and none when
// that name is taken.
func (p *olderPencil) bookByDue() {
	start := p.start(p.carriers())
	done := map[time.Time]bool{}
	for _, c := range p.carriers() {
		name, last := c.day.Format("2006-01"), c.dues[len(c.dues)-1]
		if slices.ContainsFunc(p.older, func(e olderEntry) bool { return e.id == name }) || done[last] {
			continue
		}
		months := 0
		for due := start; due.Before(last); due = p.next(due) {
			if !done[due] && !due.After(c.day) {
				done[due] = true
				months++
			}
		}
		done[last] = true
		p.bookOlder(name, c.day, months+1)
	}
}

func (p *olderPencil) bookOlder(name string, day time.Time, months int) {
	if amount := interestOf(p.owed(day, nil), p.apr, months); amount > 0 {
		p.older = append(p.older, olderEntry{id: name, day: day, amount: amount, months: months})
	}
}
