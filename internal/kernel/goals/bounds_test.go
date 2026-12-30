// SPDX-License-Identifier: MIT

package goals

import (
	"errors"
	"math"
	"reflect"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
)

func wantGoalProblem(t *testing.T, name string, f *kerneltest.Fixture, before any, field, code string, err error) {
	t.Helper()
	var invalid *kernel.InvalidError
	if !errors.As(err, &invalid) || len(invalid.Problems) == 0 ||
		invalid.Problems[0].Field != field || invalid.Problems[0].Code != code {
		t.Errorf("%s: got %v, want %s=%s", name, err, field, code)
	}
	if !reflect.DeepEqual(before, f.Store.Dump()) {
		t.Errorf("%s: refused command mutated store", name)
	}
}

// Report R7-squad-2-9: oversized goal amounts must return ProblemTooLarge
// instead of ProblemTarget/ProblemMonthly/ProblemEmpty so the field says the
// amount is too large.
func TestGoalsRefuseAmountsAboveMax(t *testing.T) {
	f, area := household(t)
	over := money.MaxMinor + 1
	quad := int64(5_000_000_000_000_000_000)

	// 1. Add refuses target and monthly exceeding MaxMinor.
	for name, tc := range map[string]struct {
		mutate func(*Draft)
		field  string
		code   string
	}{
		"target over max":    {func(d *Draft) { d.Target = some(over) }, "target", ProblemTooLarge},
		"target quadrillion": {func(d *Draft) { d.Target = some(quad) }, "target", ProblemTooLarge},
		"target MaxInt64":    {func(d *Draft) { d.Target = some(math.MaxInt64) }, "target", ProblemTooLarge},
		"monthly over max":   {func(d *Draft) { d.Monthly = some(over) }, "monthly", ProblemTooLarge},
	} {
		d := draft()
		d.ID = "bad-" + name
		tc.mutate(&d)
		before := f.Store.Dump()
		_, err := area.Add(t.Context(), d)
		wantGoalProblem(t, "Add "+name, f, before, tc.field, tc.code, err)
	}

	// Boundary: target and monthly at MaxMinor are accepted.
	atMax := draft()
	atMax.ID, atMax.Target, atMax.Monthly = "at-max", some(money.MaxMinor), some(money.MaxMinor)
	ok(t, func() error { _, err := area.Add(t.Context(), atMax); return err }())

	// Edit refuses target and monthly over MaxMinor without mutating the store.
	got, err := area.Goal(t.Context(), "at-max")
	ok(t, err)
	for name, tc := range map[string]struct {
		mutate func(*Edit)
		field  string
		code   string
	}{
		"target over max":  {func(e *Edit) { e.Target = some(over) }, "target", ProblemTooLarge},
		"monthly over max": {func(e *Edit) { e.Monthly = some(over) }, "monthly", ProblemTooLarge},
	} {
		edit := Edit{Draft: got.Form.Draft, Stamp: got.Form.Stamp}
		tc.mutate(&edit)
		before := f.Store.Dump()
		_, err := area.Edit(t.Context(), edit)
		wantGoalProblem(t, "Edit "+name, f, before, tc.field, tc.code, err)
	}

	// 2. SetAside refuses amount exceeding MaxMinor, and cumulative loose total exceeding MaxMinor.
	for name, amt := range map[string]int64{
		"over max":    over,
		"quadrillion": quad,
		"MaxInt64":    math.MaxInt64,
	} {
		before := f.Store.Dump()
		_, err := area.SetAside(t.Context(), SetAside{
			ID: "sa-" + name, GoalID: "at-max", Amount: some(amt),
		})
		wantGoalProblem(t, "SetAside "+name, f, before, "amount", ProblemTooLarge, err)
	}

	// SetAside at MaxMinor works once, then adding 1 more overflows MaxMinor and is refused.
	if _, err := area.SetAside(t.Context(), SetAside{ID: "sa-ok", GoalID: "at-max", Amount: some(money.MaxMinor)}); err != nil {
		t.Fatalf("SetAside at MaxMinor: %v", err)
	}
	before := f.Store.Dump()
	_, err = area.SetAside(t.Context(), SetAside{ID: "sa-over", GoalID: "at-max", Amount: some(1)})
	wantGoalProblem(t, "SetAside cumulative > MaxMinor", f, before, "amount", ProblemTooLarge, err)
}

