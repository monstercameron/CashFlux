// SPDX-License-Identifier: MIT

package randomtest

import (
	"cmp"
	"fmt"
	"maps"
	"math/big"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
)

// This is the truth that debts_test.go holds the app against: what a loan or a card costs and what is still asked for, as
// somebody works it out with a pencil from the list of what was sent. It shares no code with internal/repay.

// truthPaid is money that came to the debt.
type truthPaid struct {
	id      string
	day     time.Time
	arrives int64 // in the currency of the debt
	counts  int64 // in that of what is asked for
	bill    int   // the due date that it was booked for, or -1
	due     time.Time
}

// truthBill is what asks for money: a bill, or the payment of the debt itself.
type truthBill struct {
	id     string
	amount int64
	first  time.Time
	every  domain.RecurringCadence
	own    bool // the payment of the debt itself
	itself bool // the app books it
}

type truthDue struct {
	bill       int
	named, day time.Time
	asks       int64
}

// truthMark is a due date that was dealt with on a day, or skipped on a zero one.
type truthMark struct{ on time.Time }

type truthRate struct {
	from time.Time
	bps  int64 // hundredths of a percent a year
}

// pencil is one debt as it is worked out by hand.
type pencil struct {
	owed, least int64
	card        bool
	day         int // of the bill that stands for the payment
	own         int // of the debt itself
	statement   int // statement closing day for a card, or 0
	bills       []truthBill
	rates       []truthRate
	paid        []truthPaid
	marks       map[string]truthMark
	moves       map[string]time.Time
	// manual are due dates that the app does not book any more, because somebody took a booking of them back.
	manual map[string]bool
	// worth turns an amount that is asked for into the currency of the debt.
	worth func(int64) int64
}

func dueName(bill int, named time.Time) string {
	return fmt.Sprint(bill, " ", named.Format(time.DateOnly))
}
func monthStart(day time.Time) time.Time {
	return time.Date(day.Year(), day.Month(), 1, 0, 0, 0, 0, time.UTC)
}
func monthsFrom(a, b time.Time) int64 {
	return int64((b.Year()-a.Year())*12 + int(b.Month()) - int(a.Month()))
}

// dates are the due dates of a bill in a calendar month.
func (t *pencil) dates(bill int, month time.Time) []truthDue {
	b := t.bills[bill]
	var days []time.Time
	if b.every == domain.CadenceMonthly {
		on := b.first.Day()
		if b.own {
			on = t.day // which is the 31st again after a month without one
		}
		days = append(days, dueIn(month.Year(), month.Month(), on))
	} else {
		step := map[domain.RecurringCadence]int{domain.CadenceWeekly: 7, domain.CadenceBiweekly: 14}[b.every]
		for day := b.first; day.Before(month.AddDate(0, 1, 0)); day = day.AddDate(0, 0, step) {
			if !day.Before(month) {
				days = append(days, day)
			}
		}
	}
	var out []truthDue
	for _, day := range days {
		if day.Before(b.first) && !b.own {
			continue
		}
		due := truthDue{bill: bill, named: day, day: day, asks: b.amount}
		if to, moved := t.moves[dueName(bill, day)]; moved {
			due.day = to
		}
		out = append(out, due)
	}
	return out
}

// itself says whether the app is going to book a due date.
func (t *pencil) itself(d truthDue) bool {
	return t.bills[d.bill].itself && !t.manual[dueName(d.bill, d.named)]
}

// month are all due dates of a calendar month, by day.
func (t *pencil) month(month time.Time) []truthDue {
	var out []truthDue
	for i := range t.bills {
		out = append(out, t.dates(i, month)...)
	}
	slices.SortStableFunc(out, func(a, b truthDue) int {
		return cmp.Or(a.day.Compare(b.day), cmp.Compare(t.bills[a.bill].id, t.bills[b.bill].id))
	})
	return out
}

func (t *pencil) rateOn(day time.Time) int64 {
	bps := int64(0)
	for _, r := range t.rates {
		if !r.from.After(day) {
			bps = r.bps
		}
	}
	return bps
}

