// SPDX-License-Identifier: MIT

package styles

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

func TestDashPolishUsesTokensNotHex(t *testing.T) {
	raw, err := os.ReadFile("rules_dashpolish.go")
	if err != nil {
		t.Fatalf("read rules_dashpolish.go: %v", err)
	}
	hexRe := regexp.MustCompile(`#[0-9a-fA-F]{3,8}\b`)
	if matches := hexRe.FindAllString(string(raw), -1); len(matches) > 0 {
		t.Fatalf("rules_dashpolish.go must use CSS theme tokens, found hex literals: %v", matches)
	}

	registerDashPolish()
	css := Build()
	for _, selector := range []string{
		".home-hero.home-hero--summary",
		".dash-hero-bar",
		".dash-hero-grid",
		".dash-hero-kpis",
		".dash-hero-kpi",
		".bento > .w",
		".attention-groups",
		".attn-group",
		".dash-goalstates",
		".bento > .w[data-widget=\"freshness\"] .w-body",
		"[data-testid=\"dash-forecast\"] .dash-forecast-row",
	} {
		if !strings.Contains(css, selector) {
			t.Errorf("Build() missing expected dashboard polish selector %q", selector)
		}
	}
}
