// SPDX-License-Identifier: MIT

package healthscore

import (
	"fmt"
	"math"
	"os"
	"strings"
	"testing"
)

// The amounts come from the Lean model.
func TestWhatIsMissingMatchesTheProvedModel(t *testing.T) {
	raw, err := os.ReadFile("../../formal/lean/vectors/health-targets.tsv")
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	if len(lines) < 1000 {
		t.Fatalf("%d lines", len(lines))
	}
	for _, line := range lines {
		var amount, percent, whole, more, less int64
		if _, err := fmt.Sscan(line, &amount, &percent, &whole, &more, &less); err != nil {
			t.Fatal(err)
		}
		reach, err := toReach(amount, percent, whole)
		if err != nil || reach != more {
			t.Fatalf("%s: %d to reach, %v", line, reach, err)
		}
		stay, err := toStay(amount, percent, whole)
		if err != nil || stay != less {
			t.Fatalf("%s: %d to stay, %v", line, stay, err)
		}
	}
	if _, err := toReach(0, 105, math.MaxInt64); err == nil {
		t.Error("more than there can be")
	}
	if _, err := toStay(0, 105, math.MaxInt64); err == nil {
		t.Error("more than there can be")
	}
}

func TestLevelsStayOnTheirScale(t *testing.T) {
	paid := Measures{Debts: []Amount{{ID: "car"}}}
	paid.Payments.Value, paid.Typical.Income = 45, usd(1)
	for name, tc := range map[string]struct {
		key      string
		m        Measures
		at, good int
	}{
		"kept":                      {"savings", Measures{Kept: Measure{Value: 32}}, 32, 20},
		"spent more":                {"savings", Measures{Kept: Measure{Value: -8}}, 0, 20},
		"almost six months":         {"emergency", Measures{Reserve: Measure{Value: 59}}, 98, 50},
		"almost three":              {"emergency", Measures{Reserve: Measure{Value: 29}}, 48, 50},
		"for ever":                  {"emergency", Measures{Reserve: Measure{Value: math.MaxInt}}, 100, 50},
		"to debts":                  {"debt", paid, 45, 36},
		"to debts and nothing in":   {"debt", Measures{Debts: paid.Debts}, 100, 36},
		"no debts":                  {"debt", Measures{}, 0, 36},
		"all but one budget":        {"budget", Measures{Held: 199, Limited: 200}, 99, 100},
		"over the limits":           {"utilization", Measures{Cards: Measure{Value: 120}}, 100, 30},
		"net worth up by 4.9%":      {"nw-trend", Measures{Worth: Measure{Value: 49}}, 49, 50},
		"net worth down":            {"nw-trend", Measures{Worth: Measure{Value: -20}}, 0, 50},
		"something nobody measures": {"other", Measures{}, 0, 0},
	} {
		if at, good := Level(tc.key, tc.m); at != tc.at || good != tc.good {
			t.Errorf("%s: %d, good from %d", name, at, good)
		}
	}
}
