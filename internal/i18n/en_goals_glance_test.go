// SPDX-License-Identifier: MIT

package i18n

import "testing"

func TestGoalsGlanceKeysRegistered(t *testing.T) {
	required := []string{
		"goalsGlance.eyebrow",
		"goalsGlance.pillOnTrack",
		"goalsGlance.pillWatch",
		"goalsGlance.pillAction",
		"goalsGlance.headAllOnTrack",
		"goalsGlance.headNeedsPlan",
		"goalsGlance.subBreakdown",
		"goalsGlance.subBreakdownUnknown",
		"goalsGlance.subWatchOnlyUnknown",
		"goalsGlance.pulseAria",
		"goalsGlance.pulseAriaUnknown",
		"goalsGlance.pulseUnknown",
		"goalsGlance.kpiOnTrack",
		"goalsGlance.kpiNeedsPlan",
		"goalsGlance.kpiNeedsPlanUnknown",
		"goalsGlance.kpiNeedsPlanSubUnknown",
		"goalsGlance.healthySectionSubUnknown",
		"goalsGlance.kpiOfTarget",
		"goalsGlance.filterAll",
		"goalsGlance.filterNeedsPlan",
		"goalsGlance.filterOnTrack",
		"goalsModal.compareSwap",
		"goalsModal.compareClose",
		"goalsModal.roundupsStatusOn",
		"goalsModal.addQuickStart",
		"goalsModal.addPacePreview",
		"goalsEarmarks.heroTitle",
		"goalsEarmarks.heroExplain",
		"goalsEarmarks.accountsTitle",
		"goalsEarmarks.goalsTitle",
	}
	for _, k := range required {
		if got := english[k]; got == "" {
			t.Errorf("missing English catalog entry %q", k)
		}
	}
}
