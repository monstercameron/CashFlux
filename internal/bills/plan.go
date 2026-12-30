// SPDX-License-Identifier: MIT

package bills

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
)

// PlanKey is where a Plan is stored.
const PlanKey = "cashflux:bills:smartconfig"

// CardDeclinedKey is where the bills are remembered whose offered card a person declined: a JSON
// list of their ids. Two devices that decline different offers both keep theirs.
const CardDeclinedKey = "cashflux:bills:card-declined"

// Plan is how the household wants bills spread over its paydays.
type Plan struct {
	Enabled      bool   `json:"enabled"`
	ViewSmart    bool   `json:"viewSmart"`
	PayFrequency string `json:"payFrequency"`
	// MinKeepMinor is the cash to have at all times, in the household's currency.
	MinKeepMinor int64 `json:"minKeepMinor"`
}

// ParsePlan reads a stored plan. raw is empty when there is none. A pay frequency that is not
// known becomes every two weeks, and a negative amount to keep nothing.
func ParsePlan(raw string) (Plan, error) {
	p := Plan{PayFrequency: "biweekly"}
	if raw != "" {
		if !strings.HasPrefix(strings.TrimSpace(raw), "{") {
			return Plan{}, fmt.Errorf("bills: the stored plan is not a JSON object")
		}
		if err := json.Unmarshal([]byte(raw), &p); err != nil {
			return Plan{}, fmt.Errorf("bills: read the plan: %w", err)
		}
	}
	if !slices.Contains([]string{"weekly", "biweekly", "semimonthly", "monthly"}, p.PayFrequency) {
		p.PayFrequency = "biweekly"
	}
	p.MinKeepMinor = max(p.MinKeepMinor, 0)
	return p, nil
}
