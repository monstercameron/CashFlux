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

// TestNotifyTrayHangsFromTheTopBarOnPhones pins the phone layout: the bell's
// tray spans the screen under the top bar instead of hanging from the bell,
// which sits mid-row and pushed the tray off the left edge.
func TestNotifyTrayHangsFromTheTopBarOnPhones(t *testing.T) {
	resetSheet()
	registerUIComponents()
	registerTopbarPolish()
	cssOut := Build()
	i := strings.Index(cssOut, ".topbar .notify-wrap > .cf-tray{")
	if i < 0 {
		t.Fatal("no phone rule for the notification tray")
	}
	media := strings.LastIndex(cssOut[:i], "@media")
	if media < 0 || !strings.HasPrefix(cssOut[media:], "@media (max-width: 640px)") {
		t.Fatalf("the tray rule is not inside the phone media query: %q", cssOut[max(0, media):i])
	}
	for _, want := range []string{".topbar .notify-wrap{position:static", "left:var(--space-3)", "right:var(--space-3)", "width:auto"} {
		if !strings.Contains(cssOut, want) {
			t.Errorf("built stylesheet missing %q", want)
		}
	}
}
