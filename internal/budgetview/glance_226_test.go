// SPDX-License-Identifier: MIT

package budgetview

import (
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestBuildGlanceRowCarriedShortfallAvoids100PercentLabel226(t *testing.T) {
	status := budgeting.Status{
		Budget:    domain.Budget{ID: "b-shop", Name: "Shopping", Rollover: true},
		Limit:     money.New(-187000, "USD"),
		Spent:     money.New(0, "USD"),
		Remaining: money.New(-187000, "USD"),
		Percent:   100,
		State:     budgeting.StateOver,
	}
	row := BuildGlanceRow(status, "Shopping", false, 0)
	if !row.CarriedShortfall {
		t.Fatal("CarriedShortfall = false, want true")
	}
	if row.SpentText != "$0.00" {
		t.Fatalf("SpentText = %q, want $0.00", row.SpentText)
	}
	if !strings.Contains(row.LimitText, "carried") {
		t.Fatalf("LimitText = %q, want 'carried' label", row.LimitText)
	}
	if row.PercentLabel != "Shortfall" {
		t.Fatalf("PercentLabel = %q, want Shortfall", row.PercentLabel)
	}
	if !row.IsOver || row.DeltaAmount.Amount != 187000 {
		t.Fatalf("delta = (over=%v, amt=%d), want (true, 187000)", row.IsOver, row.DeltaAmount.Amount)
	}
}
