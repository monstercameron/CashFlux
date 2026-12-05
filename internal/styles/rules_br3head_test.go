// SPDX-License-Identifier: MIT

package styles

import (
	"strings"
	"testing"
)

func TestBR3HeadBudgetTypeScaleAndControls(t *testing.T) {
	resetSheet()
	registerBR3Head()
	css := Build()
	for _, want := range []string{
		".bento-budgets h1, .bento-budgets .budlist-title{font-size:var(--font-size-xl);font-weight:var(--font-weight-semibold);",
		".bento-budgets h2, .bento-budgets .brc-head{font-size:var(--font-size-lg);font-weight:var(--font-weight-semibold);",
		".bento-budgets .budget-crow-name, .bento-budgets .budget-name{font-size:var(--font-size-md);font-weight:var(--font-weight-semibold);",
		".bento-budgets .budget-crow-amt, .bento-budgets .budget-crow-left, .bento-budgets .budget-card-loader-figs{font-size:var(--font-size-md);font-weight:var(--font-weight-medium);font-variant-numeric:tabular-nums;",
		".bento-budgets .budget-sub, .bento-budgets .budget-crow-chip, .bento-budgets .bud-set-lbl, .bento-budgets .bud-set-hint{font-size:var(--font-size-xs);font-weight:var(--font-weight-regular);",
		".bento-budgets .budget-cat-row .cf-picker-trigger::after{content:\"⌄\";",
		"@media (max-width: 720px){.bento-budgets .budlist-head{height:auto;max-height:none;",
	} {
		if !strings.Contains(css, want) {
			t.Errorf("BR3HEAD stylesheet missing %q", want)
		}
	}
}
