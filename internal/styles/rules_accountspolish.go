// SPDX-License-Identifier: MIT

package styles

// registerAccountsPolish delivers the glanceable, readable Accounts redesign:
//   - Shared two-gap spacing standard (var(--gap-panel) = 16px between top-level
//     panels, var(--gap-item) = 10px between sibling cards/rows/KPIs);
//   - Zero double-boxing by stripping redundant outer .bento-accounts > .w chrome;
//   - Carded Status Hero (.acct-hero) with semantic tone accent, proportional
//     4-segment Asset Composition bar + color-coded liquidity legend, and 4 KPI cards;
//   - Refined Contradiction strip (.contra-strip) with inset rows, right-aligned
//     delta pills, and clean action buttons;
//   - Single-row carded Search / Filters / Mark all / More command toolbar;
//   - Calm, carded Account rows (.acct-row.acct-entity) with tinted type icons,
//     labelled Details button in the actions cluster, and a full-width lazy
//     Details drawer (.acct-details-drawer) that never collides with balances or actions;
//   - Clean Services tab and Manage debt footer alignment.
//
// 100% canonical theme tokens — zero hardcoded hex colors.
func registerAccountsPolish() {
	const (
		serif    = fontSerif
		hair     = "1px solid color-mix(in srgb, var(--border) 68%, transparent)"
		track    = "color-mix(in srgb, var(--text) 10%, transparent)"
		gapPanel = "var(--gap-panel)"
		gapItem  = "var(--gap-item)"
	)

	// --- Canvas Rhythm & Zero Double-Boxing -------------------------------------
	rule(".bento.bento-accounts, .bento-accounts",
		gap(gapPanel),
	)
	rule(".bento-accounts .card",
		margin("0"),
	)
	rule(".bento-accounts > .w, .bento.bento-accounts > .w",
		padding("0"),
		border("none"),
		background("transparent"),
		boxShadow("none"),
	)
	rule(".bento-accounts > .w > .wbody",
		padding("0"),
	)

	// --- Glanceable Accounts Status Hero (.acct-hero) ---------------------------
	rule(".bento-accounts .acct-summary-body",
		display("flex"),
		flexDirection("column"),
		gap(gapPanel),
	)
	rule(".bento-accounts .acct-summary-body > .callout",
		margin("0"),
	)
	rule(".bento-accounts .acct-hero",
		display("flex"),
		flexDirection("column"),
		gap(gapItem),
		padding("var(--space-4) var(--space-5) var(--space-4)"),
		borderRadius("var(--radius-lg)"),
		border("var(--border-hairline)"),
		background("var(--bg-card)"),
		boxShadow("var(--rail-accent)"),
		transition("var(--card-transition)"),
	)
	rule(".bento-accounts .acct-hero.acct-hero-positive",
		boxShadow("var(--rail-up)"),
		background("linear-gradient(135deg, color-mix(in srgb, var(--up) 7%, var(--bg-card)), var(--bg-card) 58%)"),
	)
	rule(".bento-accounts .acct-hero.acct-hero-attention",
		boxShadow("var(--rail-warn)"),
		background("linear-gradient(135deg, color-mix(in srgb, var(--warn) 6%, var(--bg-card)), var(--bg-card) 58%)"),
	)
	rule(".bento-accounts .acct-hero.acct-hero-negative",
		boxShadow("var(--rail-danger)"),
		background("linear-gradient(135deg, color-mix(in srgb, var(--danger) 7%, var(--bg-card)), var(--bg-card) 58%)"),
	)
	rule(".bento-accounts .acct-hero.acct-hero-neutral",
		boxShadow("var(--rail-muted)"),
	)

	rule(".acct-hero-top",
		display("flex"),
		alignItems("center"),
		justifyContent("space-between"),
		gap("var(--space-2) var(--space-4)"),
		flexWrap("wrap"),
	)
	rule(".acct-hero-top-left",
		display("inline-flex"),
		alignItems("center"),
		flexWrap("wrap"),
		gap("var(--space-2) var(--space-3)"),
	)
	rule(".acct-hero-eyebrow",
		margin("0"),
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		letterSpacing("0.09em"),
		prop("text-transform", "uppercase"),
		color("var(--text-dim)"),
	)
	// Add menu sits cleanly in the hero top-right flex flow (no absolute overlay).
	rule(".bento-accounts .acct-hero-top .acct-add-menu",
		position("static"),
		marginLeft("auto"),
	)

	// Keep PageHeadline inside the Accounts hero crisp and airy.
	rule(".bento-accounts .acct-summary-frame",
		position("relative"),
	)
	rule(".bento-accounts .acct-hero .page-headline",
		margin("0"),
		padding("0"),
		border("none"),
		background("transparent"),
	)
	rule(".bento-accounts .acct-hero .page-headline-figure",
		fontFamily(serif),
		fontSize("var(--font-size-hero)"),
		fontWeight("var(--font-weight-semibold)"),
		letterSpacing("-0.02em"),
		lineHeight("1.1"),
	)
	rule(".bento-accounts .acct-hero .page-headline-facts",
		display("none"),
	)

	// Proportional 4-segment Asset Composition bar + color-coded liquidity legend.
	rule(".acct-mix-wrap",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-2)"),
		marginTop("var(--space-1)"),
	)
	rule(".acct-mix-bar",
		display("flex"),
		width("100%"),
		height("10px"),
		borderRadius("var(--radius-pill)"),
		overflow("hidden"),
		gap("var(--space-1)"),
		background(track),
	)
	rule(".acct-mix-seg",
		height("100%"),
		minWidth("4px"),
		transition("width var(--motion-data) var(--var(--ease-standard)-standard)"),
	)
	rule(".acct-mix-seg.is-available, .acct-liq-dot.is-available",
		background("var(--up)"),
	)
	rule(".acct-mix-seg.is-restricted, .acct-liq-dot.is-restricted",
		background("var(--chart-4)"),
	)
	rule(".acct-mix-seg.is-investments, .acct-liq-dot.is-investments",
		background("var(--chart-3)"),
	)
	rule(".acct-mix-seg.is-held, .acct-liq-dot.is-held",
		background("color-mix(in srgb, var(--text-dim) 68%, transparent)"),
	)
	rule(".bento-accounts .acct-liquidity",
		display("flex"),
		alignItems("center"),
		flexWrap("wrap"),
		gap("var(--space-2) var(--space-4)"),
		margin("0"),
		fontSize("var(--font-size-xs)"),
		color("var(--text-dim)"),
	)
	rule(".acct-liq-item",
		display("inline-flex"),
		alignItems("center"),
		gap("var(--space-2)"),
		fontVariantNumeric("tabular-nums"),
		fontWeight("var(--font-weight-medium)"),
	)
	rule(".acct-liq-dot",
		display("inline-block"),
		width("8px"),
		height("8px"),
		borderRadius("var(--radius-pill)"),
		flexShrink("0"),
	)

	// 4 balanced KPI cards inside the Accounts Status Hero.
	rule(".acct-hero-kpis",
		display("grid"),
		gridTemplateColumns("repeat(4, minmax(0, 1fr))"),
		gap(gapItem),
		marginTop("var(--space-1)"),
	)
	rule(".acct-hero-kpi",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-1)"),
		minWidth("0"),
		padding("var(--space-3) var(--space-4)"),
		borderRadius("var(--radius-lg)"),
		border(hair),
		background("color-mix(in srgb, var(--bg-elev) 74%, var(--bg-card))"),
	)
	rule(".acct-hero-kpi-k",
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		letterSpacing("0.07em"),
		prop("text-transform", "uppercase"),
		color("var(--text-dim)"),
		lineHeight("1.25"),
	)
	rule(".acct-hero-kpi-v",
		fontFamily(serif),
		fontSize("var(--font-size-2xl)"),
		fontWeight("var(--font-weight-semibold)"),
		lineHeight("1.15"),
		color("var(--text)"),
		fontVariantNumeric("tabular-nums"),
		whiteSpace("nowrap"),
		overflow("hidden"),
		textOverflow("ellipsis"),
	)
	rule(".acct-hero-kpi-v.is-up",
		color("var(--up)"),
	)
	rule(".acct-hero-kpi-v.is-warn",
		color("var(--warn)"),
	)
	rule(".acct-hero-kpi-v.is-down",
		color("var(--danger)"),
	)
	rule(".acct-hero-kpi-sub",
		fontSize("var(--font-size-xs)"),
		lineHeight("1.35"),
		color("var(--text-dim)"),
		fontVariantNumeric("tabular-nums"),
	)

	// --- Refined Contradiction Strip (.contra-strip on Accounts) ----------------
	rule(".bento-accounts .contra-strip",
		margin("0"),
		padding("var(--space-4) var(--space-4)"),
		borderRadius("var(--radius-lg)"),
		border("1px solid color-mix(in srgb, var(--danger) 30%, var(--border))"),
		background("color-mix(in srgb, var(--danger) 4%, var(--bg-card))"),
	)
	rule(".bento-accounts .contra-head",
		display("flex"),
		alignItems("center"),
		justifyContent("space-between"),
		gap("var(--space-2)"),
		marginBottom("var(--space-3)"),
	)
	rule(".bento-accounts .contra-title",
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		letterSpacing("0.08em"),
		color("var(--danger)"),
	)
	rule(".bento-accounts .contra-head .muted",
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		padding("var(--space-1) var(--space-2)"),
		borderRadius("var(--radius-pill)"),
		background("color-mix(in srgb, var(--danger) 14%, transparent)"),
		color("var(--danger)"),
	)
	rule(".bento-accounts .contra-rows",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-2)"),
	)
	rule(".bento-accounts .contra-row",
		display("flex"),
		alignItems("center"),
		flexWrap("wrap"),
		gap("var(--space-2) var(--space-3)"),
		padding("var(--space-2) var(--space-3)"),
		borderRadius("var(--radius-lg)"),
		border(hair),
		borderLeft("3px solid var(--danger)"),
		background("var(--bg-card)"),
		fontSize("var(--font-size-sm)"),
	)
	rule(".bento-accounts .contra-row.contra-warning",
		borderLeftColor("var(--warn)"),
	)
	rule(".bento-accounts .contra-row.contra-notice",
		borderLeftColor("var(--chart-4)"),
	)
	rule(".bento-accounts .contra-text",
		flex("1 1 260px"),
		minWidth("0"),
		color("var(--text)"),
		lineHeight("1.35"),
	)
	rule(".bento-accounts .contra-delta",
		padding("var(--space-1) var(--space-2)"),
		borderRadius("var(--radius-pill)"),
		background("color-mix(in srgb, var(--text) 7%, transparent)"),
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		color("var(--text)"),
		fontVariantNumeric("tabular-nums"),
	)
	rule(".bento-accounts .contra-row .btn-link",
		padding("var(--space-1) var(--space-2)"),
		borderRadius("var(--radius-md)"),
		border("var(--border-hairline)"),
		background("transparent"),
		color("var(--text-dim)"),
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		textDecoration("none"),
		transition("background var(--motion-fast) var(--ease-standard), color var(--motion-fast) var(--ease-standard), border-color var(--motion-fast) var(--ease-standard)"),
	)
	rule(".bento-accounts .contra-row .btn-link:hover",
		color("var(--text)"),
		borderColor("color-mix(in srgb, var(--accent) 44%, var(--border))"),
		background("color-mix(in srgb, var(--accent) 10%, transparent)"),
	)

	// --- Single-Row Command Toolbar (acct-toolbar) ------------------------------
	rule(".bento-accounts > .w[data-widget=\"acct-toolbar\"] .filter-toolbar",
		padding("var(--space-3) var(--space-4)"),
		borderRadius("var(--radius-lg)"),
		border("var(--border-hairline)"),
		background("var(--bg-card)"),
		gap(gapItem),
	)
	rule(".bento-accounts > .w[data-widget=\"acct-toolbar\"] .filter-toolbar-row",
		gap("var(--space-2)"),
	)
	rule(".bento-accounts > .w[data-widget=\"acct-toolbar\"] .filter-toolbar-primary",
		flexWrap("wrap"),
		gap("var(--space-2)"),
	)
	rule(".bento-accounts .acct-sort-ctrl",
		minHeight("38px"),
		padding("0 var(--space-3)"),
		borderRadius("var(--radius-md)"),
		flexShrink("0"),
		gap("var(--space-2)"),
	)
	rule(".bento-accounts .acct-sort-ctrl .fctrl-select",
		fontSize("var(--font-size-sm)"),
		fontWeight("var(--font-weight-medium)"),
	)

	// --- Accounts List Card + Crisp Carded Account Rows -------------------------
	rule(".bento-accounts > .w[data-widget=\"acct-list\"] .card, .bento-accounts > .w[data-widget=\"acct-archived\"] .card",
		display("flex"),
		flexDirection("column"),
		gap(gapItem),
		padding("var(--space-4) var(--space-4) var(--space-4)"),
		borderRadius("var(--radius-lg)"),
		border("var(--border-hairline)"),
		background("var(--bg-card)"),
	)
	rule(".bento-accounts > .w[data-widget=\"acct-list\"] .card-head, .bento-accounts > .w[data-widget=\"acct-archived\"] .card-head",
		display("flex"),
		alignItems("center"),
		justifyContent("space-between"),
		flexWrap("wrap"),
		gap("var(--space-3)"),
		margin("0"),
		paddingBottom("var(--space-3)"),
		borderBottom(hair),
	)
	rule(".acct-list-body",
		display("flex"),
		flexDirection("column"),
		gap(gapItem),
	)
	rule(".bento-accounts .callout[data-testid=\"acct-stale-summary\"]",
		margin("0"),
		borderRadius("var(--radius-lg)"),
	)

	// Carded Account rows: override rules_accounts_s2.go's `display: contents` so
	// each account row is a solid, self-contained card with a clean full-width
	// Details drawer below the top resting line.
	rule(".bento-accounts .rows",
		display("flex"),
		flexDirection("column"),
		gap(gapItem),
	)
	rule(".bento-accounts .acct-row.acct-entity",
		display("flex"),
		flexDirection("column"),
		gap("0"),
		padding("0"),
		borderRadius("var(--radius-lg)"),
		border("var(--border-hairline)"),
		background("color-mix(in srgb, var(--bg-elev) 72%, var(--bg-card))"),
		boxShadow("var(--rail-up)"),
		overflow("visible"),
		transition("var(--card-transition)"),
	)
	// Distinct archetype visual language (matches the Hero Asset Composition Bar):
	//   - Cash/Banking:       emerald (--up)
	//   - Retirement:         sky blue (--chart-4)
	//   - Investments/Crypto: warm gold (--chart-3)
	//   - Held Assets:        calm slate (--text-dim)
	//   - Monthly Bills:      warm amber (--warn) — distinct from fixed loans
	//   - Monthly Statements: warm amber (--warn), escalating to danger at >=75% util
	//   - Loans / Mortgages:  debt coral-red (--danger)
	rule(".bento-accounts .acct-row.acct-entity.is-retirement",
		boxShadow("inset 3px 0 0 var(--chart-4)"),
	)
	rule(".bento-accounts .acct-row.acct-entity.is-invest",
		boxShadow("inset 3px 0 0 var(--chart-3)"),
	)
	rule(".bento-accounts .acct-row.acct-entity.is-held",
		boxShadow("inset 3px 0 0 color-mix(in srgb, var(--text-dim) 70%, transparent)"),
	)
	rule(".bento-accounts .acct-row.acct-entity.is-bill",
		boxShadow("var(--rail-warn)"),
		background("color-mix(in srgb, var(--warn) 4%, var(--bg-elev))"),
	)
	rule(".bento-accounts .acct-row.acct-entity.is-revolving",
		boxShadow("var(--rail-warn)"),
		background("color-mix(in srgb, var(--warn) 3%, var(--bg-elev))"),
	)
	rule(".bento-accounts .acct-row.acct-entity.is-revolving-high",
		boxShadow("var(--rail-danger)"),
		background("color-mix(in srgb, var(--danger) 5%, var(--bg-elev))"),
	)
	rule(".bento-accounts .acct-row.acct-entity.is-loan",
		boxShadow("var(--rail-danger)"),
		background("color-mix(in srgb, var(--danger) 4%, var(--bg-elev))"),
	)
	rule(".bento-accounts .acct-row.acct-entity.acct-row-inst",
		borderLeft("3px solid var(--acct-inst-color)"),
		boxShadow("none"),
	)
	rule(".bento-accounts .acct-row.acct-entity:hover",
		borderColor("color-mix(in srgb, var(--accent) 42%, var(--border))"),
		background("var(--bg-elev)"),
	)
	rule(".bento-accounts .acct-row.acct-entity.is-open",
		borderColor("color-mix(in srgb, var(--accent) 46%, var(--border))"),
		background("var(--bg-elev)"),
	)
	// Resting top EntityRow inside the carded account row.
	rule(".bento-accounts .acct-row.acct-entity > .row",
		display("flex"),
		alignItems("center"),
		gap("var(--space-3)"),
		padding("var(--space-3) var(--space-4)"),
		margin("0"),
		borderTop("none"),
		background("transparent"),
	)
	rule(".bento-accounts .acct-row.acct-entity > .row:hover",
		background("transparent"),
	)
	// Tinted semantic account-type icon badge (mirrors archetype accents).
	rule(".bento-accounts .acct-type-icon",
		display("inline-flex"),
		alignItems("center"),
		justifyContent("center"),
		width("34px"),
		height("34px"),
		borderRadius("var(--radius-lg)"),
		flexShrink("0"),
		background("color-mix(in srgb, var(--up) 13%, transparent)"),
		color("var(--up)"),
	)
	rule(".bento-accounts .acct-type-icon.is-retirement",
		background("color-mix(in srgb, var(--chart-4) 15%, transparent)"),
		color("var(--chart-4)"),
	)
	rule(".bento-accounts .acct-type-icon.is-invest",
		background("color-mix(in srgb, var(--chart-3) 15%, transparent)"),
		color("var(--chart-3)"),
	)
	rule(".bento-accounts .acct-type-icon.is-held",
		background("color-mix(in srgb, var(--text-dim) 14%, transparent)"),
		color("var(--text-dim)"),
	)
	rule(".bento-accounts .acct-type-icon.is-bill, .bento-accounts .acct-type-icon.is-revolving",
		background("color-mix(in srgb, var(--warn) 15%, transparent)"),
		color("var(--warn)"),
	)
	rule(".bento-accounts .acct-type-icon.is-revolving-high, .bento-accounts .acct-type-icon.is-loan",
		background("color-mix(in srgb, var(--danger) 14%, transparent)"),
		color("var(--danger)"),
	)

	// Archetype pill inside row badges (clearly distinguishes Monthly bill /
	// Monthly statement vs Installment loan / Mortgage / Retirement / Investment).
	rule(".bento-accounts .acct-type-pill",
		display("inline-flex"),
		alignItems("center"),
		padding("var(--space-1) var(--space-2)"),
		borderRadius("var(--radius-pill)"),
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		letterSpacing("0.02em"),
		whiteSpace("nowrap"),
		border("var(--border-hairline)"),
		background("var(--bg-card)"),
		color("var(--text-dim)"),
	)
	rule(".bento-accounts .acct-type-pill.is-bill, .bento-accounts .acct-type-pill.is-revolving",
		borderColor("color-mix(in srgb, var(--warn) 38%, transparent)"),
		background("color-mix(in srgb, var(--warn) 14%, transparent)"),
		color("var(--warn)"),
	)
	rule(".bento-accounts .acct-type-pill.is-loan",
		borderColor("color-mix(in srgb, var(--danger) 36%, transparent)"),
		background("color-mix(in srgb, var(--danger) 13%, transparent)"),
		color("var(--danger)"),
	)
	rule(".bento-accounts .acct-type-pill.is-retirement",
		borderColor("color-mix(in srgb, var(--chart-4) 38%, transparent)"),
		background("color-mix(in srgb, var(--chart-4) 14%, transparent)"),
		color("var(--chart-4)"),
	)
	rule(".bento-accounts .acct-type-pill.is-invest",
		borderColor("color-mix(in srgb, var(--chart-3) 38%, transparent)"),
		background("color-mix(in srgb, var(--chart-3) 14%, transparent)"),
		color("var(--chart-3)"),
	)
	rule(".bento-accounts .acct-type-pill.is-held",
		borderColor("color-mix(in srgb, var(--text-dim) 32%, transparent)"),
		background("color-mix(in srgb, var(--text-dim) 11%, transparent)"),
		color("var(--text-dim)"),
	)

	// Type-specific inline specs strip beneath the resting row line.
	rule(".bento-accounts .acct-specs-bar",
		display("flex"),
		alignItems("center"),
		flexWrap("wrap"),
		gap("var(--space-2) var(--space-2)"),
		padding("var(--space-2) var(--space-4) var(--space-2) var(--space-8)"),
		borderTop(hair),
		background("color-mix(in srgb, var(--bg-card) 42%, transparent)"),
	)
	rule(".bento-accounts .acct-spec-chip",
		display("inline-flex"),
		alignItems("center"),
		padding("var(--space-1) var(--space-2)"),
		borderRadius("var(--radius-md)"),
		border(hair),
		background("var(--bg-card)"),
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-medium)"),
		color("var(--text-dim)"),
		fontVariantNumeric("tabular-nums"),
		whiteSpace("nowrap"),
	)
	rule(".bento-accounts .acct-spec-chip.is-strong",
		color("var(--text)"),
		fontWeight("var(--font-weight-semibold)"),
	)
	rule(".bento-accounts .acct-spec-chip.is-up, .bento-accounts .acct-spec-chip.is-util-ok",
		borderColor("color-mix(in srgb, var(--up) 35%, transparent)"),
		background("color-mix(in srgb, var(--up) 11%, transparent)"),
		color("var(--up)"),
		fontWeight("var(--font-weight-semibold)"),
	)
	rule(".bento-accounts .acct-spec-chip.is-util-warn",
		borderColor("color-mix(in srgb, var(--warn) 38%, transparent)"),
		background("color-mix(in srgb, var(--warn) 13%, transparent)"),
		color("var(--warn)"),
		fontWeight("var(--font-weight-semibold)"),
	)
	rule(".bento-accounts .acct-spec-chip.is-util-danger",
		borderColor("color-mix(in srgb, var(--danger) 40%, transparent)"),
		background("color-mix(in srgb, var(--danger) 14%, transparent)"),
		color("var(--danger)"),
		fontWeight("var(--font-weight-semibold)"),
	)
	rule(".acct-util-wrap",
		display("inline-flex"),
		alignItems("center"),
		gap("var(--space-2)"),
	)
	rule(".acct-util-track",
		width("56px"),
		height("6px"),
		borderRadius("var(--radius-pill)"),
		background(track),
		overflow("hidden"),
		flexShrink("0"),
	)
	rule(".acct-util-fill",
		display("block"),
		height("100%"),
		borderRadius("var(--radius-pill)"),
		background("var(--up)"),
	)
	rule(".acct-util-fill.is-warn",
		background("var(--warn)"),
	)
	rule(".acct-util-fill.is-danger",
		background("var(--danger)"),
	)
	rule(".bento-accounts .acct-row .row-desc",
		fontSize("var(--font-size-lg)"),
		fontWeight("var(--font-weight-semibold)"),
		color("var(--text)"),
		lineHeight("1.25"),
	)
	rule(".bento-accounts .acct-row .row-meta-line",
		display("flex"),
		flexWrap("wrap"),
		alignItems("center"),
		gap("var(--space-1) var(--space-2)"),
		marginTop("var(--space-1)"),
	)
	rule(".bento-accounts .acct-row .row-meta",
		fontSize("var(--font-size-sm)"),
		color("var(--text-dim)"),
	)
	rule(".bento-accounts .acct-row-figure",
		fontFamily(serif),
		fontSize("var(--font-size-xl)"),
		fontWeight("var(--font-weight-semibold)"),
		letterSpacing("-0.01em"),
		padding("var(--space-1) var(--space-2)"),
		borderRadius("var(--radius-sm)"),
		textDecoration("underline"),
		prop("text-decoration-color", "color-mix(in srgb, currentColor 32%, transparent)"),
		textUnderlineOffset("4px"),
		transition("background var(--motion-fast) var(--ease-standard)"),
	)
	rule(".bento-accounts .acct-row-figure:hover",
		background("color-mix(in srgb, var(--accent) 12%, transparent)"),
		prop("text-decoration-color", "currentColor"),
	)
	// Labelled Details toggle button in the actions cluster.
	rule(".bento-accounts .acct-details-btn",
		display("inline-flex"),
		alignItems("center"),
		gap("var(--space-1)"),
		height("34px"),
		padding("0 var(--space-3)"),
		borderRadius("var(--radius-lg)"),
		fontSize("var(--font-size-sm)"),
		fontWeight("var(--font-weight-semibold)"),
		color("var(--text-dim)"),
		flexShrink("0"),
	)
	rule(".bento-accounts .acct-details-btn:hover",
		color("var(--text)"),
	)
	rule(".bento-accounts .acct-details-btn.is-open",
		borderColor("color-mix(in srgb, var(--accent) 48%, transparent)"),
		background("color-mix(in srgb, var(--accent) 14%, var(--bg-card))"),
		color("var(--text)"),
	)

	// --- Full-Width Lazy Details Drawer (.acct-details-drawer) ------------------
	rule(".bento-accounts .acct-details-drawer",
		padding("var(--space-4) var(--space-4) var(--space-4)"),
		borderTop(hair),
		background("color-mix(in srgb, var(--bg-card) 86%, var(--bg-elev))"),
		borderRadius("0 0 var(--radius-lg) var(--radius-lg)"),
	)
	rule(".bento-accounts .acct-row-details",
		display("grid"),
		gridTemplateColumns("minmax(0, 1.15fr) minmax(0, 1fr)"),
		gap(gapItem),
		margin("0"),
		padding("0"),
		border("none"),
		background("transparent"),
	)
	rule(".bento-accounts .acct-flow-facts",
		gridColumn("1 / -1"),
	)
	rule(".bento-accounts .acct-flow-facts .kv",
		display("grid"),
		gridTemplateColumns("repeat(3, minmax(0, 1fr))"),
		gap(gapItem),
	)
	rule(".bento-accounts .acct-flow-facts .kv-row",
		display("flex"),
		flexDirection("column"),
		alignItems("flex-start"),
		gap("var(--space-1)"),
		padding("var(--space-3) var(--space-3)"),
		borderRadius("var(--radius-lg)"),
		border(hair),
		background("var(--bg-elev)"),
	)
	rule(".bento-accounts .acct-flow-facts .kv-label",
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		letterSpacing("0.07em"),
		prop("text-transform", "uppercase"),
		color("var(--text-dim)"),
	)
	rule(".bento-accounts .acct-flow-facts .kv-value",
		fontFamily(serif),
		fontSize("var(--font-size-xl)"),
		fontWeight("var(--font-weight-semibold)"),
		fontVariantNumeric("tabular-nums"),
	)
	rule(".bento-accounts .acct-panel-chart, .bento-accounts .acct-panel-side",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-2)"),
		minWidth("0"),
		padding("var(--space-3) var(--space-4)"),
		borderRadius("var(--radius-lg)"),
		border(hair),
		background("var(--bg-elev)"),
	)
	rule(".bento-accounts .acct-panel-footer",
		gridColumn("1 / -1"),
		display("flex"),
		alignItems("center"),
		justifyContent("space-between"),
		flexWrap("wrap"),
		gap(gapItem),
		paddingTop("var(--space-3)"),
		borderTop(hair),
		margin("0"),
	)

	// Full-width quiet recurring-charges disclosure bar beneath the row (hide empty slots!).
	rule(".bento-accounts .acct-recur.acct-recur-empty",
		display("none"),
		minHeight("0"),
	)
	rule(".bento-accounts .acct-recur",
		minHeight("0"),
		padding("var(--space-2) var(--space-4) var(--space-2)"),
		borderTop(hair),
		background("color-mix(in srgb, var(--bg-card) 48%, transparent)"),
	)
	rule(".bento-accounts .acct-recur .disclosure-btn",
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-medium)"),
		color("var(--text-dim)"),
		padding("var(--space-1) 0"),
	)
	rule(".bento-accounts .acct-recur .disclosure-btn:hover",
		color("var(--text)"),
	)

	// Account Groups & Services Polish.
	rule(".bento-accounts .acct-groups",
		gap(gapPanel),
	)
	rule(".bento-accounts .acct-group",
		display("flex"),
		flexDirection("column"),
		gap(gapItem),
		margin("0"),
	)
	rule(".bento-accounts .acct-group-header",
		margin("0"),
		padding("var(--space-2) var(--space-1)"),
		borderBottom(hair),
	)
	rule(".bento-accounts .acct-services",
		display("flex"),
		flexDirection("column"),
		gap(gapItem),
	)
	rule(".bento-accounts .acct-services-total",
		margin("0"),
		padding("var(--space-3) var(--space-4)"),
		borderRadius("var(--radius-lg)"),
		border(hair),
		background("color-mix(in srgb, var(--bg-elev) 64%, var(--bg-card))"),
		fontFamily(serif),
		fontSize("var(--font-size-lg)"),
		fontWeight("var(--font-weight-semibold)"),
		color("var(--text)"),
	)
	rule(".bento-accounts .acct-services .acct-entity",
		display("block"),
		padding("var(--space-3) var(--space-4)"),
		borderRadius("var(--radius-lg)"),
		border("var(--border-hairline)"),
		background("color-mix(in srgb, var(--bg-elev) 68%, var(--bg-card))"),
	)
	rule(".bento-accounts .acct-services .acct-entity > .row",
		borderTop("none"),
		padding("0"),
	)

	// --- Responsive Breakpoints -------------------------------------------------
	ruleMedia("(max-width: 980px)", ".acct-hero-kpis",
		gridTemplateColumns("repeat(2, minmax(0, 1fr))"),
	)
	ruleMedia("(max-width: 820px)", ".bento-accounts .acct-row-details",
		gridTemplateColumns("1fr"),
	)
	ruleMedia("(max-width: 680px)", ".bento-accounts .acct-row.acct-entity > .row",
		flexWrap("wrap"),
		rowGap("var(--space-2)"),
	)
	ruleMedia("(max-width: 560px)", ".acct-hero-kpis, .bento-accounts .acct-flow-facts .kv",
		gridTemplateColumns("1fr"),
	)
}
