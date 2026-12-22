// SPDX-License-Identifier: MIT

package goals

import (
	"context"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel/goals"
)

// exampleSince is the day each goal about money was added.
var exampleSince = map[string]time.Time{
	"laptop": exampleDay(2026, 6, 15), "kitchen": exampleDay(2026, 4, 1), "japan": exampleDay(2026, 8, 3), "insurance": exampleDay(2026, 10, 15), "porto": exampleDay(2026, 9, 1),
	"emergency": exampleDay(2026, 1, 10), "home": exampleDay(2025, 5, 1), "bike": exampleDay(2026, 7, 1), "tires": exampleDay(2026, 9, 1), "washer": exampleDay(2026, 5, 1),
}

// expected is where equal steps would be today, in percent.
func expected(g *exampleGoal) int {
	since := exampleSince[g.ID]
	if since.IsZero() || !g.Day.After(since) {
		return 0
	}
	return int(exampleToday.Sub(since) * 100 / g.Day.Sub(since))
}

// ends is the month a goal is reached in with an amount a month. The kitchen gets no more than what
// is left for it.
func (e *example) ends(g *exampleGoal, monthly int64) time.Time {
	have, known := e.has(g)
	if !known || have >= g.Target.Amount {
		return time.Time{}
	}
	from := exampleToday
	if !g.paused.IsZero() {
		from = g.paused
	}
	if g.ID == "kitchen" {
		monthly = min(monthly, exampleKitchenFree)
	}
	return finishIn(amountOf(g.Target.Amount-have, g.Currency), monthly, from)
}

func (e *example) Trial(ctx context.Context, id string) (goals.Trial, error) {
	e.mu.Lock()
	g, err := e.goal(id)
	out := goals.Trial{GoalID: id}
	if err != nil || g.Measure != goals.Money || g.bill != nil || !e.gets(g) {
		e.mu.Unlock()
		return out, err
	}
	now, _ := e.part(g)
	have, _ := e.has(g)
	amounts := []int64{0, now}
	step := max(max(now, (g.Target.Amount-have)/12)/20/1000*1000, 1000)
	for i := range int64(40) {
		amounts = append(amounts, min((i+1)*step, g.Target.Amount-have))
	}
	slices.Sort(amounts)
	amounts = slices.Compact(amounts)
	out.Now = slices.Index(amounts, now)
	ends := map[string]time.Time{}
	for _, other := range e.goals {
		if monthly, _ := e.part(other); monthly > 0 && e.gets(other) {
			ends[other.ID] = e.ends(other, monthly)
		}
	}
	for _, amount := range amounts {
		stop := goals.Stop{Monthly: *amountOf(amount, g.Currency), Ends: map[string]time.Time{}}
		for other, end := range ends {
			stop.Ends[other] = end
		}
		if stop.Ends[id] = e.ends(g, amount); amount == 0 {
			delete(stop.Ends, id)
		}
		out.Stops = append(out.Stops, stop)
	}
	e.mu.Unlock()
	for i, stop := range out.Stops {
		if out.Stops[i].Outcome, err = e.Outcome(ctx, goals.OutcomeAsk{GoalID: id, Monthly: &stop.Monthly}); err != nil {
			return out, err
		}
	}
	return out, nil
}

// gets reports whether a goal gets money each month.
func (e *example) gets(g *exampleGoal) bool {
	return g.Measure == goals.Money && slices.Contains([]goals.Standing{goals.Late, goals.Behind, goals.NoDay, goals.OnTrack}, e.standing(g))
}