func rounded(num, den int64) int64 {
	x := new(big.Rat).SetFrac64(num, den)
	x.Add(x, big.NewRat(1, 2))
	return new(big.Int).Div(x.Num(), x.Denom()).Int64()
}

// books are the interest that is booked for each paid due date, and what is owed after each day of
// payment: every due date costs one month at its own rate, carried by the first payment assigned to it.
func (t *pencil) books(paid []truthPaid) (interest map[string]int64, owed int64, before func(day time.Time) int64) {
	from := monthStart(t.bills[0].first)
	for _, b := range t.bills[1:] {
		if m := monthStart(b.first); m.Before(from) {
			from = m
		}
	}
	for _, p := range paid {
		if m := monthStart(p.day); m.Before(from) {
			from = m
		}
	}
	_, targets, shares := t.allocate(from, paid)
	list := slices.Clone(paid)
	slices.SortStableFunc(list, func(a, b truthPaid) int { return cmp.Or(a.day.Compare(b.day), cmp.Compare(a.id, b.id)) })
	type evening struct {
		day  time.Time
		owed int64
	}
	var evenings []evening
	interest, owed = map[string]int64{}, t.owed
	if t.card || len(list) == 0 {
		for i := 0; i < len(list); {
			day := list[i].day
			for ; i < len(list) && list[i].day.Equal(day); i++ {
				owed -= list[i].arrives
			}
			evenings = append(evenings, evening{day, owed})
		}
		return interest, owed, func(day time.Time) int64 {
			at := t.owed
			for _, e := range evenings {
				if e.day.Before(day) {
					at = e.owed
				}
			}
			return at
		}
	}
	type anchor struct {
		firstDue time.Time
		due      time.Time
		day      time.Time
		pay      int64
		id       string
		dues     []time.Time
		fromIdx  []int
	}
	byDue := map[time.Time][]int{}
	for idx := range list {
		for _, m := range targets[idx] {
			due := dueIn(m.Year(), m.Month(), t.own)
			byDue[due] = append(byDue[due], idx)
		}
	}
	var anchors []anchor
	byPay := map[int]int{}
	for _, due := range slices.SortedFunc(maps.Keys(byDue), time.Time.Compare) {
		idxs := byDue[due]
		slices.SortFunc(idxs, func(i, j int) int {
			return cmp.Or(list[i].day.Compare(list[j].day), cmp.Compare(list[j].arrives, list[i].arrives), cmp.Compare(list[i].id, list[j].id))
		})
		firstIdx := idxs[0]
		if pos, ok := byPay[firstIdx]; ok {
			anchors[pos].due = due
			anchors[pos].dues = append(anchors[pos].dues, monthStart(due))
			anchors[pos].fromIdx = append(anchors[pos].fromIdx, idxs...)
			continue
		}
		byPay[firstIdx] = len(anchors)
		anchors = append(anchors, anchor{firstDue: due, due: due, day: list[firstIdx].day, pay: list[firstIdx].arrives, id: list[firstIdx].id, dues: []time.Time{monthStart(due)}, fromIdx: idxs})
	}
	slices.SortFunc(anchors, func(x, y anchor) int {
		return cmp.Or(x.day.Compare(y.day), x.due.Compare(y.due), cmp.Compare(x.id, y.id))
	})
	chargedDue := map[time.Time]bool{}
	var earliestDue time.Time
	remaining := make([]int64, len(list))
	for i := range list {
		remaining[i] = list[i].arrives
	}
	pi := 0
	for ai, a := range anchors {
		for pi < len(list) && list[pi].day.Before(a.day) {
			d := list[pi].day
			for ; pi < len(list) && list[pi].day.Equal(d); pi++ {
				owed -= remaining[pi]
				remaining[pi] = 0
			}
			evenings = append(evenings, evening{d, owed})
		}
		if !chargedDue[a.due] {
			start := a.firstDue
			if !earliestDue.IsZero() && earliestDue.Before(start) {
				start = earliestDue
			}
			bps := t.rateOn(a.due)
			for d := start; d.Before(a.due); d = dueIn(d.Year(), d.Month()+1, t.own) {
				if !chargedDue[d] && !d.After(a.day) {
					bps += t.rateOn(d)
					chargedDue[d] = true
				}
			}
			chargedDue[a.due] = true
			if earliestDue.IsZero() || start.Before(earliestDue) {
				earliestDue = start
			}
			if bps > 0 && owed > 0 {
				if cost := rounded(owed*bps, 120000); cost > 0 {
					interest[a.due.Format("2006-01")] = cost
					owed += cost
				}
			}
		}
		if ai+1 < len(anchors) && anchors[ai+1].day.Equal(a.day) {
			seen := map[int]bool{}
			for _, idx := range a.fromIdx {
				if !list[idx].day.Equal(a.day) || remaining[idx] <= 0 || seen[idx] {
					continue
				}
				seen[idx] = true
				part := int64(0)
				for _, m := range a.dues {
					part += shares[idx][m]
				}
				part = min(part, remaining[idx])
				owed -= part
				remaining[idx] -= part
			}
		} else {
			for pi < len(list) && !list[pi].day.After(a.day) {
				owed -= remaining[pi]
				remaining[pi] = 0
				pi++
			}
			evenings = append(evenings, evening{a.day, owed})
		}
	}
	for pi < len(list) {
		d := list[pi].day
		for ; pi < len(list) && list[pi].day.Equal(d); pi++ {
			owed -= remaining[pi]
			remaining[pi] = 0
		}
		evenings = append(evenings, evening{d, owed})
	}
	return interest, owed, func(day time.Time) int64 {
		at := t.owed
		for _, e := range evenings {
			if e.day.Before(day) {
				at = e.owed
			}
		}
		return at
	}
}

