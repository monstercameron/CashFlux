// SPDX-License-Identifier: MIT

package styles

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

func TestBudgetsPolishUsesDesignTokensOnly(t *testing.T) {
	hexRe := regexp.MustCompile(`#[0-9a-fA-F]{3,8}\b`)
	raw, err := os.ReadFile("rules_budgetpolish.go")
	if err != nil {
		t.Fatalf("read rules_budgetpolish.go: %v", err)
	}
	src := string(raw)
	for _, m := range hexRe.FindAllString(src, -1) {
		t.Errorf("rules_budgetpolish.go contains hardcoded hex color %q; use canonical theme tokens", m)
	}
	for _, want := range []string{
		".bento-budgets .budget-hero",
		".bud-pulse-bar",
		".bud-hero-kpis",
		".bud-filter-bar",
		".bud-filter-pill",
		".bento-budgets .budget-crow",
		".bento-budgets .budget-crow-limit",
		".bento-budgets .budget-grid",
		".bento-budgets .budget-progress-block",
		".bento-budgets .budget-unbudgeted",
		".bud-glance-toggle",
		".budget-glance",
		".budget-glance-row",
		".brc-summary-hero",
		".brc-columns",
		".brc-cov-bar",
		".bag-kpis",
		".bag-toolbar",
		".bento-budgets .budget-annualgrid-scroll",
		"var(--gap-panel)",
		"var(--gap-item)",
		"var(--up)",
		"var(--warn)",
		"var(--danger)",
		"var(--card-transition)",
	} {
		if !strings.Contains(src, want) {
			t.Errorf("rules_budgetpolish.go missing expected token/selector %q", want)
		}
	}
}
