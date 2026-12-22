// SPDX-License-Identifier: MIT

package retirement

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
)

// PlanKey is the name a household's Plan is stored under in its settings.
const PlanKey = "cashflux:retirement-plan"

// DefaultReturnPct is the yearly growth assumed until somebody says another: a common long-run
// average for US shares, and no forecast.
const DefaultReturnPct = 7.0

// Plan is what a household says about its retirement, the way it is stored. Prices are not in it:
// their rise is one assumption for the whole household.
type Plan struct {
	// Year is the calendar year in which work ends; 0 while nobody has said.
	Year int `json:"endYear,omitempty"`
	// Years is how many years of work were left when the plan was saved. Plans from before Year say only
	// this, and not when that was, so the year cannot be worked out from it.
	Years int `json:"years,omitempty"`
	// ContributionMinor is added each year, and SpendMinor is spent each year after work ends, in
	// today's money.
	ContributionMinor int64 `json:"contribution,omitempty"`
	SpendMinor        int64 `json:"spend,omitempty"`
	// SpendsNothing tells a yearly spending of zero from one that nobody has given.
	SpendsNothing bool `json:"spendsNothing,omitempty"`
	// ReturnPct is the yearly growth. 0 is an answer, and nil means that nobody gave one.
	ReturnPct *float64 `json:"returnPct,omitempty"` // float: a percentage, read exactly
}

// ParsePlan reads a stored plan. Nothing stored is an empty plan.
func ParsePlan(raw string) (Plan, error) {
	var p Plan
	if raw == "" {
		return p, nil
	}
	if trimmed := bytes.TrimSpace([]byte(raw)); len(trimmed) == 0 || trimmed[0] != '{' {
		return Plan{}, errors.New("retirement: the stored plan is not an object")
	}
	if err := json.Unmarshal([]byte(raw), &p); err != nil {
		return Plan{}, fmt.Errorf("retirement: read the stored plan: %w", err)
	}
	return p, nil
}

// Encode returns the plan as it is stored.
func (p Plan) Encode() (string, error) {
	raw, err := json.Marshal(p)
	return string(raw), err
}

// YearsLeft returns how many years of work are left in a year. A year that has passed leaves none.
func (p Plan) YearsLeft(year int) int {
	if p.Year == 0 {
		return max(p.Years, 0)
	}
	return max(p.Year-year, 0)
}

// Growth returns the yearly growth the plan assumes, in percent.
func (p Plan) Growth() float64 { // float: a percentage, read exactly
	if p.ReturnPct == nil {
		return DefaultReturnPct
	}
	return *p.ReturnPct
}
