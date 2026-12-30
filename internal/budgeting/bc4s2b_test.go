// SPDX-License-Identifier: MIT

package budgeting

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestComputeSweepExcludesRolloverStatus(t *testing.T) {
	rollover := Status{
		Budget:    domain.Budget{ID: "rollover", Name: "Rollover", Period: domain.PeriodMonthly, Rollover: true},
		Remaining: money.New(15000, "USD"),
	}
	plan := checkedComputeSweep(t, []Status{rollover}, SweepConfig{Enabled: true, BudgetIDs: []string{"rollover"}}, "USD", nil)
	if plan.Total.Amount != 0 || len(plan.Lines) != 0 {
		t.Fatalf("rollover remainder swept = %+v; want none", plan)
	}
}
