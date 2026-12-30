// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package budgets_test

import (
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

// G3: "At most this many periods" must refuse 0 at the field instead of silently saving "no limit".
func TestCarryMaxRefusesZero(t *testing.T) {
	app, api := household(t)
	kerneltest.Seed(t, app.Fixture, kernel.Budgets, domain.Budget{
		ID: "roll", Name: "Roll", CategoryID: "food", OwnerID: budgets.Shared,
		Period: domain.PeriodMonthly, Limit: usd(50000), Rollover: true, RolloverCapPeriods: 3,
	})
	s := open(t, app, api, "/budgets?edit=roll")
	s.WaitFor("edit form", has(s, "At most this many periods"))
	enter(s, "At most this many periods", "0")
	inDrawer(s, "Save changes")
	s.Flush()
	if !strings.Contains(s.Text(), "Enter 1 or more") {
		t.Errorf("expected refusal for 0 carry periods, got:\n%s", s.Text())
	}
	got, err := kernel.Query(t.Context(), app.Kernel, func(r kernel.Reader) (domain.Budget, error) {
		b, _, err := kernel.Get(r, kernel.Budgets, "roll")
		return b, err
	})
	if err != nil {
		t.Fatal(err)
	}
	if got.RolloverCapPeriods != 3 {
		t.Errorf("RolloverCapPeriods changed to %d after typing 0, want 3 unchanged", got.RolloverCapPeriods)
	}
}
