// SPDX-License-Identifier: MIT

package styles

// registerRhythmSurface emits the from-scratch "month's rhythm" vocabulary for
// the unified Bills & Recurring surface (/recurring, /bills, /subscriptions).
// The prefix is `rhy-` and the design is deliberately NOT the bento tile kit: a
// stack of full-width sections — a tideline hero, an overdue strip, a review
// strip, the up-next agenda (compact | calendar), the lineup roster, and a
// findings strip. Theme tokens only (--text/--text-dim/--border/--bg-card/--bg/
// --accent, plus --danger/--warn reserved for overdue and a negative pinch);
// --radius is never redefined. Registered from Register().
func registerRhythmSurface() {
	// ── Page shell: a vertical stack of sections filling the content column. ──
	rule(".rhy",
		prop("display", "flex"),
		prop("flex-direction", "column"),
		prop("gap", "var(--space-4)"),
		prop("width", "100%"),
	)
	// A deferred section's position holder. display:contents keeps it out of the
	// flex column entirely — an empty slot costs no box and no gap, and a filled
	// one lets its section be the flex item directly, so the stack looks the same
	// whether the section has arrived yet or not.
	rule(".rhy-slot",
		prop("display", "contents"),
	)
	// A section is this surface's LARGEST wrapper, so it wears the app's shared
	// page-section garnish: the fixed 12px --radius-lg step (NOT --radius, which is
	// the theme-editor knob and ships at 0px — see rules_gen.go's token comment and
	// rules_dp_radius.go's scale), plus the same two-layer elevation the bento `.w`
	// widget and `.catchup-card` carry, per theme. Without those a section rendered
	// square and flat beside every other page's rounded, lifted panels.
	rule(".rhy-section",
		prop("background", "var(--bg-card)"),
		prop("border", "var(--border-hairline)"),
		prop("border-radius", "var(--radius-lg)"),
		prop("padding", "var(--space-4) var(--space-4)"),
		prop("box-shadow", "0 1px 1px rgba(0,0,0,0.20), 0 10px 26px -18px rgba(0,0,0,0.55),"+
			" inset 0 1px 0 rgba(255,255,255,0.035)"),
	)
	rule("[data-theme=\"light\"] .rhy-section",
		prop("box-shadow", "0 1px 2px rgba(17,24,39,0.05), 0 12px 28px -20px rgba(17,24,39,0.16),"+
			" inset 0 1px 0 rgba(255,255,255,0.7)"),
	)
	// The hero and the strips read as one field, no card seam between them. With no
	// box there is nothing to lift, so the elevation comes off too.
	rule(".rhy-section.rhy-flush",
		prop("padding", "0"),
		prop("border", "0"),
		prop("background", "transparent"),
		prop("box-shadow", "none"),
	)
	rule("[data-theme=\"light\"] .rhy-section.rhy-flush",
		prop("box-shadow", "none"),
	)
	rule(".rhy-sec-head",
		prop("display", "flex"),
		prop("align-items", "baseline"),
		prop("justify-content", "space-between"),
		prop("gap", "var(--space-3)"),
		prop("flex-wrap", "wrap"),
		prop("margin-bottom", "var(--space-3)"),
	)
	// The section title matches the app's shared section-title garnish verbatim —
	// the `.card-title` treatment the established pages render (sans, 1rem, 600,
	// -0.01em tracking, 1.35 leading, left edge). It was a half-step heavier at 650,
	// which is enough to read as a different heading level page-to-page.
	rule(".rhy-sec-title",
		prop("font-size", "var(--font-size-lg)"),
		prop("font-weight", "var(--font-weight-semibold)"),
		prop("line-height", "1.35"),
		prop("letter-spacing", "-0.01em"),
		prop("margin", "0"),
	)
	rule(".rhy-sec-note",
		prop("color", "var(--text-dim)"),
		prop("font-size", "var(--font-size-sm)"),
		prop("margin", "0 0 var(--space-3)"),
	)

	registerRhythmTideline()
	registerRhythmStrips()
	registerRhythmAgenda()
	registerRhythmRoster()
	registerRhythmBreakpoints()
}

