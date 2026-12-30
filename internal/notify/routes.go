// SPDX-License-Identifier: MIT

package notify

import (
	"encoding/json"
	"fmt"
	"strings"
)

// Route says which page the alerts of a rule link to. Prefix is the start of an alert's id.
type Route struct {
	Prefix string `json:"prefix"`
	Route  string `json:"route"`
}

// RoutesKey is the name a household's own routes are stored under.
const RoutesKey = "cashflux:notify:routes"

// FindingsNote starts the id of the note that says how many new things look unusual. The note names none of
// them, so its link is the only way to them.
const FindingsNote = "findings:"

// DefaultRoutes returns the links used until a household stores its own.
func DefaultRoutes() []Route {
	return []Route{
		{"default-bill-due", "/bills"},
		{"default-budget", "/budgets"},
		{"default-stale", "/accounts"},
		{"default-low", "/accounts"},
		{RuleRunsShort, "/accounts"},
		{RuleOverLimit, "/accounts"},
		{"default-goal", "/goals"},
		{"default-large", "/transactions"},
		{"default-unusual", "/transactions"},
		{"default-paycheck", "/transactions"},
		{RulePayAbsent, "/recurring?open=check"},
		{"default-digest", "/reports"},
		{"default-task-reminder", "/todo"},
		{RuleBackup, "/settings?view=data&open=backup"},
		{RuleMissingRate, "/settings/household"},
		{FindingsNote, "/assistant?view=insights"},
	}
}

// ParseRoutes reads stored routes. Nothing stored, or an empty list, means the defaults.
func ParseRoutes(raw string) ([]Route, error) {
	if raw == "" {
		return DefaultRoutes(), nil
	}
	if !strings.HasPrefix(strings.TrimSpace(raw), "[") {
		return nil, fmt.Errorf("notification routes must be a JSON array")
	}
	var routes []Route
	if err := json.Unmarshal([]byte(raw), &routes); err != nil {
		return nil, fmt.Errorf("notification routes are unavailable: %w", err)
	}
	if len(routes) == 0 {
		return DefaultRoutes(), nil
	}
	return routes, nil
}

// RouteFor returns the page an alert links to, or "" when it links nowhere. The first match wins.
func RouteFor(routes []Route, id string) string {
	for _, r := range routes {
		if r.Route != "" && strings.HasPrefix(id, r.Prefix) {
			return r.Route
		}
	}
	return ""
}
