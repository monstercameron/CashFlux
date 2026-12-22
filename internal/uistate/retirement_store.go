// SPDX-License-Identifier: MIT

//go:build js && wasm

package uistate

import (
	"time"

	"github.com/monstercameron/CashFlux/internal/retirement"
)

// LoadRetirementPlan reads the household's assumptions. The year and the amounts stay empty until
// somebody gives them, because the app must not make up a plan.
func LoadRetirementPlan() RetirementPlan {
	p, err := ReadRetirementPlan(SettingKVGet(retirement.PlanKey))
	if err != nil {
		p, _ = ReadRetirementPlan("")
	}
	p.InflationPct = LoadInflationPct()
	return p
}

// ReadRetirementPlan is ParseRetirementPlan in the current year.
func ReadRetirementPlan(raw string) (RetirementPlan, error) {
	return ParseRetirementPlan(raw, time.Now().Year())
}

// InYears returns the plan with work ending in so many years. The year is stored, so that it comes
// closer as time passes.
func (p RetirementPlan) InYears(n int) RetirementPlan {
	p.YearsToRetirement, p.EndYear = n, 0
	if n > 0 {
		p.EndYear = time.Now().Year() + n
	}
	return p
}

// SaveRetirementPlan stores the assumptions, within what a projection can use. A plan without an end
// year keeps its number of years as it is.
func SaveRetirementPlan(p RetirementPlan) {
	growth := p.ReturnPct
	stored := retirement.Plan{Year: p.EndYear, ContributionMinor: max(p.AnnualContributionMinor, 0), SpendMinor: max(p.AnnualSpendMinor, 0), ReturnPct: &growth}
	if stored.Year == 0 {
		stored.Years = min(max(p.YearsToRetirement, 0), retirement.MaxYears)
	}
	if growth <= -100 {
		stored.ReturnPct = nil
	}
	SaveInflationPct(p.InflationPct)
	raw, err := stored.Encode()
	if err != nil {
		return
	}
	SettingKVSet(retirement.PlanKey, raw)
	RequestPersist()
	BumpDataRevision()
}
