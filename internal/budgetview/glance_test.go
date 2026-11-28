// SPDX-License-Identifier: MIT

package budgetview

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestBuildGlanceRow(t *testing.T) {
	tests := []struct {
		name          string
		status        budgeting.Status
		paceOver      bool
		paceMarkerPct int
		wantTone      GlanceTone
		wantStatusKey string
		wantWidth     int
		wantOver      bool
		wantDelta     int64
		wantMarker    int
	}{
		{
			name: "on track",
			status: budgeting.Status{
				Budget:    domain.Budget{ID: "b1"},
				Spent:     money.New(12000, "USD"),
				Limit:     money.New(30000, "USD"),
				Remaining: money.New(18000, "USD"),
				Percent:   40,
				State:     budgeting.StateOK,
			},
			paceMarkerPct: 50,
			wantTone:      GlanceToneOnTrack,
			wantStatusKey: "budgetsGlance.statusOnTrack",
			wantWidth:     40,
			wantOver:      false,
			wantDelta:     18000,
			wantMarker:    50,
		},
		{
			name: "fast pace risk",
			status: budgeting.Status{
				Budget:    domain.Budget{ID: "b2"},
				Spent:     money.New(20000, "USD"),
				Limit:     money.New(30000, "USD"),
				Remaining: money.New(10000, "USD"),
				Percent:   67,
				State:     budgeting.StateOK,
			},
			paceOver:      true,
			paceMarkerPct: 30,
			wantTone:      GlanceToneRisk,
			wantStatusKey: "budgetsGlance.statusRisk",
			wantWidth:     67,
			wantOver:      false,
			wantDelta:     10000,
			wantMarker:    30,
		},
		{
			name: "near limit",
			status: budgeting.Status{
				Budget:    domain.Budget{ID: "b3"},
				Spent:     money.New(27000, "USD"),
				Limit:     money.New(30000, "USD"),
				Remaining: money.New(3000, "USD"),
				Percent:   90,
				State:     budgeting.StateNear,
			},
			paceMarkerPct: 100,
			wantTone:      GlanceToneNear,
			wantStatusKey: "budgetsGlance.statusNear",
			wantWidth:     90,
			wantOver:      false,
			wantDelta:     3000,
			wantMarker:    0,
		},
		{
			name: "over budget clamps width to 100",
			status: budgeting.Status{
				Budget:    domain.Budget{ID: "b4"},
				Spent:     money.New(24250, "USD"),
				Limit:     money.New(20520, "USD"),
				Remaining: money.New(-3730, "USD"),
				Percent:   118,
				State:     budgeting.StateOver,
			},
			paceMarkerPct: 80,
			wantTone:      GlanceToneOver,
			wantStatusKey: "budgetsGlance.statusOver",
			wantWidth:     100,
			wantOver:      true,
			wantDelta:     3730,
			wantMarker:    80,
		},
		{
			name: "calculation error",
			status: budgeting.Status{
				Budget: domain.Budget{ID: "b5"},
				Error:  &budgeting.BudgetEvaluationError{},
			},
			wantTone:      GlanceToneRisk,
			wantStatusKey: "bud2.cantCalculate",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := BuildGlanceRow(tc.status, "Groceries", tc.paceOver, tc.paceMarkerPct)
			if got.Tone != tc.wantTone || got.StatusKey != tc.wantStatusKey || got.BarWidth != tc.wantWidth || got.IsOver != tc.wantOver || got.DeltaAmount.Amount != tc.wantDelta || got.PaceMarkerPct != tc.wantMarker {
				t.Fatalf("got=%+v, want tone=%q key=%q width=%d over=%v delta=%d marker=%d",
					got, tc.wantTone, tc.wantStatusKey, tc.wantWidth, tc.wantOver, tc.wantDelta, tc.wantMarker)
			}
			if tc.status.Error != nil && !got.HasError {
				t.Fatal("expected HasError=true")
			}
		})
	}
}
