// SPDX-License-Identifier: MIT

package styles

// registerPlanSurface emits the /plan ("Fix My Finances") roadmap design: the
// playbook segmented control, the yes/no/not-sure question chips, the numbered
// step ladder with its status pills, and the free-credit-score link grid. Hero,
// chip, and section chrome reuse the shared rpt-*/debt-* rules; everything here
// is token-based so it tracks both themes. Registered from Register().
func registerPlanSurface() {
	// The bento host: let the tiles size to content rather than a fixed row height.
	rule(".bento.bento-sys#plan-page > .w",
		prop("height", "auto"),
		prop("min-height", "0"),
		prop("overflow", "visible"),
	)

	// Beginner intro line under the hero eyebrow.
	rule(".plan-intro",
		prop("max-width", "52ch"),
		prop("margin", "var(--space-2) 0 var(--space-4)"),
		prop("line-height", "1.5"),
	)

	// The plain-English one-liner is the primary text on each step; the "why" detail
	// sits under it, quieter.
	rule(".plan-step-plain",
		prop("color", "var(--text)"),
		prop("font-weight", "var(--font-weight-medium)"),
		prop("line-height", "1.45"),
		prop("margin-bottom", "var(--space-1)"),
	)

	// ── Playbook segmented control. ─────────────────────────────────────────────
	rule(".plan-seg",
		prop("display", "inline-flex"),
		prop("padding", "var(--space-1)"),
		prop("gap", "var(--space-1)"),
		prop("border", "var(--border-hairline)"),
		prop("border-radius", "var(--radius)"),
		prop("background", "var(--bg)"),
	)
	rule(".plan-seg-btn",
		prop("appearance", "none"),
		prop("border", "0"),
		prop("cursor", "pointer"),
		prop("padding", "var(--space-2) var(--space-4)"),
		prop("border-radius", "var(--radius-sm)"),
		prop("font", "inherit"),
		prop("font-weight", "var(--font-weight-semibold)"),
		prop("color", "var(--text-dim)"),
		prop("background", "transparent"),
	)
	rule(".plan-seg-btn.is-on",
		prop("background", "var(--bg-card)"),
		prop("color", "var(--text)"),
		prop("box-shadow", "0 1px 2px rgba(0,0,0,0.08)"),
	)

	// ── Onboarding questions. ───────────────────────────────────────────────────
	rule(".plan-q",
		prop("padding", "var(--space-3) 0"),
		prop("border-top", "var(--border-hairline)"),
	)
	rule(".plan-q:first-of-type", prop("border-top", "0"))
	rule(".plan-q-label",
		prop("font-weight", "var(--font-weight-semibold)"),
		prop("color", "var(--text)"),
		prop("margin-bottom", "var(--space-1)"),
	)
	rule(".plan-choices",
		prop("display", "flex"),
		prop("gap", "var(--space-2)"),
		prop("margin-top", "var(--space-2)"),
		prop("flex-wrap", "wrap"),
	)
	rule(".plan-choice-btn",
		prop("appearance", "none"),
		prop("cursor", "pointer"),
		prop("padding", "var(--space-2) var(--space-4)"),
		prop("border", "var(--border-hairline)"),
		prop("border-radius", "var(--radius-pill)"),
		prop("font", "inherit"),
		prop("color", "var(--text-dim)"),
		prop("background", "var(--bg-card)"),
	)
	rule(".plan-choice-btn.is-on",
		prop("background", "var(--accent)"),
		prop("border-color", "var(--accent)"),
		prop("color", "#fff"),
		prop("font-weight", "var(--font-weight-semibold)"),
	)

	// ── The step ladder. ────────────────────────────────────────────────────────
	rule(".plan-ladder",
		prop("display", "flex"),
		prop("flex-direction", "column"),
		prop("gap", "var(--space-3)"),
	)
	rule(".plan-step",
		prop("display", "flex"),
		prop("gap", "var(--space-4)"),
		prop("align-items", "flex-start"),
		prop("padding", "var(--space-4)"),
		prop("border", "var(--border-hairline)"),
		prop("border-radius", "var(--radius)"),
		prop("background", "var(--bg-card)"),
	)
	rule(".plan-step.is-current",
		prop("border-color", "var(--accent)"),
		prop("box-shadow", "inset 3px 0 0 0 var(--accent)"),
		prop("background", "color-mix(in srgb, var(--accent) 5%, var(--bg-card))"),
	)
	rule(".plan-step-num",
		prop("flex", "0 0 auto"),
		prop("width", "1.9rem"),
		prop("height", "1.9rem"),
		prop("display", "grid"),
		prop("place-items", "center"),
		prop("border-radius", "var(--radius-pill)"),
		prop("background", "var(--bg)"),
		prop("border", "var(--border-hairline)"),
		prop("font-weight", "var(--font-weight-semibold)"),
		prop("font-variant-numeric", "tabular-nums"),
		prop("color", "var(--text-dim)"),
	)
	rule(".plan-step.is-current .plan-step-num",
		prop("background", "var(--accent)"),
		prop("border-color", "var(--accent)"),
		prop("color", "#fff"),
	)
	rule(".plan-step-body", prop("flex", "1 1 auto"), prop("min-width", "0"))
	rule(".plan-step-head",
		prop("display", "flex"),
		prop("align-items", "baseline"),
		prop("justify-content", "space-between"),
		prop("gap", "var(--space-3)"),
		prop("margin-bottom", "var(--space-1)"),
	)
	rule(".plan-step-title",
		prop("font-size", "var(--font-size-lg)"),
		prop("font-weight", "var(--font-weight-semibold)"),
		prop("color", "var(--text)"),
	)

	// ── Status pills. ───────────────────────────────────────────────────────────
	rule(".plan-pill",
		prop("flex", "0 0 auto"),
		prop("font-size", "var(--font-size-xs)"),
		prop("font-weight", "var(--font-weight-semibold)"),
		prop("letter-spacing", "0.02em"),
		prop("text-transform", "uppercase"),
		prop("padding", "var(--space-1) var(--space-2)"),
		prop("border-radius", "var(--radius-pill)"),
		prop("white-space", "nowrap"),
	)
	rule(".plan-pill.is-done",
		prop("background", "color-mix(in srgb, var(--up) 16%, transparent)"),
		prop("color", "var(--up)"),
	)
	rule(".plan-pill.is-now",
		prop("background", "var(--accent)"),
		prop("color", "#fff"),
	)
	rule(".plan-pill.is-todo",
		prop("background", "var(--bg)"),
		prop("color", "var(--text-dim)"),
		prop("border", "var(--border-hairline)"),
	)
	rule(".plan-pill.is-ask",
		prop("background", "color-mix(in srgb, var(--warn) 16%, transparent)"),
		prop("color", "var(--warn)"),
	)

	// ── Free-credit link grid. ──────────────────────────────────────────────────
	rule(".plan-credit-grid",
		prop("display", "grid"),
		prop("grid-template-columns", "repeat(auto-fit, minmax(220px, 1fr))"),
		prop("gap", "var(--space-3)"),
	)
	rule(".plan-credit-card",
		prop("display", "block"),
		prop("padding", "var(--space-4)"),
		prop("border", "var(--border-hairline)"),
		prop("border-radius", "var(--radius)"),
		prop("background", "var(--bg-card)"),
		prop("text-decoration", "none"),
		prop("transition", "border-color var(--motion-fast) var(--ease-standard), transform var(--motion-fast) var(--ease-standard)"),
	)
	rule(".plan-credit-card:hover",
		prop("border-color", "var(--accent)"),
		prop("transform", "translateY(-1px)"),
	)
	rule(".plan-credit-name",
		prop("font-weight", "var(--font-weight-semibold)"),
		prop("color", "var(--text)"),
		prop("margin-bottom", "var(--space-1)"),
	)
}
