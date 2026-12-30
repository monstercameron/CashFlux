// SPDX-License-Identifier: MIT

package statement

import (
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/money"
)

// fitting returns the ways to read the lines that agree with the balances of the file: with those beside
// the lines, and with the first and the last one that it states. It is empty when there are none, or when
// they agree with no way. views are the ways to see the balances: 1 is what the account holds, and -1 what is owed.
func (r reader) fitting(entries []entry, options []ways, views []int64) []ways {
	fewest, steps := -1, 0
	var fits []ways
	for _, w := range options {
		breaks, n, ok := r.breaks(entries, w, views)
		if !ok {
			continue
		}
		if steps = n; fewest < 0 || breaks < fewest {
			fits, fewest = nil, breaks
		}
		if breaks == fewest {
			fits = append(fits, w)
		}
	}
	// A payment that is not in the file breaks a balance or two. More than that, and it proves nothing.
	if fewest < 0 || fewest*2 >= steps {
		fits = nil
	}
	if r.Opening == nil || r.Closing == nil {
		return fits
	}
	from := fits
	if len(from) == 0 {
		from = options
	}
	var agree []ways
	for _, w := range from {
		amounts := r.effects(entries, w)
		if off, err := Off(*r.Opening, *r.Closing, amounts); amounts != nil && err == nil && off == 0 {
			agree = append(agree, w)
		}
	}
	if len(agree) > 0 {
		return agree
	}
	return fits
}

// breaks counts the balances beside the lines that do not follow from the one before, in the order in which they
// were booked, and says how many there are to compare. Some banks print a balance only once for each day: the lines
// between two of them count together.
func (r reader) breaks(entries []entry, w ways, views []int64) (fewest, compared int, ok bool) {
	amounts := r.effects(entries, w)
	if amounts == nil {
		return 0, 0, false
	}
	back, backwards := slices.Clone(entries), slices.Clone(amounts)
	slices.Reverse(back)
	slices.Reverse(backwards)
	order := listedBy(entries)
	fewest = -1
	for _, view := range views {
		var each [][]Step
		if order != newestFirst {
			each = append(each, balancedSteps(entries, amounts, view))
		}
		if order != oldestFirst {
			each = append(each, balancedSteps(back, backwards, view))
		}
		for _, steps := range each {
			if len(steps) < 2 {
				return 0, 0, false
			}
			compared = len(steps) - 1
			if _, n := Breaks(steps); fewest < 0 || n < fewest {
				fewest = n
			}
		}
	}
	return fewest, compared, true
}

// listOrder is how a file has its lines.
type listOrder int

const (
	anyOrder listOrder = iota // its days do not say
	oldestFirst
	newestFirst
)

// listedBy is the order that the days of the lines show.
func listedBy(entries []entry) listOrder {
	up, down := false, false
	var before time.Time
	for _, e := range entries {
		if e.day.IsZero() {
			continue
		}
		if !before.IsZero() {
			up, down = up || e.day.After(before), down || e.day.Before(before)
		}
		before = e.day
	}
	switch {
	case up && !down:
		return oldestFirst
	case down && !up:
		return newestFirst
	}
	return anyOrder
}

// views are the ways in which the balances of the account can be meant. Those of a debt may be what the account
// holds, below zero, or what is owed, above zero. likely is the one that makes it a debt all the time, or 0.
func (r reader) views(entries []entry) (views []int64, likely int64) {
	if !r.Debt {
		return []int64{1}, 0
	}
	above, below := false, false
	for _, e := range entries {
		above, below = above || e.balanced && e.balance > 0, below || e.balanced && e.balance < 0
	}
	switch {
	case above && !below:
		likely = -1
	case below && !above:
		likely = 1
	}
	return []int64{1, -1}, likely
}

// balancedSteps are the balances beside entries, each with what moved since the one before. way is -1 where the
// balances are what is owed: the lines go the other way then. Sums that are too large give nothing.
func balancedSteps(entries []entry, amounts []int64, way int64) []Step {
	var out []Step
	moved := int64(0)
	for i, e := range entries {
		var err error
		if moved, err = money.Add(moved, amounts[i]*way); err != nil {
			return nil
		}
		if e.balanced {
			out = append(out, Step{Amount: moved, Balance: e.balance})
			moved = 0
		}
	}
	return out
}

// steps gives lines their direction by the balances beside them: up is in and down is out, and the other way
// round where the balances are what is owed. Lines that share a balance get one when they all went the same way.
// A line that does not follow from the one before gets none, and neither does the first one that was booked,
// unless the file states a balance before it. When the days do not say which line that is, the order that fits
// better counts, and when both fit, only what they agree on. It is nil when most lines do not follow, or
// when nothing is left. noFee says that the amounts hold their fees already.
func (r reader) steps(entries []entry, noFee bool) map[int]int64 {
	balanced, above, below := 0, false, false
	for _, e := range entries {
		if e.balanced {
			balanced++
			above, below = above || e.balance > 0, below || e.balance < 0
		}
	}
	if balanced < 2 || r.Debt && above == below {
		return nil
	}
	owed := r.Debt && above
	back := slices.Clone(entries)
	slices.Reverse(back)
	forward, missed := r.follow(entries, owed, noFee)
	backward, missedBack := r.follow(back, owed, noFee)
	switch listedBy(entries) {
	case oldestFirst:
		missedBack = balanced
	case newestFirst:
		missed = balanced
	}
	switch {
	case min(missed, missedBack)*2 >= balanced-1:
		return nil
	case missed < missedBack:
		return forward
	case missed > missedBack:
		return backward
	}
	return common(forward, backward)
}

// common is what two readings of a file agree on. It is nil when they contradict each other or share nothing.
func common(a, b map[int]int64) map[int]int64 {
	out := map[int]int64{}
	for number, way := range a {
		other, ok := b[number]
		if ok && other != way {
			return nil
		}
		if ok {
			out[number] = way
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// follow is steps for lines in the order in which they were booked, and how many balances do not follow.
func (r reader) follow(entries []entry, owed, noFee bool) (out map[int]int64, missed int) {
	out = map[int]int64{}
	first, before := true, int64(0)
	if r.Opening != nil {
		if before = *r.Opening; owed {
			before = -before
		}
	}
	start := 0
	for i, e := range entries {
		if !e.balanced {
			continue
		}
		if !first || r.Opening != nil {
			change, err := money.Sub(e.balance, before)
			if owed {
				change = -change
			}
			if way, ok := r.stepOf(entries[start:i+1], change, noFee); err == nil && ok {
				for _, moved := range entries[start : i+1] {
					out[moved.number] = way
				}
			} else if !first {
				missed++
			}
		}
		first, before, start = false, e.balance, i+1
	}
	return out, missed
}

// stepOf is the direction that a change of the balance gives the lines before it, and false when they did not
// all go one way.
func (r reader) stepOf(lines []entry, change int64, noFee bool) (int64, bool) {
	for _, way := range []int64{1, -1} {
		sum, err := int64(0), error(nil)
		for _, e := range lines {
			fee, ok := r.fee(e.cells)
			if !ok {
				return 0, false
			}
			if noFee {
				fee = 0
			}
			var amount int64
			if amount, err = money.Sub(max(e.size, -e.size)*way, fee); err != nil {
				break
			}
			if sum, err = money.Add(sum, amount); err != nil {
				break
			}
		}
		if err == nil && sum == change {
			return way, true
		}
	}
	return 0, false
}
