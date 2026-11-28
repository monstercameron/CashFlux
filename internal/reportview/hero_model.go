// SPDX-License-Identifier: MIT

package reportview

import "github.com/monstercameron/CashFlux/internal/healthscore"

// HeroTone names the semantic accent of the Reports hub hero card.
type HeroTone string

const (
	HeroTonePositive  HeroTone = "positive"
	HeroToneAttention HeroTone = "attention"
	HeroToneDanger    HeroTone = "danger"
	HeroToneNeutral   HeroTone = "neutral"
)

// HeroSummary captures the deterministic visual posture of the Reports masthead
// hero card, keeping tone & progress math out of view code.
type HeroSummary struct {
	Tone            HeroTone
	VerdictKey      string
	HasScore        bool
	Score           int
	Band            string
	KeptRateClamped int
}

// BuildHeroSummary maps a health evaluation and period savings rate into the
// Reports hero card's tone, verdict i18n key, and clamped savings-rate bar.
func BuildHeroSummary(h healthscore.Result, savingsRatePct int) HeroSummary {
	out := HeroSummary{
		Tone:            HeroToneNeutral,
		VerdictKey:      "rpta.verdictNoData",
		Score:           h.Score,
		Band:            string(h.Band),
		KeptRateClamped: clampInt(savingsRatePct, 0, 100),
	}
	switch h.Band {
	case healthscore.BandExcellent:
		out.Tone = HeroTonePositive
		out.VerdictKey = "rpta.verdictExcellent"
		out.HasScore = true
	case healthscore.BandGood:
		out.Tone = HeroTonePositive
		out.VerdictKey = "rpta.verdictGood"
		out.HasScore = true
	case healthscore.BandFair:
		out.Tone = HeroToneAttention
		out.VerdictKey = "rpta.verdictFair"
		out.HasScore = true
	case healthscore.BandNeedsWork:
		out.Tone = HeroToneAttention
		out.VerdictKey = "rpta.verdictNeedsWork"
		out.HasScore = true
	case healthscore.BandCritical:
		out.Tone = HeroToneDanger
		out.VerdictKey = "rpta.verdictCritical"
		out.HasScore = true
	}
	return out
}

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