func prevOnDay(day int, before time.Time) time.Time {
	m := time.Date(before.Year(), before.Month(), 1, 0, 0, 0, 0, time.UTC)
	if d := dueIn(m.Year(), m.Month(), day); d.Before(before) {
		return d
	}
	prev := m.AddDate(0, -1, 0)
	return dueIn(prev.Year(), prev.Month(), day)
}

// begins is the first day on which money is for a month: six days after the last due date of the month before,
// or the day after the card's statement closed, whichever is later, and never after the first of its own.
func (t *pencil) begins(month time.Time) time.Time {
	own := t.month(month)
	prev := month.AddDate(0, -1, 0)
	before := t.month(prev)
	due := dueIn(month.Year(), month.Month(), t.own)
	if len(own) == 0 {
		if !t.card && t.own > 0 {
			return dueIn(prev.Year(), prev.Month(), t.own).AddDate(0, 0, 6)
		}
		return month
	}
	first := own[0].day
	if len(before) == 0 {
		if !t.card && t.own > 0 {
			if from := dueIn(prev.Year(), prev.Month(), t.own).AddDate(0, 0, 6); from.Before(first) {
				return from
			}
			return first
		}
		if t.statement > 0 {
			if closed := prevOnDay(t.statement, due).AddDate(0, 0, 1); closed.Before(first) {
				return closed
			}
			return first
		}
		return first.AddDate(0, 0, -400)
	}
	last := before[0].day
	for _, d := range before {
		if d.day.After(last) {
			last = d.day
		}
	}
	from := last.AddDate(0, 0, 5)
	if t.statement > 0 {
		if closed := prevOnDay(t.statement, due); closed.After(from) {
			from = closed
		}
	}
	if from = from.AddDate(0, 0, 1); from.Before(first) {
		return from
	}
	return first
}

// given works out what each due date got: what was booked for it, and all other money by day, the largest of a day first,
// for the oldest due dates that are open.
func (t *pencil) given(from time.Time) map[string]int64 {
	got, _, _ := t.allocate(from, t.paid)
	return got
}

