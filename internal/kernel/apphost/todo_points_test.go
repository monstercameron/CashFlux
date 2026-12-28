// SPDX-License-Identifier: MIT

package apphost

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/accountedit"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/activity"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/goals"
	"github.com/monstercameron/CashFlux/internal/kernel/tasks"
)

// Somebody adds a record, then a to-do about it, and takes the record back in Activity. The plan says that the to-do goes
// too, and nothing points at a record that is gone. Taking that back brings both again.
func TestTakingARecordBackTakesTheToDoAboutItAlong(t *testing.T) {
	limit := dollars(100_00)
	for kind, add := range map[tasks.LinkKind]func(e *books) (kernel.Receipt, error){
		tasks.ToAccount: func(e *books) (kernel.Receipt, error) {
			return e.h.Accounts.Add(e.ctx, accounts.Draft{ID: "rec", Details: accountedit.Details{Name: "Savings", Type: domain.TypeSavings, Currency: "USD", OwnerID: domain.GroupOwnerID}})
		},
		tasks.ToBudget: func(e *books) (kernel.Receipt, error) {
			added, err := e.h.Budgets.Add(e.ctx, budgets.Draft{ID: "rec", Name: "Food", OwnerID: domain.GroupOwnerID, CategoryIDs: []string{"c-food"}, Period: budgets.Monthly, Amount: limit, Day: e.day(15)})
			return added.Receipt, err
		},
		tasks.ToGoal: func(e *books) (kernel.Receipt, error) {
			return e.h.Goals.Add(e.ctx, goals.Draft{ID: "rec", Name: "Trip", OwnerID: domain.GroupOwnerID, Measure: goals.Money, Currency: "USD", Target: &limit})
		},
		tasks.ToTransaction: func(e *books) (kernel.Receipt, error) {
			return e.add("rec", "a", "c-food", limit, false, e.day(14))
		},
	} {
		t.Run(string(kind), func(t *testing.T) {
			e := newBooks(t)
			e.account("a", "Checking", domain.TypeChecking, "USD", 500_00)
			added, err := add(e)
			e.ok(err)
			_, err = e.h.Tasks.Add(e.ctx, tasks.Draft{ID: "k", Fields: tasks.Fields{Title: "Do", LinkKind: kind, LinkID: "rec"}})
			e.ok(err)
			if _, err := e.h.Kernel.Undo(e.ctx, added); err == nil {
				t.Error("the Undo of the message leaves a to-do that points at nothing")
			}
			plan, err := e.h.Activity.Plan(e.ctx, added.EntryID)
			e.ok(err)
			if plan.Blocked != activity.NotBlocked || len(plan.Also) != 1 {
				t.Fatalf("the plan is blocked by %q and names %d other changes, want the to-do", plan.Blocked, len(plan.Also))
			}
			back, err := e.h.Activity.Undo(e.ctx, added.EntryID, plan.Stamp)
			e.ok(err)
			if left := e.app.Tasks(); len(left) != 0 {
				t.Errorf("there is still %+v", left)
			}
			_, err = e.h.Kernel.Undo(e.ctx, back)
			e.ok(err)
			if again := e.app.Tasks(); len(again) != 1 || again[0].RelatedID != "rec" {
				t.Errorf("after putting it back there is %+v", again)
			}
		})
	}
}
