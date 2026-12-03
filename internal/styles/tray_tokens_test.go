// SPDX-License-Identifier: MIT

package styles

import (
	"strings"
	"testing"
)

func TestPopoverTrayTokensRegistered(t *testing.T) {
	resetSheet()
	registerLayoutTokens()
	registerUIComponents()
	cssOut := Build()
	for _, want := range []string{
		"--tray-width:23rem;",
		"--tray-max-h:29rem;",
		"--tray-radius:var(--radius-lg);",
		"--tray-pad:var(--space-3);",
		".cf-tray{",
		".cf-tray-head{",
		".cf-tray-body{",
		".cf-tray-foot{",
		".cf-tray-empty{",
		"var(--gap-item)",
	} {
		if !strings.Contains(cssOut, want) {
			t.Errorf("shared UI stylesheet missing PopoverTray token/rule %q", want)
		}
	}
}