// registerRhythmTideline emits the signature hero: an SVG pay-cycle band plus a
// compact stat rail.
func registerRhythmTideline() {
	rule(".rhy-hero",
		prop("display", "grid"),
		prop("grid-template-columns", "minmax(0, 1fr) auto"),
		prop("gap", "var(--space-5)"),
		prop("align-items", "stretch"),
	)
	rule(".rhy-tide",
		prop("position", "relative"),
		prop("min-width", "0"),
	)
	rule(".rhy-tide-svg",
		prop("display", "block"),
		prop("width", "100%"),
		prop("height", "auto"),
		prop("overflow", "visible"),
	)
	// Income up-ticks carry the accent; outflow down-ticks are a muted line. Both
	// need real weight — at 2px/0.7 opacity against the card the band read as
	// nearly empty, which defeats the whole point of a signature element.
	rule(".rhy-tick-in",
		prop("stroke", "var(--accent)"),
		prop("stroke-width", "3.5"),
		prop("stroke-linecap", "round"),
	)
	rule(".rhy-tick-in.is-scheduled",
		prop("stroke-dasharray", "2 2"),
	)
	rule(".rhy-tick-out",
		prop("stroke", "var(--text)"),
		prop("stroke-width", "3"),
		prop("stroke-linecap", "round"),
		prop("opacity", "0.55"),
	)
	rule(".rhy-tick-out.is-scheduled",
		prop("opacity", "0.3"),
	)
	rule(".rhy-cushion",
		prop("fill", "none"),
		prop("stroke", "var(--accent)"),
		prop("stroke-width", "2.5"),
		prop("stroke-linejoin", "round"),
		prop("opacity", "0.9"),
	)
	rule(".rhy-cushion-area",
		prop("fill", "var(--accent)"),
		prop("opacity", "0.1"),
	)
	rule(".rhy-axis",
		prop("stroke", "var(--border)"),
		prop("stroke-width", "1"),
	)
	rule(".rhy-axis-label",
		prop("fill", "var(--text-dim)"),
		prop("font-size", "var(--font-size-xs)"),
	)
	rule(".rhy-today",
		prop("stroke", "var(--text)"),
		prop("stroke-width", "1"),
		prop("stroke-dasharray", "3 3"),
		prop("opacity", "0.5"),
	)
	// The pinch marker + flag. Amber by default; red only when negative.
	rule(".rhy-pinch-dot",
		prop("fill", "var(--warn)"),
		prop("stroke", "var(--bg-card)"),
		prop("stroke-width", "1.5"),
	)
	rule(".rhy-pinch-dot.is-neg",
		prop("fill", "var(--danger)"),
	)
	rule(".rhy-tick-hit",
		prop("cursor", "pointer"),
	)
	rule(".rhy-tide-svg .rhy-tick-hit:hover + .rhy-tick-in",
		prop("stroke-width", "3"),
	)
	// Pinch caption under the band.
	rule(".rhy-pinch-note",
		prop("display", "inline-flex"),
		prop("align-items", "center"),
		prop("gap", "var(--space-2)"),
		prop("margin-top", "var(--space-2)"),
		prop("padding", "var(--space-1) var(--space-3)"),
		prop("border-radius", "var(--radius-pill)"),
		prop("font-size", "var(--font-size-sm)"),
		prop("background", "color-mix(in srgb, var(--warn) 14%, transparent)"),
		prop("color", "var(--text)"),
		prop("border", "1px solid color-mix(in srgb, var(--warn) 40%, var(--border))"),
	)
	rule(".rhy-pinch-note.is-neg",
		prop("background", "color-mix(in srgb, var(--danger) 14%, transparent)"),
		prop("border-color", "color-mix(in srgb, var(--danger) 45%, var(--border))"),
	)
	// The calm state is quiet chrome, not a warning — no amber, no alarm.
	rule(".rhy-pinch-note.is-calm",
		prop("background", "transparent"),
		prop("border-color", "var(--border)"),
		prop("color", "var(--text-dim)"),
	)
	rule(".rhy-tide-empty",
		prop("display", "flex"),
		prop("flex-direction", "column"),
		prop("justify-content", "center"),
		prop("gap", "var(--space-2)"),
		prop("min-height", "6rem"),
		prop("color", "var(--text-dim)"),
	)
	// Compact stat rail beside the band.
	rule(".rhy-stats",
		prop("display", "flex"),
		prop("flex-direction", "column"),
		prop("justify-content", "center"),
		prop("gap", "var(--space-4)"),
		prop("min-width", "9rem"),
		prop("padding-left", "var(--space-4)"),
		prop("border-left", "var(--border-hairline)"),
	)
	rule(".rhy-stat",
		prop("display", "flex"),
		prop("flex-direction", "column"),
		prop("gap", "var(--space-1)"),
	)
	// Stat labels use the app's shared `.stat-label` garnish: the 12-13px metadata
	// band (a bare 11px sits below it and reads as texture rather than text — the
	// exact drift rules_dp_type.go was written to correct) with the 0.05em uppercase
	// tracking every other stat tile in the app carries.
	rule(".rhy-stat-label",
		prop("font-size", "var(--font-size-sm)"),
		prop("color", "var(--text-dim)"),
		prop("text-transform", "uppercase"),
		prop("letter-spacing", "0.05em"),
	)
	// …and the value takes the shared `.stat-value` weight/tracking, so a figure on
	// this surface reads at the same level as a figure on any other stat tile. The
	// size stays 20px: the rail sits beside the band rather than owning a tile, and
	// it is not this page's ONE hero value.
	rule(".rhy-stat-value",
		prop("font-size", "var(--font-size-xl)"),
		prop("font-weight", "var(--font-weight-semibold)"),
		prop("letter-spacing", "-0.015em"),
		prop("font-variant-numeric", "tabular-nums"),
	)
}

