// SPDX-License-Identifier: MIT

//go:build js && wasm

package styles

// registerWorkflowsSurface emits the bespoke /workflows surface — a
// from-scratch "automations desk", NOT the shared card kit: a masthead, the
// three savings quick-start panels as one band, then the automation registry
// (ledger rows with status dots and dry-run-first controls) beside the
// composer whose footprint reads the draft back in plain English. Registered
// after the generated rules so these win equal-specificity ties.
func registerWorkflowsSurface() {
	const mono = fontMono

	rule(".wf-deck",
		prop("display", "flex"),
		prop("flex-direction", "column"),
		prop("gap", "var(--space-5)"),
		prop("margin-top", "var(--space-4)"),
	)

	// ── Section language: serif accent-tick titles, quiet ledes. ────────────────
	rule(".wf-sec-head",
		prop("display", "flex"),
		prop("align-items", "baseline"),
		prop("gap", "var(--space-3)"),
		prop("margin-bottom", "var(--space-2)"),
	)
	rule(".wf-sec-title",
		prop("font-family", "var(--font-serif)"),
		prop("font-size", "var(--font-size-xl)"),
		prop("font-weight", "var(--font-weight-semibold)"),
		prop("border-left", "3px solid var(--accent)"),
		prop("padding-left", "var(--space-3)"),
		prop("margin", "0"),
	)
	rule(".wf-sec-lede",
		prop("font-size", "var(--font-size-md)"),
		prop("opacity", "0.65"),
		prop("margin", "var(--space-2) 0 var(--space-4)"),
		prop("max-width", "46rem"),
	)
	rule(".wf-count",
		prop("font-family", mono),
		prop("font-size", "var(--font-size-xs)"),
		prop("color", "var(--accent)"),
		prop("border", "1px solid color-mix(in srgb, var(--accent) 35%, transparent)"),
		prop("border-radius", "var(--radius-pill)"),
		prop("padding", "0 var(--space-2)"),
		prop("line-height", "1.35"),
	)

	// ── Savings quick-starts: three template panels in one band. ────────────────
	rule(".wf-quick-grid",
		prop("display", "grid"),
		prop("grid-template-columns", "repeat(3, minmax(0, 1fr))"),
		prop("gap", "var(--space-5)"),
		prop("align-items", "start"),
	)
	ruleContentMax(contentTwoCol, ".wf-quick-grid",
		prop("grid-template-columns", "minmax(0, 1fr)"),
	)
	rule(".wf-quick-panel",
		prop("display", "flex"),
		prop("flex-direction", "column"),
		prop("border", "var(--border-hairline)"),
		prop("border-radius", "var(--radius-lg)"),
		prop("padding", "var(--space-4) var(--space-4)"),
		prop("background", "color-mix(in srgb, var(--text) 2.5%, transparent)"),
	)
	rule(".wf-panel-title",
		prop("font-family", "var(--font-serif)"),
		prop("font-size", "var(--font-size-lg)"),
		prop("font-weight", "var(--font-weight-semibold)"),
		prop("margin", "0 0 var(--space-1)"),
	)
	rule(".wf-panel-desc",
		prop("font-size", "var(--font-size-sm)"),
		prop("line-height", "1.5"),
		prop("opacity", "0.65"),
		prop("margin", "0 0 var(--space-4)"),
	)
	rule(".wf-panel-enable",
		prop("margin", "0 0 var(--space-4)"),
		prop("font-size", "var(--font-size-md)"),
	)
	rule(".wf-quick-panel .field",
		prop("width", "100%"),
	)
	rule(".wf-panel-save",
		prop("align-self", "flex-start"),
		prop("margin-top", "var(--space-2)"),
	)
	// The "Already running" summary inside a quick-start panel.
	rule(".wf-active",
		prop("display", "flex"),
		prop("flex-direction", "column"),
		prop("gap", "var(--space-2)"),
		prop("border-left", "3px solid color-mix(in srgb, var(--accent) 55%, transparent)"),
		prop("padding", "var(--space-1) 0 var(--space-1) var(--space-3)"),
		prop("margin-bottom", "var(--space-4)"),
	)
	rule(".wf-active-line",
		prop("display", "flex"),
		prop("align-items", "center"),
		prop("gap", "var(--space-2)"),
		prop("font-size", "var(--font-size-sm)"),
	)
	rule(".wf-active-line.is-off",
		prop("opacity", "0.55"),
	)
	rule(".wf-dot.is-off",
		prop("background", "none"),
		prop("border", "1.5px solid var(--border)"),
		prop("box-shadow", "none"),
	)
	// The raw formula shown as the auditable aside under a translated footprint.
	rule(".wf-foot-raw",
		prop("font-family", mono),
		prop("font-size", "var(--font-size-xs)"),
		prop("opacity", "0.55"),
		prop("margin-top", "var(--space-1)"),
	)
	rule(".wf-quick-panel .ok",
		prop("font-size", "var(--font-size-sm)"),
		prop("color", "var(--accent)"),
		prop("margin", "0 0 var(--space-2)"),
	)
	rule(".wf-quick-panel .err",
		prop("font-size", "var(--font-size-sm)"),
		prop("margin", "0 0 var(--space-2)"),
	)

	// ── The desk: registry + history beside the composer rail. ──────────────────
	rule(".wf-grid",
		prop("display", "grid"),
		prop("grid-template-columns", "minmax(0, 1fr) 25rem"),
		prop("gap", "var(--space-6)"),
		prop("align-items", "start"),
	)
	ruleContentMax(contentTwoCol, ".wf-grid",
		prop("display", "flex"),
		prop("flex-direction", "column"),
	)
	rule(".wf-main",
		prop("display", "flex"),
		prop("flex-direction", "column"),
		prop("gap", "var(--space-2)"),
		prop("min-width", "0"),
	)
	rule(".wf-empty",
		prop("font-size", "var(--font-size-md)"),
		prop("opacity", "0.6"),
		prop("margin", "var(--space-2) 0 0"),
	)

	// Registry rows.
	rule(".wf-row",
		prop("padding", "var(--space-4) var(--space-1)"),
		prop("border-bottom", "1px solid color-mix(in srgb, var(--text) 8%, transparent)"),
	)
	rule(".wf-row-head",
		prop("display", "grid"),
		prop("grid-template-columns", "auto minmax(0, 1fr) auto"),
		prop("gap", "var(--space-3)"),
		prop("align-items", "center"),
	)
	rule(".wf-dot",
		prop("width", "9px"),
		prop("height", "9px"),
		prop("border-radius", "var(--radius-pill)"),
		prop("background", "var(--accent)"),
		prop("box-shadow", "0 0 0 3px color-mix(in srgb, var(--accent) 18%, transparent)"),
	)
	rule(".wf-row.is-off .wf-dot",
		prop("background", "none"),
		prop("border", "1.5px solid var(--border)"),
		prop("box-shadow", "none"),
	)
	rule(".wf-row.is-off .wf-row-main",
		prop("opacity", "0.55"),
	)
	rule(".wf-row-top",
		prop("display", "flex"),
		prop("align-items", "baseline"),
		prop("gap", "var(--space-2)"),
	)
	rule(".wf-name",
		prop("font-family", "var(--font-serif)"),
		prop("font-size", "var(--font-size-lg)"),
		prop("font-weight", "var(--font-weight-semibold)"),
	)
	rule(".wf-meta",
		prop("font-size", "var(--font-size-xs)"),
		prop("opacity", "0.62"),
		prop("margin-top", "var(--space-1)"),
	)
	rule(".wf-cond",
		prop("font-family", mono),
		prop("font-size", "var(--font-size-xs)"),
		prop("color", "var(--accent)"),
	)
	rule(".wf-row-actions",
		prop("display", "flex"),
		prop("align-items", "center"),
		prop("gap", "var(--space-2)"),
		prop("flex-wrap", "wrap"),
	)
	rule(".wf-dry",
		prop("border-color", "color-mix(in srgb, var(--accent) 45%, var(--border))"),
		prop("color", "var(--accent)"),
	)

	// Run results: an accent-ticked read-out under the row.
	rule(".wf-result",
		prop("margin", "var(--space-3) 0 0 var(--space-5)"),
		prop("border-left", "3px solid color-mix(in srgb, var(--accent) 55%, transparent)"),
		prop("padding", "var(--space-1) 0 var(--space-1) var(--space-3)"),
		prop("display", "flex"),
		prop("flex-direction", "column"),
		prop("gap", "var(--space-1)"),
	)
	rule(".wf-result-head",
		prop("font-size", "var(--font-size-xs)"),
		prop("font-weight", "var(--font-weight-semibold)"),
		prop("letter-spacing", "0.1em"),
		prop("text-transform", "uppercase"),
		prop("opacity", "0.55"),
	)
	rule(".wf-result-line",
		prop("font-size", "var(--font-size-sm)"),
		prop("opacity", "0.8"),
	)
	rule(".wf-result-err",
		prop("margin", "var(--space-2) 0 0 var(--space-5)"),
		prop("font-size", "var(--font-size-sm)"),
		prop("color", "var(--danger)"),
	)
	rule(".wf-cond-warn",
		prop("font-size", "var(--font-size-xs)"),
		prop("color", "var(--danger)"),
		prop("margin", "calc(var(--space-2) * -1) 0 var(--space-3)"),
	)
	rule(".wf-result-quiet",
		prop("margin", "var(--space-2) 0 0 var(--space-5)"),
		prop("font-size", "var(--font-size-sm)"),
		prop("opacity", "0.55"),
	)

	// Run history: quiet mono-stamped hairline rows.
	rule(".wf-history",
		prop("margin-top", "var(--space-5)"),
	)
	rule(".wf-hist-row",
		prop("display", "flex"),
		prop("align-items", "baseline"),
		prop("justify-content", "space-between"),
		prop("gap", "var(--space-4)"),
		prop("padding", "var(--space-2) var(--space-1)"),
		prop("border-bottom", "1px solid color-mix(in srgb, var(--text) 6%, transparent)"),
	)
	rule(".wf-hist-name",
		prop("font-size", "var(--font-size-md)"),
		prop("font-weight", "var(--font-weight-semibold)"),
	)
	rule(".wf-hist-meta",
		prop("font-family", mono),
		prop("font-size", "var(--font-size-xs)"),
		prop("opacity", "0.55"),
		prop("white-space", "nowrap"),
	)

	// ── Composer rail: the fld-composer margin-note language. ───────────────────
	rule(".wf-composer",
		prop("border-left", "var(--border-hairline)"),
		prop("padding-left", "var(--space-5)"),
		prop("display", "flex"),
		prop("flex-direction", "column"),
	)
	ruleContentMax(contentTwoCol, ".wf-composer",
		prop("border-left", "none"),
		prop("padding-left", "0"),
		prop("max-width", "34rem"),
	)
	rule(".wf-comp-title",
		prop("font-family", "var(--font-serif)"),
		prop("font-size", "var(--font-size-xl)"),
		prop("font-weight", "var(--font-weight-semibold)"),
		prop("border-left", "3px solid var(--accent)"),
		prop("padding-left", "var(--space-3)"),
		prop("margin", "0"),
	)
	rule(".wf-comp-lede",
		prop("font-size", "var(--font-size-sm)"),
		prop("line-height", "1.5"),
		prop("opacity", "0.65"),
		prop("margin", "var(--space-2) 0 var(--space-4)"),
	)
	rule(".wf-composer .field",
		prop("width", "100%"),
	)
	rule(".wf-cond-help",
		prop("display", "flex"),
		prop("flex-direction", "column"),
		prop("gap", "var(--space-2)"),
		prop("margin", "calc(var(--space-2) * -1) 0 var(--space-4)"),
	)
	rule(".wf-hint",
		prop("font-size", "var(--font-size-xs)"),
		prop("opacity", "0.55"),
		prop("line-height", "1.45"),
		prop("margin", "0"),
	)
	rule(".wf-varselect",
		prop("max-width", "16rem"),
		prop("font-size", "var(--font-size-sm)"),
	)
	rule(".wf-actions-head",
		prop("border-top", "var(--border-hairline)"),
		prop("padding-top", "var(--space-4)"),
		prop("margin-bottom", "var(--space-3)"),
	)
	rule(".wf-param",
		prop("margin-bottom", "var(--space-3)"),
	)
	rule(".wf-param .field",
		prop("width", "100%"),
	)
	rule(".wf-addaction",
		prop("align-self", "flex-start"),
		prop("margin-bottom", "var(--space-4)"),
	)
	rule(".wf-staged",
		prop("display", "flex"),
		prop("flex-direction", "column"),
		prop("margin-bottom", "var(--space-4)"),
	)
	rule(".wf-staged .row",
		prop("padding", "var(--space-2) 0"),
		prop("border-bottom", "1px solid color-mix(in srgb, var(--text) 8%, transparent)"),
	)
	rule(".wf-save",
		prop("align-self", "stretch"),
		prop("margin-top", "var(--space-4)"),
	)
}