// allocate runs the due-date assignment over paid, returning the amounts given per due date,
// the non-passed due months each payment pays, and the arrival-currency share per payment and month.
func (t *pencil) allocate(from time.Time, paid []truthPaid) (map[string]int64, [][]time.Time, []map[time.Time]int64) {
	sorted := slices.Clone(paid)
	slices.SortStableFunc(sorted, func(a, b truthPaid) int { return cmp.Or(a.day.Compare(b.day), cmp.Compare(a.id, b.id)) })
	got, targets, shares := map[string]int64{}, make([][]time.Time, len(sorted)), make([]map[time.Time]int64, len(sorted))
	for i := range shares {
		shares[i] = map[time.Time]int64{}
	}
	type indexed struct {
		truthPaid
		idx int
	}
	var list []indexed
	for idx, p := range sorted {
		if p.bill >= 0 {
			got[dueName(p.bill, p.due)] += p.counts
			m := monthStart(p.due)
			targets[idx] = append(targets[idx], m)
			shares[idx][m] += p.arrives
		} else {
			list = append(list, indexed{p, idx})
		}
	}
	slices.SortStableFunc(list, func(a, b indexed) int {
		return cmp.Or(a.day.Compare(b.day), cmp.Compare(b.arrives, a.arrives), cmp.Compare(a.id, b.id))
	})
	paidOn := func(d truthDue, on time.Time) bool {
		return slices.ContainsFunc(sorted, func(p truthPaid) bool {
			return p.bill < 0 && p.day.Equal(on) || p.bill == d.bill && p.due.Equal(d.named)
		})
	}
	// open says whether a due date takes money of a day.
	open := func(d truthDue, day time.Time) bool {
		if mark, dealt := t.marks[dueName(d.bill, d.named)]; dealt {
			if mark.on.IsZero() {
				return max(day.Sub(d.day), d.day.Sub(day)) <= 4*24*time.Hour
			}
			return !day.After(mark.on) && paidOn(d, mark.on)
		}
		return !t.itself(d)
	}
	lacks := func(d truthDue) int64 { return max(0, d.asks-got[dueName(d.bill, d.named)]) }
	for _, p := range list {
		rest, cur := p.counts, from
		arrivesLeft := p.arrives
		for !p.day.Before(t.begins(cur.AddDate(0, 1, 0))) {
			cur = cur.AddDate(0, 1, 0)
		}
		for month := from; month.Before(cur); month = month.AddDate(0, 1, 0) {
			for _, d := range t.month(month) {
				if t.bills[d.bill].own { // it is asked for until the next one is due
					if now := t.month(cur); !month.AddDate(0, 1, 0).Equal(cur) || !p.day.Before(now[0].day) {
						continue
					}
				}
				if mark, dealt := t.marks[dueName(d.bill, d.named)]; dealt && mark.on.IsZero() || !open(d, p.day) {
					continue
				}
				if part := min(rest, lacks(d)); part > 0 {
					got[dueName(d.bill, d.named)] += part
					rest -= part
					targets[p.idx] = append(targets[p.idx], month)
					ownPart := min(arrivesLeft, t.worth(part))
					if rest == 0 {
						ownPart = arrivesLeft
					}
					shares[p.idx][month] += ownPart
					arrivesLeft -= ownPart
				}
			}
		}
		if rest == 0 {
			continue
		}
		takes := func(d truthDue) bool {
			mark, dealt := t.marks[dueName(d.bill, d.named)]
			return open(d, p.day) || dealt && !mark.on.IsZero() && paidOn(d, mark.on) && got[dueName(d.bill, d.named)] == 0
		}
		missing := func(month time.Time) bool {
			return slices.ContainsFunc(t.month(month), func(d truthDue) bool { return takes(d) && lacks(d) > 0 })
		}
		waits := !slices.ContainsFunc(t.month(cur), func(d truthDue) bool { _, dealt := t.marks[dueName(d.bill, d.named)]; return dealt || !t.itself(d) })
		targets[p.idx] = append(targets[p.idx], cur)
		shares[p.idx][cur] += arrivesLeft
		curDues := t.month(cur)
		pastGrace := len(curDues) > 0 && p.day.After(curDues[len(curDues)-1].day.AddDate(0, 0, 5))
		nextMonth := cur.AddDate(0, 1, 0)
		closed := !t.card || t.statement > 0 && prevOnDay(t.statement, dueIn(nextMonth.Year(), nextMonth.Month(), t.own)).Before(p.day)
		if !pastGrace && !missing(cur) && closed && !waits {
			cur = nextMonth
		}
		dues := t.month(cur)
		for _, chosen := range []bool{true, false} {
			for _, d := range dues {
				mark, dealt := t.marks[dueName(d.bill, d.named)]
				if (dealt && mark.on.Equal(p.day)) != chosen || !takes(d) {
					continue
				}
				part := min(rest, lacks(d))
				got[dueName(d.bill, d.named)] += part
				rest -= part
			}
		}
	}
	return got, targets, shares
}