// registerRhythmStrips emits the overdue, review, and findings strips plus the
// shared row/badge/tag primitives.
func registerRhythmStrips() {
	// Posting-mode + evidence badges, shared across sections.
	rule(".rhy-badge",
		prop("display", "inline-flex"),
		prop("align-items", "center"),
		prop("gap", "var(--space-1)"),
		prop("font-size", "var(--font-size-xs)"),
		prop("font-weight", "var(--font-weight-semibold)"),
		prop("padding", "var(--space-1) var(--space-2)"),
		prop("border-radius", "var(--radius-pill)"),
		prop("border", "var(--border-hairline)"),
		prop("color", "var(--text-dim)"),
		prop("white-space", "nowrap"),
	)
	rule(".rhy-badge.is-auto",
		prop("border-color", "color-mix(in srgb, var(--accent) 45%, var(--border))"),
		prop("color", "var(--accent)"),
	)
	rule(".rhy-badge.is-watch",
		prop("border-style", "dashed"),
	)

	// Overdue strip — the one place (with a negative pinch) red is allowed.
	rule(".rhy-overdue",
		prop("border-color", "color-mix(in srgb, var(--danger) 40%, var(--border))"),
		prop("background", "color-mix(in srgb, var(--danger) 6%, var(--bg-card))"),
	)
	rule(".rhy-overdue-head",
		prop("display", "flex"),
		prop("align-items", "center"),
		prop("gap", "var(--space-2)"),
		prop("font-weight", "var(--font-weight-semibold)"),
		prop("color", "var(--danger)"),
		prop("margin-bottom", "var(--space-3)"),
	)
	rule(".rhy-row",
		prop("display", "flex"),
		prop("align-items", "center"),
		prop("gap", "var(--space-3)"),
		prop("padding", "var(--space-2) 0"),
		prop("border-top", "var(--border-hairline)"),
	)
	rule(".rhy-row:first-of-type",
		prop("border-top", "0"),
	)
	rule(".rhy-row-main",
		prop("display", "flex"),
		prop("flex-direction", "column"),
		prop("gap", "var(--space-1)"),
		prop("min-width", "0"),
		prop("flex", "1 1 auto"),
	)
	rule(".rhy-row-name",
		prop("font-weight", "var(--font-weight-semibold)"),
		prop("overflow", "hidden"),
		prop("text-overflow", "ellipsis"),
		prop("white-space", "nowrap"),
	)
	rule(".rhy-row-meta",
		prop("font-size", "var(--font-size-xs)"),
		prop("color", "var(--text-dim)"),
	)
	rule(".rhy-row-amt",
		prop("font-variant-numeric", "tabular-nums"),
		prop("font-weight", "var(--font-weight-semibold)"),
		prop("white-space", "nowrap"),
	)
	rule(".rhy-row-actions",
		prop("display", "flex"),
		prop("align-items", "center"),
		prop("gap", "var(--space-2)"),
		prop("flex-shrink", "0"),
	)

	// Review strip — the provenance trust ladder.
	rule(".rhy-review-group + .rhy-review-group",
		prop("margin-top", "var(--space-4)"),
		prop("padding-top", "var(--space-4)"),
		prop("border-top", "var(--border-hairline)"),
	)
	rule(".rhy-group-head",
		prop("display", "flex"),
		prop("align-items", "center"),
		prop("gap", "var(--space-2)"),
		prop("font-size", "var(--font-size-sm)"),
		prop("font-weight", "var(--font-weight-semibold)"),
		prop("margin-bottom", "var(--space-2)"),
	)
	rule(".rhy-smark",
		prop("display", "inline-flex"),
		prop("align-items", "center"),
		prop("gap", "var(--space-1)"),
		prop("font-size", "var(--font-size-xs)"),
		prop("font-weight", "var(--font-weight-semibold)"),
		prop("padding", "var(--space-1) var(--space-2)"),
		prop("border-radius", "var(--radius-pill)"),
		prop("color", "var(--accent)"),
		prop("background", "color-mix(in srgb, var(--accent) 12%, transparent)"),
	)
	rule(".rhy-smark.is-plus",
		prop("color", "var(--text)"),
		prop("background", "color-mix(in srgb, var(--accent) 22%, transparent)"),
		prop("border", "1px solid color-mix(in srgb, var(--accent) 45%, var(--border))"),
	)
	rule(".rhy-cand",
		prop("padding", "var(--space-2) 0"),
		prop("border-top", "var(--border-hairline)"),
	)
	rule(".rhy-cand:first-of-type",
		prop("border-top", "0"),
	)
	rule(".rhy-cand-top",
		prop("display", "flex"),
		prop("align-items", "center"),
		prop("gap", "var(--space-3)"),
	)
	rule(".rhy-cand-name",
		prop("font-weight", "var(--font-weight-semibold)"),
		prop("flex", "1 1 auto"),
		prop("min-width", "0"),
	)
	rule(".rhy-cand-ev",
		prop("font-size", "var(--font-size-xs)"),
		prop("color", "var(--text-dim)"),
		prop("margin", "var(--space-1) 0 0"),
	)
	rule(".rhy-cand-reason",
		prop("font-size", "var(--font-size-xs)"),
		prop("color", "var(--text-dim)"),
		prop("font-style", "italic"),
		prop("margin", "var(--space-1) 0 0"),
	)
	// A block nested INSIDE a section takes the scale's one-step-down 8px
	// (--radius-lg) so the nesting reads, and follows the app's reduce-border rule:
	// an inner object inside an already-bordered, elevated panel drops its own box
	// and separates with the shared subtle-lift background instead (--bg-elev sits
	// above --bg-card in both themes).
	rule(".rhy-ev-list",
		prop("margin", "var(--space-2) 0 0"),
		prop("padding", "var(--space-2) var(--space-3)"),
		prop("list-style", "none"),
		prop("background", "color-mix(in srgb, var(--bg-elev) 48%, transparent)"),
		prop("border", "0"),
		prop("border-radius", "var(--radius-lg)"),
		prop("font-size", "var(--font-size-xs)"),
		prop("font-variant-numeric", "tabular-nums"),
	)
	rule(".rhy-ev-list li",
		prop("display", "flex"),
		prop("justify-content", "space-between"),
		prop("gap", "var(--space-3)"),
		prop("padding", "var(--space-1) 0"),
		prop("color", "var(--text-dim)"),
	)
	// The paged candidate region is bounded so the review strip can never
	// dominate the viewport, whatever the page size or how many the detector
	// found. The pager + opt-in footer sit OUTSIDE this scroll region.
	// Sized so a DEFAULT page (5 candidates) fits whole — a shorter bound clipped
	// the last card mid-row, which read as a candidate with a missing evidence
	// line. Larger page sizes still scroll, so the strip stays bounded.
	rule(".rhy-review-page",
		prop("max-height", "44rem"),
		prop("overflow-y", "auto"),
	)
	// The demoted ("weaker") signals, listed in Detection preferences — the place
	// the review strip's header sends you. Bounded and scrollable: on a long
	// history there are dozens, and they must not push the preferences form's own
	// controls off the modal.
	rule(".rhy-weak-list",
		prop("margin", "var(--space-2) 0 0"),
		prop("padding", "var(--space-2) var(--space-3)"),
		prop("list-style", "none"),
		prop("max-height", "18rem"),
		prop("overflow-y", "auto"),
		prop("background", "color-mix(in srgb, var(--bg-elev) 48%, transparent)"),
		prop("border", "0"),
		prop("border-radius", "var(--radius-lg)"),
	)
	rule(".rhy-weak-list li",
		prop("display", "flex"),
		prop("flex-direction", "column"),
		prop("gap", "var(--space-1)"),
		prop("padding", "var(--space-1) 0"),
		prop("border-top", "var(--border-hairline)"),
	)
	rule(".rhy-weak-list li:first-child",
		prop("border-top", "0"),
	)
	rule(".rhy-weak-name",
		prop("font-size", "var(--font-size-xs)"),
		prop("font-weight", "var(--font-weight-semibold)"),
		prop("color", "var(--text)"),
	)
	rule(".rhy-weak-ev",
		prop("font-size", "var(--font-size-xs)"),
		prop("color", "var(--text-dim)"),
	)
	// The rejected list carries a verb per row, so its rows read across rather
	// than down: name on the left, the way back on the right.
	rule(".rhy-hidden-list li",
		prop("flex-direction", "row"),
		prop("align-items", "center"),
		prop("justify-content", "space-between"),
		prop("gap", "var(--space-3)"),
	)
	// The disabled opt-in reads as one unavailable control, not an enabled button
	// contradicted by the sentence beside it.
	rule(".rhy-review-foot.is-disabled .btn[disabled]",
		prop("opacity", "0.5"),
		prop("cursor", "not-allowed"),
	)
	rule(".rhy-review-foot",
		prop("margin-top", "var(--space-4)"),
		prop("padding-top", "var(--space-3)"),
		prop("border-top", "var(--border-hairline)"),
		prop("display", "flex"),
		prop("align-items", "center"),
		prop("gap", "var(--space-3)"),
		prop("flex-wrap", "wrap"),
	)

	// Findings strip.
	rule(".rhy-finding",
		prop("display", "flex"),
		prop("align-items", "center"),
		prop("gap", "var(--space-3)"),
		prop("padding", "var(--space-2) 0"),
		prop("border-top", "var(--border-hairline)"),
	)
	rule(".rhy-finding:first-of-type",
		prop("border-top", "0"),
	)
	rule(".rhy-finding-ic",
		prop("flex-shrink", "0"),
		prop("color", "var(--warn)"),
	)
	rule(".rhy-finding-ic.is-alarm",
		prop("color", "var(--danger)"),
	)
	rule(".rhy-finding-text",
		prop("flex", "1 1 auto"),
		prop("min-width", "0"),
		prop("font-size", "var(--font-size-sm)"),
	)

	// Utilities toolbar.
	rule(".rhy-tools",
		prop("display", "flex"),
		prop("align-items", "center"),
		prop("gap", "var(--space-2)"),
		prop("flex-wrap", "wrap"),
	)
	rule(".rhy-tools-spacer",
		prop("flex", "1 1 auto"),
	)
}

