// SPDX-License-Identifier: MIT

package goalplan

import (
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
)

// Ahead returns what each goal still has to find itself in this month and the ones after it, by its id and in
// its currency. Entry 0 is this month. What the bills for a debt bring, and what the goals for the same debt
// that come before it bring, is left out, because that money is counted there: see Own. Every month counts what
// the ones before it brought, so a goal that has its target asks for nothing more. One that is paused starts in
// the month in which the pause ends. Goals that are put away, reached or not known are not in it.
func Ahead(goals []Goal, rates currency.Rates, today time.Time, months int) (map[string][]int64, error) {
	out := make(map[string][]int64, len(goals))
	together := func(g Goal) bool { return g.Active() || g.DebtID != "" && !g.Archived && !g.Reached() }
	going, savers, err := saversOf(goals, rates, together)
	if err != nil {
		return nil, err
	}
	for i, g := range going {
		// This month asks for Needs, also for what goes to a loan on top of a bill that is paid already. Saver has that begin with
		// the next payment, as Debt does, and the months after this one would ask for it again.
		if savers[i].First = 0; g.AsksNow() && g.Needs.IsPositive() {
			savers[i].First = g.Needs.Amount + g.OthersDue.Amount // no more than its part
		}
	}
	asks, err := asked(savers, months)
	if err != nil {
		return nil, err
	}
	for i, g := range going {
		out[g.ID] = asks[i]
	}
	for _, g := range goals {
		if together(g) || g.Archived || !g.Known() || g.Reached() || g.Part == nil {
			continue
		}
		saver, err := g.Saver(g.Takes())
		if err != nil {
			return nil, err
		}
		asks, err := asked([]Saver{saver}, months)
		if err != nil {
			return nil, err
		}
		waits := min(dateutil.MonthsBetween(today, g.StartsOn(today)), months)
		out[g.ID] = append(make([]int64, waits), asks[0][:months-waits]...)
	}
	return out, nil
}

// asked plays savers for some months in which each gets all it wants, as Paths does, and returns that.
func asked(savers []Saver, months int) ([][]int64, error) {
	st, err := newPathState(savers)
	if err != nil {
		return nil, err
	}
	out := make([][]int64, len(savers))
	for month := range months {
		wants, _, err := st.prepare(month)
		if err != nil {
			return nil, err
		}
		for i, want := range wants {
			out[i] = append(out[i], want)
		}
		if _, err := st.apply(wants); err != nil {
			return nil, err
		}
	}
	return out, nil
}
