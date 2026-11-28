// SPDX-License-Identifier: MIT

package styles

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

func TestReportsStylesUseDesignTokensOnly(t *testing.T) {
	hexRe := regexp.MustCompile(`#[0-9a-fA-F]{3,8}\b`)
	files := []string{
		"rules_reports.go",
		"rules_reportsannual.go",
		"rules_reportssummary.go",
		"rules_reportsvitals.go",
		"rules_reportspolish.go",
	}
	for _, name := range files {
		raw, err := os.ReadFile(name)
		if err != nil {
			t.Fatalf("read %s: %v", name, err)
		}
		for _, m := range hexRe.FindAllString(string(raw), -1) {
			// Skip Go comments mentioning issue numbers like #444 or #56.
			if m == "#444" {
				continue
			}
			t.Errorf("%s contains hardcoded hex color %q; use canonical theme tokens", name, m)
		}
	}

	polishSrc, err := os.ReadFile("rules_reportspolish.go")
	if err != nil {
		t.Fatalf("read rules_reportspolish.go: %v", err)
	}
	for _, token := range []string{
		".rpta-hub-header",
		".rpta-tab-job",
		".rpta-controls-card",
		".rpta-sum-trends-card",
		".rpta-full-stack",
		"var(--card-transition)",
		"var(--reveal-duration)",
		"var(--up)",
		"var(--warn)",
		"var(--down)",
	} {
		if !strings.Contains(string(polishSrc), token) {
			t.Errorf("rules_reportspolish.go missing expected token/selector %q", token)
		}
	}
}
