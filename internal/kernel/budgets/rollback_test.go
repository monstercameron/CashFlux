// SPDX-License-Identifier: MIT

package budgets_test

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
)

// Changing how the household budgets writes the setting and every budget that starts to carry over. All of
// it happens or none, and taking it back leaves nothing behind, from any method to any other.
func TestEveryChangeOfMethodRollsBack(t *testing.T) {
	methods := []budgets.Method{budgets.Simple, budgets.ZeroBased, budgets.Envelope, budgets.Flex}
	for _, from := range methods {
		for _, to := range methods {
			if from == to {
				continue
			}
			t.Run(string(from)+" to "+string(to), func(t *testing.T) {
				f, api := small(t, limit("food", 10000), limit("fun", 5000))
				if _, err := api.SetMethod(t.Context(), from); err != nil {
					t.Fatal(err)
				}
				rollsBack(t, f.Store.Dump, f.Store.FailCommits, f.Undo, func() (kernel.Receipt, error) { return api.SetMethod(t.Context(), to) })
			})
		}
	}
}

// A plan that gives the rest away changes many budgets and adds one. It is one change all the same.
func TestAPlanThatGivesTheRestAwayRollsBack(t *testing.T) {
	f, api := planned(t)
	plan := propose(t, api, budgets.PlanAsk{Day: date(time.April, 1), Start: budgets.StartUsual, RestID: "pets"}).Plan
	if len(plan.New) == 0 || len(plan.Changes) == 0 {
		t.Fatalf("the plan has to change budgets and add one: %+v", plan)
	}
	rollsBack(t, f.Store.Dump, f.Store.FailCommits, f.Undo, func() (kernel.Receipt, error) { return api.SavePlan(t.Context(), plan) })
}

// rollsBack checks that a change leaves nothing when it cannot be saved, and nothing when it is undone.
func rollsBack[S any](t *testing.T, dump func() S, fail func(error), undo func(context.Context, kernel.Receipt) (kernel.Receipt, error), change func() (kernel.Receipt, error)) {
	t.Helper()
	before := dump()
	fail(errors.New("disk full"))
	if _, err := change(); err == nil || !reflect.DeepEqual(before, dump()) {
		t.Fatalf("a change that was not saved left something behind (%v)", err)
	}
	fail(nil)
	receipt, err := change()
	if err != nil || !receipt.Changed() {
		t.Fatalf("nothing changed: %v", err)
	}
	if _, err := undo(t.Context(), receipt); err != nil || !reflect.DeepEqual(before, dump()) {
		t.Errorf("undoing it left something behind (%v)", err)
	}
}