// truthLine is a due date that is still open.
type truthLine struct {
	truthDue
	id    string
	left  int64
	later int // how many more of its bill are late
}

// copied is the same debt, for looking at what is still to come.
func (t *pencil) copied() *pencil {
	then := *t
	then.paid, then.marks = slices.Clone(t.paid), map[string]truthMark{}
	maps.Copy(then.marks, t.marks)
	return &then
}

// pays pays a due date to come. One that the app books is dealt with then, and what is on top of its month goes on to the
// next one. By hand, 19,288.90 at 7.25 %, with 153.88 on May 17 and 480.00 on July 6, when the app is going to book May 13
// and leaves June to somebody: once May has its 480.00, the 153.88 are for June, and July 6 has the rest of June and a part
// of July. So it costs two months of 18,771.56, which is 226.82.
func (t *pencil) pays(d truthDue, on time.Time, amount int64) {
	paid := truthPaid{id: "~future", day: on, arrives: t.worth(amount), counts: amount, bill: -1}
	if t.itself(d) {
		paid.bill, paid.due = d.bill, d.named
		t.marks[dueName(d.bill, d.named)] = truthMark{on}
	}
	t.paid = append(t.paid, paid)
}

// lines are what is still asked for up to a day, the oldest first, and together never more than what pays the debt off.
func (t *pencil) lines(from, today, until time.Time) []truthLine {
	_, owed, _ := t.books(t.paid)
	if owed <= 0 {
		return nil
	}
	var dates []truthDue
	for month := from; !month.After(until.AddDate(0, 1, 0)); month = month.AddDate(0, 1, 0) {
		dates = append(dates, t.month(month)...)
	}
	slices.SortStableFunc(dates, func(a, b truthDue) int {
		return cmp.Or(a.day.Compare(b.day), cmp.Compare(t.bills[a.bill].id, t.bills[b.bill].id))
	})
	// What the app books before a due date is booked when its day comes. By hand, a loan of 1,080.00 a month: the app is
	// going to book March 27, somebody sent 1,080.00 on March 17, and took the booking of April 27 back. Today the money of
	// March 17 is on top of March. Once March 27 is booked, March has its own payment and that money is for April, so nobody
	// is asked for April. TestMoneyOnTopIsForTheNextDueDateOnceTheAppBooked has it with the app.
	then := t.copied()
	open := t.given(from)
	got := open
	var all []truthLine
	covered := map[int]int{} // late due dates of a bill that are open today, and that money pays once the app booked
	for _, d := range dates {
		name := dueName(d.bill, d.named)
		if _, dealt := t.marks[name]; dealt || d.asks <= got[name] && !t.itself(d) {
			if !dealt && d.asks > open[name] && d.day.Before(today) {
				covered[d.bill]++
			}
			continue
		}
		left := d.asks - got[name]
		if t.itself(d) {
			left = d.asks
			then.pays(d, d.day, left)
			got = then.given(from)
		}
		if t.bills[d.bill].own { // it is only asked for until the next one is due
			after := monthStart(d.named).AddDate(0, 1, 0)
			if next := dueIn(after.Year(), after.Month(), t.day); !next.After(today) {
				continue
			}
		}
		all = append(all, truthLine{truthDue: d, id: t.bills[d.bill].id, left: left})
	}
	for bill, n := range covered { // the first late line of a bill says how many more are open today
		if i := slices.IndexFunc(all, func(l truthLine) bool { return l.bill == bill && l.day.Before(today) }); i >= 0 {
			all[i].later = n
		}
	}
	// One after another is paid, on its day or today, until nothing is owed.
	next := t.copied()
	var out []truthLine
	for _, line := range all {
		on := line.day
		if on.Before(today) && !t.itself(line.truthDue) {
			on = today
		}
		after := func(amount int64) int64 {
			with := next.copied()
			with.pays(line.truthDue, on, amount)
			_, owed, _ := with.books(with.paid)
			return owed
		}
		if after(line.left) <= 0 { // the least that is enough
			low, high := int64(0), line.left
			for high-low > 1 {
				if middle := (low + high) / 2; after(middle) <= 0 {
					high = middle
				} else {
					low = middle
				}
			}
			line.left = high
			out = append(out, line)
			break
		}
		next.pays(line.truthDue, on, line.left)
		out = append(out, line)
	}
	return slices.DeleteFunc(out, func(l truthLine) bool { return l.day.After(until) })
}

