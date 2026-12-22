// SPDX-License-Identifier: MIT

package uistate

import (
	"fmt"
	"strconv"
	"time"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/inflation"
	"github.com/monstercameron/CashFlux/internal/retirement"
)

const (
	RoundUpCadenceWeekly  = "weekly"
	RoundUpCadenceMonthly = "monthly"
)

// DebtConfig is the persisted, user-overridable policy for the debt page. It holds the
// tunables the tiles used to hardcode — the utilization bands that tint a card's rail and
// the payoff planner's defaults — so changing them is a config write, not a code change.
// The engine still computes the raw figures (owed, utilization, APR); this config only
// decides how they're banded and what the planner seeds.
type DebtConfig struct {
	// WarnUtilizationPct: a credit card at/above this utilization tints amber (default 30 —
	// the conventional "starts to weigh on a credit score" line).
	WarnUtilizationPct int `json:"warnUtilizationPct"`
	// HighUtilizationPct: at/above this tints red / reads as critical (default 75).
	HighUtilizationPct int `json:"highUtilizationPct"`
	// DefaultStrategy seeds the payoff planner: "avalanche" (highest APR first) or
	// "snowball" (smallest balance first). Default "avalanche".
	DefaultStrategy string `json:"defaultStrategy"`
	// DefaultExtraMinor is the payoff planner's seed extra monthly payment, in minor units
	// of the base currency (default 0).
	DefaultExtraMinor int64 `json:"defaultExtraMinor"`
	// ExcludeMortgage: exclude a mortgage from the payoff plan by default (default true —
	// most people don't snowball a 30-year mortgage).
	ExcludeMortgage bool `json:"excludeMortgage"`
}

// defaultDebtConfig is the seed config used until the user overrides it — the values the
// debt tiles previously baked in as literals, now data.
func defaultDebtConfig() DebtConfig {
	return DebtConfig{
		WarnUtilizationPct: 30,
		HighUtilizationPct: 75,
		DefaultStrategy:    "avalanche",
		DefaultExtraMinor:  0,
		ExcludeMortgage:    true,
	}
}

// UtilizationBand classifies a utilization percent into "good" | "warn" | "high" using the
// config's thresholds, so the tiles tint a card's rail without hardcoding the cutoffs.
func (c DebtConfig) UtilizationBand(pct float64) string {
	switch {
	case pct >= float64(c.HighUtilizationPct):
		return "high"
	case pct >= float64(c.WarnUtilizationPct):
		return "warn"
	default:
		return "good"
	}
}

// SweepConfig is the stored rule for money that budgets have left at the end of a month.
type SweepConfig = budgeting.SweepConfig

// RoundUpConfig is the persisted virtual round-up policy (TX11): whether the
// round-up jar is on, the goal the jar sweeps into, the sweep cadence, which
// accounts participate, and the timestamp of the last approved sweep (the
// accrual window starts there). Stored as config so the ritual is data, not code.
type RoundUpConfig struct {
	// Enabled turns the round-up jar + sweep card on.
	Enabled bool `json:"enabled"`
	// TargetGoalID is the goal the swept jar is earmarked toward.
	TargetGoalID string `json:"targetGoalId"`
	// Cadence is RoundUpCadenceWeekly or RoundUpCadenceMonthly.
	Cadence string `json:"cadence"`
	// AccountIDs are the participating accounts; empty means every account.
	AccountIDs []string `json:"accountIds"`
	// LastSweepStamp is the RFC3339 time the jar was last swept, the exclusive
	// lower bound of the next accrual window. Empty means never swept.
	LastSweepStamp string `json:"lastSweepStamp"`
}

// EffectiveCadence returns the cadence, defaulting to weekly.
func (c RoundUpConfig) EffectiveCadence() string {
	if c.Cadence == RoundUpCadenceMonthly {
		return RoundUpCadenceMonthly
	}
	return RoundUpCadenceWeekly
}

// SinceOr returns the accrual window's start: the parsed LastSweepStamp, or the
// supplied fallback when no sweep has been recorded yet.
func (c RoundUpConfig) SinceOr(fallback time.Time) time.Time {
	if c.LastSweepStamp == "" {
		return fallback
	}
	t, err := time.Parse(time.RFC3339, c.LastSweepStamp)
	if err != nil {
		return fallback
	}
	return t
}

