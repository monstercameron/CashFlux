// SPDX-License-Identifier: MIT

package assistantview

import "github.com/monstercameron/CashFlux/internal/monthlyreview"

// AutomationsHeroModel summarizes the Automations tab hero posture in a
// platform-independent struct so tone, heading, and pipeline states are
// unit-tested on native Go.
type AutomationsHeroModel struct {
	HeroTone       string
	TitleKey       string
	TitleArg       int
	HasTitleArg    bool
	VoiceKey       string
	VoiceArg       int
	HasVoiceArg    bool
	WatchingTone   string
	FindingsTone   string
	SpendTone      string
	TotalEnabled   int
	HasAnyEnabled  bool
	HasOpenFinding bool
}

// BuildAutomationsHeroModel derives the hero and 3-node pipeline presentation
// state from live rule counts, findings counts, and monthly AI spend presence.
func BuildAutomationsHeroModel(freeOn, aiOn, needsYou, watching int, hasAISpend bool) AutomationsHeroModel {
	total := freeOn + aiOn
	m := AutomationsHeroModel{
		TotalEnabled:   total,
		HasAnyEnabled:  total > 0,
		HasOpenFinding: needsYou > 0,
		WatchingTone:   "neutral",
		FindingsTone:   "positive",
		SpendTone:      "neutral",
	}
	if total > 0 {
		m.WatchingTone = "positive"
	}
	if hasAISpend {
		m.SpendTone = "accent"
	}
	switch {
	case total == 0:
		m.HeroTone = "neutral"
		m.TitleKey = "auto.heroTitleOff"
		m.VoiceKey = "smart.heroVoiceOff"
		m.FindingsTone = "neutral"
	case needsYou > 0:
		m.HeroTone = "warn"
		m.TitleKey = "auto.heroTitleFindings"
		m.TitleArg = needsYou
		m.HasTitleArg = true
		m.VoiceKey = "smart.heroVoiceFindings"
		m.VoiceArg = needsYou
		m.HasVoiceArg = true
		m.FindingsTone = "warn"
	default:
		m.HeroTone = "positive"
		m.TitleKey = "auto.heroTitleQuiet"
		m.VoiceKey = "smart.heroVoiceQuiet"
		m.FindingsTone = "positive"
	}
	_ = watching
	return m
}

// ReviewStepDescriptor describes one step for the shared ui.Stepper bar on the
// Insights monthly review card.
type ReviewStepDescriptor struct {
	Key      string
	LabelKey string
	State    string // "done", "current", or "upcoming"
}

// BuildMonthlyReviewSteps maps monthlyreview.State steps into ordered stepper
// items so the user can see all 5 review stages at a glance.
func BuildMonthlyReviewSteps(state monthlyreview.State) []ReviewStepDescriptor {
	out := make([]ReviewStepDescriptor, 0, len(state.Steps))
	for i, step := range state.Steps {
		st := "upcoming"
		switch {
		case i < state.Index:
			st = "done"
		case i == state.Index:
			st = "current"
		}
		out = append(out, ReviewStepDescriptor{
			Key:      string(step),
			LabelKey: reviewStepShortLabelKey(step),
			State:    st,
		})
	}
	return out
}

func reviewStepShortLabelKey(step monthlyreview.Step) string {
	switch step {
	case monthlyreview.StepFindings:
		return "insights1.stepShortFindings"
	case monthlyreview.StepBudgets:
		return "insights1.stepShortBudgets"
	case monthlyreview.StepGoals:
		return "insights1.stepShortGoals"
	case monthlyreview.StepClose:
		return "insights1.stepShortClose"
	default:
		return "insights1.stepShortRecap"
	}
}
