// SPDX-License-Identifier: MIT

package styles

import (
	"strings"
	"testing"
)

// TestSettingsControlsUseThemeTokens ensures the shared Settings controls
// (.set-input, .seg, .seg-btn, .switch, .member-chip, .member-add, .data-btn)
// resolve their colors through CSS theme custom properties in both dark and
// light modes rather than hardcoded hex literals.
func TestSettingsControlsUseThemeTokens(t *testing.T) {
	resetSheet()
	registerGenerated()
	registerUIComponents()
	css := Build()

	wants := []string{
		`.set-input{width:100%;padding:var(--space-2) var(--space-3);background:var(--bg-elev);border:var(--border-hairline);border-radius:var(--radius-sm);color:var(--text)`,
		`.seg{display:inline-flex;background:var(--bg-elev);border:var(--border-hairline)`,
		`.switch.on{background:var(--accent)`,
		`.member-chip{display:inline-flex;align-items:center;gap:var(--space-2);padding:var(--space-1) var(--space-3);background:var(--bg-elev);border:var(--border-hairline);border-radius:var(--radius-sm);color:var(--text)`,
		`.member-add{padding:var(--space-1) var(--space-3);border:var(--border-dashed);border-radius:var(--radius-sm);color:var(--text-dim)`,
		`[data-theme="light"] .seg-btn.active{background:color-mix(in srgb, var(--accent) 18%, var(--bg-card));border-color:var(--accent);color:var(--text)`,
		`[data-theme="light"] .set-input, [data-theme="light"] .member-chip, [data-theme="light"] .rate-row .rate-in, [data-theme="light"] .data-btn{background:var(--bg-card);border-color:var(--border);color:var(--text)`,
		`.set-input:focus-visible, .rate-in:focus-visible, .seg-btn:focus-visible{border-color:var(--accent)`,
		`.stepper-item.is-current .stepper-badge{border-color:var(--accent);background:var(--accent);color:var(--primary-button-ink, #ffffff)`,
		`--tab-track-bg:var(--bg-elev)`,
		`--tab-pill-bg:color-mix(in srgb, var(--accent) 18%, var(--bg-card))`,
		`--tab-pill-duration:var(--motion-layout, 240ms)`,
		`--tab-panel-offset:12px`,
		`@keyframes cf-tab-enter-next{`,
		`@keyframes cf-tab-enter-prev{`,
		`.cf-tab-panel.is-enter-next, .settings-tab-panel.is-enter-next{animation:cf-tab-enter-next var(--tab-panel-duration) var(--tab-panel-ease) backwards;}`,
		`main.cf-scroll{scrollbar-gutter:stable;}`,
		`.cf-tab-strip .seg-pill, .set-tab-strip .seg-pill{`,
		`.seg[role="radiogroup"] .seg-btn{display:inline-flex;flex-direction:row;align-items:center;justify-content:center;text-align:center;}`,
		`.cf-tab-strip .seg-btn, .set-tab-strip .seg-btn{display:inline-flex;flex-direction:row;flex:1 1 0;align-items:center;justify-content:center;text-align:center;`,
		`.cf-tab-strip .seg-btn.active, [data-theme="light"] .cf-tab-strip .seg-btn.active, .set-tab-strip .seg-btn.active, [data-theme="light"] .set-tab-strip .seg-btn.active{background:transparent;border-color:transparent;color:var(--text)`,
		`[data-wonder="off"] .cf-tab-panel, [data-wonder="off"] .settings-tab-panel{animation:none;}`,
		`.btn-tool.notify-bell, .notify-btn{position:relative;overflow:visible;z-index:2;}`,
		`.notify-badge{position:absolute;top:-5px;right:-5px;z-index:3;`,
		`.todo-ctrl select.todo-select, .fctrl select.fctrl-select{width:auto;height:auto;min-width:0;min-height:0;line-height:1.35;`,
		`--reveal-duration:var(--motion-standard, 200ms)`,
		`--card-transition:border-color`,
		`@keyframes cf-panel-reveal{`,
		`.cf-section-head{display:flex;`,
		`.cf-finding{display:flex;flex-direction:column;`,
		`.cf-finding.is-alert{border-left-color:var(--danger);}`,
		`.cf-finding.is-warn{border-left-color:var(--warn);}`,
		`.cf-finding.is-nudge{border-left-color:var(--accent);}`,
		`.cf-disclosure-card{border:var(--border-hairline);`,
	}
	for _, want := range wants {
		if !strings.Contains(css, want) {
			t.Errorf("compiled CSS missing tokenized rule %q", want)
		}
	}
}

// TestAssistantLayoutAndDrawerRulesGuards verifies that the checkbox sizing
// rule on .todo-select does not clip <select class="todo-select"> controls and
// that the narrow-width Ask drawer uses clip-path + visibility rather than an
// off-canvas transform that creates a horizontal scrollbar.
func TestAssistantLayoutAndDrawerRulesGuards(t *testing.T) {
	resetSheet()
	registerLane6Fixes()
	registerVSweep()
	css := Build()

	if strings.Contains(css, "}.todo-select{flex:0 0 auto;width:1rem;height:1rem;") || strings.HasPrefix(css, ".todo-select{flex:0 0 auto;width:1rem;height:1rem;") {
		t.Error("bare .todo-select rule must be scoped to input[type=\"checkbox\"].todo-select so select dropdowns are not clipped")
	}
	for _, want := range []string{
		`input[type="checkbox"].todo-select{flex:0 0 auto;width:1rem;height:1rem;`,
		`clip-path:inset(0 0 0 100%)`,
		`visibility:hidden`,
		`clip-path:inset(0 0 0 0)`,
		`visibility:visible`,
	} {
		if !strings.Contains(css, want) {
			t.Errorf("compiled lane6/vsweep CSS missing %q", want)
		}
	}
}
