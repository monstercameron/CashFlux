// SPDX-License-Identifier: MIT

package i18n

import "testing"

func TestBudgetsGlanceKeysRegistered(t *testing.T) {
	required := []string{
		"budgetsGlance.eyebrow",
		"budgetsGlance.pillOnTrack",
		"budgetsGlance.pillAttention",
		"budgetsGlance.pillOver",
		"budgetsGlance.pulseAria",
		"budgetsGlance.kpiLeft",
		"budgetsGlance.kpiSpent",
		"budgetsGlance.kpiPlan",
		"budgetsGlance.kpiAttention",
		"budgetsGlance.filterAll",
		"budgetsGlance.filterAttention",
		"budgetsGlance.filterOver",
		"budgetsGlance.filterOnTrack",
		"budgetsGlance.filterEmpty",
		"budgetsGlance.filterReset",
		"budgetsGlance.glanceToggle",
		"budgetsGlance.glanceColBudget",
		"budgetsGlance.glanceColSpend",
		"budgetsGlance.glanceColBar",
		"budgetsGlance.glanceColDelta",
		"budgetsGlance.glanceColStatus",
		"budgetsGlance.statusOver",
		"budgetsGlance.statusNear",
		"budgetsGlance.statusRisk",
		"budgetsGlance.statusOnTrack",
		"budgetsGlance.recKpiTotal",
		"budgetsGlance.recKpiCovered",
		"budgetsGlance.recKpiUnbudgeted",
		"budgetsGlance.annKpiPlan",
		"budgetsGlance.annKpiSpent",
		"budgetsGlance.annKpiOver",
	}
	for _, k := range required {
		if got := english[k]; got == "" {
			t.Errorf("missing English catalog entry %q", k)
		}
	}
}
