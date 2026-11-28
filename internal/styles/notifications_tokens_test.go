// SPDX-License-Identifier: MIT

package styles

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

func TestNotificationsStylesUseDesignTokensOnly(t *testing.T) {
	hexRe := regexp.MustCompile(`#[0-9a-fA-F]{3,8}\b`)
	files := []string{"rules_notif.go", "rules_notifyhistory.go"}
	for _, name := range files {
		raw, err := os.ReadFile(name)
		if err != nil {
			t.Fatalf("read %s: %v", name, err)
		}
		src := string(raw)
		if match := hexRe.FindString(src); match != "" {
			t.Errorf("%s contains hardcoded hex color %q; use theme tokens (var(--danger)/var(--warn)/var(--accent))", name, match)
		}
		if strings.Contains(src, "var(--warning") {
			t.Errorf("%s references undefined token --warning; use var(--warn)", name)
		}
	}

	notifSrc, err := os.ReadFile("rules_notif.go")
	if err != nil {
		t.Fatalf("read rules_notif.go: %v", err)
	}
	for _, token := range []string{
		".notif-hub-header",
		".notif-tab-job",
		".notif-hero-bar",
		".notif-content-col",
		"var(--card-transition)",
		"var(--reveal-duration)",
		"var(--danger)",
		"var(--warn)",
	} {
		if !strings.Contains(string(notifSrc), token) {
			t.Errorf("rules_notif.go missing expected token/selector %q", token)
		}
	}
}
