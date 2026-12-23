// SPDX-License-Identifier: MIT

package goalview

import (
	"strings"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/goals"
	"github.com/monstercameron/CashFlux/internal/money"
)

// HeroTone drives the semantic accent of the glanceable Goals status hero.
type HeroTone string

const (
	HeroTonePositive  HeroTone = "positive"
	HeroToneAttention HeroTone = "attention"
	HeroToneDanger    HeroTone = "danger"
	HeroToneNeutral   HeroTone = "neutral"
)

// HealthFilter selects which open goals are visible in the glanceable list.
type HealthFilter string

const (
	FilterAll       HealthFilter = "all"
	FilterNeedsPlan HealthFilter = "needs-plan"
	FilterOnTrack   HealthFilter = "on-track"
)

// NormalizeHealthFilter maps unknown filter slugs to FilterAll.
func NormalizeHealthFilter(raw string) HealthFilter {
	switch HealthFilter(raw) {
	case FilterNeedsPlan:
		return FilterNeedsPlan
	case FilterOnTrack:
		return FilterOnTrack
	default:
		return FilterAll
	}
}

// HeroSummary distills a goalview.View into an instant-glance verdict: how many
// goals are on track, how many need watch vs. urgent action, proportional bar
// widths, total monthly pace needed, and plain-English copy keys.
type HeroSummary struct {
	Tone           HeroTone
	TotalOpen      int
	OnTrackCount   int
	WatchCount     int
	RiskCount      int
	NeedsPlanCount int
	ReachedCount   int
	// Unknown are the names of the open goals that cannot be worked out. They are in TotalOpen and in
	// none of the counts by state.
	Unknown            []string
	OnTrackPct         int
	WatchPct           int
	RiskPct            int
	FundedPct          int
	MonthlyNeededTotal money.Money
	HasMonthlyNeeded   bool
	StatusPillKey      string
	HeadlineKey        string
	HeadlineArgs       []any
	SubKey             string
	SubArgs            []any
}

// GoalNeedsPlan reports whether an open goal's deadline or funding verdict
// calls for attention (missed deadline, At risk, or Watch).
func GoalNeedsPlan(missed bool, h goals.Health) bool {
	return missed || h == goals.HealthAtRisk || h == goals.HealthWatch
}

// GoalIsUrgent reports whether an open goal is in the red tier: missed
// deadline, At risk, or Watch graded Far behind.
func GoalIsUrgent(missed bool, p Pace) bool {
	if missed || p.Health == goals.HealthAtRisk {
		return true
	}
	if p.Health == goals.HealthWatch {
		return goals.ClassifyPlanUrgency(p.RequiredMinor, p.SurplusMinor, p.FairMinor) == goals.UrgencyFarBehind
	}
	return false
}

// MatchesHealthFilter reports whether an open goal passes the quick status filter.
func MatchesHealthFilter(filter HealthFilter, missed bool, h goals.Health) bool {
	switch NormalizeHealthFilter(string(filter)) {
	case FilterNeedsPlan:
		return GoalNeedsPlan(missed, h)
	case FilterOnTrack:
		return !GoalNeedsPlan(missed, h)
	default:
		return true
	}
}

