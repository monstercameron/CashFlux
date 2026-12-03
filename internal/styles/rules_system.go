// SPDX-License-Identifier: MIT

package styles

// registerSystemSurface emits the shared host for the redesigned system pages
// (/help, /about, /appearance): the auto-row bento grid in the Understand
// language. Hero/section/takeaway chrome reuses the shared rpt-*/debt-* rules.
// Registered from Register().
func registerSystemSurface() {
	rule(".bento.bento-sys",
		prop("grid-template-rows", "auto"),
		prop("grid-auto-rows", "auto"),
	)
	rule(".bento.bento-sys > .w",
		prop("height", "auto"),
		prop("min-height", "0"),
		prop("overflow", "visible"),
	)
	// Prose sections keep a readable measure.
	rule(".bento-sys .sys-prose",
		prop("max-width", "62ch"),
		prop("display", "flex"),
		prop("flex-direction", "column"),
		prop("gap", "var(--space-2)"),
	)
	// The setup checklist's step rows: tick column + label.
	rule(".sys-step",
		prop("display", "flex"),
		prop("align-items", "center"),
		prop("gap", "var(--space-3)"),
		prop("padding", "var(--space-1) 0"),
	)
	rule(".sys-step-mark",
		prop("width", "1.25rem"),
		prop("text-align", "center"),
		prop("flex-shrink", "0"),
	)
	// The tabbed settings panel's strip breathes under the flip header.
	rule(".set-tab-strip",
		prop("position", "sticky"),
		prop("top", "0"),
		prop("z-index", "5"),
		prop("background", "var(--bg-card)"),
		prop("padding-top", "var(--space-1)"),
	)
	// The routed /settings page hosts the same form in the content column: a
	// readable form measure, and the strip re-sticks BELOW the page's sticky
	// top bar (the modal's top:0 would wedge it underneath) so a long tab —
	// Household, Alerts — can switch tabs from anywhere in the scroll. 3.5rem
	// is the topbar's min-height, the same offset the ledger tables' sticky
	// headers use (--dt-sticky-top).
	rule(".settings-page",
		prop("max-width", "72rem"),
		prop("margin", "0 auto"),
		prop("padding-bottom", "var(--space-5)"),
	)
	rule(".settings-page .set-tab-strip",
		prop("top", "3.5rem"),
		prop("background", "var(--bg)"),
		prop("padding-top", "0"),
	)

	// ── Sidebar footer (shell.go HouseholdCard) ──────────────────────────────────
	// A tidy, intentional footer: the household identity, a local-first privacy
	// assurance, and a meta row (About & privacy / version), grouped under a hairline
	// so the foot of the rail reads as one deliberate block rather than loose lines.
	rule(".rail-foot-info",
		prop("display", "flex"),
		prop("flex-direction", "column"),
		prop("gap", "var(--space-3)"),
		prop("margin-top", "var(--space-4)"),
		prop("padding-top", "var(--space-3)"),
		prop("padding-bottom", "var(--space-2)"),
		prop("border-top", "var(--border-hairline)"),
	)
	// Collapsed rail: hide the whole footer block as a unit (the old per-element
	// hide rules targeted direct span/a children this wrapper now nests).
	rule("aside.rail.collapsed .rail-foot-info",
		prop("display", "none"),
	)
	rule(".rail-foot-hh",
		prop("display", "flex"),
		prop("flex-direction", "column"),
		prop("gap", "var(--space-1)"),
	)
	rule(".rail-foot-hh-name",
		prop("font-family", "var(--font-serif)"),
		prop("font-size", "var(--font-size-sm)"),
		prop("font-weight", "var(--font-weight-semibold)"),
		prop("line-height", "1.2"),
		prop("color", "var(--text-dim)"),
	)
	rule(".rail-foot-hh-sub",
		prop("font-size", "var(--font-size-xs)"),
		prop("line-height", "1.2"),
		prop("color", "var(--text-faint)"),
		prop("font-variant-numeric", "tabular-nums"),
	)
	// The privacy assurance: a small lock glyph beside a muted two-line note.
	rule(".rail-foot-privacy",
		prop("display", "flex"),
		prop("align-items", "flex-start"),
		prop("gap", "var(--space-2)"),
		prop("font-size", "var(--font-size-xs)"),
		prop("line-height", "1.4"),
		prop("color", "var(--text-dim)"),
	)
	rule(".rail-foot-privacy svg",
		prop("color", "var(--text-faint)"),
		prop("margin-top", "var(--space-1)"),
	)
	// Meta row: About & privacy pinned left, version pinned right, on one baseline.
	rule(".rail-foot-meta",
		prop("display", "flex"),
		prop("align-items", "center"),
		prop("justify-content", "space-between"),
		prop("gap", "var(--space-2)"),
	)
	rule(".rail-foot-about",
		prop("font-size", "var(--font-size-xs)"),
		prop("color", "var(--text-faint)"),
		prop("text-decoration", "none"),
		prop("transition", "color var(--motion-fast) var(--ease-standard)"),
	)
	rule(".rail-foot-about:hover",
		prop("color", "var(--text)"),
		prop("text-decoration", "underline"),
	)
	rule(".rail-foot .app-version",
		prop("font-size", "var(--font-size-xs)"),
		prop("color", "var(--text-faint)"),
		prop("font-variant-numeric", "tabular-nums"),
		prop("letter-spacing", "0.02em"),
	)

	// Workspace switcher — styled like the app's standard select control: a bordered
	// box that stacks an uppercase heading ("Workspace") over the selected option
	// (colour dot + name) with a trailing chevron, so both the label and the value read.
	// The identity row. NOT a bordered box: it used to be one, sitting directly
	// above the filter's identical box, so the two read as a pair of form fields
	// and neither said which mattered. A switcher is a menu trigger — it earns a
	// background on hover and shows nothing at rest.
	rule(".ws-switch-trigger",
		prop("width", "100%"),
		prop("display", "flex"),
		prop("align-items", "center"),
		prop("gap", "var(--space-2)"),
		prop("padding", "var(--space-2) var(--space-3)"),
		prop("margin", "var(--space-2) var(--space-2) 0"),
		prop("width", "calc(100% - 1rem)"),
		prop("border", "0"),
		prop("border-radius", "var(--radius-md)"),
		prop("background", "transparent"),
		prop("cursor", "pointer"),
		prop("text-align", "left"),
		prop("transition", "background var(--motion-fast) var(--ease-standard)"),
	)
	rule(".ws-switch-trigger:hover", prop("background", "var(--hover)"))
	rule(".ws-switch-trigger[aria-expanded=\"true\"]", prop("background", "var(--hover)"))
	rule(".ws-switch-text",
		prop("flex", "1 1 auto"),
		prop("min-width", "0"),
		prop("display", "flex"),
		prop("flex-direction", "column"),
		prop("line-height", "1.25"),
	)
	rule(".ws-switch-name",
		prop("font-size", "var(--font-size-sm)"),
		prop("font-weight", "var(--font-weight-semibold)"),
		prop("color", "var(--text)"),
		prop("white-space", "nowrap"),
		prop("overflow", "hidden"),
		prop("text-overflow", "ellipsis"),
	)
	// The chevron is the quietest thing here until you reach for it: the row's job
	// is to STATE the household, and a permanently dark arrow beside it advertises
	// a menu nobody opens most sessions.
	rule(".ws-switch-chev",
		prop("flex", "0 0 auto"),
		prop("width", "1rem"),
		prop("height", "1rem"),
		prop("color", "var(--text-faint)"),
		prop("opacity", "0"),
		prop("transition", "opacity var(--motion-fast) var(--ease-standard)"),
	)
	rule(".ws-switch-trigger:hover .ws-switch-chev, .ws-switch-trigger:focus-visible .ws-switch-chev, .ws-switch-trigger[aria-expanded=\"true\"] .ws-switch-chev",
		prop("opacity", "1"),
	)
}