// ParticipatingSet returns the account-id set (empty map when all participate).
func (c RoundUpConfig) ParticipatingSet() map[string]bool {
	if len(c.AccountIDs) == 0 {
		return nil
	}
	m := make(map[string]bool, len(c.AccountIDs))
	for _, id := range c.AccountIDs {
		m[id] = true
	}
	return m
}

// TaxPlan is what an estimated-tax calculation needs beyond the ledger.
type TaxPlan struct {
	// EffectiveRatePct is the household's own blended rate — income tax plus
	// self-employment tax. Stated by the user, never derived: this app does not
	// know the filing status, the state, or the other income that sets it, and a
	// rate invented from a bracket table would be wrong in a way that looks
	// computed. Zero means unset, and the estimate refuses rather than guessing.
	EffectiveRatePct float64 `json:"effectiveRatePct,omitempty"`
	// PriorYearTaxMinor is what was owed last year — the number the safe harbour
	// is a rule about. Zero means unknown, which removes the harbour rather than
	// treating last year's tax as nothing.
	PriorYearTaxMinor int64 `json:"priorYearTaxMinor,omitempty"`
	// PriorYearIncomeMinor decides which safe-harbour tier applies.
	PriorYearIncomeMinor int64 `json:"priorYearIncomeMinor,omitempty"`
	// PaidToDateMinor is what has already been sent this year.
	PaidToDateMinor int64 `json:"paidToDateMinor,omitempty"`
}

// RetirementPlan is what the retirement card shows and changes. retirement.Plan is how it is stored.
type RetirementPlan struct {
	// EndYear is the year in which work ends, or 0 for a plan from before that was asked.
	EndYear int
	// YearsToRetirement is how many years are left until then. Zero means that no projection is possible.
	YearsToRetirement       int
	AnnualContributionMinor int64
	// AnnualSpendMinor is a year's spending after that, in today's money.
	AnnualSpendMinor int64
	ReturnPct        float64
	// InflationPct is the household's one inflation assumption, which is stored on its own.
	InflationPct float64
}

// ParseDebtConfig shares the debt page's partial-override defaults and bands.
func ParseDebtConfig(raw string) (DebtConfig, error) {
	c := defaultDebtConfig()
	if err := decodeFinancialConfig(raw, &c); err != nil {
		return DebtConfig{}, err
	}
	if c.HighUtilizationPct < c.WarnUtilizationPct {
		c.HighUtilizationPct = c.WarnUtilizationPct
	}
	if c.DefaultStrategy != "snowball" && c.DefaultStrategy != "avalanche" {
		c.DefaultStrategy = "avalanche"
	}
	return c, nil
}

func ParseSweepConfig(raw string) (SweepConfig, error) {
	var c SweepConfig
	if err := decodeFinancialConfig(raw, &c); err != nil {
		return SweepConfig{}, err
	}
	return c, nil
}

func ParseRoundUpConfig(raw string) (RoundUpConfig, error) {
	if raw == "" {
		return RoundUpConfig{Cadence: RoundUpCadenceWeekly}, nil
	}
	var c RoundUpConfig
	if err := decodeFinancialConfig(raw, &c); err != nil {
		return RoundUpConfig{}, err
	}
	return c, nil
}

func ParseTaxPlan(raw string) (TaxPlan, error) {
	var p TaxPlan
	if err := decodeFinancialConfig(raw, &p); err != nil {
		return TaxPlan{}, err
	}
	return p, nil
}

// ParseRetirementPlan reads a stored plan as it stands in a year. It leaves inflation out, which is
// stored on its own.
func ParseRetirementPlan(raw string, year int) (RetirementPlan, error) {
	p, err := retirement.ParsePlan(raw)
	if err != nil {
		return RetirementPlan{}, err
	}
	return RetirementPlan{EndYear: p.Year, YearsToRetirement: p.YearsLeft(year), AnnualContributionMinor: p.ContributionMinor,
		AnnualSpendMinor: p.SpendMinor, ReturnPct: p.Growth()}, nil
}

// ParseInflationPct distinguishes an absent household assumption from bad data.
func ParseInflationPct(raw string) (float64, error) {
	if raw == "" {
		return inflation.DefaultRatePct, nil
	}
	f, err := strconv.ParseFloat(raw, 64)
	if err != nil || !inflation.Valid(f) {
		return 0, fmt.Errorf("inflation assumption is unavailable: invalid annual percentage")
	}
	return f, nil
}
