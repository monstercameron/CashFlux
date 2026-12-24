// SPDX-License-Identifier: MIT

package healthscore

import (
	"slices"

	"github.com/monstercameron/CashFlux/internal/money"
)

// mostStops is how many places a trial goes through, besides the one where the figure stands.
const mostStops = 12

// Trial is what the score would be if one factor stood elsewhere and all else stayed the same.
type Trial struct {
	Key string
	// Stops start with today and end where the factor has all its points.
	Stops []Stop
	// Good is the place in Stops where the factor begins to be good.
	Good int
}

// Stop is a place where a factor could stand.
type Stop struct {
	// Value is in the unit of Measure.Value, and how many budgets are kept for the budgets.
	Value int
	// Amount is the least that it takes to come there, as in Measure.Short. It is zero for the first
	// stop and for the budgets.
	Amount money.Money
	Result Result
}

// road says which ways a factor can go. Past worst it has no points.
type road struct {
	key               string
	of                func(*Measures) *Measure
	worst, good, full int
	// steps are the distances between stops, the finest first.
	steps []int
	// set puts the figure at a value, and needs is the amount that takes.
	set   func(*Inputs, int)
	needs func(Measures, int) (int64, error)
}

var roads = []road{
	{key: "savings", of: func(m *Measures) *Measure { return &m.Kept }, worst: -1, good: goodKept, full: 20, steps: []int{1, 2},
		set: func(in *Inputs, v int) { in.SavingsRatePct, in.Overspent = v, false },
		needs: func(m Measures, v int) (int64, error) {
			return toReach(m.Left.Amount, int64(v), m.Typical.Income.Amount)
		}},
	{key: "emergency", of: func(m *Measures) *Measure { return &m.Reserve }, worst: 0, good: goodReserve, full: 60, steps: []int{5},
		set: func(in *Inputs, v int) { in.EmergencyMonths = float64(v) / 10 },
		needs: func(m Measures, v int) (int64, error) {
			return toReach(m.Cash.Amount, int64(v)*10, m.Typical.Cost.Amount)
		}},
	{key: "debt", of: func(m *Measures) *Measure { return &m.Payments }, worst: 43, good: goodPayments, full: 15, steps: []int{3},
		set: func(in *Inputs, v int) { in.ObligationRatioPct = v },
		needs: func(m Measures, v int) (int64, error) {
			return toStay(m.Payment.Amount, int64(v), m.Typical.Income.Amount)
		}},
	{key: "utilization", of: func(m *Measures) *Measure { return &m.Cards }, worst: 80, good: goodCards, full: 10, steps: []int{5, 10},
		set:   func(in *Inputs, v int) { in.AggUtilizationPct = v },
		needs: func(m Measures, v int) (int64, error) { return toStay(m.Owed.Amount, int64(v), m.Limits.Amount) }},
	// Whole percents only, so that the amounts are the proved ones.
	{key: "nw-trend", of: func(m *Measures) *Measure { return &m.Worth }, worst: -100, good: goodWorth, full: 100, steps: []int{10, 20},
		set:   func(in *Inputs, v int) { in.NWTrendPct = float64(v) / 10 },
		needs: func(m Measures, v int) (int64, error) { return toReach(m.Net.Amount, int64(100+v/10), m.Before.Amount) }},
}

// Trials returns what one change would do to the score, in the order of the factors. There is no trial
// without a score, for a factor that has all its points, and for one that no amount alone would move,
// such as a part of an income that is not there.
func Trials(m Measures, partial bool) []Trial {
	today := Evaluate(m.Inputs(partial))
	if today.Band == BandNoData {
		return nil
	}
	var out []Trial
	add := func(trial Trial) {
		at := slices.IndexFunc(today.Factors, func(f Factor) bool { return f.Key == trial.Key })
		if factor := today.Factors[at]; factor.Applicable && factor.Score < 100 && len(trial.Stops) > 1 {
			out = append(out, trial)
		}
	}
	for i, r := range roads {
		if i == 3 {
			add(m.budgetTrial(partial, today))
		}
		if trial, err := r.try(m, partial, today); err == nil {
			add(trial)
		}
	}
	return out
}

func (r road) try(m Measures, partial bool, today Result) (Trial, error) {
	measure := *r.of(&m)
	out := Trial{Key: r.key, Stops: []Stop{{Value: measure.Value, Result: today}}}
	if measure.Why != "" || !m.Typical.Income.IsPositive() && (r.key == "savings" || r.key == "debt") {
		return out, nil
	}
	for _, value := range r.values(measure.Value) {
		amount, err := r.needs(m, value)
		if err != nil {
			return out, err
		}
		in := m.Inputs(partial)
		r.set(&in, value)
		if value == r.good && !measure.Met {
			out.Good = len(out.Stops)
		}
		out.Stops = append(out.Stops, Stop{Value: value, Amount: money.New(amount, m.Cash.Currency), Result: Evaluate(in)})
	}
	return out, nil
}

// values lists where the factor could stand, from where it is on.
func (r road) values(from int) []int {
	way := 1
	if r.full < r.worst {
		way = -1
	}
	if (r.worst-from)*way > 0 {
		from = r.worst
	}
	var out []int
	for _, step := range r.steps {
		out = nil
		for value := from + way; (r.full-value)*way >= 0; value += way {
			if value%step == 0 || value == r.good || value == r.full {
				out = append(out, value)
			}
		}
		if len(out) <= mostStops {
			break
		}
	}
	return out
}

// budgetTrial keeps one budget more at each stop, or several when there are many.
func (m Measures) budgetTrial(partial bool, today Result) Trial {
	out := Trial{Key: "budget", Stops: []Stop{{Value: m.Held, Result: today}}}
	if m.Budgets.Why != "" || m.Held == m.Limited {
		return out
	}
	step := (m.Limited - m.Held + mostStops - 1) / mostStops
	for held := m.Held; held < m.Limited; {
		held = min(held+step, m.Limited)
		in := m.Inputs(partial)
		in.BudgetAdherencePct = 100 * held / m.Limited
		out.Stops = append(out.Stops, Stop{Value: held, Result: Evaluate(in)})
	}
	out.Good = len(out.Stops) - 1
	return out
}
