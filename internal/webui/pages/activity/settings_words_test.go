// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package activity_test

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/activity"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
)

// "Setting changed", with an Undo beside it, does not say what an Undo would take back.
func TestAChangedSettingSaysWhichOne(t *testing.T) {
	f := kerneltest.New(t)
	plan, set := budgets.New(f.Kernel), settings.NewWithHost(f.Kernel, struct{ settings.Host }{})
	for name, run := range map[string]func() (kernel.Receipt, error){
		"method": func() (kernel.Receipt, error) { return plan.SetMethod(t.Context(), budgets.ZeroBased) },
		"pool":   func() (kernel.Receipt, error) { return plan.SetPoolLeftover(t.Context(), true) },
		"week":   func() (kernel.Receipt, error) { return set.SetWeekStart(t.Context(), settings.WeekMonday) },
		"payday": func() (kernel.Receipt, error) { return set.SetPayday(t.Context(), f.Kernel.Now()) },
	} {
		if _, err := run(); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
	}
	s := open(t, activity.New(f.Kernel), "/activity?show=100")
	for _, text := range []string{"How you budget changed", "Leftover of last month counted differently", "Start of the week changed", "Payday changed"} {
		s.WaitFor(text, has(s, text))
	}
	if !hasNot(s, "Setting changed")() || !hasNot(s, "Setting added")() {
		t.Error(s.Text())
	}
}