// registerRhythmAgenda emits the up-next agenda: the view toggle plus the dense
// compact list. The CALENDAR view reuses the shared .cal-grid rules from the
// bills surface (kept intact), so only the compact list needs new chrome.
func registerRhythmAgenda() {
	rule(".rhy-agenda-list",
		prop("display", "flex"),
		prop("flex-direction", "column"),
	)
	// The date track is sized by its own longest value (auto = max-content),
	// never by a guessed width: "Aug 15, 2026" does not fit in a fixed 4.2rem, and
	// a nowrap date in a too-small track spills straight into the name beside it
	// with no gap at all. The name column is the flexible one (minmax(0, 1fr)), so
	// letting the date take exactly what it needs costs the row nothing.
	rule(".rhy-ag-row",
		prop("display", "grid"),
		prop("grid-template-columns", "auto minmax(0, 1fr) auto auto"),
		prop("align-items", "center"),
		prop("gap", "var(--space-3)"),
		prop("padding", "var(--space-2) 0"),
		prop("border-top", "var(--border-hairline)"),
	)
	rule(".rhy-ag-row:first-of-type",
		prop("border-top", "0"),
	)
	// Month heading: the quiet divider that makes a monthly bill appearing twice in
	// the window read as two months rather than two charges.
	rule(".rhy-ag-month",
		prop("font-size", "var(--font-size-xs)"),
		prop("font-weight", "var(--font-weight-semibold)"),
		prop("letter-spacing", "0.04em"),
		prop("text-transform", "uppercase"),
		prop("color", "var(--text-dim)"),
		prop("padding", "var(--space-3) 0 var(--space-1)"),
		prop("border-top", "var(--border-hairline)"),
	)
	rule(".rhy-ag-month:first-of-type",
		prop("border-top", "0"),
		prop("padding-top", "0"),
	)
	// The heading already draws the separating line, so the row beneath it must not
	// draw a second one right under it.
	rule(".rhy-ag-month + .rhy-ag-row",
		prop("border-top", "0"),
	)
	rule(".rhy-ag-row.is-overdue .rhy-ag-date",
		prop("color", "var(--danger)"),
	)
	rule(".rhy-ag-date",
		prop("font-size", "var(--font-size-xs)"),
		prop("font-weight", "var(--font-weight-semibold)"),
		prop("color", "var(--text-dim)"),
		prop("white-space", "nowrap"),
	)
	rule(".rhy-ag-body",
		prop("display", "flex"),
		prop("align-items", "center"),
		prop("gap", "var(--space-2)"),
		prop("min-width", "0"),
	)
	rule(".rhy-ag-name",
		prop("font-weight", "var(--font-weight-medium)"),
		prop("overflow", "hidden"),
		prop("text-overflow", "ellipsis"),
		prop("white-space", "nowrap"),
	)
	rule(".rhy-ag-amt",
		prop("font-variant-numeric", "tabular-nums"),
		prop("font-weight", "var(--font-weight-semibold)"),
		prop("white-space", "nowrap"),
		prop("text-align", "right"),
	)
	rule(".rhy-ag-verb",
		prop("display", "flex"),
		prop("justify-content", "flex-end"),
		prop("min-width", "0"),
	)
	// Density: when the app is in compact density, tighten the row rhythm.
	rule("[data-density=\"compact\"] .rhy-ag-row",
		prop("padding", "var(--space-1) 0"),
	)
	// CALENDAR view: the same agenda data as a month grid, carrying REAL amounts
	// on the days (never bare dots) with income distinguished by the accent.
	rule(".rhy-cal-cell",
		prop("display", "flex"),
		prop("flex-direction", "column"),
		prop("align-items", "flex-start"),
		prop("gap", "var(--space-1)"),
		prop("min-height", "4.4rem"),
		prop("padding", "var(--space-1) var(--space-1)"),
		prop("overflow", "hidden"),
	)
	rule(".rhy-cal-day",
		prop("font-size", "var(--font-size-xs)"),
		prop("color", "var(--text-dim)"),
		prop("font-variant-numeric", "tabular-nums"),
	)
	rule(".rhy-cal-cell.today .rhy-cal-day",
		prop("color", "var(--text)"),
		prop("font-weight", "var(--font-weight-semibold)"),
	)
	// One in-cell entry: the name (truncated) plus its amount, so the grid says
	// WHAT is due, not just how much.
	rule(".rhy-cal-item",
		prop("display", "flex"),
		prop("align-items", "baseline"),
		prop("justify-content", "space-between"),
		prop("gap", "var(--space-1)"),
		prop("width", "100%"),
		prop("min-width", "0"),
		prop("font-size", "var(--font-size-xs)"),
		prop("color", "var(--text-dim)"),
	)
	rule(".rhy-cal-name",
		prop("min-width", "0"),
		prop("overflow", "hidden"),
		prop("text-overflow", "ellipsis"),
		prop("white-space", "nowrap"),
	)
	rule(".rhy-cal-amt",
		prop("flex-shrink", "0"),
		prop("font-variant-numeric", "tabular-nums"),
	)
	// Days that have already gone by say what HAPPENED. Settled obligations
	// recede (struck amount, dimmed); ones that went by unpaid take the amber
	// warning tone — red stays reserved for the overdue strip and a negative
	// cushion.
	rule(".rhy-cal-item.is-done",
		prop("opacity", "0.75"),
	)
	rule(".rhy-cal-item.is-done .rhy-cal-amt",
		prop("text-decoration", "line-through"),
	)
	// Missed is the only past state that makes an accusation, so it must not be
	// separable from settled/unknown by hue alone — at cell size, a dimmed grey and
	// an amber are easy to mistake for one another. Weight carries it too.
	rule(".rhy-cal-item.is-missed",
		prop("color", "var(--warn)"),
		prop("opacity", "1"),
		prop("font-weight", "var(--font-weight-semibold)"),
	)
	// Past, with nothing known about it either way: history, receding. No claim
	// is made, so no colour is spent.
	rule(".rhy-cal-item.is-past",
		prop("opacity", "0.6"),
	)
	rule(".rhy-cal-item.is-in",
		prop("color", "var(--accent)"),
		prop("font-weight", "var(--font-weight-semibold)"),
	)
	rule(".rhy-cal-more",
		prop("font-size", "var(--font-size-xs)"),
		prop("color", "var(--text-dim)"),
		prop("opacity", "0.8"),
	)
	rule(".rhy-ag-fit",
		prop("font-size", "var(--font-size-xs)"),
		prop("color", "var(--text-dim)"),
	)
	rule(".rhy-ag-fit.is-over",
		prop("color", "var(--warn)"),
	)
}