func TestSetPlanRefusesAmountsAboveMax(t *testing.T) {
	f, area := household(t)
	d := draft()
	d.ID = "plan-goal"
	ok(t, func() error { _, err := area.Add(t.Context(), d); return err }())

	over := money.MaxMinor + 1
	quad := int64(5_000_000_000_000_000_000)
	for name, amt := range map[string]int64{
		"over max":    over,
		"quadrillion": quad,
		"MaxInt64":    math.MaxInt64,
	} {
		before := f.Store.Dump()
		_, err := area.SetPlan(t.Context(), "plan-goal", some(amt))
		wantGoalProblem(t, "SetPlan "+name, f, before, "monthly", ProblemTooLarge, err)
	}

	// Boundary: MaxMinor is accepted and persisted, and nil still clears the plan.
	if _, err := area.SetPlan(t.Context(), "plan-goal", some(money.MaxMinor)); err != nil {
		t.Fatalf("SetPlan at MaxMinor: %v", err)
	}
	got, err := area.Goal(t.Context(), "plan-goal")
	ok(t, err)
	if got.Form.Monthly == nil || *got.Form.Monthly != usd(money.MaxMinor) {
		t.Fatalf("SetPlan at MaxMinor saved %v", got.Form.Monthly)
	}
	if _, err := area.SetPlan(t.Context(), "plan-goal", nil); err != nil {
		t.Fatalf("SetPlan nil: %v", err)
	}
}

func TestAccountBackedGoalCommandsRefuseAmountsAboveMax(t *testing.T) {
	f, area := household(t)
	d := draft()
	d.ID, d.Target = "big", some(money.MaxMinor)
	ok(t, func() error { _, err := area.Add(t.Context(), d); return err }())
	// Top up savings to hold exactly MaxMinor (household seeds $5,000 in savings).
	kerneltest.Seed(t, f, kernel.Transactions, domain.Transaction{
		ID: "big-deposit", AccountID: "savings", Date: on(2026, 3, 1), Amount: usd(money.MaxMinor - 500000),
	})

	over := money.MaxMinor + 1
	quad := int64(5_000_000_000_000_000_000)

	// SetAsideAll refuses amounts above MaxMinor without mutating the store.
	for name, amt := range map[string]int64{
		"over max":    over,
		"quadrillion": quad,
		"MaxInt64":    math.MaxInt64,
	} {
		before := f.Store.Dump()
		_, err := area.SetAsideAll(t.Context(), Plan{
			ID:    "plan-" + name,
			Parts: []PlanPart{{GoalID: "big", AccountID: "savings", Amount: usd(amt)}},
		})
		wantGoalProblem(t, "SetAsideAll "+name, f, before, "big", ProblemTooLarge, err)
	}

	// Boundary: SetAsideAll at MaxMinor succeeds, then adding 1 more overflows MaxMinor.
	if _, err := area.SetAsideAll(t.Context(), Plan{
		ID:    "plan-max",
		Parts: []PlanPart{{GoalID: "big", AccountID: "savings", Amount: usd(money.MaxMinor)}},
	}); err != nil {
		t.Fatalf("SetAsideAll at MaxMinor: %v", err)
	}
	kerneltest.Seed(t, f, kernel.Transactions, domain.Transaction{
		ID: "extra-cent", AccountID: "savings", Date: on(2026, 3, 2), Amount: usd(1),
	})
	before := f.Store.Dump()
	_, err := area.SetAside(t.Context(), SetAside{ID: "sa-plus-1", GoalID: "big", AccountID: "savings", Amount: some(1)})
	wantGoalProblem(t, "SetAside account cumulative > MaxMinor", f, before, "amount", ProblemTooLarge, err)

	// TakeOut refuses MaxMinor + 1 and accepts MaxMinor.
	before = f.Store.Dump()
	_, err = area.TakeOut(t.Context(), TakeOut{ID: "to-over", GoalID: "big", AccountID: "savings", Amount: some(over)})
	wantGoalProblem(t, "TakeOut over max", f, before, "amount", ProblemTooLarge, err)
	if _, err := area.TakeOut(t.Context(), TakeOut{ID: "to-max", GoalID: "big", AccountID: "savings", Amount: some(money.MaxMinor)}); err != nil {
		t.Fatalf("TakeOut at MaxMinor: %v", err)
	}

	// Locate refuses MaxMinor + 1 and accepts MaxMinor.
	if _, err := area.SetAside(t.Context(), SetAside{ID: "sa-loose", GoalID: "big", Amount: some(money.MaxMinor)}); err != nil {
		t.Fatalf("SetAside loose at MaxMinor: %v", err)
	}
	before = f.Store.Dump()
	_, err = area.Locate(t.Context(), Locate{ID: "loc-over", GoalID: "big", AccountID: "savings", Amount: some(over)})
	wantGoalProblem(t, "Locate over max", f, before, "amount", ProblemTooLarge, err)
	if _, err := area.Locate(t.Context(), Locate{ID: "loc-max", GoalID: "big", AccountID: "savings", Amount: some(money.MaxMinor)}); err != nil {
		t.Fatalf("Locate at MaxMinor: %v", err)
	}
}
