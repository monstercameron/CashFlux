// SPDX-License-Identifier: MIT

package networth

import (
	"cmp"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/balancesheet"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/ledger"
	"github.com/monstercameron/CashFlux/internal/money"
)

// mostMarks is how many points stand out at most.
const mostMarks = 3

// between explains a stretch the way page explains its window.
func (f *facts) between(s Stretch) (Change, error) {
	out := Change{From: dateutil.CalendarDayUTC(s.From), To: dateutil.CalendarDayUTC(s.To)}
	counted := ledger.Convertible(f.accounts, f.rates)
	if out.From.Before(ledger.Begins(counted, f.transactions, f.now)) || !out.From.Before(out.To) || out.To.After(f.today) {
		return Change{}, &kernel.InvalidError{Problems: []kernel.Problem{{Field: "stretch", Code: ProblemStretch}}}
	}
	bridge, listed, _, err := f.compare(out.From, out.To)
	if err != nil {
		return Change{}, err
	}
	out.LastDay = f.lastDay(out.To)
	out.Start, out.End = f.base(bridge.StartMinor), f.base(bridge.EndMinor)
	miss, err := balancesheet.MissingOver(f.accounts, f.transactions, []time.Time{out.From, out.LastDay.AddDate(0, 0, 1)}, f.rates)
	if err != nil {
		return Change{}, err
	}
	out.Missing = miss.Net
	change, err := out.End.Sub(out.Start)
	if err != nil {
		return Change{}, err
	}
	out.Way, out.Steps, out.Movers = wayOf(change), f.steps(bridge), movers(listed)
	return out, nil
}

// marks finds the points that stand out: net worth changed by more than twice as much as it does
// between two points in the middle of the order.
func (f *facts) marks(points []Point) ([]Mark, error) {
	type jump struct {
		to     int
		change money.Money
	}
	var jumps []jump
	for i := 1; i < len(points); i++ {
		change, err := points[i].Net.Sub(points[i-1].Net)
		if err != nil {
			return nil, err
		}
		jumps = append(jumps, jump{i, change})
	}
	if len(jumps) == 0 {
		return nil, nil
	}
	slices.SortStableFunc(jumps, func(a, b jump) int { return cmp.Compare(size(b.change), size(a.change)) })
	usual := size(jumps[len(jumps)/2].change)
	var out []Mark
	for _, jump := range jumps {
		// The comparison is written so that it cannot overflow.
		if by := size(jump.change); len(out) == mostMarks || by <= usual || by-usual <= usual {
			break
		}
		bridge, err := f.bridge(points[jump.to-1].Day, points[jump.to].Day)
		if err != nil {
			return nil, err
		}
		mark := Mark{Day: points[jump.to].Day, Way: wayOf(jump.change)}
		why, err := reason(mark.Way, f.steps(bridge))
		if err != nil {
			return nil, err
		}
		if why != nil {
			mark.Reason = *why
			out = append(out, mark)
		}
	}
	slices.SortFunc(out, func(a, b Mark) int { return a.Day.Compare(b.Day) })
	return out, nil
}
