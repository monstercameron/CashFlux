// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package websync_test

import (
	"context"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
)

// A device with an older app sends a budget of $500 that begins on the 15th. Both devices end up with one that
// begins on the 1st, with the same amount.
func TestAReceivedBudgetBeginsOnTheFirstDayOfAPeriod(t *testing.T) {
	r2WithTimeout(t, 90*time.Second, func(ctx context.Context) {
		devs := reviewCluster(t, ctx, "start", seedReviewHouseholdWithSpare(t))
		a, b := devs[0], devs[1]
		_, err := a.host.Kernel.Do(ctx, kernel.Command{Name: "budgets.add", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
			return kernel.Create(tx, kernel.Budgets, domain.Budget{
				ID: "old", Name: "Old", CategoryID: "c2", Period: domain.PeriodMonthly, Limit: money.New(500_00, "USD"),
				EffectiveFrom: time.Date(2026, time.March, 15, 0, 0, 0, 0, time.UTC), LimitHistory: map[string]int64{"2026-03-15": 500_00},
			})
		}})
		a.must("add a budget as an older app does", err)
		a.sync(ctx)
		b.sync(ctx)
		reviewSettleAll(ctx, a, b)
		assertReviewSame(t, a, b)
		first := time.Date(2026, time.March, 1, 0, 0, 0, 0, time.UTC)
		for name, dev := range map[string]*reviewDevice{"a": a, "b": b} {
			got, err := kernel.Query(ctx, dev.host.Kernel, func(r kernel.Reader) (domain.Budget, error) { return kernel.Require(r, kernel.Budgets, "old") })
			dev.must("read the budget", err)
			if !got.EffectiveFrom.Equal(first) || len(got.LimitHistory) != 1 || got.LimitHistory["2026-03-01"] != 500_00 {
				t.Errorf("device %s: begins on %s with %v, want 1 March with $500", name, got.EffectiveFrom.Format(time.DateOnly), got.LimitHistory)
			}
		}
	})
}
