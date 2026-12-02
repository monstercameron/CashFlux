// SPDX-License-Identifier: MIT

package styles

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

func TestTxnPolishStylesUseDesignTokensOnly(t *testing.T) {
	hexRe := regexp.MustCompile(`#[0-9a-fA-F]{3,8}\b`)
	raw, err := os.ReadFile("rules_txnpolish.go")
	if err != nil {
		t.Fatalf("read rules_txnpolish.go: %v", err)
	}
	src := string(raw)
	for _, m := range hexRe.FindAllString(src, -1) {
		t.Errorf("rules_txnpolish.go contains hardcoded hex color %q; use canonical theme tokens", m)
	}
	for _, want := range []string{
		".txn-hero",
		".txn-hero-positive",
		".txn-hero-attention",
		".txn-hero-negative",
		".txn-hero-kpis",
		".txn-kpi-card",
		".txn-toolbar-card",
		".txn-bulk-bar",
		".txn-table-card",
		".txn-desc-stack",
		".txn-tag-pill",
		".txn-modal-sec-head",
		".txn-split-meter",
		".txn-history-entry",
		"var(--gap-panel)",
		"var(--gap-item)",
		"var(--up)",
		"var(--warn)",
		"var(--danger)",
		"var(--accent)",
		"var(--card-transition)",
	} {
		if !strings.Contains(src, want) {
			t.Errorf("rules_txnpolish.go missing expected token/selector %q", want)
		}
	}

	resetSheet()
	registerUIComponents()
	registerTxnPolish()
	cssOut := Build()
	for _, want := range []string{
		".txn-hero{",
		".txn-hero-kpis{",
		".txn-kpi-card{",
		".txn-modal-sec-head{",
		"var(--gap-panel)",
		"var(--gap-item)",
	} {
		if !strings.Contains(cssOut, want) {
			t.Errorf("built stylesheet missing %q", want)
		}
	}
}
