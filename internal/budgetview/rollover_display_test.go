// SPDX-License-Identifier: MIT

package budgetview

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestRolloverBreakdownDistinguishesBaseCarryShortfallAndDeficit(t *testing.T) {
	// $50 monthly allocation + $80 prior shortfall -> $30 remaining deficit.
	s := budgeting.Status{
		Budget: domain.Budget{ID: "b1", Name: "Dining", Rollover: true, Limit: money.New(5000, "USD")},
		Base:   money.New(5000, "USD"),
		Limit:  money.New(-3000, "USD"),
		Rollover: budgeting.RolloverView{
			Current: budgeting.RolloverPeriodState{
				CarryIn:      money.New(-8000, "USD"),
				EffectiveCap: money.New(-3000, "USD"),
			},
		},
	}
	got := BuildRolloverBreakdown(s)
	if !got.Active || !got.CarryShortfall || !got.Deficit {
		t.Fatalf("expected active shortfall+deficit breakdown, got %+v", got)
	}
	if got.Base.Amount != 5000 || got.CarryIn.Amount != -8000 || got.Available.Amount != -3000 {
		t.Fatalf("unexpected figures: %+v", got)
	}
	if disp := DisplayLimitForRow(s); disp.Amount != 5000 {
		t.Fatalf("DisplayLimitForRow = %d, want positive base 5000 instead of -3000", disp.Amount)
	}

	// Non-rollover budget has no rollover breakdown and displays its limit directly.
	plain := budgeting.Status{
		Budget: domain.Budget{ID: "b2", Name: "Groceries", Rollover: false, Limit: money.New(30000, "USD")},
		Base:   money.New(30000, "USD"),
		Limit:  money.New(30000, "USD"),
	}
	if b := BuildRolloverBreakdown(plain); b.Active {
		t.Fatalf("non-rollover budget should not have active breakdown: %+v", b)
	}
	if disp := DisplayLimitForRow(plain); disp.Amount != 30000 {
		t.Fatalf("DisplayLimitForRow(plain) = %d, want 30000", disp.Amount)
	}
}

func TestSelectionsChangedDetectsPendingCategoryEdits(t *testing.T) {
	saved := map[string]bool{"c1": true}
	if SelectionsChanged(map[string]bool{"c1": true}, saved) {
		t.Fatal("identical maps should not be dirty")
	}
	if !SelectionsChanged(map[string]bool{"c1": true, "c2": true}, saved) {
		t.Fatal("added category should be dirty")
	}
	if !SelectionsChanged(map[string]bool{"c1": false}, saved) {
		t.Fatal("unchecked category should be dirty")
	}
	if SelectionsChanged(map[string]bool{"c1": true, "c2": false}, saved) {
		t.Fatal("explicit false for unselected key should not be dirty")
	}
}
