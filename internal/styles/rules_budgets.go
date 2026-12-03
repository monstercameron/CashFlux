// SPDX-License-Identifier: MIT

package styles

// registerBudgetsSurface emits the /budgets zero-based "by source" income-basis
// ledger: a grouped, tactile list of the household's income categories, each an
// include / hold-aside toggle with its last-month amount, under a live "budgeting
// against $X" total. It reuses the page's existing zbb vocabulary (uppercase micro-
// labels, tabular figures, the accent/positive/faint tones) so the new control reads
// as part of the same surface rather than a bolted-on panel. Registered after the
// generated sheet, so equal-specificity refinements win.
func registerBudgetsSurface() {
	// A named token for the savings allocation tone, so it inherits theme handling like
	// every other surface color instead of a bare literal hex (a soft indigo that stays
	// distinct from the green --accent used for expenses).
	rule(":root", customProp("--accent-savings", "#8b7cf6"))
	// The ledger is a quiet inset panel: it groups the sources visually and gives the
	// toggles a surface to sit on, distinct from the demoted spend bar below.
	rule(".zbb-sources",
		marginTop("var(--space-1)"),
		padding("var(--space-2) var(--space-3) var(--space-2)"),
		background("var(--bg-elev)"),
		border("var(--border-hairline)"),
		borderRadius("var(--radius)"),
	)
	// Header row: title on the left, bulk include / hold-aside actions on the right.
	rule(".zbb-sources-head",
		display("flex"),
		alignItems("baseline"),
		justifyContent("space-between"),
		gap("var(--space-3)"),
		paddingBottom("var(--space-1)"),
	)
	rule(".zbb-sources-title",
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		letterSpacing("0.06em"),
		textTransform("uppercase"),
		color("var(--text-faint)"),
	)
	rule(".zbb-sources-actions",
		display("flex"),
		alignItems("baseline"),
		gap("var(--space-2)"),
		prop("flex-shrink", "0"),
	)
	rule(".zbb-sources-act",
		background("transparent"),
		border("0"),
		padding("0"),
		cursor("pointer"),
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		color("var(--accent)"),
	)
	rule(".zbb-sources-act:hover", textDecoration("underline"))
	rule(".zbb-sources-actsep",
		color("var(--text-faint)"),
		fontSize("var(--font-size-xs)"),
	)
	// The running total row, under the header: the figure the checked rows sum to, plus
	// how many sources are included.
	rule(".zbb-sources-total",
		display("flex"),
		alignItems("baseline"),
		flexWrap("wrap"),
		gap("var(--space-1) var(--space-2)"),
		paddingBottom("var(--space-2)"),
		borderBottom("var(--border-hairline)"),
	)
	rule(".zbb-sources-total-cap",
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		letterSpacing("0.03em"),
		textTransform("uppercase"),
		color("var(--text-faint)"),
	)
	rule(".zbb-sources-total-val",
		fontSize("var(--font-size-lg)"),
		fontWeight("var(--font-weight-semibold)"),
		color("var(--accent)"),
	)
	rule(".zbb-sources-count", fontSize("var(--font-size-xs)"))
	// Cap the height once the list is long, so a household with many income categories
	// scrolls the ledger instead of stretching the modal past the viewport.
	rule(".zbb-sources-rows",
		display("flex"),
		flexDirection("column"),
		maxHeight("264px"),
		overflowY("auto"),
	)
	// One income source. Default (unchecked) is the held-aside state — muted, so the
	// eye lands on what IS funding the budget.
	rule(".zbb-source",
		display("flex"),
		alignItems("center"),
		gap("var(--space-2)"),
		padding("var(--space-2) var(--space-1)"),
		cursor("pointer"),
		borderTop("var(--border-hairline)"),
		color("var(--text-faint)"),
	)
	rule(".zbb-sources-rows .zbb-source:first-child",
		borderTop("0"),
	)
	rule(".zbb-source:hover",
		background("var(--bg-card)"),
	)
	rule(".zbb-source .cf-check",
		flexShrink("0"),
	)
	rule(".zbb-source-name",
		flex("1"),
		minWidth("0"),
		overflow("hidden"),
		textOverflow("ellipsis"),
		whiteSpace("nowrap"),
		fontWeight("var(--font-weight-medium)"),
	)
	rule(".zbb-source-aside",
		flexShrink("0"),
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		letterSpacing("0.04em"),
		textTransform("uppercase"),
		color("var(--text-faint)"),
	)
	rule(".zbb-source-amt",
		flexShrink("0"),
		fontWeight("var(--font-weight-semibold)"),
		color("var(--text-faint)"),
	)
	// A category with no income last month: a plain italic note, not a figure — so it
	// reads as "nothing here" rather than a source you forgot to include.
	rule(".zbb-source-none",
		fontSize("var(--font-size-xs)"),
		fontStyle("italic"),
		fontWeight("var(--font-weight-regular)"),
	)
	// Included: the source counts toward the budget — name reads full-strength, its
	// amount in the positive (money-in) tone, and the held-aside tag is gone.
	rule(".zbb-source.is-in",
		color("var(--text)"),
	)
	rule(".zbb-source.is-in .zbb-source-name",
		color("var(--text)"),
	)
	rule(".zbb-source.is-in .zbb-source-amt",
		color("var(--money-positive)"),
		fontWeight("var(--font-weight-semibold)"),
	)
	rule(".zbb-sources-empty",
		margin("0"),
		padding("var(--space-2) var(--space-1)"),
		fontSize("var(--font-size-sm)"),
	)

	// --- zero-based hero: header row + allocation bar + legend --------------------
	// The eyebrow label and the income button share the top row so the action reads as
	// part of the hero rather than a stray button.
	rule(".zbb-hero-top",
		display("flex"),
		alignItems("center"),
		justifyContent("space-between"),
		gap("var(--space-3)"),
	)
	// A quiet caption above the bar naming the income pool it splits.
	rule(".zbb-alloc-cap",
		display("flex"),
		alignItems("baseline"),
		flexWrap("wrap"),
		gap("var(--space-1) var(--space-2)"),
		marginTop("var(--space-3)"),
	)
	rule(".zbb-alloc-cap-label",
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		letterSpacing("0.05em"),
		textTransform("uppercase"),
		color("var(--text-faint)"),
	)
	rule(".zbb-alloc-cap-val",
		fontSize("var(--font-size-md)"),
		fontWeight("var(--font-weight-semibold)"),
		color("var(--text)"),
	)
	rule(".zbb-alloc-cap-note",
		fontSize("var(--font-size-xs)"),
		color("var(--text-dim)"),
	)
	// A non-clipping wrapper positions the income marker so its tick can protrude past
	// the bar (which clips its own segments).
	rule(".zbb-alloc-wrap",
		position("relative"),
		marginTop("var(--space-2)"),
	)
	// The allocation bar: income split into expenses, savings, and the unassigned gap.
	// The track color is the "empty" tone, so any rounding remainder reads as gap.
	rule(".zbb-alloc",
		position("relative"),
		display("flex"),
		height("16px"),
		overflow("hidden"),
		borderRadius("var(--radius)"),
		background("color-mix(in srgb, var(--text-faint) 26%, transparent)"),
	)
	rule(".zbb-alloc-seg",
		height("100%"),
		transition("width var(--wonder-dur) var(--wonder-var(--ease-standard))"),
	)
	rule(".zbb-alloc-seg.is-exp", background("var(--accent)"))
	// A hairline (inset shadow) separates savings from the expenses segment beside it.
	rule(".zbb-alloc-seg.is-sav",
		background("var(--accent-savings)"),
		prop("box-shadow", "inset 1px 0 0 var(--bg-card)"),
	)
	// The unassigned segment uses the same tone as its legend dot, so "still open" reads
	// as a real color in both the bar and the legend (not just the empty track).
	rule(".zbb-alloc-seg.is-gap", background("color-mix(in srgb, var(--text-faint) 45%, transparent)"))
	// Income reference marker: a vertical tick showing where actual income runs out, so
	// the fill past it (when over-assigned) reads as the overage.
	rule(".zbb-alloc-marker",
		position("absolute"),
		top("-2px"),
		bottom("-2px"),
		width("2px"),
		marginLeft("calc(var(--space-1) * -1)"),
		background("var(--text)"),
		prop("box-shadow", "0 0 0 1px var(--bg-card)"),
	)
	// The legend ties each amount to its bar color.
	rule(".zbb-legend",
		display("flex"),
		flexWrap("wrap"),
		gap("var(--space-1) var(--space-4)"),
		marginTop("var(--space-2)"),
	)
	rule(".zbb-legend-item",
		display("flex"),
		alignItems("baseline"),
		gap("var(--space-2)"),
	)
	rule(".zbb-legend-dot",
		width("0.6rem"),
		height("0.6rem"),
		borderRadius("var(--radius)"),
		prop("flex-shrink", "0"),
		prop("align-self", "center"),
	)
	rule(".zbb-legend-dot.is-exp", background("var(--accent)"))
	rule(".zbb-legend-dot.is-sav", background("var(--accent-savings)"))
	rule(".zbb-legend-dot.is-gap", background("color-mix(in srgb, var(--text-faint) 45%, transparent)"))
	// The over-assigned swatch is a vertical tick (matching the bar's income marker), not
	// a round dot — it reads as a threshold reading, not an additive fourth slice.
	rule(".zbb-legend-dot.is-over",
		width("2px"),
		height("0.85rem"),
		borderRadius("0"),
		background("var(--text)"),
		prop("box-shadow", "0 0 0 1px var(--bg-card)"),
	)
	rule(".zbb-legend-label",
		fontSize("var(--font-size-xs)"),
		color("var(--text-dim)"),
	)
	rule(".zbb-legend-val",
		fontSize("var(--font-size-sm)"),
		fontWeight("var(--font-weight-semibold)"),
		color("var(--text)"),
	)
	// The over-assigned legend figure reads in the danger tone (matches the headline).
	rule(".zbb-legend-val-over", color("var(--money-negative)"))

	// --- the income button (page) + the basis modal (config lives in the modal) -----
	rule(".zbb-basis-open",
		prop("flex-shrink", "0"),
	)
	// Simple/envelope summary: the income context line + the income button on one row.
	rule(".budget-basis-row",
		display("flex"),
		alignItems("center"),
		justifyContent("space-between"),
		flexWrap("wrap"),
		gap("var(--space-2) var(--space-4)"),
		marginTop("var(--space-2)"),
	)
	rule(".zbb-basis-modal",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-2)"),
		padding("var(--space-1) var(--space-1)"),
	)
	rule(".zbb-basis-modal-help",
		margin("0"),
		fontSize("var(--font-size-md)"),
		lineHeight("1.45"),
	)

	// --- 2026-07-12 refinements: sort picker, formulas modal, top-up funding, add template ---

	// Toolbar: budgets now uses the shared two-row .filter-toolbar (matching the
	// transactions/accounts toolbar). It has no free-text search, so the primary row
	// carries the two view-shaping pickers (budgeting method + sort). They share the
	// line — each grows equally — and each picker's <select> fills its pill so the two
	// controls read as one deliberate row instead of two small huddled capsules.
	rule(".budgets-tb .filter-toolbar-primary",
		flexWrap("wrap"),
	)
	rule(".budgets-tb .filter-toolbar-primary .fctrl",
		flex("1 1 0"),
		minWidth("13rem"),
	)
	rule(".budgets-tb .filter-toolbar-primary .fctrl .fctrl-select",
		flex("1 1 auto"),
		width("auto"),
	)

	// Formulas modal: copyable variable → value rows.
	rule(".budget-formulas",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-2)"),
		marginTop("var(--space-2)"),
	)
	rule(".budget-formula-row",
		display("flex"),
		alignItems("center"),
		gap("var(--space-3)"),
		padding("var(--space-2) var(--space-3)"),
		border("var(--border-hairline)"),
		borderRadius("var(--radius-lg)"),
		background("var(--bg-card)"),
	)
	// The variable name is itself a click-to-copy control, monospace + accent so it reads
	// as a code token.
	rule(".budget-formula-name",
		flex("1"),
		minWidth("0"),
		prop("font-family", "var(--font-mono)"),
		fontSize("var(--font-size-sm)"),
		color("var(--accent)"),
		background("transparent"),
		border("0"),
		padding("0"),
		prop("text-align", "left"),
		cursor("pointer"),
		overflow("hidden"),
		textOverflow("ellipsis"),
		whiteSpace("nowrap"),
	)
	rule(".budget-formula-name:hover", textDecoration("underline"))
	rule(".budget-formula-val",
		prop("font-variant-numeric", "tabular-nums"),
		fontWeight("var(--font-weight-semibold)"),
		color("var(--text)"),
		whiteSpace("nowrap"),
	)
	rule(".budget-formula-copy",
		flexShrink("0"),
		padding("var(--space-1) var(--space-2)"),
	)

	// Top-up: "fund from other budgets" checklist.
	rule(".budget-topup-cover",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-2)"),
		marginTop("var(--space-2)"),
		padding("var(--space-3) var(--space-3)"),
		border("var(--border-hairline)"),
		borderRadius("var(--radius-lg)"),
		background("var(--hover)"),
	)
	rule(".budget-topup-src",
		display("flex"),
		alignItems("center"),
		gap("var(--space-2)"),
		padding("var(--space-1) var(--space-1)"),
		cursor("pointer"),
	)
	rule(".budget-topup-src .row-main",
		flexDirection("row"),
		alignItems("baseline"),
		justifyContent("space-between"),
		gap("var(--space-2)"),
		flex("1"),
		minWidth("0"),
	)

	// Add-budget: the 50/30/20 template banner + the "or" divider.
	rule(".budget-add-tmpl",
		display("flex"),
		alignItems("center"),
		justifyContent("space-between"),
		gap("var(--space-4)"),
		padding("var(--space-3) var(--space-4)"),
		border("var(--border-hairline)"),
		borderRadius("var(--radius-lg)"),
		background("var(--hover)"),
	)
	rule(".budget-add-tmpl-title",
		display("block"),
		fontWeight("var(--font-weight-semibold)"),
		color("var(--text)"),
	)
	rule(".budget-add-tmpl .btn", flexShrink("0"))
	// The banner's start-from actions: the 50/30/20 button + the copy-existing select
	// stack as one right-aligned group.
	rule(".budget-add-tmpl-actions",
		display("flex"),
		flexDirection("column"),
		alignItems("stretch"),
		gap("var(--space-2)"),
		flexShrink("0"),
	)
	// Category-fate + owner-scope hints: quiet one-liners directly under their fields.
	rule(".budget-cat-fate, .budget-owner-hint",
		display("block"),
		fontSize("var(--font-size-xs)"),
		lineHeight("1.35"),
		marginTop("calc(var(--space-2) * -1)"),
	)
	// 50/30/20 review list: one checkbox row per proposal, amount right-aligned.
	rule(".budget-tmpl-rows",
		display("flex"),
		flexDirection("column"),
		margin("var(--space-2) 0"),
		border("var(--border-hairline)"),
		borderRadius("var(--radius-lg)"),
		overflow("hidden"),
	)
	rule(".budget-tmpl-row",
		display("flex"),
		alignItems("center"),
		gap("var(--space-3)"),
		padding("var(--space-2) var(--space-3)"),
		cursor("pointer"),
		borderBottom("1px solid color-mix(in srgb, var(--border) 55%, transparent)"),
	)
	rule(".budget-tmpl-row:last-child", borderBottom("0"))
	rule(".budget-tmpl-row:hover", background("var(--hover)"))
	rule(".budget-tmpl-name",
		flex("1 1 auto"),
		minWidth("0"),
		overflow("hidden"),
		textOverflow("ellipsis"),
		whiteSpace("nowrap"),
	)
	rule(".budget-tmpl-amt",
		fontVariantNumeric("tabular-nums"),
		fontWeight("var(--font-weight-semibold)"),
		whiteSpace("nowrap"),
	)
	rule(".budget-tmpl-total",
		margin("var(--space-1) 0 0"),
		textAlign("right"),
		fontWeight("var(--font-weight-semibold)"),
		color("var(--text)"),
	)
	rule(".budget-add-or",
		display("flex"),
		alignItems("center"),
		gap("var(--space-3)"),
		margin("var(--space-1) 0"),
		color("var(--text-dim)"),
		fontSize("var(--font-size-xs)"),
		textTransform("uppercase"),
		letterSpacing("0.06em"),
	)
	rule(".budget-add-or::before, .budget-add-or::after",
		content("\"\""),
		flex("1"),
		height("1px"),
		background("var(--border)"),
	)

	// G1: the inline limit editor inside the card's loader bar. The limit figure is a
	// quiet button (dotted underline on hover signals "editable in place"); editing
	// swaps it for a compact number input + save/cancel.
	rule(".budget-limit-btn",
		prop("appearance", "none"),
		background("transparent"),
		border("0"),
		padding("0"),
		margin("0"),
		font("inherit"),
		color("inherit"),
		cursor("pointer"),
		borderRadius("var(--radius-sm)"),
		textDecoration("underline"),
		prop("text-decoration-style", "dotted"),
		prop("text-decoration-color", "transparent"),
		prop("text-underline-offset", "3px"),
		transition("text-decoration-color var(--motion-fast) var(--ease-standard)"),
	)
	rule(".budget-limit-btn:hover",
		prop("text-decoration-color", "var(--text-dim)"),
	)
	rule(".budget-limit-btn:focus-visible",
		outline("2px solid var(--accent)"),
		outlineOffset("2px"),
	)
	rule(".budget-limit-editform",
		display("inline-flex"),
		alignItems("center"),
		gap("var(--space-1)"),
	)
	rule(".budget-limit-editform .budget-limit-input",
		width("110px"),
		minHeight("28px"),
		padding("var(--space-1) var(--space-2)"),
		fontSize("var(--font-size-md)"),
		fontVariantNumeric("tabular-nums"),
	)
	rule(".budget-limit-editform .btn",
		minHeight("28px"),
		padding("var(--space-1) var(--space-2)"),
	)
	// The "base limit" tag: shown while editing when carry/boost make the cap differ
	// from the base, so the button→input number swap reads as intentional.
	rule(".budget-limit-basetag",
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		letterSpacing("0.05em"),
		textTransform("uppercase"),
		color("var(--text-faint)"),
		whiteSpace("nowrap"),
	)

	// C1: the edit form's link-out to the dedicated tracked-categories editor.
	rule(".budget-edit-cats-link",
		display("flex"),
		alignItems("center"),
		justifyContent("space-between"),
		gap("var(--space-3)"),
		padding("var(--space-2) var(--space-3)"),
		border("var(--border-dashed)"),
		borderRadius("var(--radius-lg)"),
	)

	// G8: the "Unbudgeted spending" strip — an invitation to budget the categories
	// that are actually taking money this month. Quiet dashed frame so it reads as an
	// offer, not another data card.
	rule(".budget-unbudgeted",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-2)"),
		margin("var(--space-4) 0 var(--space-2)"),
		padding("var(--space-3) var(--space-4)"),
		border("var(--border-dashed)"),
		borderRadius("var(--radius-lg)"),
	)
	rule(".budget-unbudgeted-head",
		display("flex"),
		alignItems("baseline"),
		gap("var(--space-3)"),
		flexWrap("wrap"),
	)
	rule(".budget-unbudgeted-title",
		fontWeight("var(--font-weight-semibold)"),
		color("var(--text)"),
	)
	rule(".budget-unbudgeted-chips",
		display("flex"),
		flexWrap("wrap"),
		gap("var(--space-2)"),
	)
	rule(".budget-unbudgeted-chip",
		prop("appearance", "none"),
		display("inline-flex"),
		alignItems("center"),
		gap("var(--space-2)"),
		padding("var(--space-2) var(--space-3)"),
		border("var(--border-hairline)"),
		borderRadius("var(--radius-pill)"),
		background("var(--bg-elev)"),
		color("var(--text)"),
		font("inherit"),
		fontSize("var(--font-size-md)"),
		cursor("pointer"),
		transition("border-color var(--motion-fast) var(--ease-standard), background var(--motion-fast) var(--ease-standard)"),
	)
	rule(".budget-unbudgeted-chip:hover",
		borderColor("var(--accent)"),
		background("color-mix(in srgb, var(--accent) 10%, var(--bg-elev))"),
	)
	rule(".budget-unbudgeted-chip:focus-visible",
		outline("2px solid var(--accent)"),
		outlineOffset("2px"),
	)
	rule(".budget-unbudgeted-cta",
		display("inline-flex"),
		alignItems("center"),
		gap("var(--space-1)"),
		fontWeight("var(--font-weight-semibold)"),
		color("var(--accent)"),
		whiteSpace("nowrap"),
	)

	// Budget-card notes line reuses the /accounts .acct-notes treatment; a touch of
	// separation from the metadata above.
	rule(".budget-notes", marginTop("var(--space-2)"))

	// Notes modal: the textarea grows to fill the modal so there's room to write. The
	// scroll region is a flex column; the labeled field and its textarea both flex-grow.
	rule(".budget-notes-scroll > .labeled-field",
		flex("1"),
		display("flex"),
		flexDirection("column"),
		minHeight("0"),
	)
	// Sized to the notes people actually write — a sentence or two — rather than to
	// the modal. A ten-line empty box oversold how much was expected and made the
	// silent close after Save read as more suspicious than it needed to. It stays
	// resizable, so a genuinely long note is still comfortable to write and review;
	// shrinking the box while forbidding resize would have traded one problem for
	// another.
	rule(".budget-notes-scroll textarea",
		flex("1"),
		width("100%"),
		minHeight("5.5rem"),
		prop("resize", "vertical"),
	)
	// The remove control sits apart from Cancel/Save, hard left, so a destructive
	// action is never adjacent to the primary one.
	rule(".budget-notes-foot .budget-notes-remove",
		marginRight("auto"),
		color("var(--danger)"),
	)

	// --- Sweep-leftovers config modal ------------------------------------------------
	// The "Budgets to sweep" participation list is a bordered inset box (like the top-up
	// funding checklist), scrolling once a household has many budgets so it never balloons
	// the modal. Each row is an aligned checkbox + name with a quiet hover.
	rule(".sweep-budgets",
		display("flex"),
		flexDirection("column"),
		maxHeight("15rem"),
		overflowY("auto"),
		border("var(--border-hairline)"),
		borderRadius("var(--radius-lg)"),
		background("var(--bg-elev)"),
		padding("var(--space-1) var(--space-2)"),
	)
	rule(".sweep-check-row",
		display("flex"),
		alignItems("center"),
		gap("var(--space-3)"),
		padding("var(--space-2) var(--space-2)"),
		borderRadius("var(--radius-md)"),
		cursor("pointer"),
		color("var(--text)"),
		transition("background var(--motion-fast) var(--ease-standard)"),
	)
	rule(".sweep-check-row:hover",
		background("var(--bg-card)"),
	)
	rule(".sweep-check-row .t-body",
		flex("1"),
		minWidth("0"),
		overflow("hidden"),
		textOverflow("ellipsis"),
		whiteSpace("nowrap"),
	)

	// --- Age of Money stat (budgets summary) -----------------------------------------
	// YNAB's signature buffer metric, surfaced as a calm insight card just under the
	// spend bar. An accent spine on the left marks it as a distinct read without
	// shouting; the day count borrows the page's serif hero-figure signature so it
	// speaks the same typographic language as the spent/left figures above it.
	rule(".budget-agemoney",
		// A subordinate INSIGHT strip, not a fourth hero stat — sits under the
		// SPENT/BUDGETED/LEFT hero with a quiet accent stripe and a compact figure.
		marginTop("var(--space-2)"),
		padding("var(--space-2) var(--space-3)"),
		background("var(--bg-elev)"),
		border("var(--border-hairline)"),
		prop("border-left", "2px solid var(--accent)"),
		borderRadius("var(--radius)"),
	)
	rule(".budget-agemoney-head",
		display("flex"),
		alignItems("baseline"),
		justifyContent("space-between"),
		gap("var(--space-3)"),
	)
	rule(".budget-agemoney-label",
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		letterSpacing("0.06em"),
		textTransform("uppercase"),
		color("var(--text-faint)"),
	)
	// The figure: a large serif numeral (the app's clearest typographic signature) with
	// a small unit word riding the baseline beside it.
	rule(".budget-agemoney-fig",
		display("flex"),
		alignItems("baseline"),
		gap("var(--space-1)"),
		marginTop("var(--space-2)"),
	)
	rule(".budget-agemoney-num",
		// Serif (consistent with the budget hero figures) but sized as an insight, not a
		// hero — clearly smaller than the 2rem SPENT/BUDGETED/LEFT numbers above it.
		prop("font-family", "var(--font-serif)"),
		fontSize("var(--font-size-xl)"),
		fontWeight("var(--font-weight-semibold)"),
		letterSpacing("-0.01em"),
		prop("line-height", "1"),
		prop("font-variant-numeric", "tabular-nums"),
		color("var(--text)"),
	)
	// Tone the count by buffer health: a healthy buffer reads positive-green; a tight
	// one takes the on-brand accent — calm, never the danger red of an error.
	rule(".budget-agemoney-fig.is-healthy .budget-agemoney-num", color("var(--money-positive)"))
	rule(".budget-agemoney-fig.is-tight .budget-agemoney-num", color("var(--accent)"))
	rule(".budget-agemoney-unit",
		fontSize("var(--font-size-md)"),
		fontWeight("var(--font-weight-semibold)"),
		color("var(--text-dim)"),
	)
	rule(".budget-agemoney-explain",
		marginTop("var(--space-1)"),
		fontSize("var(--font-size-sm)"),
		color("var(--text-dim)"),
		prop("line-height", "1.4"),
	)

	// Sinking-fund shortfall alert: the sibling of the red .budget-over-banner, in the
	// caution amber — nothing is overspent yet, the PLAN doesn't add up. One icon, a bold
	// shortfall headline over a plain-English body, and the review action pinned right.
	rule(".budget-fundshort",
		display("flex"),
		alignItems("center"),
		gap("var(--space-3)"),
		padding("var(--space-3) var(--space-4)"),
		margin("var(--space-3) 0"),
		borderRadius("var(--radius-lg)"),
		borderLeft("4px solid var(--warn)"),
		background("color-mix(in srgb, var(--warn) 10%, var(--bg-elev))"),
	)
	rule(".budget-fundshort-icon", color("var(--warn)"))
	rule(".budget-fundshort-main",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-1)"),
		prop("flex", "1 1 auto"),
		minWidth("0"),
	)
	rule(".budget-fundshort-title",
		fontWeight("var(--font-weight-semibold)"),
		fontSize("var(--font-size-md)"),
		color("var(--text)"),
	)
	rule(".budget-fundshort-body",
		fontSize("var(--font-size-sm)"),
		color("var(--text-dim)"),
		prop("line-height", "1.4"),
	)
	rule(".budget-fundshort-btn", prop("flex", "0 0 auto"), whiteSpace("nowrap"))

	// Historical (last-month overlay) fills are NEUTRAL: green is reserved for healthy
	// LIVE progress and amber for live warnings, so last month's spend renders as a
	// quiet theme-agnostic gray band. Overruns keep danger red — a fact is a fact,
	// whenever it happened. (Design critique: green was doing too many jobs.)
	rule(".bar-fill.is-hist",
		background("color-mix(in srgb, var(--text) 22%, transparent)"),
		boxShadow("none"),
	)
	// Over-budget overage segment on the summary band (2026-07-19): when spending
	// passes the cap, the track rescales to SPENT — the cap sits at limit/spent
	// (the fill's 2px right edge marks it) and this striped segment fills the rest
	// of the track, sized to the overshoot. The under-cap fill keeps the healthy
	// accent; the stripes reuse the app's diagonal over-budget hazard idiom
	// (rules_budgetovercalm.go) in the danger tone.
	// The under-cap fill in the over state pins to the app's semantic GREEN
	// (--money-positive, green in both themes) at a near-flat alpha, so it reads
	// as solidly green as the To-do/Goals bands (Cam 2026-07-19). The base fill's
	// accent gradient fades to 15% alpha — fine for short fills, but stretched
	// to ~80% width beside vivid danger stripes it went murky and stopped reading
	// "healthy up to the cap".
	rule(".budget-loader.is-over .budget-loader-fill",
		background("linear-gradient(90deg, color-mix(in srgb, var(--money-positive) 34%, transparent), color-mix(in srgb, var(--money-positive) 26%, transparent))"),
		borderRight("2px solid color-mix(in srgb, var(--money-positive) 80%, transparent)"),
	)
	rule(".budget-loader-overage",
		position("absolute"),
		top("0"),
		bottom("0"),
		zIndex("0"),
		pointerEvents("none"),
		prop("background", "repeating-linear-gradient(45deg,"+
			" color-mix(in srgb, var(--danger) 34%, transparent) 0,"+
			" color-mix(in srgb, var(--danger) 34%, transparent) 6px,"+
			" color-mix(in srgb, var(--danger) 12%, transparent) 6px,"+
			" color-mix(in srgb, var(--danger) 12%, transparent) 12px)"),
		transition("left var(--motion-data) var(--var(--ease-standard)-standard), width var(--motion-data) var(--var(--ease-standard)-standard)"),
	)
	rule(".budget-loader-fill.is-hist",
		background("linear-gradient(90deg, color-mix(in srgb, var(--text) 18%, transparent), color-mix(in srgb, var(--text) 9%, transparent))"),
		borderRight("2px solid color-mix(in srgb, var(--text) 40%, transparent)"),
	)
	// The LAST MONTH tag follows: a neutral chip, not the accent used for live/healthy.
	rule(".bento-budgets .budget-lastmonth-tag",
		color("var(--text-dim)"),
		background("color-mix(in srgb, var(--text) 10%, transparent)"),
	)

	// Compact density: the budget list as a LEDGER — one hairline row per budget with a
	// left state stripe, a mini meter, and tabular figures. The card layout's job is
	// depth; this one's is span (fifteen categories without scrolling).
	rule(".budget-clist",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-2)"),
	)
	// FIXED data columns (2026-07-19): only name + bar flex; amount, left-phrase,
	// chip, and kebab hold constant widths. Each row is its own grid, so the old
	// max-content columns measured each row's own text — bars started/ended at
	// different x per row and the amounts never formed a column. Widths: amt fits
	// "$00,000.00 / $00,000.00" at type-14 tabular; left fits "$0,000.00 left";
	// chip fits the widest pill ("Over budget").
	// The floors used to be 8rem (name) and 9rem (bar), which — with four fixed
	// tracks, five gaps and the row's padding — put the row's MINIMUM at ~832px
	// inside a 763px container. Over-constrained by construction, so the kebab
	// column was clipped at the card's edge at any ordinary window width and the
	// row scrolled inside itself (Cam, 2026-08-31).
	//
	// The two flexible tracks give the width back: a name needs enough to say
	// something (5rem, then it ellipsizes), and the BAR is the one cell that can
	// vanish without losing information — its numbers are printed beside it. The
	// chip track grows 7rem → 8.5rem instead, because 7rem never fitted its own
	// widest label ("Period just started" renders at 130px), so a wide status
	// overflowed leftwards into the amount beside it.
	rule(".budget-crow",
		display("grid"),
		alignItems("center"),
		gap("var(--space-3)"),
		padding("var(--space-2) var(--space-3) var(--space-2) var(--space-3)"),
		border("var(--border-hairline)"),
		borderLeft("3px solid var(--border)"),
		borderRadius("var(--radius-lg)"),
		background("var(--bg-card)"),
	)
	// The name cell: title + optional note marker + optional rollover badge sharing
	// one grid cell; the title ellipsizes first, the markers never wrap or shrink.
	// overflow:hidden is the structural guarantee, not a nicety. Three separate
	// bugs in this cell were all "something painted outside its box": a note button
	// squeezed to width 0 whose 16px icon still drew over its neighbour, and a
	// 168px pill in a 151px cell spilling 87px across the progress bar. Each was
	// fixed at its source, but the cell should not depend on every future marker
	// getting its own sizing right (Cam, 2026-08-31). Popovers are portalled to
	// <body>, so nothing that needs to escape this box lives inside it.
	rule(".budget-crow-head",
		display("flex"),
		alignItems("center"),
		gap("var(--space-2)"),
		minWidth("0"),
		overflow("hidden"),
	)
	// min-width was 0, which let the title be squeezed out ENTIRELY: the
	// "part funded by a goal" pill is 148px and does not shrink, so in a 128px
	// name cell the only flexible thing — the title — collapsed to zero and two
	// budgets rendered with no name at all, just a pill (Cam, 2026-08-31). A floor
	// keeps a readable stub; the title ellipsizes into it rather than disappearing.
	rule(".budget-crow-head .budget-crow-name",
		flex("0 1 auto"),
		minWidth("3.5rem"),
	)
	// Markers hold their natural width again. Letting them shrink did stop the
	// title being squeezed to nothing, but it traded that for markers ellipsized to
	// single letters — a "Rolls over" badge reading "R" and a goal pill reading "p"
	// say less than no badge at all. The room comes from dropping a whole COLUMN at
	// narrow widths instead (see the five-track rule below); the title's own
	// min-width is what now guarantees it survives.
	rule(".budget-crow-head > :not(.budget-crow-name)",
		flexShrink("0"),
	)
	rule(".budget-crow.is-over", borderLeftColor("var(--danger)"))
	rule(".budget-crow.is-near", borderLeftColor("var(--warn)"))
	rule(".budget-crow.is-risk", borderLeftColor("var(--warn)"))
	rule(".budget-crow.is-ontrack", borderLeftColor("color-mix(in srgb, var(--accent) 55%, var(--border))"))
	rule(".budget-crow-name",
		fontWeight("var(--font-weight-semibold)"),
		fontSize("var(--font-size-md)"),
		color("var(--text)"),
		overflow("hidden"),
		textOverflow("ellipsis"),
		whiteSpace("nowrap"),
		textAlign("left"),
	)
	rule("button.budget-crow-name",
		background("transparent"),
		border("0"),
		padding("0"),
		margin("0"),
		font("inherit"),
		cursor("pointer"),
	)
	rule(".budget-crow-bar",
		position("relative"),
		height("8px"),
		borderRadius("var(--radius-pill)"),
		background("var(--bg-elev)"),
		border("var(--border-hairline)"),
		overflow("hidden"),
	)
	rule(".budget-crow-bar .bar-fill",
		position("absolute"),
		top("0"),
		left("0"),
		bottom("0"),
		height("100%"),
		borderRadius("0"),
		boxShadow("none"),
	)
	// Numeric cells right-align inside their fixed columns so decimals stack into
	// true columns across rows (tabular numerals do the digit work).
	rule(".budget-crow-amt",
		fontSize("var(--font-size-md)"),
		whiteSpace("nowrap"),
		fontVariantNumeric("tabular-nums"),
		textAlign("right"),
		justifySelf("end"),
	)
	rule(".budget-crow-spent",
		fontWeight("var(--font-weight-semibold)"),
		color("var(--text)"),
	)
	rule(".budget-crow-limit",
		color("var(--text-dim)"),
	)
	rule(".budget-crow-left",
		fontSize("var(--font-size-sm)"),
		color("var(--text-dim)"),
		whiteSpace("nowrap"),
		fontVariantNumeric("tabular-nums"),
		textAlign("right"),
		justifySelf("end"),
	)
	rule(".budget-crow-chip", whiteSpace("nowrap"), justifySelf("end"))
	rule(".budget-crow > .add-wrap", justifySelf("end"))
	// --- C594: named groups inside the Add-budget advanced surface ---
	// A heading and one sentence per group, so the advanced section reads as three
	// answerable questions rather than a wall of controls.
	rule(".ba-group",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-1)"),
		marginTop("var(--space-3)"),
		paddingTop("var(--space-2)"),
		borderTop("var(--border-hairline)"),
	)
	rule(".ba-group:first-child", marginTop("var(--space-1)"))
	rule(".ba-group-head",
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		letterSpacing("0.05em"),
		textTransform("uppercase"),
		color("var(--text-faint)"),
	)
	rule(".ba-group-hint",
		fontSize("var(--font-size-xs)"),
		lineHeight("1.4"),
	)

	// --- C595: the budget card's details disclosure ---
	// A quiet toggle, not a button competing with the card's real actions: the
	// point of the disclosure is to give the headline figure room, so its own
	// control must not take that room back.
	rule(".budget-details-toggle",
		// .budget-lower-main is a block, not a flex column, so the toggle has to
		// claim its own line explicitly — inline it sat beside the rollover badge
		// and read as part of that chip row.
		display("block"),
		marginTop("var(--space-1)"),
		padding("var(--space-1) 0"),
		border("0"),
		background("transparent"),
		color("var(--text-dim)"),
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		cursor("pointer"),
	)
	rule(".budget-details-toggle:hover", color("var(--text)"), textDecoration("underline"))
	rule(".budget-details",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-1)"),
		marginTop("var(--space-1)"),
		paddingLeft("var(--space-2)"),
		borderLeft("2px solid var(--border)"),
	)

	// --- C608: the year planner's month-window control ---
	// It replaces a sighted-only "scroll sideways" cue, so it has to look like a
	// control rather than a hint: real buttons with a pressed state, in the flow
	// above the grid where the cue used to sit.
	rule(".budget-annualgrid-winbar",
		display("flex"),
		alignItems("center"),
		flexWrap("wrap"),
		gap("var(--space-1)"),
		margin("var(--space-2) 0 var(--space-2)"),
	)
	rule(".budget-annualgrid-winlabel",
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		letterSpacing("0.05em"),
		textTransform("uppercase"),
		marginRight("var(--space-1)"),
	)
	rule(".budget-annualgrid-win",
		padding("var(--space-1) var(--space-2)"),
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		color("var(--text-dim)"),
		background("var(--bg-elev)"),
		border("var(--border-hairline)"),
		borderRadius("var(--radius-pill)"),
		cursor("pointer"),
	)
	rule(".budget-annualgrid-win:hover",
		color("var(--text)"),
		borderColor("var(--accent)"),
	)
	rule(".budget-annualgrid-win.is-on",
		color("var(--text)"),
		background("color-mix(in srgb, var(--accent) 16%, transparent)"),
		borderColor("var(--accent)"),
	)

	// --- C587: the "assigned but not funded" state ---
	// Warn-toned, not danger: nothing is broken, the plan is simply ahead of the
	// money. It sits directly under the allocation bar because that bar is what
	// makes a fully-assigned plan look fully funded.
	rule(".budget-funded",
		display("flex"),
		alignItems("center"),
		flexWrap("wrap"),
		gap("var(--space-2) var(--space-3)"),
		marginTop("var(--space-2)"),
		padding("var(--space-2) var(--space-3)"),
		background("color-mix(in srgb, var(--warn) 12%, transparent)"),
		border("1px solid color-mix(in srgb, var(--warn) 40%, var(--border))"),
		borderRadius("var(--radius)"),
	)
	rule(".budget-funded-main",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-1)"),
		flex("1"),
		minWidth("14rem"),
	)
	rule(".budget-funded-title",
		fontWeight("var(--font-weight-semibold)"),
		color("var(--text)"),
	)
	rule(".budget-funded-body",
		fontSize("var(--font-size-xs)"),
		lineHeight("1.4"),
	)

	// C609: only an overdue recurring is a call to action, so only it is toned.
	// The other two states are context and stay as quiet as the rest of the meta
	// line — colouring all three would make the one that matters invisible.
	rule(".brc-date.is-overdue",
		color("var(--warn)"),
		fontWeight("var(--font-weight-semibold)"),
	)

	// --- C606: the funding list's two extra facts ---
	// A caveat and a consequence, both quiet: the headline is still what can be
	// moved, and these explain it rather than competing with it.
	rule(".cover-src-committed",
		display("block"),
		fontSize("var(--font-size-xs)"),
		color("var(--warn)"),
		lineHeight("1.35"),
	)
	rule(".cover-src-after",
		display("block"),
		fontSize("var(--font-size-xs)"),
		color("var(--text-faint)"),
		fontVariantNumeric("tabular-nums"),
	)

	// --- C593: Auto budget's impact strip, bulk controls and group headings ---
	// The impact sits ABOVE the list, not in the footer beside Save: the question
	// it answers ("can I afford this?") is the one being asked while the sliders
	// are moving, and a figure that only appears next to the commit button is read
	// once, at the end.
	rule(".autobudget-impact",
		display("flex"),
		alignItems("baseline"),
		flexWrap("wrap"),
		gap("var(--space-1) var(--space-2)"),
		padding("var(--space-2) var(--space-3)"),
		background("var(--bg-elev)"),
		border("var(--border-hairline)"),
		borderRadius("var(--radius)"),
	)
	rule(".autobudget-impact-lbl",
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		letterSpacing("0.05em"),
		textTransform("uppercase"),
		color("var(--text-faint)"),
	)
	rule(".autobudget-impact-after",
		fontSize("var(--font-size-lg)"),
		fontWeight("var(--font-weight-semibold)"),
		color("var(--text)"),
	)
	rule(".autobudget-impact-left",
		fontSize("var(--font-size-sm)"),
		color("var(--text-dim)"),
	)
	// Over income is the one state worth a colour: the plan does not fit.
	rule(".autobudget-impact-left.is-over",
		color("var(--danger)"),
		fontWeight("var(--font-weight-semibold)"),
	)
	rule(".autobudget-bulk",
		display("flex"),
		alignItems("center"),
		flexWrap("wrap"),
		gap("var(--space-2)"),
		marginTop("var(--space-1)"),
	)
	rule(".autobudget-group",
		marginTop("var(--space-3)"),
		paddingBottom("var(--space-1)"),
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		letterSpacing("0.05em"),
		textTransform("uppercase"),
		color("var(--text-faint)"),
		borderBottom("var(--border-hairline)"),
	)
	rule(".autobudget-rows > .autobudget-group:first-child",
		marginTop("0"),
	)

	// C590: the scope sentence under the household method picker. Quiet, but a
	// full line — it is the only thing on the page that distinguishes this control
	// from the identically-named one on each budget.
	rule(".bud-set-hint",
		margin("var(--space-1) 0 var(--space-2)"),
		fontSize("var(--font-size-xs)"),
		lineHeight("1.4"),
		color("var(--text-faint)"),
		maxWidth("20rem"),
	)

	// --- C592: the "Adjust all" form ---
	// The percentage field carries its unit inside the control, so the number and
	// the "%" read as one value rather than a number beside a stray symbol.
	rule(".adjustall-field",
		display("flex"),
		alignItems("center"),
		gap("var(--space-2)"),
	)
	rule(".adjustall-field .field",
		maxWidth("9rem"),
	)
	rule(".adjustall-suffix",
		fontWeight("var(--font-weight-semibold)"),
	)
	// The hint is its own line under the field. As an inline span it sat tight
	// against the input, and the focused input's ring clipped its first line.
	rule(".adjustall-field + .budget-owner-hint",
		display("block"),
		marginTop("var(--space-2)"),
		lineHeight("1.4"),
	)
	// The preview: the sentence, then the household total's before → after, then
	// one line per affected budget. The total is the figure a bulk edit is really
	// about, so it gets the weight and the per-budget list stays reference detail.
	rule(".adjustall-preview",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-2)"),
		marginTop("var(--space-3)"),
		padding("var(--space-3) var(--space-3)"),
		background("var(--bg-elev)"),
		border("var(--border-hairline)"),
		borderRadius("var(--radius)"),
	)
	rule(".adjustall-count",
		margin("0"),
		fontSize("var(--font-size-sm)"),
		color("var(--text)"),
	)
	rule(".adjustall-total",
		display("flex"),
		alignItems("baseline"),
		flexWrap("wrap"),
		gap("var(--space-1) var(--space-2)"),
		paddingBottom("var(--space-2)"),
		borderBottom("var(--border-hairline)"),
	)
	rule(".adjustall-total-lbl",
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		letterSpacing("0.05em"),
		textTransform("uppercase"),
		color("var(--text-faint)"),
	)
	rule(".adjustall-total .adjustall-after",
		fontSize("var(--font-size-lg)"),
		fontWeight("var(--font-weight-semibold)"),
	)
	rule(".adjustall-delta",
		fontSize("var(--font-size-sm)"),
		fontWeight("var(--font-weight-semibold)"),
		fontVariantNumeric("tabular-nums"),
	)
	rule(".adjustall-delta.is-up", color("var(--accent)"))
	rule(".adjustall-delta.is-down", color("var(--text-dim)"))
	// Long lists scroll inside the preview rather than pushing Apply off screen —
	// the button that commits the change must stay reachable while reading it.
	rule(".adjustall-rows",
		display("flex"),
		flexDirection("column"),
		maxHeight("13rem"),
		overflowY("auto"),
	)
	rule(".adjustall-row",
		display("grid"),
		gridTemplateColumns("1fr auto auto auto"),
		alignItems("baseline"),
		gap("var(--space-2)"),
		padding("var(--space-1) 0"),
		fontSize("var(--font-size-sm)"),
		fontVariantNumeric("tabular-nums"),
	)
	rule(".adjustall-row + .adjustall-row",
		borderTop("var(--border-hairline)"),
	)
	rule(".adjustall-name",
		overflow("hidden"),
		textOverflow("ellipsis"),
		whiteSpace("nowrap"),
	)
	rule(".adjustall-after",
		fontWeight("var(--font-weight-semibold)"),
		color("var(--text)"),
	)
	// The acknowledgement for a reduction or an outsized raise: deliberately not
	// styled as a warning banner. It is a sentence the user opts into, and dressing
	// it in danger chrome teaches people to click past it.
	rule(".adjustall-ack",
		display("flex"),
		alignItems("flex-start"),
		gap("var(--space-2)"),
		marginTop("var(--space-3)"),
		fontSize("var(--font-size-sm)"),
		lineHeight("1.4"),
		cursor("pointer"),
	)

	// --- C589: the period pill's custom-range editor ---
	// A distinct block inside the popover, separated from the quick jumps above
	// it, so "I am composing a range" reads as its own step rather than one more
	// preset. The preview sentence and the scope note are the two things the old
	// mode toggle never said.
	rule(".period-rangeedit",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-2)"),
		marginTop("var(--space-2)"),
		paddingTop("var(--space-2)"),
		borderTop("var(--border-hairline)"),
	)
	rule(".period-rangepreview",
		margin("0"),
		fontSize("var(--font-size-sm)"),
		fontWeight("var(--font-weight-semibold)"),
		color("var(--text)"),
	)
	rule(".period-rangenote",
		margin("0"),
		fontSize("var(--font-size-xs)"),
		color("var(--text-faint)"),
		maxWidth("22rem"),
	)
	rule(".period-rangeacts",
		marginTop("var(--space-1)"),
	)

	// C591: the compact row's action cell — one labelled Transactions button and
	// the ⋯ overflow, side by side in the last column. The row's name is a heading
	// again, so this is the only place a click navigates.
	rule(".budget-crow-actions",
		display("flex"),
		alignItems("center"),
		gap("var(--space-1)"),
		justifySelf("end"),
	)
	rule(".budget-crow-drill",
		padding("var(--space-1)"),
		lineHeight("1"),
	)
	// C545: the compact row's note marker, inline after the budget name. It is a
	// marker first and a control second, so it carries no button chrome — muted,
	// borderless, sized to the text it follows — and comes forward on hover/focus.
	// flex: 1 1 0 — a ZERO basis, so the note asks for none of the row's width and
	// simply grows into whatever the budget name leaves behind. Sizing it from its
	// content instead (any `auto` basis) makes the name and the note compete: the
	// name in a compact row has almost no slack, so even after weighting the shrink
	// heavily the name still lost the fraction of a pixel that turns "Transportation"
	// into "Transportati…" on a 2× display. With no deficit there is nothing to
	// shrink, and the name is never charged for the note's presence.
	// Below ~900px of content the six-column row cannot hold six legible columns:
	// the first attempt kept all of them and simply shrank the flexible tracks,
	// which produced "Groce…", "Transpor…" and markers ellipsized to one letter.
	// Crushing every column is a worse answer than dropping the one that is
	// REDUNDANT — "$200.00 left" is arithmetic the "$1,100.00 / $1,300.00" beside
	// it already shows. Removing it frees 120px plus a gap and gives the name back
	// a readable width (Cam, 2026-08-31).
	ruleContentMax(900, ".budget-crow-left", display("none"))
	ruleContentMax(900, ".budget-crow",
		gridTemplateColumns("minmax(7.5rem, 1fr) minmax(0, 1.2fr) 10.5rem 8.5rem 4.6rem"))
	// In the chip slot the LAST MONTH tag is an inline chip, not an overline above a bar.
	rule(".budget-crow .budget-lastmonth-tag", margin("0"), alignSelf("center"))
	// Narrow columns: drop the meter and the left phrase, keep name/amount/chip/menu
	// — same fixed-column discipline as the full row so narrow panes align too.
	ruleContentMax(860-railCollapsedPx, ".budget-crow",
		gridTemplateColumns("minmax(7rem, 1fr) 10.5rem 7rem 4.6rem"),
	)
	ruleContentMax(860-railCollapsedPx, ".budget-crow-bar", display("none"))
	ruleContentMax(860-railCollapsedPx, ".budget-crow-left", display("none"))

	// --- 2026-07-17 audit P0: the summary's three-column status strip ---
	// Plan (To-Assign hero / income basis) · Spending (the loader) · Age of money
	// side by side, so the first budget category lands in the initial viewport.
	rule(".budget-status-strip",
		display("grid"),
		gridTemplateColumns("minmax(0, 1.1fr) minmax(0, 1.3fr) minmax(0, 0.8fr)"),
		gap("var(--space-3) var(--space-5)"),
		alignItems("stretch"),
	)
	rule(".budget-strip-cell",
		minWidth("0"),
		display("flex"),
		flexDirection("column"),
		justifyContent("flex-start"),
	)
	rule(".budget-strip-cell.is-spend, .budget-strip-cell.is-age",
		borderLeft("var(--border-hairline)"),
		paddingLeft("var(--space-5)"),
	)
	rule(".budget-strip-label",
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		letterSpacing("0.06em"),
		textTransform("uppercase"),
		color("var(--text-faint)"),
	)
	// Inside the strip the zero-based hero is one column, not the page centrepiece:
	// tighter padding and a page-KPI-sized figure (audit type scale), not a hero.
	rule(".budget-status-strip .zbb-hero",
		padding("var(--space-1) 0 var(--space-1)"),
		gap("var(--space-1)"),
	)
	rule(".budget-status-strip .zbb-figure",
		fontSize("var(--font-size-hero)"),
	)
	rule(".budget-status-strip .budget-loader",
		minHeight("84px"),
		marginBottom("var(--space-2)"),
	)
	// The loader now lives in a ~1/3-width column: the full-size serif figures
	// (1.45/2rem, 1.5rem side padding) collided into each other there. Scale the
	// figures to the column, tighten the padding, and let the middle "Budgeted"
	// cell truncate before anything overlaps.
	rule(".budget-status-strip .budget-loader-figs",
		minHeight("84px"),
		padding("0 var(--space-3)"),
		gap("var(--space-2)"),
	)
	rule(".budget-status-strip .budget-loader-value",
		fontSize("var(--font-size-lg)"),
	)
	rule(".budget-status-strip .budget-loader-value.is-hero",
		fontSize("var(--font-size-xl)"),
	)
	// Zero-based To Assign with a pool still waiting: neither an error (.neg) nor
	// done (.pos). A surplus is unfinished work in this method, so it must not
	// borrow the success colour the way "money left over" does elsewhere.
	rule(".budget-loader-value.warn",
		color("var(--warn)"),
	)
	rule(".budget-status-strip .budget-loader-fig",
		overflow("hidden"),
	)
	rule(".budget-status-strip .budget-loader-fig .budget-loader-value",
		overflow("hidden"),
		textOverflow("ellipsis"),
	)
	rule(".budget-status-strip .budget-agemoney",
		marginTop("0"),
	)
	ruleContentMax(contentTwoCol, ".budget-status-strip",
		gridTemplateColumns("1fr"),
	)
	ruleContentMax(contentTwoCol, ".budget-strip-cell.is-spend, .budget-strip-cell.is-age",
		borderLeft("0"),
		paddingLeft("0"),
	)

	// --- the collapsed "N issues need attention" rail (replaces stacked banners) ---
	rule(".budget-issues-wrap",
		marginTop("var(--space-3)"),
		display("flex"),
		flexDirection("column"),
		gap("var(--space-2)"),
	)
	// The rail is now a CONTAINER, not one giant button: the disclosure toggle and
	// the Resolve action are separate controls inside it, because they go to
	// different places and a button cannot legally nest inside another button.
	rule(".budget-issues-rail",
		display("flex"),
		alignItems("center"),
		gap("var(--space-2)"),
		width("100%"),
		padding("var(--space-2) var(--space-3)"),
		background("color-mix(in srgb, #f59e0b 8%, transparent)"),
		border("1px solid color-mix(in srgb, #f59e0b 45%, var(--border))"),
		borderRadius("var(--radius-lg)"),
		color("var(--text)"),
		fontSize("var(--font-size-md)"),
		fontWeight("var(--font-weight-semibold)"),
	)
	// The toggle claims the row's slack so the whole strip stays clickable, but it
	// carries no chrome of its own — the container already draws the box.
	rule(".budget-issues-toggle",
		display("flex"),
		alignItems("center"),
		gap("var(--space-2)"),
		flex("1"),
		minWidth("0"),
		padding("0"),
		border("0"),
		background("none"),
		textAlign("left"),
		color("inherit"),
		font("inherit"),
		cursor("pointer"),
	)
	rule(".budget-issues-toggle:focus-visible",
		outline("2px solid var(--accent)"),
		outlineOffset("2px"),
	)
	// The caret's own hit area, pinned to the bar's right edge.
	rule(".budget-issues-chevbtn",
		display("inline-flex"),
		alignItems("center"),
		flexShrink("0"),
		padding("0"),
		border("0"),
		background("none"),
		color("inherit"),
		cursor("pointer"),
	)
	rule(".budget-issues-icon", color("#f59e0b"))
	rule(".budget-issues-title", flex("1"), minWidth("0"))
	// The over-assignment "Resolve $X" button is the rail's call to action — and now
	// genuinely a button, so it needs the affordances one: a pointer, a hover state
	// and a focus ring. It keeps the filled danger pill; that treatment is earned
	// here precisely because it IS the page's primary fix.
	rule(".budget-rail-resolve",
		padding("var(--space-1) var(--space-3)"),
		border("0"),
		borderRadius("var(--radius-pill)"),
		background("var(--danger)"),
		color("#fff"),
		font("inherit"),
		fontWeight("var(--font-weight-semibold)"),
		fontSize("var(--font-size-xs)"),
		whiteSpace("nowrap"),
		fontVariantNumeric("tabular-nums"),
		cursor("pointer"),
		transition("filter var(--motion-fast) var(--var(--ease-standard)-standard)"),
	)
	rule(".budget-rail-resolve:hover", prop("filter", "brightness(1.12)"))
	rule(".budget-rail-resolve:focus-visible",
		outline("2px solid var(--accent)"),
		outlineOffset("2px"),
	)
	rule(".budget-issues-chev", color("var(--text-faint)"))
	rule(".budget-issues-detail",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-2)"),
	)
	rule(".budget-issue-row",
		display("flex"),
		alignItems("center"),
		gap("var(--space-3)"),
		padding("var(--space-2) var(--space-3)"),
		border("var(--border-hairline)"),
		borderRadius("var(--radius-lg)"),
		background("var(--bg-elev)"),
	)
	rule(".budget-issue-main",
		flex("1"),
		minWidth("0"),
		display("flex"),
		flexDirection("column"),
		gap("var(--space-1)"),
	)
	rule(".budget-issue-title",
		fontWeight("var(--font-weight-semibold)"),
		fontSize("var(--font-size-md)"),
	)
	rule(".budget-issue-body",
		fontSize("var(--font-size-xs)"),
		color("var(--text-dim)"),
	)
	// W6 rows/styling lane: the per-row rollover policy badge (C395) + the calmer
	// over-budget bar (C396). Chained here rather than in the contended install.go.
	registerBudgetRolloverBadge()
	registerBudgetOverCalm()
}
