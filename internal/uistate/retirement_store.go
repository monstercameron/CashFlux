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
