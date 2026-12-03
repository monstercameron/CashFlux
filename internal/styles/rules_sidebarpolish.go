// SPDX-License-Identifier: MIT

package styles

// registerSidebarPolish emits the token-only visual redesign for the primary
// navigation sidebar (aside.rail) in both expanded and collapsed icon-rail
// modes. Zero hardcoded hex colors — every surface, border, and state derives
// from canonical CSS variables.
func registerSidebarPolish() {
	const (
		hair     = "1px solid color-mix(in srgb, var(--border) 70%, transparent)"
		hairSoft = "1px solid color-mix(in srgb, var(--border) 55%, transparent)"
	)

	// --- Sidebar Shell & Brand Header -------------------------------------------
	rule("aside.rail",
		background("color-mix(in srgb, var(--bg-card) 84%, var(--bg))"),
		borderRight("1px solid var(--border)"),
	)
	rule("aside.rail .railhead",
		padding("0 1rem"),
		borderBottom(hair),
	)
	rule("aside.rail .railhead > span:first-child",
		boxShadow("0 2px 8px color-mix(in srgb, var(--accent) 28%, transparent)"),
	)

	// --- Workspace Switcher Card ------------------------------------------------
	rule("aside.rail .ws-switch",
		padding("0.65rem 0.7rem 0.3rem"),
		borderBottom("none"),
	)
	rule("aside.rail .ws-switch-trigger",
		margin("0"),
		width("100%"),
		padding("0.48rem 0.65rem"),
		borderRadius("var(--radius-lg)"),
		border(hair),
		background("color-mix(in srgb, var(--bg-elev) 65%, transparent)"),
		transition("background-color 0.14s ease, border-color 0.14s ease"),
	)
	rule("aside.rail .ws-switch-trigger:hover, aside.rail .ws-switch-trigger[aria-expanded=\"true\"]",
		background("var(--bg-elev)"),
		borderColor("color-mix(in srgb, var(--accent) 38%, var(--border))"),
	)
	rule("aside.rail .ws-switch-name",
		fontSize("var(--font-size-sm)"),
		fontWeight("var(--font-weight-semibold)"),
		letterSpacing("-0.01em"),
	)
	rule("aside.rail .ws-switch-sub",
		fontSize("var(--font-size-xs)"),
		color("var(--text-dim)"),
	)
	rule("aside.rail .ws-switch-chev",
		opacity("0.55"),
		transition("opacity 0.14s ease, transform 0.14s ease"),
	)
	rule("aside.rail .ws-switch-trigger:hover .ws-switch-chev, aside.rail .ws-switch-trigger[aria-expanded=\"true\"] .ws-switch-chev",
		opacity("1"),
	)

	// --- Compact Sync Status Pill -----------------------------------------------
	rule("aside.rail .sync-chip",
		margin("0.15rem 0.7rem 0.35rem"),
		padding("0.34rem 0.65rem"),
		borderRadius("var(--radius-md)"),
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-medium)"),
		fontVariantNumeric("tabular-nums"),
		transition("background-color 0.14s ease, border-color 0.14s ease"),
	)
	rule("aside.rail .sync-chip.sync-warn",
		background("color-mix(in srgb, var(--warn) 10%, var(--bg))"),
		border("1px solid color-mix(in srgb, var(--warn) 28%, var(--border))"),
	)
	rule("aside.rail .sync-chip.sync-warn:hover",
		background("color-mix(in srgb, var(--warn) 16%, var(--bg))"),
		borderColor("color-mix(in srgb, var(--warn) 45%, var(--border))"),
	)

	// --- Recessed Jump-to Search Field ------------------------------------------
	rule("aside.rail .railsearch",
		padding("0.2rem 0.7rem 0.55rem"),
	)
	rule("aside.rail .railsearch-icon",
		left("1.3rem"),
		color("var(--text-faint)"),
	)
	rule("aside.rail .railsearch-input",
		height("2.1rem"),
		paddingLeft("2rem"),
		paddingRight("1.85rem"),
		borderRadius("var(--radius-lg)"),
		border(hair),
		background("color-mix(in srgb, var(--bg) 68%, var(--bg-elev))"),
		fontSize("var(--font-size-sm)"),
		transition("background-color 0.14s ease, border-color 0.14s ease, box-shadow 0.14s ease"),
	)
	rule("aside.rail .railsearch:hover .railsearch-input",
		borderColor("color-mix(in srgb, var(--text-dim) 32%, var(--border))"),
		background("color-mix(in srgb, var(--bg) 52%, var(--bg-elev))"),
	)
	rule("aside.rail .railsearch-input:focus, aside.rail .railsearch-input:focus-visible",
		background("var(--bg-elev)"),
		borderColor("var(--accent)"),
		boxShadow("0 0 0 3px color-mix(in srgb, var(--accent) 16%, transparent)"),
	)

	// --- Unified Nav Rows, Active State, Pin Star & Quiet Keycaps ---------------
	rule("aside.rail .rail-nav",
		padding("0.35rem 0.65rem 0.75rem"),
		gap("0.15rem"),
	)
	rule("aside.rail .rail-sec-head",
		padding("0.25rem 0.55rem 0.3rem"),
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		letterSpacing("0.08em"),
		color("var(--text-faint)"),
	)
	rule("aside.rail .rail-pinned",
		gap("0.125rem"),
		paddingBottom("0.55rem"),
		marginBottom("0.35rem"),
		borderBottom(hairSoft),
	)
	// Full-width row highlight so the trailing pin star or overflow menu sits
	// inside the pill instead of floating outside in the right gutter.
	rule("aside.rail .nav-row",
		borderRadius("var(--radius-lg)"),
		paddingRight("0.25rem"),
		transition("background-color 0.14s ease, box-shadow 0.14s ease"),
	)
	rule("aside.rail .nav-row:hover",
		background("var(--hover)"),
	)
	rule("aside.rail .nav-row:has(> a.active)",
		background("color-mix(in srgb, var(--accent) 11%, var(--bg-elev))"),
		boxShadow("inset 0 0 0 1px color-mix(in srgb, var(--accent) 22%, transparent)"),
	)
	rule("aside.rail .nav-row > a.nv",
		minHeight("2.2rem"),
		padding("0.36rem 0.55rem"),
		gap("0.6rem"),
		borderRadius("var(--radius-lg)"),
		background("transparent"),
		fontSize("var(--font-size-sm)"),
		color("var(--text-dim)"),
		transition("color 0.14s ease"),
	)
	rule("aside.rail .nav-row:hover > a.nv",
		background("transparent"),
		color("var(--text)"),
	)
	rule("aside.rail .nav-row > a.nv.active",
		background("transparent"),
		color("var(--text)"),
		fontWeight("var(--font-weight-semibold)"),
	)
	rule("aside.rail .nav-row > a.nv.active > svg",
		color("var(--accent)"),
	)
	// Quiet Alt+1..9 keycaps at rest; gently brighten on row hover/active.
	rule("aside.rail .nav-alt-hint",
		fontSize("var(--font-size-xs)"),
		fontVariantNumeric("tabular-nums"),
		color("var(--text-faint)"),
		background("transparent"),
		borderColor("transparent"),
		opacity("0.45"),
		transition("opacity 0.14s ease, border-color 0.14s ease, background-color 0.14s ease, color 0.14s ease"),
	)
	rule("aside.rail .nav-row:hover .nav-alt-hint, aside.rail .nav-row:has(> a.active) .nav-alt-hint",
		opacity("0.88"),
		color("var(--text-dim)"),
		borderColor("color-mix(in srgb, var(--border) 80%, transparent)"),
		background("color-mix(in srgb, var(--bg) 55%, transparent)"),
	)
	// In Pinned, collapse the hidden star's width at rest so labels and shortcut
	// digits align flush; smoothly reveal inside the row pill on hover/focus.
	rule("aside.rail .rail-pinned .nav-row .nav-pin",
		width("0"),
		overflow("hidden"),
		padding("0"),
		opacity("0"),
		transition("width 0.14s ease, opacity 0.14s ease, color 0.14s ease"),
	)
	rule("aside.rail .rail-pinned .nav-row:hover .nav-pin, aside.rail .rail-pinned .nav-row:focus-within .nav-pin",
		width("1.5rem"),
		opacity("1"),
	)

	// --- Collapsible Browse Sections & My Pages ---------------------------------
	rule("aside.rail button.rail-subhead.rail-section",
		padding("0.4rem 0.55rem"),
		borderRadius("var(--radius-md)"),
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		color("var(--text-dim)"),
		transition("background-color 0.14s ease, color 0.14s ease"),
	)
	rule("aside.rail button.rail-subhead.rail-section:hover",
		background("var(--hover)"),
		color("var(--text)"),
	)
	rule("aside.rail .cp-nav-group",
		marginTop("0.4rem"),
		paddingTop("0.45rem"),
		borderTop(hairSoft),
	)
	// Reveal custom-page overflow menu on hover/focus/open so long page names
	// get full breathing room at rest.
	rule("aside.rail .cp-row-more",
		width("0"),
		padding("0"),
		overflow("hidden"),
		opacity("0"),
		borderRadius("var(--radius-sm)"),
		transition("width 0.14s ease, opacity 0.14s ease, color 0.14s ease"),
	)
	rule("aside.rail .nav-row:hover .cp-row-more, aside.rail .nav-row:focus-within .cp-row-more, aside.rail .cp-row-more[aria-expanded=\"true\"]",
		width("1.65rem"),
		padding("0.25rem"),
		opacity("1"),
	)
	rule("aside.rail .cp-new-page",
		marginTop("0.2rem"),
		minHeight("2.1rem"),
		padding("0.35rem 0.55rem"),
		borderRadius("var(--radius-lg)"),
		fontSize("var(--font-size-sm)"),
		color("var(--text-dim)"),
		transition("background-color 0.14s ease, color 0.14s ease"),
	)
	rule("aside.rail .cp-new-page:hover",
		background("var(--hover)"),
		color("var(--text)"),
	)

	// --- Grounded Sticky Footer -------------------------------------------------
	rule("aside.rail .rail-foot",
		padding("0.45rem 0.65rem"),
		borderTop(hair),
		background("color-mix(in srgb, var(--bg-card) 92%, var(--bg))"),
		flexShrink("0"),
	)
	rule("aside.rail .rail-collapse-btn",
		width("1.9rem"),
		height("1.9rem"),
		borderRadius("var(--radius-md)"),
		border("1px solid transparent"),
		color("var(--text-dim)"),
		transition("background-color 0.14s ease, border-color 0.14s ease, color 0.14s ease"),
	)
	rule("aside.rail .rail-collapse-btn:hover",
		background("var(--hover)"),
		borderColor(hair),
		color("var(--text)"),
	)

	// --- Collapsed Icon-Rail Parity ---------------------------------------------
	// Center every collapsed-rail element (brand mark, workspace initial, sync
	// pill, nav icons, collapse button) on one exact vertical axis.
	rule("aside.rail.collapsed .railhead",
		padding("0"),
		justifyContent("center"),
		gap("0"),
	)
	rule("aside.rail.collapsed .ws-switch",
		padding("0.5rem 0 0.25rem"),
		display("flex"),
		justifyContent("center"),
	)
	rule("aside.rail.collapsed .ws-switch-trigger",
		width("2.125rem"),
		height("2.125rem"),
		margin("0"),
		padding("0"),
		justifyContent("center"),
		alignItems("center"),
		borderRadius("var(--radius-lg)"),
		border(hair),
		background("color-mix(in srgb, var(--bg-elev) 75%, transparent)"),
	)
	rule("aside.rail.collapsed .ws-switch-trigger:hover",
		borderColor("color-mix(in srgb, var(--accent) 42%, var(--border))"),
		background("var(--bg-elev)"),
	)
	rule("aside.rail.collapsed .sync-chip",
		width("2.125rem"),
		height("1.35rem"),
		margin("0.1rem auto 0.35rem"),
		padding("0"),
		justifyContent("center"),
		alignItems("center"),
		borderRadius("var(--radius-pill)"),
	)
	rule("aside.rail.collapsed .sync-chip .sync-dot",
		width("0.45rem"),
		height("0.45rem"),
		margin("0"),
	)
	rule("aside.rail.collapsed .rail-nav",
		padding("0.35rem 0.45rem 0.75rem"),
	)
	rule("aside.rail.collapsed .nav-row",
		paddingRight("0"),
		justifyContent("center"),
	)
	rule("aside.rail.collapsed .nav-row > a.nv",
		justifyContent("center"),
		padding("0.45rem"),
	)
	rule("aside.rail.collapsed .cp-row-more",
		display("none"),
	)
	rule("aside.rail.collapsed .rail-foot",
		padding("0.45rem 0"),
		display("flex"),
		justifyContent("center"),
	)
	rule("aside.rail.collapsed .rail-collapse-row",
		justifyContent("center"),
	)
}
