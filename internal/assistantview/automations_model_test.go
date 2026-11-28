// SPDX-License-Identifier: MIT

package assistantview

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/monthlyreview"
)

func TestBuildAutomationsHeroModel(t *testing.T) {
	t.Run("all off", func(t *testing.T) {
		m := BuildAutomationsHeroModel(0, 0, 0, 0, false)
		if m.HeroTone != "neutral" || m.TitleKey != "auto.heroTitleOff" || m.HasAnyEnabled {
			t.Fatalf("unexpected off model: %+v", m)
		}
	})
	t.Run("active with open findings", func(t *testing.T) {
		m := BuildAutomationsHeroModel(12, 2, 7, 15, true)
		if m.HeroTone != "warn" || m.TitleKey != "auto.heroTitleFindings" || !m.HasTitleArg || m.TitleArg != 7 {
			t.Fatalf("unexpected findings model: %+v", m)
		}
		if m.TotalEnabled != 14 || m.WatchingTone != "positive" || m.FindingsTone != "warn" || m.SpendTone != "accent" {
			t.Fatalf("unexpected pipeline tones: %+v", m)
		}
	})
	t.Run("active and quiet", func(t *testing.T) {
		m := BuildAutomationsHeroModel(10, 0, 0, 4, false)
		if m.HeroTone != "positive" || m.TitleKey != "auto.heroTitleQuiet" || m.FindingsTone != "positive" {
			t.Fatalf("unexpected quiet model: %+v", m)
		}
	})
}

func TestBuildMonthlyReviewSteps(t *testing.T) {
	state := monthlyreview.State{
		Steps: []monthlyreview.Step{
			monthlyreview.StepRecap,
			monthlyreview.StepFindings,
			monthlyreview.StepBudgets,
			monthlyreview.StepGoals,
			monthlyreview.StepClose,
		},
		Index:   2,
		Current: monthlyreview.StepBudgets,
	}
	got := BuildMonthlyReviewSteps(state)
	if len(got) != 5 {
		t.Fatalf("len(steps) = %d, want 5", len(got))
	}
	wantStates := []string{"done", "done", "current", "upcoming", "upcoming"}
	wantKeys := []string{
		"insights1.stepShortRecap",
		"insights1.stepShortFindings",
		"insights1.stepShortBudgets",
		"insights1.stepShortGoals",
		"insights1.stepShortClose",
	}
	for i := range got {
		if got[i].State != wantStates[i] {
			t.Errorf("step %d state = %q, want %q", i, got[i].State, wantStates[i])
		}
		if got[i].LabelKey != wantKeys[i] {
			t.Errorf("step %d labelKey = %q, want %q", i, got[i].LabelKey, wantKeys[i])
		}
	}
}
