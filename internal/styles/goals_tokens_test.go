// SPDX-License-Identifier: MIT

package styles

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

func TestGoalsStylesUseDesignTokensOnly(t *testing.T) {
	hexRe := regexp.MustCompile(`#[0-9a-fA-F]{3,8}\b`)
	files := []string{
		"rules_goalhealth.go",
		"rules_goalspolish.go",
	}
	for _, name := range files {
		raw, err := os.ReadFile(name)
		if err != nil {
			t.Fatalf("read %s: %v", name, err)
		}
		for _, m := range hexRe.FindAllString(string(raw), -1) {
			t.Errorf("%s contains hardcoded hex color %q; use canonical theme tokens", name, m)
		}
	}

	polishSrc, err := os.ReadFile("rules_goalspolish.go")
	if err != nil {
		t.Fatalf("read rules_goalspolish.go: %v", err)
	}
	for _, token := range []string{
		".goals-hero",
		".goals-pulse-bar",
		".goals-hero-kpis",
		".goals-toolbar-card",
		".goals-filter-pill",
		".goals-sec-card",
		".goal-progress-block",
		".goal-progress-track",
		".goal-card-actions-right",
		".gcmp-pickers",
		".gcmp-table-card",
		".ru-enable-card",
		".gmodal-sec-head",
		".gadd-start-card",
		".gadd-adv-card",
		".ea-hero-card",
		".ea-how-strip",
		".ea-claim-chip",
		"var(--gap-panel)",
		"var(--gap-item)",
		"var(--up)",
		"var(--warn)",
		"var(--danger)",
		"var(--card-transition)",
	} {
		if !strings.Contains(string(polishSrc), token) {
			t.Errorf("rules_goalspolish.go missing expected token/selector %q", token)
		}
	}

	// Verify the shared global two-gap layout spacing tokens are registered once
	// on :root and applied to #cf-page-view and .cf-stack for every page.
	resetSheet()
	registerLayoutTokens()
	registerUIComponents()
	sharedCSS := Build()
	for _, want := range []string{
		"--gap-panel:var(--space-4);",
		"--gap-item:var(--space-3);",
		"#cf-page-view{padding:var(--gap-panel);}",
		".cf-stack{display:flex;flex-direction:column;gap:var(--gap-panel);}",
		".cf-stack > .card, .cf-stack > div > .card, .cf-tab-view .card, .settings-page .card{margin-bottom:0;}",
		".set-tab-strip{margin-bottom:var(--gap-panel);}",
	} {
		if !strings.Contains(sharedCSS, want) {
			t.Errorf("shared UI stylesheet missing %q", want)
		}
	}

	// Every redesigned page stylesheet must consume the shared --gap-panel token.
	for _, file := range []string{
		"rules_goalspolish.go",
		"rules_reportspolish.go",
		"rules_todopolish.go",
		"rules_notif.go",
		"rules_assistant.go",
	} {
		raw, err := os.ReadFile(file)
		if err != nil {
			t.Fatalf("read %s: %v", file, err)
		}
		if !strings.Contains(string(raw), "var(--gap-panel)") {
			t.Errorf("%s does not reference shared var(--gap-panel)", file)
		}
	}
}
