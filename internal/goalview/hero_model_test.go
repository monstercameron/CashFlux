// SPDX-License-Identifier: MIT

package goalview

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/goals"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestBuildHeroSummaryTonesAndCounts(t *testing.T) {
	mkGoal := func(id string) domain.Goal {
		return domain.Goal{ID: id, Name: id, TargetAmount: money.New(100000, "USD")}
	}

	tests := []struct {
		name         string
		view         View
		wantTone     HeroTone
		wantOpen     int
		wantOnTrack  int
		wantWatch    int
		wantRisk     int
		wantReached  int
		wantHeadKey  string
		wantPctTotal int
	}{
		{
			name:         "empty goals",
			view:         View{Base: "USD"},
			wantTone:     HeroToneNeutral,
			wantHeadKey:  "goalsGlance.headEmpty",
			wantPctTotal: 0,
		},
		{
			name: "only achieved goals",
			view: View{
				Base:     "USD",
				Achieved: []domain.Goal{mkGoal("a1"), mkGoal("a2")},
			},
			wantTone:     HeroTonePositive,
			wantReached:  2,
			wantHeadKey:  "goalsGlance.headAllReached",
			wantPctTotal: 0,
		},
		{
			name: "all open on track",
			view: View{
				Base:   "USD",
				Active: []domain.Goal{mkGoal("g1"), mkGoal("g2")},
				Health: map[string]Pace{
					"g1": {Health: goals.HealthOnTrack, RequiredMinor: 20000, FairMinor: 50000, SurplusMinor: 100000},
					"g2": {Health: goals.HealthOnTrack, RequiredMinor: 30000, FairMinor: 50000, SurplusMinor: 100000},
				},
			},
			wantTone:     HeroTonePositive,
			wantOpen:     2,
			wantOnTrack:  2,
			wantHeadKey:  "goalsGlance.headAllOnTrack",
			wantPctTotal: 100,
		},
		{
			name: "one on track and one without an exchange rate",
			view: View{
				Base:   "USD",
				Active: []domain.Goal{mkGoal("g1"), mkGoal("g2")},
				Rows:   map[string]RowModel{"g2": {Evaluation: goals.Evaluation{Err: currency.ErrUnknownRate}}},
				Health: map[string]Pace{"g1": {Health: goals.HealthOnTrack, RequiredMinor: 20000, FairMinor: 50000, SurplusMinor: 100000}},
			},
			wantTone:     HeroToneAttention,
			wantOpen:     2,
			wantOnTrack:  1,
			wantHeadKey:  "goalsGlance.headUnknown",
			wantPctTotal: 100,
		},
		{
			name: "only one without an exchange rate",
			view: View{
				Base:   "USD",
				Active: []domain.Goal{mkGoal("g2")},
				Rows:   map[string]RowModel{"g2": {Evaluation: goals.Evaluation{Err: currency.ErrUnknownRate}}},
			},
			wantTone:    HeroToneAttention,
			wantOpen:    1,
			wantHeadKey: "goalsGlance.headUnknown",
		},
		{
			name: "watch only triggers attention",
			view: View{
				Base:   "USD",
				Active: []domain.Goal{mkGoal("g1"), mkGoal("g2")},
				Health: map[string]Pace{
					"g1": {Health: goals.HealthOnTrack, RequiredMinor: 20000, FairMinor: 50000, SurplusMinor: 100000},
					"g2": {Health: goals.HealthWatch, RequiredMinor: 60000, FairMinor: 50000, SurplusMinor: 100000},
				},
			},
			wantTone:     HeroToneAttention,
			wantOpen:     2,
			wantOnTrack:  1,
			wantWatch:    1,
			wantHeadKey:  "goalsGlance.headOneNeedsPlan",
			wantPctTotal: 100,
		},
		{
			name: "far behind or missed triggers danger",
			view: View{
				Base:   "USD",
				Missed: []domain.Goal{mkGoal("m1")},
				Active: []domain.Goal{mkGoal("g1"), mkGoal("g2")},
				Fund:   []domain.Goal{mkGoal("f1")},
				Health: map[string]Pace{
					"g1": {Health: goals.HealthOnTrack, RequiredMinor: 20000, FairMinor: 50000, SurplusMinor: 100000},
					"g2": {Health: goals.HealthWatch, RequiredMinor: 60000, FairMinor: 50000, SurplusMinor: 100000},
					"f1": {Health: goals.HealthAtRisk, RequiredMinor: 200000, FairMinor: 50000, SurplusMinor: 100000},
				},
				TargetTotal: money.New(400000, "USD"),
				FundedTotal: money.New(100000, "USD"),
			},
			wantTone:     HeroToneDanger,
			wantOpen:     4,
			wantOnTrack:  1,
			wantWatch:    1,
			wantRisk:     2,
			wantHeadKey:  "goalsGlance.headNeedsPlan",
			wantPctTotal: 100,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := BuildHeroSummary(tc.view)
			if got.Tone != tc.wantTone {
				t.Fatalf("Tone = %q, want %q", got.Tone, tc.wantTone)
			}
			if got.TotalOpen != tc.wantOpen || got.OnTrackCount != tc.wantOnTrack || got.WatchCount != tc.wantWatch || got.RiskCount != tc.wantRisk || got.ReachedCount != tc.wantReached {
				t.Fatalf("counts = (open=%d onTrack=%d watch=%d risk=%d reached=%d), want (%d,%d,%d,%d,%d)",
					got.TotalOpen, got.OnTrackCount, got.WatchCount, got.RiskCount, got.ReachedCount,
					tc.wantOpen, tc.wantOnTrack, tc.wantWatch, tc.wantRisk, tc.wantReached)
			}
			if got.HeadlineKey != tc.wantHeadKey {
				t.Fatalf("HeadlineKey = %q, want %q", got.HeadlineKey, tc.wantHeadKey)
			}
			if sum := got.OnTrackPct + got.WatchPct + got.RiskPct; sum != tc.wantPctTotal {
				t.Fatalf("segment sum = %d (%d+%d+%d), want %d", sum, got.OnTrackPct, got.WatchPct, got.RiskPct, tc.wantPctTotal)
			}
		})
	}
}

func TestMatchesHealthFilter(t *testing.T) {
	if !MatchesHealthFilter(FilterAll, true, goals.HealthAtRisk) {
		t.Fatal("FilterAll should match every goal")
	}
	if !MatchesHealthFilter(FilterNeedsPlan, false, goals.HealthWatch) || MatchesHealthFilter(FilterNeedsPlan, false, goals.HealthOnTrack) {
		t.Fatal("FilterNeedsPlan mismatch")
	}
	if !MatchesHealthFilter(FilterOnTrack, false, goals.HealthOnTrack) || MatchesHealthFilter(FilterOnTrack, true, goals.HealthOnTrack) {
		t.Fatal("FilterOnTrack mismatch")
	}
	if NormalizeHealthFilter("unknown") != FilterAll {
		t.Fatal("unknown filter must normalize to FilterAll")
	}
}
