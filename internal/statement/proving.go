// SPDX-License-Identifier: MIT

package statement

import (
	"slices"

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

// breaks counts the balances beside the lines that do not follow from the one before, in the order of the
// file or the other way round, and says how many there are to compare. Some banks print a balance only once for each day: the lines between two of them count together.
func (r reader) breaks(entries []entry, w ways, views []int64) (fewest, compared int, ok bool) {
	amounts := r.effects(entries, w)
	if amounts == nil {
		return 0, 0, false
	}
	back, backwards := slices.Clone(entries), slices.Clone(amounts)
	slices.Reverse(back)
	slices.Reverse(backwards)
	fewest = -1
	for _, view := range views {
		for _, steps := range [][]Step{balancedSteps(entries, amounts, view), balancedSteps(back, backwards, view)} {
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

// unbroken reports whether every balance beside the lines follows from the one before.
func (r reader) unbroken(entries []entry, w ways) bool {
	views, _ := r.views(entries)
	breaks, _, ok := r.breaks(entries, w, views)
	return ok && breaks == 0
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
// round where the balances are what is owed. A line that does not follow from the one before gets none, and
// neither does the first one, unless the file states a balance before it. It is nil when most of them do
// not follow, or when they do so in both orders and differently.
func (r reader) steps(entries []entry) map[int]int64 {
	var lines []entry
	above, below := false, false
	for _, e := range entries {
		if e.balanced {
			lines = append(lines, e)
			above, below = above || e.balance > 0, below || e.balance < 0
		}
	}
	if len(lines) < 2 || r.Debt && above == below {
		return nil
	}
	owed := r.Debt && above
	forward, missed := r.follow(lines, owed)
	slices.Reverse(lines)
	back, missedBack := r.follow(lines, owed)
	switch {
	case min(missed, missedBack)*2 >= len(lines)-1:
		return nil
	case missed < missedBack:
		return forward
	case missed > missedBack:
		return back
	}
	for number, way := range back {
		if other, ok := forward[number]; ok && other != way {
			return nil
		}
	}
	return forward
}

// follow is steps for lines in the order in which they were booked, and how many do not follow.
func (r reader) follow(lines []entry, owed bool) (out map[int]int64, missed int) {
	out = map[int]int64{}
	for i, e := range lines {
		var before int64
		switch {
		case i > 0:
			before = lines[i-1].balance
		case r.Opening == nil:
			continue
		case owed:
			before = -*r.Opening
		default:
			before = *r.Opening
		}
		change, err := money.Sub(e.balance, before)
		if owed {
			change = -change
		}
		if way, ok := r.stepOf(e, change); err == nil && ok {
			out[e.number] = way
		} else if i > 0 {
			missed++
		}
	}
	return out, missed
}

// stepOf is the direction that a change of the balance gives a line, and false when that is not its amount.
func (r reader) stepOf(e entry, change int64) (int64, bool) {
	fee, ok := r.fee(e.cells)
	if !ok {
		return 0, false
	}
	size := max(e.size, -e.size)
	for _, way := range []int64{1, -1} {
		if amount, err := money.Sub(size*way, fee); err == nil && amount == change {
			return way, true
		}
	}
	return 0, false
}
