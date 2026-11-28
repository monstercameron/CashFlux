// SPDX-License-Identifier: MIT

package budgetview

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestBuildHeroSummary(t *testing.T) {
	makeStatus := func(id string, state budgeting.State) budgeting.Status {
		return budgeting.Status{
			Budget: domain.Budget{ID: id, Name: id, Limit: money.New(10000, "USD")},
			State:  state,
		}
	}

	tests := []struct {
		name           string
		statuses       []budgeting.Status
		spent, plan    int64
		elapsed        int
		wantTone       HeroTone
		wantOver       int
		wantNear       int
		wantOnTrack    int
		wantAttention  int
		wantOverPlan   bool
		wantPctSum     int
		wantOnTrackPct int
	}{
		{
			name:       "empty budgets is neutral",
			statuses:   nil,
			spent:      0,
			plan:       0,
			elapsed:    50,
			wantTone:   HeroToneNeutral,
			wantPctSum: 0,
		},
		{
			name: "all on track is positive",
			statuses: []budgeting.Status{
				makeStatus("a", budgeting.StateOK),
				makeStatus("b", budgeting.StateOK),
			},
			spent:          5000,
			plan:           20000,
			elapsed:        40,
			wantTone:       HeroTonePositive,
			wantOnTrack:    2,
			wantPctSum:     100,
			wantOnTrackPct: 100,
		},
		{
			name: "near limit without over budget is attention",
			statuses: []budgeting.Status{
				makeStatus("a", budgeting.StateOK),
				makeStatus("b", budgeting.StateNear),
			},
			spent:          15000,
			plan:           20000,
			elapsed:        75,
			wantTone:       HeroToneAttention,
			wantNear:       1,
			wantOnTrack:    1,
			wantAttention:  1,
			wantPctSum:     100,
			wantOnTrackPct: 50,
		},
		{
			name: "over budget triggers danger and sums segments to 100",
			statuses: []budgeting.Status{
				makeStatus("a", budgeting.StateOver),
				makeStatus("b", budgeting.StateOver),
				makeStatus("c", budgeting.StateNear),
			},
			spent:          24700,
			plan:           355833,
			elapsed:        90,
			wantTone:       HeroToneDanger,
			wantOver:       2,
			wantNear:       1,
			wantOnTrack:    0,
			wantAttention:  3,
			wantPctSum:     100,
			wantOnTrackPct: 0,
		},
		{
			name: "spent above plan triggers danger even when rows ok",
			statuses: []budgeting.Status{
				makeStatus("a", budgeting.StateOK),
			},
			spent:          25000,
			plan:           20000,
			elapsed:        120,
			wantTone:       HeroToneDanger,
			wantOnTrack:    1,
			wantOverPlan:   true,
			wantPctSum:     100,
			wantOnTrackPct: 100,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := BuildHeroSummary(tc.statuses, tc.spent, tc.plan, tc.elapsed, false, false)
			if got.Tone != tc.wantTone {
				t.Errorf("Tone = %q, want %q", got.Tone, tc.wantTone)
			}
			if got.OverBudget != tc.wantOver || got.NearLimit != tc.wantNear || got.OnTrack != tc.wantOnTrack {
				t.Errorf("counts = over:%d near:%d ok:%d, want over:%d near:%d ok:%d",
					got.OverBudget, got.NearLimit, got.OnTrack, tc.wantOver, tc.wantNear, tc.wantOnTrack)
			}
			if got.NeedsAttention != tc.wantAttention {
				t.Errorf("NeedsAttention = %d, want %d", got.NeedsAttention, tc.wantAttention)
			}
			if got.OverPlan != tc.wantOverPlan {
				t.Errorf("OverPlan = %v, want %v", got.OverPlan, tc.wantOverPlan)
			}
			if sum := got.OnTrackPct + got.NearLimitPct + got.OverBudgetPct; sum != tc.wantPctSum {
				t.Errorf("segment pct sum = %d (%d+%d+%d), want %d", sum, got.OnTrackPct, got.NearLimitPct, got.OverBudgetPct, tc.wantPctSum)
			}
			if got.OnTrackPct != tc.wantOnTrackPct {
				t.Errorf("OnTrackPct = %d, want %d", got.OnTrackPct, tc.wantOnTrackPct)
			}
			if got.ElapsedPct < 0 || got.ElapsedPct > 100 {
				t.Errorf("ElapsedPct = %d out of [0,100]", got.ElapsedPct)
			}
		})
	}
}

func TestMatchesHealthFilter(t *testing.T) {
	over := budgeting.Status{State: budgeting.StateOver}
	near := budgeting.Status{State: budgeting.StateNear}
	ok := budgeting.Status{State: budgeting.StateOK}

	cases := []struct {
		filter string
		st     budgeting.Status
		want   bool
	}{
		{"", over, true},
		{"", near, true},
		{"", ok, true},
		{"needs-attention", over, true},
		{"needs-attention", near, true},
		{"needs-attention", ok, false},
		{"over", over, true},
		{"over", near, false},
		{"over", ok, false},
		{"ontrack", over, false},
		{"ontrack", near, false},
		{"ontrack", ok, true},
		{"unknown-filter", ok, false},
	}
	for _, tc := range cases {
		if got := MatchesHealthFilter(tc.st, tc.filter); got != tc.want {
			t.Errorf("MatchesHealthFilter(%v, %q) = %v, want %v", tc.st.State, tc.filter, got, tc.want)
		}
	}
}
