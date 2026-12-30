// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package budgets_test

import (
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

// Numbers F7: when a rollover budget has no recorded RolloverStart, the drawer says so and
// offers to begin on a day via StartCarryOver.
func TestCarryStartAssumedNotice(t *testing.T) {
	app, api := household(t)
	app.Fixture.Clock.Set(time.Date(2026, time.July, 15, 12, 0, 0, 0, time.UTC))
	kerneltest.Seed(t, app.Fixture, kernel.Budgets, domain.Budget{
		ID: "legacy-food", Name: "Legacy Food", CategoryID: "food", OwnerID: budgets.Shared,
		Period: domain.PeriodMonthly, Limit: usd(60000), Rollover: true,
		EffectiveFrom: time.Date(2026, time.May, 1, 0, 0, 0, 0, time.UTC),
	})
	kerneltest.Seed(t, app.Fixture, kernel.Transactions,
		domain.Transaction{ID: "may-f", Date: time.Date(2026, time.May, 10, 0, 0, 0, 0, time.UTC), CategoryID: "food", AccountID: "checking", Amount: usd(-55000)},
		domain.Transaction{ID: "jun-f", Date: time.Date(2026, time.June, 10, 0, 0, 0, 0, time.UTC), CategoryID: "food", AccountID: "checking", Amount: usd(-56000)},
	)
	s := open(t, app, api, "/budgets?month=2026-07&open=legacy-food")
	s.WaitFor("drawer", has(s, "Legacy Food"))
	want := "Nobody wrote down since when this budget keeps what is left, so only June 2026 counts."
	if !strings.Contains(s.Text(), want) {
		t.Errorf("drawer omitted assumed carry-over start notice (%q):\n%s", want, s.Text())
	}
	if !strings.Contains(s.Text(), "Choose start day") {
		t.Errorf("drawer did not offer to choose a carry-over start day:\n%s", s.Text())
	}
}

func TestCarryStartRecordedHasNoAssumedNotice(t *testing.T) {
	app, api := household(t)
	app.Fixture.Clock.Set(time.Date(2026, time.July, 15, 12, 0, 0, 0, time.UTC))
	kerneltest.Seed(t, app.Fixture, kernel.Budgets, domain.Budget{
		ID: "known-food", Name: "Known Food", CategoryID: "food", OwnerID: budgets.Shared,
		Period: domain.PeriodMonthly, Limit: usd(60000), Rollover: true,
		EffectiveFrom: time.Date(2026, time.May, 1, 0, 0, 0, 0, time.UTC),
		RolloverStart: time.Date(2026, time.May, 1, 0, 0, 0, 0, time.UTC),
	})
	kerneltest.Seed(t, app.Fixture, kernel.Transactions,
		domain.Transaction{ID: "may-f", Date: time.Date(2026, time.May, 10, 0, 0, 0, 0, time.UTC), CategoryID: "food", AccountID: "checking", Amount: usd(-55000)},
		domain.Transaction{ID: "jun-f", Date: time.Date(2026, time.June, 10, 0, 0, 0, 0, time.UTC), CategoryID: "food", AccountID: "checking", Amount: usd(-56000)},
	)
	s := open(t, app, api, "/budgets?month=2026-07&open=known-food")
	s.WaitFor("drawer", has(s, "Known Food"))
	if strings.Contains(s.Text(), "Nobody wrote down since when") {
		t.Errorf("drawer unexpectedly showed assumed carry-over start notice:\n%s", s.Text())
	}
}
