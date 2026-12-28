// SPDX-License-Identifier: MIT

package apphost

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"testing"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/activity"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
)

func (u *undoing) editBudget(id string, change func(*budgets.Draft)) kernel.Receipt {
	u.t.Helper()
	f, err := u.h.Budgets.Form(u.ctx, id, u.now)
	u.ok(err)
	change(&f.Draft)
	return u.done(u.h.Budgets.Edit(u.ctx, budgets.Edit{Draft: f.Draft, Stamp: f.Stamp}))
}

func (u *undoing) weekly(id, name string) {
	u.t.Helper()
	added, err := u.h.Budgets.Add(u.ctx, budgets.Draft{ID: id, Name: name, OwnerID: budgets.Shared, CategoryIDs: []string{"c-food"}, Period: budgets.Weekly, Amount: dollars(70_00), Day: aprilDay(1)})
	u.done(added.Receipt, err)
}

func every(p budgets.Period) func(*budgets.Draft) { return func(d *budgets.Draft) { d.Period = p } }

// Another rhythm may make two budgets for the same spending. Whatever happens then, each change can be undone.
func TestTwoBudgetsForOneThingStandInNoWay(t *testing.T) {
	note := func(text string) func(*budgets.Draft) { return func(d *budgets.Draft) { d.Note = text } }
	for _, test := range []struct {
		name string
		do   func(u *undoing) []kernel.Receipt // undone one after the other
	}{
		{"right away", func(u *undoing) []kernel.Receipt {
			return []kernel.Receipt{u.editBudget("week", every(budgets.Monthly))}
		}},
		{"after the other one went and something else changed", func(u *undoing) []kernel.Receipt {
			second := u.editBudget("week", every(budgets.Monthly))
			gone := u.removeBudget("month")
			u.editBudget("week", note("for all of us"))
			return []kernel.Receipt{gone, second}
		}},
		{"after the other one got the rhythm of this one", func(u *undoing) []kernel.Receipt {
			first := u.editBudget("month", every(budgets.Yearly))
			second := u.editBudget("week", every(budgets.Monthly))
			return []kernel.Receipt{first, second}
		}},
		{"after a new one took its place", func(u *undoing) []kernel.Receipt {
			first := u.editBudget("month", every(budgets.Yearly))
			return []kernel.Receipt{first, u.budget("new", "New", "c-food")}
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			u := newUndoing(t)
			u.budget("month", "Month", "c-food")
			u.weekly("week", "Week")
			for i, receipt := range test.do(u) {
				if got := u.undo(receipt.EntryID); got != "" {
					t.Errorf("Undo %d is refused for %q", i+1, got)
				}
			}
		})
	}
}

// Two budgets for the same spending get another rhythm, a note, go and come back in any order. No rule ever stands
// in the way of an Undo, because no form would have refused any of it.
func TestNoRhythmBlocksAnUndo(t *testing.T) {
	rhythms := []budgets.Period{budgets.Weekly, budgets.Monthly, budgets.Yearly}
	undone, twins := 0, 0
	for seed := range uint64(12) {
		u, random := newUndoing(t), rand.New(rand.NewPCG(seed, 11))
		u.budget("month", "Month", "c-food")
		u.weekly("week", "Week")
		there := map[string]bool{"month": true, "week": true}
		var receipts []kernel.Receipt
		for step := range 14 {
			id := []string{"month", "week"}[random.IntN(2)]
			switch action := random.IntN(5); {
			case len(receipts) > 0 && (action == 0 || !there[id]):
				receipt := receipts[random.IntN(len(receipts))]
				plan, err := u.h.Activity.Plan(u.ctx, receipt.EntryID)
				u.ok(err)
				if plan.Blocked == activity.BreaksRule {
					t.Fatalf("seed %d, step %d: Undo is refused for %+v", seed, step, plan.Broken)
				}
				if plan.Blocked == activity.NotBlocked {
					u.undo(receipt.EntryID)
					undone++
				}
			case action == 1:
				receipts = append(receipts, u.removeBudget(id))
			case action == 2:
				receipts = append(receipts, u.editBudget(id, func(d *budgets.Draft) { d.Note = fmt.Sprint("step ", step) }))
			default:
				receipts = append(receipts, u.editBudget(id, every(rhythms[random.IntN(3)])))
			}
			receipts = slices.DeleteFunc(receipts, func(r kernel.Receipt) bool { return r.EntryID == "" }) // Nothing changed.
			stored, err := kernel.Query(u.ctx, u.h.Kernel, func(r kernel.Reader) ([]domain.Budget, error) { return kernel.List(r, kernel.Budgets) })
			u.ok(err)
			there = map[string]bool{}
			for _, b := range stored {
				there[b.ID] = true
			}
			if len(stored) == 2 && budgeting.SameScope(stored[0], stored[1]) {
				twins++
			}
		}
	}
	if undone < 20 || twins < 20 {
		t.Errorf("only %d times undone and %d times two of a kind", undone, twins)
	}
}
