// SPDX-License-Identifier: MIT

package smoothing

import "github.com/monstercameron/CashFlux/internal/money"

// month is what one month asks of the money that is put aside for a bill, in the smallest units. See Month in
// CashFlux.Fund.
type month struct {
	// due is what the bill asks for in this month, and back what was put aside for due days before it that nobody has
	// to pay any more.
	due, back int64
	// next is what it asks for next after this month, and left how many months there are until then, both included.
	next, left int64
	// steady is what a bill that has always been the same would have put aside when the month begins and when it ends.
	// Nil when there is no such figure for next.
	steady *[2]int64
	// stops says that nothing is put aside any more once the month is over, and ahead is what was paid in it or before for
	// due days after it.
	stops bool
	ahead int64
}

// figures is what a month counts for a bill. See Figures in CashFlux.Fund.
type figures struct {
	// aside is what it puts aside, for what it has to pay itself too.
	aside int64
	// freed is what was put aside before and is not needed any more. Below zero it is what was paid in advance and will
	// not be put aside: free less lost in the proof.
	freed int64
}

// step returns what a month counts, and what is put aside when it ends, from what was when it began. What is missing is
// shared evenly over the months left, in whole units, the larger parts first. See step in CashFlux.Fund.
func (m month) step(fund int64) (out figures, left int64, err error) {
	if fund, err = money.Add(fund, m.back); err != nil {
		return out, 0, err
	}
	switch {
	case m.stops:
		out.aside = max(m.due-fund, 0)
		out.freed, err = money.Sub(max(fund-m.due, 0), m.ahead)
		return out, 0, err
	case m.due > 0:
		return figures{aside: max(m.due-fund, 0)}, max(fund-m.due, 0), nil
	case m.steady != nil && m.steady[0] == fund:
		out.aside = m.steady[1] - fund
	default:
		if out.aside, err = CatchUp(m.next, fund, m.left); err != nil {
			return out, 0, err
		}
	}
	left, err = money.Add(fund, out.aside)
	return out, left, err
}

// shareOfDays returns what the days from one to another have of an amount that is spread evenly over so many days, all
// counted from its first one. Days that follow each other add up to the amount. See days in CashFlux.Fund.
func shareOfDays(amount, days, from, to int64) (int64, error) {
	before, err := money.MulDiv(amount, from, days, money.RoundHalfAwayFromZero)
	if err != nil {
		return 0, err
	}
	after, err := money.MulDiv(amount, to, days, money.RoundHalfAwayFromZero)
	if err != nil {
		return 0, err
	}
	return money.Sub(after, before)
}