// BuildHeroSummary produces the glanceable pulse shown at the top of /goals.
// Pure and deterministic over an already-built View.
func BuildHeroSummary(v View) HeroSummary {
	base := v.Base
	if base == "" {
		base = "USD"
	}
	s := HeroSummary{
		Tone:               HeroToneNeutral,
		ReachedCount:       len(v.Achieved),
		MonthlyNeededTotal: money.Zero(base),
		StatusPillKey:      "goalsGlance.pillEmpty",
		HeadlineKey:        "goalsGlance.headEmpty",
		SubKey:             "goalsGlance.subEmpty",
	}

	classifyOpen := func(list []domain.Goal, missed bool) {
		for _, g := range list {
			s.TotalOpen++
			row := v.Rows[g.ID]
			if row.Evaluation.Err != nil {
				s.Unknown = append(s.Unknown, g.Name)
				continue
			}
			if row.Evaluation.Complete {
				s.ReachedCount++
			}
			pace := v.Health[g.ID]
			if pace.RequiredMinor > 0 {
				if sum, err := s.MonthlyNeededTotal.Add(money.New(pace.RequiredMinor, base)); err == nil {
					s.MonthlyNeededTotal = sum
					s.HasMonthlyNeeded = true
				}
			}
			switch {
			case GoalIsUrgent(missed, pace):
				s.RiskCount++
			case GoalNeedsPlan(missed, pace.Health):
				s.WatchCount++
			default:
				s.OnTrackCount++
			}
		}
	}
	classifyOpen(v.Missed, true)
	classifyOpen(v.Active, false)
	classifyOpen(v.Fund, false)
	s.NeedsPlanCount = s.RiskCount + s.WatchCount

	if v.TargetTotal.Amount > 0 && v.FundedTotal.Amount > 0 {
		if v.FundedTotal.Amount >= v.TargetTotal.Amount {
			s.FundedPct = 100
		} else {
			s.FundedPct = ratioPercent(v.FundedTotal.Amount, v.TargetTotal.Amount)
		}
	}

	if known := s.TotalOpen - len(s.Unknown); known > 0 {
		s.OnTrackPct = s.OnTrackCount * 100 / known
		s.WatchPct = s.WatchCount * 100 / known
		s.RiskPct = 100 - s.OnTrackPct - s.WatchPct
		if s.RiskCount == 0 {
			s.RiskPct = 0
			if s.WatchCount > 0 {
				s.WatchPct = 100 - s.OnTrackPct
			} else {
				s.OnTrackPct = 100
			}
		}
	}

	switch {
	case s.TotalOpen == 0 && s.ReachedCount > 0:
		s.Tone = HeroTonePositive
		s.StatusPillKey = "goalsGlance.pillDone"
		s.HeadlineKey = "goalsGlance.headAllReached"
		s.HeadlineArgs = []any{s.ReachedCount}
		s.SubKey = "goalsGlance.subAllReached"
	case s.TotalOpen == 0:
		s.Tone = HeroToneNeutral
	case s.NeedsPlanCount == 0 && len(s.Unknown) > 0:
		s.Tone = HeroToneAttention
		s.StatusPillKey = "goalsGlance.pillUnknown"
		s.HeadlineKey = "goalsGlance.headUnknown"
		s.HeadlineArgs = []any{s.OnTrackCount, s.TotalOpen}
		s.SubKey = "goalsGlance.subUnknown"
		s.SubArgs = []any{strings.Join(s.Unknown, ", ")}
	case s.NeedsPlanCount == 0:
		s.Tone = HeroTonePositive
		s.StatusPillKey = "goalsGlance.pillOnTrack"
		if s.TotalOpen == 1 {
			s.HeadlineKey = "goalsGlance.headOneOnTrack"
		} else {
			s.HeadlineKey = "goalsGlance.headAllOnTrack"
			s.HeadlineArgs = []any{s.TotalOpen}
		}
		s.SubKey = "goalsGlance.subAllOnTrack"
	case s.RiskCount > 0:
		s.Tone = HeroToneDanger
		s.StatusPillKey = "goalsGlance.pillAction"
		if s.NeedsPlanCount == 1 {
			s.HeadlineKey = "goalsGlance.headOneNeedsPlan"
			s.HeadlineArgs = []any{s.TotalOpen}
		} else {
			s.HeadlineKey = "goalsGlance.headNeedsPlan"
			s.HeadlineArgs = []any{s.NeedsPlanCount, s.TotalOpen}
		}
		if len(s.Unknown) > 0 {
			s.SubKey = "goalsGlance.subBreakdownUnknown"
			s.SubArgs = []any{s.OnTrackCount, s.WatchCount, s.RiskCount, strings.Join(s.Unknown, ", ")}
		} else {
			s.SubKey = "goalsGlance.subBreakdown"
			s.SubArgs = []any{s.OnTrackCount, s.WatchCount, s.RiskCount}
		}
	default:
		s.Tone = HeroToneAttention
		s.StatusPillKey = "goalsGlance.pillWatch"
		if s.NeedsPlanCount == 1 {
			s.HeadlineKey = "goalsGlance.headOneNeedsPlan"
			s.HeadlineArgs = []any{s.TotalOpen}
		} else {
			s.HeadlineKey = "goalsGlance.headNeedsPlan"
			s.HeadlineArgs = []any{s.NeedsPlanCount, s.TotalOpen}
		}
		if len(s.Unknown) > 0 {
			s.SubKey = "goalsGlance.subWatchOnlyUnknown"
			s.SubArgs = []any{s.OnTrackCount, s.WatchCount, strings.Join(s.Unknown, ", ")}
		} else {
			s.SubKey = "goalsGlance.subWatchOnly"
			s.SubArgs = []any{s.OnTrackCount, s.WatchCount}
		}
	}

	return s
}
