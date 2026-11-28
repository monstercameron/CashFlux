// SPDX-License-Identifier: MIT

//go:build js && wasm

package styles

import (
	"strings"
	"testing"
)

// TestAssistantSurfaceScrollAndTokenRules guards the /assistant stylesheet
// invariants:
//   - #main scroll locking only applies while the Ask tab's .ask-deck is mounted
//     so Insights and Automations scroll freely.
//   - .mrev expands to full content width above the Insights bento grid.
//   - .chat-send and Automations severity accents use theme tokens rather than
//     hardcoded hex colors.
func TestAssistantSurfaceScrollAndTokenRules(t *testing.T) {
	resetSheet()
	registerAssistantSurface()
	registerSmartSurface()
	registerNotifTriage()
	css := Build()

	if strings.Contains(css, `#main[data-route="/assistant"]{overflow:hidden;}`) {
		t.Error("unscoped #main[data-route=\"/assistant\"] overflow:hidden traps scrolling on Insights and Automations")
	}
	if strings.Contains(css, `#cfa14e`) {
		t.Error("smart surface warn border must use var(--warn) instead of hardcoded #cfa14e")
	}
	if strings.Contains(css, `--accent-fg`) {
		t.Error(".chat-send must use var(--primary-button-ink) instead of legacy --accent-fg")
	}
	for _, want := range []string{
		`.ask-cap-grid{display:grid;`,
		`.ask-cap-card{display:flex;`,
		`.chat-send{`,
		`color:var(--primary-button-ink)`,
		`.mrev{`,
		`width:100%;max-width:none;`,
		`.smt-deck .smart-card[data-severity="warn"]{border-left-color:var(--warn) !important;}`,
		`.smart-triage-bar{display:flex;flex-wrap:wrap;align-items:center;`,
	} {
		if !strings.Contains(css, want) {
			t.Errorf("compiled assistant/smart CSS missing %q", want)
		}
	}
}
