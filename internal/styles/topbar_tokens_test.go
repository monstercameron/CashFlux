// SPDX-License-Identifier: MIT

package styles

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

func TestTopbarPolishStylesUseDesignTokensOnly(t *testing.T) {
	hexRe := regexp.MustCompile(`#[0-9a-fA-F]{3,8}\b`)
	raw, err := os.ReadFile("rules_topbarpolish.go")
	if err != nil {
		t.Fatalf("read rules_topbarpolish.go: %v", err)
	}
	src := string(raw)
	for _, m := range hexRe.FindAllString(src, -1) {
		t.Errorf("rules_topbarpolish.go contains hardcoded hex color %q; use canonical theme tokens", m)
	}
	for _, want := range []string{
		".topbar",
		".topbar .tb-menu",
		".topbar .tb-actions",
		"add-menu-btn",
		".topbar .notify-badge",
		".topbar .add-menu",
		"var(--gap-panel)",
		"var(--gap-item)",
		"var(--accent)",
		"var(--border)",
		"var(--danger)",
		"backdrop-filter",
	} {
		if !strings.Contains(src, want) {
			t.Errorf("rules_topbarpolish.go missing expected token/selector %q", want)
		}
	}

	resetSheet()
	registerUIComponents()
	registerTopbarPolish()
	cssOut := Build()
	for _, want := range []string{
		".topbar{",
		".topbar .tb-menu{",
		".topbar .tb-actions{",
		`[data-testid="add-menu-btn"]{`,
		"var(--gap-panel)",
	} {
		if !strings.Contains(cssOut, want) {
			t.Errorf("built stylesheet missing %q", want)
		}
	}
}
