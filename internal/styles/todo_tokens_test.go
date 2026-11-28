// SPDX-License-Identifier: MIT

package styles

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

func TestTodoStylesUseDesignTokensOnly(t *testing.T) {
	hexRe := regexp.MustCompile(`#[0-9a-fA-F]{3,8}\b`)
	files := []string{"rules_todopolish.go", "rules_todoboard.go", "rules_todocal.go"}
	for _, name := range files {
		raw, err := os.ReadFile(name)
		if err != nil {
			t.Fatalf("read %s: %v", name, err)
		}
		if match := hexRe.FindString(string(raw)); match != "" {
			t.Errorf("%s contains hardcoded hex color %q; use canonical theme tokens", name, match)
		}
	}

	polishSrc, err := os.ReadFile("rules_todopolish.go")
	if err != nil {
		t.Fatalf("read rules_todopolish.go: %v", err)
	}
	for _, token := range []string{
		".todo-hub-header",
		".todo-tab-job",
		".todo-progress-track",
		".todo-cmdbar-card",
		".todo-suggest-row",
		".tc-del-btn",
		".tc-rail-pair",
		"var(--card-transition)",
		"var(--reveal-duration)",
		"var(--danger)",
	} {
		if !strings.Contains(string(polishSrc), token) {
			t.Errorf("rules_todopolish.go missing expected token/selector %q", token)
		}
	}

	resetSheet()
	registerUIComponents()
	css := Build()
	if !strings.Contains(css, "overflow-y:hidden !important") || !strings.Contains(css, "overscroll-behavior:contain") {
		t.Errorf("stylesheet missing modal scroll lock for main.cf-scroll and overscroll containment")
	}
}