// registerRhythmRoster emits the lineup roster: lenses, the weight-first claim
// rows with a %-of-outflow spine, chips, and the watching-after-cancellation
// tail group.
func registerRhythmRoster() {
	rule(".rhy-lenses",
		prop("display", "flex"),
		prop("align-items", "center"),
		prop("gap", "var(--space-1)"),
		prop("flex-wrap", "wrap"),
	)
	rule(".rhy-lens",
		prop("padding", "var(--space-1) var(--space-3)"),
		prop("border-radius", "var(--radius-pill)"),
		prop("border", "var(--border-hairline)"),
		prop("background", "transparent"),
		prop("color", "var(--text-dim)"),
		prop("font-size", "var(--font-size-xs)"),
		prop("cursor", "pointer"),
	)
	// A lens is a FILTER CHIP, and the app reserves a solid accent fill for the one
	// beneficial primary action per region (rules_dp_color.go). So the selected lens
	// speaks the shared filter-chip dialect from rules_dp_controls.go — the same one
	// the notification triage and to-do view chips use: a subtle accent tint, accent
	// ink tuned for contrast on that tint, and a 2px inset accent marker rail
	// standing in for a check. Selection stays unmistakable without a green button
	// appearing where no action lives.
	rule(".rhy-lens.is-on",
		prop("background", "color-mix(in srgb, var(--accent) 14%, transparent)"),
		prop("border-color", "transparent"),
		prop("color", "var(--accent-ink, var(--accent))"),
		prop("box-shadow", "inset 2px 0 0 var(--accent)"),
	)
	rule(".rhy-lens-sub",
		prop("margin-left", "auto"),
		prop("font-size", "var(--font-size-xs)"),
		prop("color", "var(--text-dim)"),
	)
	rule(".rhy-roster-list",
		prop("display", "flex"),
		prop("flex-direction", "column"),
	)
	rule(".rhy-claim",
		prop("display", "grid"),
		prop("grid-template-columns", "8rem minmax(0, 1fr) auto auto"),
		prop("align-items", "center"),
		prop("gap", "var(--space-3)"),
		prop("padding", "var(--space-2) 0"),
		prop("border-top", "var(--border-hairline)"),
	)
	rule(".rhy-claim:first-of-type",
		prop("border-top", "0"),
	)
	// The scannable weight spine: a share-of-outflow bar under a tiny percent.
	rule(".rhy-spine",
		prop("display", "flex"),
		prop("flex-direction", "column"),
		prop("gap", "var(--space-1)"),
	)
	rule(".rhy-spine-pct",
		prop("font-size", "var(--font-size-xs)"),
		prop("color", "var(--text-dim)"),
		prop("font-variant-numeric", "tabular-nums"),
	)
	rule(".rhy-spine-track",
		prop("height", "0.35rem"),
		prop("border-radius", "var(--radius-pill)"),
		prop("background", "var(--bg)"),
		prop("overflow", "hidden"),
	)
	rule(".rhy-spine-fill",
		prop("height", "100%"),
		prop("border-radius", "var(--radius-pill)"),
		prop("background", "var(--text-dim)"),
		prop("opacity", "0.55"),
	)
	rule(".rhy-claim-main",
		prop("display", "flex"),
		prop("flex-direction", "column"),
		prop("gap", "var(--space-1)"),
		prop("min-width", "0"),
	)
	rule(".rhy-claim-head",
		prop("display", "flex"),
		prop("align-items", "center"),
		prop("gap", "var(--space-2)"),
		prop("flex-wrap", "wrap"),
	)
	rule(".rhy-claim-name",
		prop("font-weight", "var(--font-weight-semibold)"),
	)
	rule(".rhy-claim-meta",
		prop("font-size", "var(--font-size-xs)"),
		prop("color", "var(--text-dim)"),
	)
	rule(".rhy-chip",
		prop("display", "inline-flex"),
		prop("align-items", "center"),
		prop("gap", "var(--space-1)"),
		prop("font-size", "var(--font-size-xs)"),
		prop("padding", "var(--space-1) var(--space-2)"),
		prop("border-radius", "var(--radius-pill)"),
		prop("border", "var(--border-hairline)"),
		prop("color", "var(--text-dim)"),
	)
	rule(".rhy-chip.is-anchor",
		prop("cursor", "pointer"),
	)
	rule(".rhy-chip.is-creep",
		prop("color", "var(--warn)"),
		prop("border-color", "color-mix(in srgb, var(--warn) 40%, var(--border))"),
	)
	rule(".rhy-claim-amt",
		prop("text-align", "right"),
		prop("min-width", "0"),
	)
	rule(".rhy-claim-per",
		prop("font-weight", "var(--font-weight-semibold)"),
		prop("font-variant-numeric", "tabular-nums"),
		prop("white-space", "nowrap"),
	)
	rule(".rhy-claim-cad",
		prop("font-size", "var(--font-size-xs)"),
		prop("color", "var(--text-dim)"),
		prop("white-space", "nowrap"),
	)
	rule(".rhy-watch-group",
		prop("margin-top", "var(--space-3)"),
	)
	rule(".rhy-watch-summary",
		prop("cursor", "pointer"),
		prop("color", "var(--text-dim)"),
		prop("font-size", "var(--font-size-sm)"),
		prop("padding", "var(--space-2) 0"),
	)
}

