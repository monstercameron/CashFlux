// SPDX-License-Identifier: MIT

package styles

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

func TestSidebarPolishUsesTokensNotHex(t *testing.T) {
	raw, err := os.ReadFile("rules_sidebarpolish.go")
	if err != nil {
		t.Fatalf("read rules_sidebarpolish.go: %v", err)
	}
	hexRe := regexp.MustCompile(`#[0-9a-fA-F]{3,8}\b`)
	if matches := hexRe.FindAllString(string(raw), -1); len(matches) > 0 {
		t.Fatalf("rules_sidebarpolish.go must use CSS theme tokens, found hex literals: %v", matches)
	}

	registerSidebarPolish()
	css := Build()
	for _, selector := range []string{
		"aside.rail .ws-switch-trigger",
		"aside.rail .sync-chip.sync-warn",
		"aside.rail .railsearch-input",
		"aside.rail .nav-row:has(> a.active)",
		"aside.rail .nav-alt-hint",
		"aside.rail .rail-pinned .nav-row .nav-pin",
		"aside.rail .cp-nav-group",
		"aside.rail .cp-row-more",
		"aside.rail .cp-new-page",
		"aside.rail .rail-foot",
		"aside.rail.collapsed .nav-row",
	} {
		if !strings.Contains(css, selector) {
			t.Errorf("Build() missing expected sidebar polish selector %q", selector)
		}
	}
}