// listed are the lines as a list of bills has them: of the late ones of a bill only the first, which says how many follow.
func listed(lines []truthLine, today time.Time) []truthLine {
	var out []truthLine
	for _, line := range lines {
		if line.day.Before(today) {
			if i := slices.IndexFunc(out, func(l truthLine) bool { return l.bill == line.bill && l.day.Before(today) }); i >= 0 {
				out[i].later++
				continue
			}
		}
		out = append(out, line)
	}
	return out
}

// ends pays what the app still has to book in earlier months, the lines of this month and then each every month, and says on which day the debt is gone and what interest it
// takes until then. It is zero when a hundred years are not enough.
func (t *pencil) ends(lines []truthLine, today time.Time, each int64) (last time.Time, interest int64) {
	then := t.copied()
	was, owed, _ := t.books(t.paid)
	already := int64(0)
	for _, cost := range was {
		already += cost
	}
	month := time.Time{}
	for _, line := range lines {
		on := line.day
		if on.Before(today) && !t.itself(line.truthDue) {
			on = today
		}
		if early := on.Before(monthStart(today)); !early && month.IsZero() {
			month = monthStart(on)
		} else if !early && !monthStart(on).Equal(month) {
			break
		}
		then.pays(line.truthDue, on, line.left)
		last = line.day
	}
	costs, owed, _ := then.books(then.paid)
	for _, cost := range costs {
		interest += cost
	}
	interest -= already
	if month.IsZero() {
		month = monthStart(today)
	}
	// From here on every month has one payment, so it is a sum of its own.
	for n := 1; owed > 0; n++ {
		if n > 1200 {
			return time.Time{}, 0
		}
		at := month.AddDate(0, n, 0)
		day := dueIn(at.Year(), at.Month(), t.day)
		cost := rounded(owed*t.rateOn(day), 120000)
		interest += cost
		owed += cost - each
		last = day
	}
	return last, interest
}

func (t *pencil) String() string {
	var out strings.Builder
	fmt.Fprintf(&out, "owed %d, asks %d on day %d, card %v, rates %v\n", t.owed, t.least, t.day, t.card, t.rates)
	for i, b := range t.bills {
		fmt.Fprintf(&out, "  bill %d %s: %d %s from %s own %v itself %v\n", i, b.id, b.amount, b.every, b.first.Format(time.DateOnly), b.own, b.itself)
	}
	list := slices.Clone(t.paid)
	slices.SortStableFunc(list, func(a, b truthPaid) int { return a.day.Compare(b.day) })
	for _, p := range list {
		fmt.Fprintf(&out, "  paid %s %d (%d) for %d %s\n", p.day.Format(time.DateOnly), p.arrives, p.counts, p.bill, p.due.Format("01-02"))
	}
	for name, mark := range t.marks {
		fmt.Fprintf(&out, "  dealt %s on %s\n", name, mark.on.Format(time.DateOnly))
	}
	for name, to := range t.moves {
		fmt.Fprintf(&out, "  moved %s to %s\n", name, to.Format(time.DateOnly))
	}
	return out.String()
}
