// SPDX-License-Identifier: MIT

package reportview

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/healthscore"
)

func TestBuildHeroSummary(t *testing.T) {
	cases := []struct {
		name     string
		band     healthscore.Band
		score    int
		keptPct  int
		wantTone HeroTone
		wantKey  string
		wantHas  bool
		wantKeep int
	}{
		{"excellent", healthscore.BandExcellent, 92, 46, HeroTonePositive, "rpta.verdictExcellent", true, 46},
		{"good", healthscore.BandGood, 74, 120, HeroTonePositive, "rpta.verdictGood", true, 100},
		{"fair", healthscore.BandFair, 58, 12, HeroToneAttention, "rpta.verdictFair", true, 12},
		{"needs work", healthscore.BandNeedsWork, 42, -15, HeroToneAttention, "rpta.verdictNeedsWork", true, 0},
		{"critical", healthscore.BandCritical, 18, -40, HeroToneDanger, "rpta.verdictCritical", true, 0},
		{"no data", healthscore.BandNoData, 0, 0, HeroToneNeutral, "rpta.verdictNoData", false, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := BuildHeroSummary(healthscore.Result{Band: tc.band, Score: tc.score}, tc.keptPct)
			if got.Tone != tc.wantTone {
				t.Errorf("Tone = %q, want %q", got.Tone, tc.wantTone)
			}
			if got.VerdictKey != tc.wantKey {
				t.Errorf("VerdictKey = %q, want %q", got.VerdictKey, tc.wantKey)
			}
			if got.HasScore != tc.wantHas {
				t.Errorf("HasScore = %v, want %v", got.HasScore, tc.wantHas)
			}
			if got.KeptRateClamped != tc.wantKeep {
				t.Errorf("KeptRateClamped = %d, want %d", got.KeptRateClamped, tc.wantKeep)
			}
		})
	}
}
