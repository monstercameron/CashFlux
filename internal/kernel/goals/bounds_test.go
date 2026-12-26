// SPDX-License-Identifier: MIT

package goals

import (
	"errors"
	"math"
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestGoalsRefuseAmountsAboveMax(t *testing.T) {
	_, area := household(t)
	over := money.MaxMinor + 1
	quad := int64(5_000_000_000_000_000_000)

	// 1. Add refuses target and monthly exceeding MaxMinor.
	for name, tc := range map[string]struct {
		mutate func(*Draft)
		field  string
		code   string
	}{
		"target over max":    {func(d *Draft) { d.Target = some(over) }, "target", ProblemTarget},
		"target quadrillion": {func(d *Draft) { d.Target = some(quad) }, "target", ProblemTarget},
		"target MaxInt64":    {func(d *Draft) { d.Target = some(math.MaxInt64) }, "target", ProblemTarget},
		"monthly over max":   {func(d *Draft) { d.Monthly = some(over) }, "monthly", ProblemMonthly},
	} {
		d := draft()
		d.ID = "bad-" + name
		tc.mutate(&d)
		_, err := area.Add(t.Context(), d)
		var invalid *kernel.InvalidError
		if !errors.As(err, &invalid) || len(invalid.Problems) == 0 ||
			invalid.Problems[0].Field != tc.field || invalid.Problems[0].Code != tc.code {
			t.Errorf("Add %s: got %v, want %s=%s", name, err, tc.field, tc.code)
		}
	}

	// Boundary: target at MaxMinor is accepted, then Edit refuses target/monthly over MaxMinor.
	atMax := draft()
	atMax.ID, atMax.Target = "at-max", some(money.MaxMinor)
	ok(t, func() error { _, err := area.Add(t.Context(), atMax); return err }())

	got, err := area.Goal(t.Context(), "at-max")
	ok(t, err)
	edit := Edit{Draft: got.Form.Draft, Stamp: got.Form.Stamp}
	edit.Target = some(over)
	if _, err := area.Edit(t.Context(), edit); err == nil {
		t.Fatalf("Edit accepted target over MaxMinor")
	}

	// 2. SetAside refuses amount exceeding MaxMinor, and cumulative loose total exceeding MaxMinor.
	for name, amt := range map[string]int64{
		"over max":    over,
		"quadrillion": quad,
		"MaxInt64":    math.MaxInt64,
	} {
		_, err := area.SetAside(t.Context(), SetAside{
			ID: "sa-" + name, GoalID: "at-max", Amount: some(amt),
		})
		var invalid *kernel.InvalidError
		if !errors.As(err, &invalid) || len(invalid.Problems) == 0 || invalid.Problems[0].Code != ProblemEmpty {
			t.Errorf("SetAside %s: got %v, want %s", name, err, ProblemEmpty)
		}
	}

	// SetAside at MaxMinor works once, then adding 1 more overflows MaxMinor and is refused.
	if _, err := area.SetAside(t.Context(), SetAside{ID: "sa-ok", GoalID: "at-max", Amount: some(money.MaxMinor)}); err != nil {
		t.Fatalf("SetAside at MaxMinor: %v", err)
	}
	if _, err := area.SetAside(t.Context(), SetAside{ID: "sa-over", GoalID: "at-max", Amount: some(1)}); err == nil {
		t.Fatalf("SetAside cumulative > MaxMinor was accepted")
	}

	// 3. TakeOut and Locate also refuse amount exceeding MaxMinor.
	if _, err := area.TakeOut(t.Context(), TakeOut{ID: "to-over", GoalID: "at-max", Amount: some(over)}); err == nil {
		t.Errorf("TakeOut over MaxMinor was accepted")
	}
	if _, err := area.Locate(t.Context(), Locate{ID: "loc-over", GoalID: "at-max", AccountID: "savings", Amount: some(over)}); err == nil {
		t.Errorf("Locate over MaxMinor was accepted")
	}
}
