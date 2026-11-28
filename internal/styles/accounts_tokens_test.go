// SPDX-License-Identifier: MIT

package styles

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

func TestAccountsPolishUsesDesignTokensOnly(t *testing.T) {
	hexRe := regexp.MustCompile(`#[0-9a-fA-F]{3,8}\b`)
	raw, err := os.ReadFile("rules_accountspolish.go")
	if err != nil {
		t.Fatalf("read rules_accountspolish.go: %v", err)
	}
	src := string(raw)
	for _, m := range hexRe.FindAllString(src, -1) {
		t.Errorf("rules_accountspolish.go contains hardcoded hex color %q; use canonical theme tokens", m)
	}
	if strings.Contains(src, "var(--info)") {
		t.Error("rules_accountspolish.go references undefined var(--info); use var(--chart-4)")
	}
	for _, want := range []string{
		".bento-accounts .acct-hero",
		".acct-mix-bar",
		".acct-hero-kpis",
		".bento-accounts .contra-strip",
		".bento-accounts .acct-row.acct-entity",
		".bento-accounts .acct-details-drawer",
		".bento-accounts .acct-details-btn",
		".bento-accounts .acct-type-pill",
		".bento-accounts .acct-specs-bar",
		".acct-util-track",
		"var(--gap-panel)",
		"var(--gap-item)",
		"var(--up)",
		"var(--warn)",
		"var(--danger)",
		"var(--card-transition)",
	} {
		if !strings.Contains(src, want) {
			t.Errorf("rules_accountspolish.go missing expected token/selector %q", want)
		}
	}
}
