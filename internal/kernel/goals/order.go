// SPDX-License-Identifier: MIT

package goals

import (
	"context"
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/goalplan"
)

func (s service) Order(ctx context.Context, goalIDs []string) ([]Ordered, error) {
	return ask(ctx, s, func(in look) ([]Ordered, error) {
		was, err := in.finishes(in.Goals)
		if err != nil {
			return nil, err
		}
		var tried []goalplan.Goal
		for _, goal := range inOrder(in.All, goalIDs) {
			if g, ok := in.Goal(goal.ID); ok && g.Active() {
				tried = append(tried, g)
			}
		}
		finish, err := in.finishes(tried)
		if err != nil {
			return nil, err
		}
		var out []Ordered
		for _, g := range tried {
			row := Ordered{GoalID: g.ID, Goal: g.Name, Monthly: g.Part, Finish: finish[g.ID], Was: was[g.ID]}
			row.Changed = !row.Finish.Equal(row.Was)
			if g.Known() {
				row.ToGo = ptr(g.ToGo)
			}
			out = append(out, row)
		}
		return out, nil
	})
}

// finishes returns the first day of the month each active goal is reached in, when what is left in
// a month goes to them in an order. Goals that never are do not appear.
func (in look) finishes(order []goalplan.Goal) (map[string]time.Time, error) {
	ways, err := in.together(order)
	out := make(map[string]time.Time, len(ways))
	for id, way := range ways {
		out[id] = way.month()
	}
	return out, err
}

// together returns the paths of the active goals when what is left in a month goes to them in an
// order. Goals that are never reached do not appear.
func (in look) together(order []goalplan.Goal) (map[string]path, error) {
	var going []goalplan.Goal
	var savers []goalplan.Saver
	for _, g := range order {
		if !g.Active() || !g.Known() || g.Part == nil {
			continue
		}
		saver, err := g.Saver(g.Part.Amount)
		if err != nil {
			return nil, err
		}
		going, savers = append(going, g), append(savers, saver)
	}
	paths, err := goalplan.Paths(savers, in.Sharing(going))
	if err != nil {
		return nil, err
	}
	out := map[string]path{}
	for i, balances := range paths {
		if balances != nil {
			out[going[i].ID] = path{from: dateutil.MonthStart(in.Today), balances: balances, reached: true}
		}
	}
	return out, nil
}