// registerRhythmBreakpoints stacks the surface at the pane-based thresholds:
// at 966 the hero drops its stat rail beneath the band and the agenda/roster
// grids relax; at 710 everything single-columns and rows compress.
func registerRhythmBreakpoints() {
	ruleContentMax(contentGrid4, ".rhy-hero",
		prop("grid-template-columns", "1fr"),
	)
	ruleContentMax(contentGrid4, ".rhy-stats",
		prop("flex-direction", "row"),
		prop("flex-wrap", "wrap"),
		prop("gap", "var(--space-5)"),
		prop("padding-left", "0"),
		prop("padding-top", "var(--space-4)"),
		prop("border-left", "0"),
		prop("border-top", "var(--border-hairline)"),
	)
	ruleContentMax(contentGrid1, ".rhy-claim",
		prop("grid-template-columns", "5rem minmax(0, 1fr) auto"),
		prop("gap", "var(--space-2)"),
	)
	// Below the single-column threshold the spine's bar is noise — keep the
	// percent, drop the track to reclaim width.
	ruleContentMax(contentGrid1, ".rhy-spine-track",
		prop("display", "none"),
	)
	ruleContentMax(contentGrid1, ".rhy-ag-row",
		prop("grid-template-columns", "auto minmax(0, 1fr) auto"),
		prop("gap", "var(--space-2)"),
	)
	// The trailing verb wraps under on the tightest widths rather than crushing
	// the name column.
	ruleContentMax(contentGrid1, ".rhy-ag-verb",
		prop("grid-column", "2 / -1"),
		prop("justify-content", "flex-start"),
	)
}
