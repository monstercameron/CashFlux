// SPDX-License-Identifier: MIT

package apphost

import (
	"fmt"
	"maps"
	"math/rand/v2"
	"slices"
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/categories"
	"github.com/monstercameron/CashFlux/internal/kernel/goals"
	"github.com/monstercameron/CashFlux/internal/store"
)

// records are all records of the household but the history, by table and id.
func (u *undoing) records() map[string]string {
	u.t.Helper()
	out := make(map[string]string)
	for _, table := range store.RecordTables() {
		if table == kernel.History.Table() {
			continue
		}
		rows, _, err := u.app.Store().ListRecords(u.ctx, table)
		u.ok(err)
		for _, row := range rows {
			out[table+"/"+row.ID] = string(row.Data)
		}
	}
	return out
}

// anyChange changes one thing in the household.
func (u *undoing) anyChange(random *rand.Rand, i int) kernel.Receipt {
	u.t.Helper()
	name := fmt.Sprint("Name ", i)
	switch random.IntN(6) {
	case 0, 1:
		return u.editBudget([]string{"food", "fun"}[random.IntN(2)], func(d *budgets.Draft) { d.Amount = dollars(int64(100_00 + i)) })
	case 2:
		return u.spend(fmt.Sprint("t", i), "c-food", int64(1_00+i))
	case 3:
		return u.done(u.editCategory("c-fun", func(d *categories.Draft) { d.Name = name }))
	case 4:
		return u.done(u.editAccount("a", func(e *accounts.Edit) { e.Details.Name = name }))
	default:
		if goal, err := u.goal("g", "a"); err == nil {
			return u.done(goal, nil)
		}
		g, err := u.h.Goals.Goal(u.ctx, "g")
		u.ok(err)
		draft := g.Form.Draft
		draft.Name = name
		return u.done(u.h.Goals.Edit(u.ctx, goals.Edit{Draft: draft, Stamp: g.Form.Stamp}))
	}
}

// madeStep is a change with what every record that it wrote was before and after it, "" for none.
type madeStep struct {
	entry   string         // on Activity
	receipt kernel.Receipt // of what was done last with it, for the message
	records map[string][2]string
	undone  bool
}

func (s madeStep) meets(other madeStep) bool {
	return slices.ContainsFunc(slices.Collect(maps.Keys(s.records)), func(key string) bool { _, both := other.records[key]; return both })
}

// Several things are changed several times. All of it is undone, in any order in which nothing later on the same
// records is left, and put back again, and that twice. The whole household is right after every step.
func TestEverythingIsUndoneAndPutBackInAnyOrder(t *testing.T) {
	for seed := range uint64(12) {
		t.Run(fmt.Sprint(seed), func(t *testing.T) {
			t.Parallel()
			random := rand.New(rand.NewPCG(seed, 8))
			u := newUndoing(t)
			u.category("c-fun", "Fun", categories.Spending)
			u.budget("food", "Food", "c-food")
			u.budget("fun", "Fun", "c-fun")
			now := u.records()
			var steps []madeStep
			for i := range 14 {
				receipt := u.anyChange(random, i)
				if !receipt.Changed() {
					continue
				}
				after, wrote := u.records(), make(map[string][2]string)
				for key := range maps.Keys(after) {
					if now[key] != after[key] {
						wrote[key] = [2]string{now[key], after[key]}
					}
				}
				for key := range now {
					if _, left := after[key]; !left {
						wrote[key] = [2]string{now[key], ""}
					}
				}
				steps, now = append(steps, madeStep{entry: receipt.EntryID, receipt: receipt, records: wrote}), after
			}
			for _, back := range []bool{true, false, true, false} {
				for range steps {
					var ready []int
					for i, s := range steps {
						inTheWay := steps[i+1:] // of an undo what came later, and of putting it back what came before
						if !back {
							inTheWay = steps[:i]
						}
						if s.undone != back && !slices.ContainsFunc(inTheWay, func(o madeStep) bool { return o.undone != back && o.meets(s) }) {
							ready = append(ready, i)
						}
					}
					i := ready[random.IntN(len(ready))]
					var receipt kernel.Receipt
					var err error
					if random.IntN(2) == 0 {
						receipt, err = u.h.Kernel.Undo(u.ctx, steps[i].receipt)
					} else {
						plan, planned := u.h.Activity.Plan(u.ctx, steps[i].entry)
						u.ok(planned)
						receipt, err = u.h.Activity.Undo(u.ctx, steps[i].entry, plan.Stamp)
					}
					if err != nil {
						t.Fatalf("change %d (%s), back %v: %v", i, steps[i].receipt.Command, back, err)
					}
					steps[i].receipt = u.done(receipt, nil)
					steps[i].undone = back
					for key, sides := range steps[i].records {
						value := sides[1]
						if back {
							value = sides[0]
						}
						if now[key] = value; value == "" {
							delete(now, key)
						}
					}
					if got := u.records(); !maps.Equal(got, now) {
						maps.DeleteFunc(got, func(key, value string) bool { return now[key] == value })
						t.Fatalf("change %d (%s), back %v: %v is not what it was", i, steps[i].receipt.Command, back, got)
					}
				}
			}
		})
	}
}
