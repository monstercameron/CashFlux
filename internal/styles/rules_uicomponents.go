// SPDX-License-Identifier: MIT

package styles

// registerUIComponents styles the shared ui components Disclosure, Callout and KeyValue, and the
// trailing value slot of EntityRow. Colour comes from the theme tokens, so light and dark both
// follow. Registered from Register().
func registerUIComponents() {
	// Shared two-gap layout spacing standard across every page and modal:
	//   --gap-panel (16px) — page canvas inset (#cf-page-view) and gaps between top-level panels/cards
	//   --gap-item  (10px) — gaps between sibling cards/items inside a panel or modal
	// Plus shared PopoverTray tokens (--tray-*) for top-bar drawers.
	rule(":root",
		customProp("--tray-width", "23rem"),
		customProp("--tray-max-h", "29rem"),
	)
	rule("#cf-page-view",
		padding("var(--gap-panel)"),
	)
	ruleMedia("(max-width: 640px)", "#cf-page-view",
		padding("var(--gap-item)"),
	)

	// Disclosure: a full-width real button that shows and hides a body region.
	rule(".disclosure-btn",
		display("flex"),
		alignItems("center"),
		justifyContent("space-between"),
		gap("var(--space-2)"),
		width("100%"),
		padding("var(--space-2) 0"),
		background("transparent"),
		border("0"),
		color("var(--text)"),
		fontSize("inherit"),
		textAlign("left"),
		cursor("pointer"),
	)
	rule(".disclosure-btn:focus-visible",
		outline("2px solid var(--accent)"),
		outlineOffset("2px"),
	)
	rule(".disclosure-summary",
		minWidth("0"),
		flex("1"),
	)
	rule(".disclosure-chevron",
		flexShrink("0"),
		color("var(--text-dim)"),
		transition("transform var(--motion-base) var(--ease-standard)"),
	)
	rule(".disclosure-btn[aria-expanded=\"true\"] .disclosure-chevron",
		transform("rotate(180deg)"),
	)
	ruleMedia("(prefers-reduced-motion: reduce)", ".disclosure-chevron",
		transition("none"),
	)

	// Callout: an inline notice with a toned edge. The base is the info tone.
	rule(".callout",
		display("flex"),
		alignItems("flex-start"),
		justifyContent("space-between"),
		gap("var(--space-3)"),
		padding("var(--space-3) var(--space-3)"),
		borderRadius("var(--radius-md)"),
		border("var(--border-hairline)"),
		borderLeft("3px solid var(--text-faint)"),
		background("var(--bg-elev)"),
		color("var(--text-dim)"),
		fontSize("var(--font-size-md)"),
	)
	rule(".callout-text",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-1)"),
		minWidth("0"),
		flex("1"),
	)
	rule(".callout-title",
		color("var(--text)"),
		fontWeight("var(--font-weight-semibold)"),
	)
	rule(".callout-action",
		flexShrink("0"),
	)
	rule(".callout-warn",
		borderLeftColor("var(--warn, #d97706)"),
		background("color-mix(in srgb, var(--warn, #d97706) 8%, var(--bg-elev))"),
	)
	rule(".callout-danger",
		borderLeftColor("var(--danger)"),
		background("color-mix(in srgb, var(--danger) 8%, var(--bg-elev))"),
	)
	rule(".callout-ok",
		borderLeftColor("var(--accent)"),
		background("color-mix(in srgb, var(--accent) 8%, var(--bg-elev))"),
	)
	rule(".callout-compact",
		padding("var(--space-2) var(--space-3)"),
		gap("var(--space-2)"),
		fontSize("var(--font-size-sm)"),
	)
	ruleMedia("(max-width: 760px)", ".callout",
		flexWrap("wrap"),
	)

	// EmptyState: shared plain-English empty state for pages, cards, and drawers.
	rule(".empty-state",
		display("flex"),
		flexDirection("column"),
		alignItems("center"),
		justifyContent("center"),
		textAlign("center"),
		gap("var(--space-2)"),
		padding("var(--space-6) var(--space-4)"),
		borderRadius("var(--radius-md)"),
		border("var(--border-dashed)"),
		background("var(--bg-elev)"),
		color("var(--text-dim)"),
	)
	rule(".empty-state--compact",
		padding("var(--space-4) var(--space-3)"),
		gap("var(--space-1)"),
		border("var(--border-hairline)"),
	)
	rule(".empty-state-icon",
		display("inline-flex"),
		alignItems("center"),
		justifyContent("center"),
		color("var(--text-faint)"),
	)
	rule(".empty-state-title",
		margin("0"),
		color("var(--text)"),
		fontSize("var(--font-size-md)"),
		fontWeight("var(--font-weight-semibold)"),
	)
	rule(".empty-state-body",
		margin("0"),
		maxWidth("46ch"),
		fontSize("var(--font-size-sm)"),
		color("var(--text-dim)"),
	)
	rule(".empty-state-action",
		display("flex"),
		alignItems("center"),
		justifyContent("center"),
		gap("var(--space-2)"),
		marginTop("var(--space-2)"),
	)
	rule(".stat-sub",
		fontSize("var(--font-size-xs)"),
		color("var(--text-dim)"),
		marginTop("var(--space-1)"),
	)

	// KeyValue: a list of facts. Each row puts the label on the left and the value on the right.
	rule(".kv",
		display("flex"),
		flexDirection("column"),
		margin("0"),
	)
	rule(".kv-row",
		display("flex"),
		alignItems("baseline"),
		justifyContent("space-between"),
		gap("var(--space-4)"),
		padding("var(--space-2) 0"),
		borderTop("var(--border-hairline)"),
	)
	rule(".kv-row:first-child",
		borderTop("0"),
	)
	rule(".kv-label",
		margin("0"),
		minWidth("0"),
	)
	rule(".kv-value",
		margin("0"),
		minWidth("0"),
		color("var(--text)"),
		textAlign("right"),
		overflowWrap("anywhere"),
		fontVariantNumeric("tabular-nums"),
	)
	rule(".kv-value.pos",
		color("var(--money-positive)"),
	)
	rule(".kv-value.neg",
		color("var(--money-negative)"),
	)
	rule(".kv-value.dim",
		color("var(--text-dim)"),
	)

	// EntityRow trailing value: stays on one line beside the text block.
	rule(".row-value",
		flexShrink("0"),
		textAlign("right"),
		whiteSpace("nowrap"),
		fontVariantNumeric("tabular-nums"),
	)

	// Shared responsive 2-column card grid (collapses to 1 column on narrow panes).
	rule(".card-grid-2",
		display("grid"),
		gridTemplateColumns("repeat(2, minmax(0, 1fr))"),
		gap("var(--gap-panel)"),
		alignItems("stretch"),
	)
	// Start-aligned 2-column grid for briefing/summary cards whose content heights
	// naturally differ so short cards never stretch into empty tall boxes.
	rule(".card-grid-2.is-start",
		alignItems("start"),
	)
	rule(".card-grid-2.is-start > div > .card",
		flex("0 0 auto"),
	)
	rule(".cf-expand-foot",
		display("flex"),
		alignItems("center"),
		justifyContent("flex-start"),
		marginTop("var(--space-3)"),
		paddingTop("var(--space-2)"),
		borderTop("var(--border-hairline)"),
	)
	// Keep pinned answers scannable inside Insights cards rather than multi-page essays.
	rule("[data-testid=\"assistant-insights-surface\"] .insights-answer",
		display("-webkit-box"),
		prop("-webkit-box-orient", "vertical"),
		prop("-webkit-line-clamp", "3"),
		prop("line-clamp", "3"),
		overflow("hidden"),
	)
	rule("[data-testid=\"assistant-insights-surface\"] .insights-answer p",
		margin("0"),
	)
	rule(".card-grid-2 > .card",
		display("flex"),
		flexDirection("column"),
		minWidth("0"),
		marginBottom("0"),
	)
	rule(".card-grid-2 > div",
		display("flex"),
		flexDirection("column"),
		minWidth("0"),
	)
	rule(".card-grid-2 > div > .card",
		flex("1 1 auto"),
		display("flex"),
		flexDirection("column"),
		minWidth("0"),
		marginBottom("0"),
	)
	ruleContentMax(contentGrid1, ".card-grid-2",
		gridTemplateColumns("minmax(0, 1fr)"),
	)

	// StatusHero: prominent tone-accented status card with live region, CTA, notice, and footer.
	rule(".status-hero",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-4)"),
		borderLeft("4px solid var(--border)"),
		background("var(--bg-card)"),
	)
	rule(".status-hero-neutral",
		borderLeftColor("var(--text-faint)"),
	)
	rule(".status-hero-accent",
		borderLeftColor("var(--accent)"),
	)
	rule(".status-hero-positive",
		borderLeftColor("var(--up, var(--accent))"),
	)
	rule(".status-hero-warn",
		borderLeftColor("var(--warn, #d97706)"),
	)
	rule(".status-hero-danger",
		borderLeftColor("var(--danger)"),
	)
	rule(".status-hero-top",
		display("flex"),
		flexWrap("wrap"),
		alignItems("flex-start"),
		justifyContent("space-between"),
		gap("var(--space-4)"),
	)
	rule(".status-hero-main",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-2)"),
		minWidth("0"),
		flex("1 1 16rem"),
	)
	rule(".status-hero-heading",
		display("flex"),
		flexWrap("wrap"),
		alignItems("center"),
		gap("var(--space-2)"),
	)
	rule(".status-hero-dot",
		width("0.625rem"),
		height("0.625rem"),
		borderRadius("var(--radius-pill)"),
		flexShrink("0"),
		background("var(--text-faint)"),
	)
	rule(".status-hero-accent .status-hero-dot",
		background("var(--accent)"),
	)
	rule(".status-hero-positive .status-hero-dot",
		background("var(--up, var(--accent))"),
		boxShadow("0 0 0 3px color-mix(in srgb, var(--up, var(--accent)) 22%, transparent)"),
	)
	rule(".status-hero-warn .status-hero-dot",
		background("var(--warn, #d97706)"),
		boxShadow("0 0 0 3px color-mix(in srgb, var(--warn, #d97706) 22%, transparent)"),
	)
	rule(".status-hero-danger .status-hero-dot",
		background("var(--danger)"),
		boxShadow("0 0 0 3px color-mix(in srgb, var(--danger) 22%, transparent)"),
	)
	rule(".status-hero-title",
		margin("0"),
		fontSize("var(--font-size-xl)"),
		fontWeight("var(--font-weight-semibold)"),
		lineHeight("1.25"),
		color("var(--text)"),
	)
	rule(".status-hero-pills",
		display("flex"),
		flexWrap("wrap"),
		alignItems("center"),
		gap("var(--space-2)"),
	)
	rule(".status-hero-subtitle",
		margin("0"),
		fontSize("var(--font-size-md)"),
		color("var(--text-dim)"),
		lineHeight("1.45"),
	)
	rule(".status-hero-action",
		flexShrink("0"),
		display("flex"),
		alignItems("center"),
		gap("var(--space-2)"),
	)
	rule(".status-hero-notice",
		minWidth("0"),
	)
	rule(".status-hero-footer",
		paddingTop("var(--space-3)"),
		borderTop("var(--border-hairline)"),
		display("flex"),
		flexDirection("column"),
		gap("var(--space-2)"),
	)

	// Pipeline: compact connected status strip (e.g. Device ⇄ Protection ⇄ Server).
	rule(".pipeline",
		display("flex"),
		alignItems("stretch"),
		gap("var(--space-2)"),
	)
	rule(".pipeline-node",
		flex("1 1 0"),
		minWidth("0"),
		padding("var(--space-3) var(--space-3)"),
		borderRadius("var(--radius-sm)"),
		border("var(--border-hairline)"),
		background("var(--bg-elev)"),
		display("flex"),
		flexDirection("column"),
		gap("var(--space-1)"),
	)
	rule(".pipeline-kicker",
		display("flex"),
		alignItems("center"),
		gap("var(--space-2)"),
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		prop("text-transform", "uppercase"),
		letterSpacing("0.04em"),
		color("var(--text-dim)"),
	)
	rule(".pipeline-dot",
		width("0.45rem"),
		height("0.45rem"),
		borderRadius("var(--radius-pill)"),
		flexShrink("0"),
		background("var(--text-faint)"),
	)
	rule(".pipeline-node-ok .pipeline-dot",
		background("var(--up, var(--accent))"),
	)
	rule(".pipeline-node-accent .pipeline-dot",
		background("var(--accent)"),
	)
	rule(".pipeline-node-warn .pipeline-dot",
		background("var(--warn, #d97706)"),
	)
	rule(".pipeline-node-danger .pipeline-dot",
		background("var(--danger)"),
	)
	rule(".pipeline-value",
		fontSize("var(--font-size-md)"),
		fontWeight("var(--font-weight-semibold)"),
		color("var(--text)"),
		overflowWrap("anywhere"),
	)
	rule(".pipeline-detail",
		fontSize("var(--font-size-xs)"),
		color("var(--text-dim)"),
		overflowWrap("anywhere"),
	)
	rule(".pipeline-arrow",
		display("flex"),
		alignItems("center"),
		justifyContent("center"),
		flexShrink("0"),
		color("var(--text-faint)"),
		fontSize("var(--font-size-md)"),
		prop("user-select", "none"),
	)
	ruleContentMax(contentGrid1, ".pipeline",
		flexDirection("column"),
		gap("var(--space-2)"),
	)
	ruleContentMax(contentGrid1, ".pipeline-arrow",
		display("none"),
	)

	// Stepper: horizontal numbered progress bar with checkmark / active / upcoming states.
	rule(".stepper",
		display("grid"),
		gridTemplateColumns("repeat(auto-fit, minmax(8.5rem, 1fr))"),
		gap("var(--space-2)"),
		listStyle("none"),
		margin("0"),
		padding("0"),
	)
	rule(".stepper-item",
		display("flex"),
		alignItems("center"),
		gap("var(--space-2)"),
		padding("var(--space-2) var(--space-3)"),
		borderRadius("var(--radius-sm)"),
		border("var(--border-hairline)"),
		background("var(--bg-elev)"),
		color("var(--text-dim)"),
		minWidth("0"),
	)
	rule(".stepper-item.is-current",
		borderColor("var(--accent)"),
		background("color-mix(in srgb, var(--accent) 10%, var(--bg-elev))"),
		color("var(--text)"),
	)
	rule(".stepper-item.is-done",
		borderColor("color-mix(in srgb, var(--up, var(--accent)) 45%, var(--border))"),
		color("var(--text)"),
	)
	rule(".stepper-badge",
		display("inline-flex"),
		alignItems("center"),
		justifyContent("center"),
		width("1.4rem"),
		height("1.4rem"),
		borderRadius("var(--radius-pill)"),
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		flexShrink("0"),
		border("var(--border-hairline)"),
		background("var(--bg-card)"),
		color("var(--text-dim)"),
	)
	rule(".stepper-item.is-current .stepper-badge",
		borderColor("var(--accent)"),
		background("var(--accent)"),
		color("var(--primary-button-ink, #ffffff)"),
	)
	rule(".stepper-item.is-done .stepper-badge",
		borderColor("var(--up, var(--accent))"),
		background("color-mix(in srgb, var(--up, var(--accent)) 18%, var(--bg-card))"),
		color("var(--up, var(--accent))"),
	)
	rule(".stepper-text",
		display("flex"),
		flexDirection("column"),
		minWidth("0"),
	)
	rule(".stepper-label",
		fontSize("var(--font-size-sm)"),
		fontWeight("var(--font-weight-semibold)"),
		lineHeight("1.25"),
	)
	rule(".stepper-detail",
		fontSize("var(--font-size-xs)"),
		color("var(--text-dim)"),
	)

	// SettingRow / SettingList: structured settings action rows with right-aligned controls.
	rule(".setting-rows",
		display("flex"),
		flexDirection("column"),
		listStyle("none"),
		margin("0"),
		padding("0"),
	)
	rule(".card-danger",
		borderColor("color-mix(in srgb, var(--danger) 35%, var(--border))"),
	)
	rule(".setting-row",
		display("flex"),
		flexWrap("wrap"),
		alignItems("center"),
		justifyContent("space-between"),
		gap("var(--space-3)"),
		padding("var(--space-3) 0"),
		borderTop("var(--border-hairline)"),
	)
	rule(".setting-rows > .setting-row:first-child",
		borderTop("0"),
		paddingTop("var(--space-1)"),
	)
	rule(".setting-rows > .setting-row:last-child",
		paddingBottom("var(--space-1)"),
	)
	rule(".setting-row-main",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-1)"),
		minWidth("0"),
		flex("1 1 8rem"),
	)
	rule(".setting-row-title",
		fontSize("var(--font-size-md)"),
		fontWeight("var(--font-weight-semibold)"),
		color("var(--text)"),
	)
	rule(".setting-row-title.is-danger",
		color("var(--danger)"),
	)
	rule(".setting-row-desc",
		fontSize("var(--font-size-xs)"),
		color("var(--text-dim)"),
		lineHeight("1.4"),
	)
	rule(".setting-row-meta",
		fontSize("var(--font-size-xs)"),
		color("var(--text-dim)"),
	)
	rule(".setting-row-action",
		flex("0 1 auto"),
		minWidth("0"),
		maxWidth("100%"),
		display("flex"),
		flexWrap("wrap"),
		alignItems("center"),
		justifyContent("flex-start"),
		gap("var(--space-2)"),
	)
	rule(".setting-row-action .set-input",
		width("auto"),
		minWidth("9.5rem"),
	)
	rule(".card-grid-2 .callout",
		flexDirection("column"),
		alignItems("stretch"),
	)
	rule(".data-hygiene",
		display("flex"),
		flexWrap("wrap"),
		alignItems("center"),
		gap("var(--space-2) var(--space-3)"),
	)

	// Account pickers replace native selects, so their trigger keeps the select's
	// look: the same height, padding, border and a chevron at the end.
	rule(".cf-account-picker",
		minHeight("44px"),
		padding("var(--space-2) var(--space-3)"),
		background("var(--bg-elev)"),
		border("1px solid var(--control-border)"),
		borderRadius("var(--radius-md)"),
		color("var(--text)"),
		textAlign("left"),
		cursor("pointer"),
	)
	rule(".cf-account-picker::after",
		content("\"▾\""),
		marginLeft("auto"),
		color("var(--text-dim)"),
		lineHeight("1"),
	)
	rule(".cf-account-picker:disabled",
		opacity("0.6"),
		cursor("not-allowed"),
	)
	// Shared Picker styling: theme-native popover, search input, option hover/selected, and settings row fill.
	rule(".set-model-row .cf-picker",
		flex("1 1 0"),
		minWidth("0"),
	)
	rule(".set-model-row .cf-picker-trigger",
		width("100%"),
		minHeight("40px"),
		padding("var(--space-2) var(--space-3)"),
		borderRadius("var(--radius-md)"),
		background("var(--bg-elev)"),
		color("var(--text)"),
		fontSize("var(--font-size-md)"),
		cursor("pointer"),
	)
	rule(".set-model-row .cf-picker-trigger::after",
		content("\"▾\""),
		marginLeft("auto"),
		color("var(--text-dim)"),
		fontSize("var(--font-size-md)"),
		lineHeight("1"),
	)
	rule(".cf-picker-popover",
		border("var(--border-hairline)"),
		background("var(--bg-card)"),
		color("var(--text)"),
		boxShadow("var(--shadow-1, 0 12px 32px rgba(0,0,0,0.35))"),
		minWidth("280px"),
	)
	rule(".cf-picker-search",
		border("var(--border-hairline)"),
		background("var(--bg-elev)"),
		color("var(--text)"),
		fontSize("var(--font-size-md)"),
		marginBottom("var(--space-2)"),
		outline("none"),
	)
	rule(".cf-picker-search:focus, .cf-picker-search:focus-visible",
		borderColor("var(--accent)"),
		outline("none"),
		boxShadow("0 0 0 2px color-mix(in srgb, var(--accent) 26%, transparent)"),
	)
	rule(".cf-picker-option",
		background("transparent"),
		border("0"),
		color("var(--text)"),
		fontSize("var(--font-size-md)"),
		justifyContent("space-between"),
		cursor("pointer"),
		padding("var(--space-2) var(--space-3)"),
	)
	rule(".cf-picker-option:hover, .cf-picker-option[aria-selected=\"true\"]",
		background("color-mix(in srgb, var(--accent) 16%, var(--bg-elev))"),
		color("var(--text)"),
	)
	rule(".cf-picker-create",
		background("color-mix(in srgb, var(--accent) 12%, var(--bg-elev))"),
		border("1px dashed var(--accent)"),
		color("var(--text)"),
		fontSize("var(--font-size-sm)"),
		cursor("pointer"),
		marginTop("var(--space-2)"),
	)
	rule(".seg-btn",
		whiteSpace("nowrap"),
	)
	rule(".seg[role=\"radiogroup\"] .seg-btn",
		display("inline-flex"),
		flexDirection("row"),
		alignItems("center"),
		justifyContent("center"),
		textAlign("center"),
	)
	rule(".seg-btn:disabled",
		opacity("0.42"),
		cursor("not-allowed"),
	)
	rule(".set-input:focus-visible, .rate-in:focus-visible, .seg-btn:focus-visible",
		borderColor("var(--accent)"),
		outline("none"),
		boxShadow("0 0 0 2px color-mix(in srgb, var(--accent) 26%, transparent)"),
	)
	// Ensure primary ActionButtons keep their themed accent surface on hover
	// instead of falling back to .btn:hover's neutral surface with dark ink.
	rule(".btn.btn-primary:hover",
		background("color-mix(in srgb, var(--accent) 62%, #000 38%)"),
		borderColor("color-mix(in srgb, var(--accent) 62%, #000 38%)"),
		color("#ffffff"),
	)
	// Native radios, checkboxes, and range sliders inherit the active theme accent.
	rule("input[type=\"radio\"], input[type=\"checkbox\"], input[type=\"range\"]",
		accentColor("var(--accent)"),
	)
	rule(".member-dot",
		width("9px"),
		height("9px"),
		borderRadius("var(--radius-pill)"),
		flexShrink("0"),
	)
	rule(".theme-contrast-list",
		margin("var(--space-1) 0 0"),
		paddingLeft("var(--space-4)"),
		listStyle("disc"),
	)

	// Reusable tab strip & panel design tokens — any tabbed page (Settings, Reports,
	// Studio, etc.) uses .cf-tab-strip + .cf-tab-panel + .cf-tab-view to share the
	// exact sliding highlighter and directional panel transitions.
	rule(":root",
		customProp("--tab-track-bg", "var(--bg-elev)"),
		customProp("--tab-track-border", "var(--border)"),
		customProp("--tab-track-radius", "var(--radius-md)"),
		customProp("--tab-track-pad", "4px"),
		customProp("--tab-track-gap", "4px"),
		customProp("--tab-pill-bg", "color-mix(in srgb, var(--accent) 18%, var(--bg-card))"),
		customProp("--tab-pill-border", "var(--accent)"),
		customProp("--tab-pill-radius", "var(--radius-sm)"),
		customProp("--tab-pill-shadow", "0 2px 8px color-mix(in srgb, var(--accent) 16%, transparent)"),
		customProp("--tab-pill-duration", "var(--motion-layout, 240ms)"),
		customProp("--tab-pill-ease", "var(--ease-enter, cubic-bezier(0.16, 1, 0.3, 1))"),
		customProp("--tab-panel-duration", "var(--motion-layout, 240ms)"),
		customProp("--tab-panel-fade-duration", "var(--motion-standard, 180ms)"),
		customProp("--tab-panel-ease", "var(--ease-enter, cubic-bezier(0.16, 1, 0.3, 1))"),
		customProp("--tab-panel-offset", "12px"),
		customProp("--reveal-duration", "var(--motion-standard, 200ms)"),
		customProp("--reveal-ease", "var(--ease-enter, cubic-bezier(0.16, 1, 0.3, 1))"),
		customProp("--reveal-offset", "6px"),
		customProp("--card-transition", "border-color var(--motion-fast, 140ms) ease, background-color var(--motion-fast, 140ms) ease, box-shadow var(--motion-fast, 140ms) ease"),
	)
	rule("[data-theme=\"light\"]",
		customProp("--tab-pill-bg", "color-mix(in srgb, var(--accent) 16%, var(--bg-card))"),
		customProp("--tab-pill-shadow", "0 2px 8px color-mix(in srgb, var(--accent) 14%, transparent)"),
	)
	// Keep vertical scrollbar gutter stable and clip horizontal tab glides so
	// switching between tall and short tabs never shifts layout on any page.
	rule("main.cf-scroll",
		prop("scrollbar-gutter", "stable"),
	)
	// Lock page and main content scrolling whenever a modal dialog or flip panel
	// is open. CashFlux scrolls inside main.cf-scroll (not body), so locking both
	// html/body and main.cf-scroll stops wheel/touch scroll-through while keeping
	// scrollTop intact and zero layout shift via scrollbar-gutter: stable.
	rule("html:has(.flip-backdrop.show, [role=\"dialog\"][aria-modal=\"true\"], [role=\"alertdialog\"][aria-modal=\"true\"]), body:has(.flip-backdrop.show, [role=\"dialog\"][aria-modal=\"true\"], [role=\"alertdialog\"][aria-modal=\"true\"])",
		overflow("hidden"),
	)
	rule("body:has(.flip-backdrop.show, [role=\"dialog\"][aria-modal=\"true\"], [role=\"alertdialog\"][aria-modal=\"true\"]) main.cf-scroll",
		prop("overflow-y", "hidden !important"),
		prop("overscroll-behavior", "none"),
	)
	rule(".flip-backdrop, .set-body",
		prop("overscroll-behavior", "contain"),
	)
	rule(".cf-tab-view, .settings-page",
		prop("overflow-x", "clip"),
	)
	rule(".cf-tab-strip .seg, .set-tab-strip .seg",
		display("flex"),
		alignItems("stretch"),
		flexWrap("nowrap"),
		overflowX("auto"),
		gap("var(--tab-track-gap)"),
		padding("var(--tab-track-pad)"),
		width("100%"),
		background("var(--tab-track-bg)"),
		border("1px solid var(--tab-track-border)"),
		borderRadius("var(--tab-track-radius)"),
		position("relative"),
	)
	rule(".cf-tab-strip .seg-pill, .set-tab-strip .seg-pill",
		position("absolute"),
		top("var(--tab-track-pad)"),
		bottom("var(--tab-track-pad)"),
		left("0"),
		borderRadius("var(--tab-pill-radius)"),
		background("var(--tab-pill-bg)"),
		border("1px solid var(--tab-pill-border)"),
		boxShadow("var(--tab-pill-shadow)"),
		transition("transform var(--tab-pill-duration) var(--tab-pill-var(--ease-standard)), width var(--tab-pill-duration) var(--tab-pill-var(--ease-standard)), opacity var(--motion-fast, var(--motion-fast)) var(--var(--ease-standard)-standard, cubic-bezier(0.2, 0, 0, 1))"),
		prop("will-change", "transform, width"),
	)
	rule(".cf-tab-strip .seg-btn, .set-tab-strip .seg-btn",
		display("inline-flex"),
		flexDirection("row"),
		flex("1 1 0"),
		alignItems("center"),
		justifyContent("center"),
		textAlign("center"),
		padding("var(--space-2) var(--space-4)"),
		border("1px solid transparent"),
		borderRadius("var(--tab-pill-radius)"),
		background("transparent"),
		color("var(--text-dim)"),
		fontSize("var(--font-size-md)"),
		fontWeight("var(--font-weight-medium)"),
		transition("color var(--motion-standard, var(--motion-base)) var(--var(--ease-standard)-standard, cubic-bezier(0.2, 0, 0, 1)), background-color var(--motion-standard, var(--motion-base)) var(--var(--ease-standard)-standard, cubic-bezier(0.2, 0, 0, 1))"),
	)
	rule(".cf-tab-strip .seg-btn:hover:not(.active), .set-tab-strip .seg-btn:hover:not(.active)",
		background("color-mix(in srgb, var(--text) 6%, transparent)"),
		borderColor("transparent"),
		color("var(--text)"),
		transform("none"),
	)
	rule(".cf-tab-strip .seg-btn.active, [data-theme=\"light\"] .cf-tab-strip .seg-btn.active, .set-tab-strip .seg-btn.active, [data-theme=\"light\"] .set-tab-strip .seg-btn.active",
		background("transparent"),
		borderColor("transparent"),
		color("var(--text)"),
		fontWeight("var(--font-weight-semibold)"),
	)
	keyframes("cf-tab-enter-next",
		at("from",
			opacity("0"),
			transform("translateX(calc(var(--tab-panel-offset) * var(--wonder-on, 1)))"),
		),
		at("to",
			opacity("1"),
			transform("none"),
		),
	)
	keyframes("cf-tab-enter-prev",
		at("from",
			opacity("0"),
			transform("translateX(calc(-1 * var(--tab-panel-offset) * var(--wonder-on, 1)))"),
		),
		at("to",
			opacity("1"),
			transform("none"),
		),
	)
	keyframes("cf-tab-enter-fade",
		at("from",
			opacity("0"),
		),
		at("to",
			opacity("1"),
		),
	)
	rule(".cf-tab-panel.is-enter-next, .settings-tab-panel.is-enter-next",
		animation("cf-tab-enter-next var(--tab-panel-duration) var(--tab-panel-ease) backwards"),
	)
	rule(".cf-tab-panel.is-enter-prev, .settings-tab-panel.is-enter-prev",
		animation("cf-tab-enter-prev var(--tab-panel-duration) var(--tab-panel-ease) backwards"),
	)
	rule(".cf-tab-panel.is-enter-fade, .settings-tab-panel.is-enter-fade",
		animation("cf-tab-enter-fade var(--tab-panel-fade-duration) var(--tab-panel-ease) backwards"),
	)
	rule("[data-wonder=\"off\"] .cf-tab-panel, [data-wonder=\"off\"] .settings-tab-panel",
		animation("none"),
	)
	rule("[data-wonder=\"off\"] .cf-tab-strip .seg-btn, [data-wonder=\"off\"] .cf-tab-strip .seg-pill, [data-wonder=\"off\"] .set-tab-strip .seg-btn, [data-wonder=\"off\"] .set-tab-strip .seg-pill",
		transition("none"),
	)
	ruleMedia("(prefers-reduced-motion: reduce)", ".cf-tab-panel, .settings-tab-panel",
		animation("none"),
	)
	ruleMedia("(prefers-reduced-motion: reduce)", ".cf-tab-strip .seg-btn, .cf-tab-strip .seg-pill, .set-tab-strip .seg-btn, .set-tab-strip .seg-pill",
		transition("none"),
	)

	// Alerts tab grids & compact rule cards.
	rule(".freshness-grid",
		display("grid"),
		gridTemplateColumns("repeat(2, minmax(0, 1fr))"),
		gap("var(--space-2) var(--space-4)"),
	)
	rule(".freshness-item",
		display("flex"),
		alignItems("center"),
		justifyContent("space-between"),
		gap("var(--space-2)"),
		padding("var(--space-2) var(--space-3)"),
		borderRadius("var(--radius-sm)"),
		border("var(--border-hairline)"),
		background("var(--bg-elev)"),
		minWidth("0"),
	)
	rule(".freshness-item-label",
		fontSize("var(--font-size-sm)"),
		color("var(--text)"),
		minWidth("0"),
	)
	rule(".freshness-item-input",
		display("inline-flex"),
		alignItems("center"),
		gap("var(--space-2)"),
		flexShrink("0"),
	)
	rule(".freshness-item-input .rate-in",
		width("4.4rem"),
		textAlign("right"),
		background("var(--bg-card)"),
		border("var(--border-hairline)"),
		borderRadius("var(--radius-sm)"),
		padding("var(--space-1) var(--space-2)"),
		color("var(--text)"),
	)
	rule(".quiet-range-inputs",
		display("flex"),
		flexWrap("wrap"),
		alignItems("center"),
		gap("var(--space-3)"),
	)
	rule("[data-testid=\"settings-quiet-hours\"]",
		flexDirection("column"),
		alignItems("stretch"),
	)
	rule("[data-testid=\"settings-quiet-hours\"] .setting-row-main",
		flex("0 0 auto"),
	)
	rule(".quiet-range-field",
		display("inline-flex"),
		alignItems("center"),
		gap("var(--space-2)"),
		fontSize("var(--font-size-xs)"),
		color("var(--text-dim)"),
	)
	rule(".quiet-range-field .set-input",
		width("auto"),
		minWidth("7.5rem"),
	)
	rule(".alert-rules-grid",
		display("grid"),
		gridTemplateColumns("repeat(2, minmax(0, 1fr))"),
		gap("var(--space-3)"),
	)
	rule(".alert-rule-item",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-2)"),
		padding("var(--space-3) var(--space-4)"),
		borderRadius("var(--radius-md)"),
		border("var(--border-hairline)"),
		background("var(--bg-elev)"),
		minWidth("0"),
	)
	rule(".alert-rule-item.is-off",
		opacity("0.72"),
	)
	rule(".alert-rule-head",
		display("flex"),
		alignItems("center"),
		justifyContent("space-between"),
		gap("var(--space-2)"),
	)
	rule(".alert-rule-head .toggle-row",
		width("100%"),
		padding("0"),
		border("0"),
		margin("0"),
	)
	rule(".alert-rule-controls",
		display("flex"),
		flexWrap("wrap"),
		alignItems("center"),
		gap("var(--space-2) var(--space-3)"),
	)
	rule(".alert-rule-field",
		display("inline-flex"),
		alignItems("center"),
		gap("var(--space-2)"),
		fontSize("var(--font-size-xs)"),
		color("var(--text-dim)"),
	)
	rule(".alert-rule-field .rate-in",
		width("5.25rem"),
		background("var(--bg-card)"),
		border("var(--border-hairline)"),
		borderRadius("var(--radius-sm)"),
		padding("var(--space-1) var(--space-2)"),
		color("var(--text)"),
	)
	rule(".alert-rule-select",
		width("auto"),
		minWidth("8.75rem"),
		maxWidth("12rem"),
		padding("var(--space-1) var(--space-2)"),
		fontSize("var(--font-size-sm)"),
	)
	ruleMedia("(max-width: 820px)", ".alert-rules-grid, .freshness-grid",
		gridTemplateColumns("1fr"),
	)

	// Appearance & ThemeEditor layout helpers.
	rule(".theme-color-grid",
		display("grid"),
		gridTemplateColumns("repeat(2, minmax(0, 1fr))"),
		gap("var(--space-2)"),
	)
	rule(".theme-color-item",
		display("flex"),
		alignItems("center"),
		gap("var(--space-2)"),
		padding("var(--space-2) var(--space-3)"),
		borderRadius("var(--radius-sm)"),
		border("var(--border-hairline)"),
		background("var(--bg-elev)"),
		cursor("pointer"),
		minWidth("0"),
	)
	rule(".theme-color-swatch",
		width("1.75rem"),
		height("1.5rem"),
		padding("0"),
		border("0"),
		background("transparent"),
		cursor("pointer"),
		flexShrink("0"),
	)
	rule(".theme-color-meta",
		display("flex"),
		flexDirection("column"),
		minWidth("0"),
	)
	rule(".theme-color-name",
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-medium)"),
		color("var(--text)"),
		lineHeight("1.2"),
	)
	rule(".theme-color-hex",
		fontSize("var(--font-size-xs)"),
		fontFamily("var(--font-mono)"),
		color("var(--text-dim)"),
	)
	rule(".appearance-music-slider",
		display("inline-flex"),
		alignItems("center"),
		gap("var(--space-3)"),
	)
	rule(".appearance-music-slider .set-range",
		width("10rem"),
	)
	rule(".prefs-compact-input",
		display("inline-flex"),
		alignItems("center"),
		gap("var(--space-2)"),
	)
	rule(".prefs-compact-input .set-input",
		width("9.5rem"),
		minWidth("8.5rem"),
		textAlign("right"),
	)
	rule(".prefs-compact-input .rate-in",
		width("5.25rem"),
		textAlign("right"),
		background("var(--bg-card)"),
		border("var(--border-hairline)"),
		borderRadius("var(--radius-sm)"),
		padding("var(--space-1) var(--space-2)"),
		color("var(--text)"),
	)
	rule(".prefs-date-input",
		width("11rem"),
		minWidth("10rem"),
	)

	// Household tab grids: member chips, visible screen toggle tiles, and FX rate cards.
	rule(".household-members-row",
		display("flex"),
		flexWrap("wrap"),
		alignItems("center"),
		gap("var(--space-2)"),
		padding("var(--space-1) 0 var(--space-2)"),
	)
	rule(".screens-grid",
		display("grid"),
		gridTemplateColumns("repeat(3, minmax(0, 1fr))"),
		gap("var(--space-2)"),
	)
	rule(".screens-grid .toggle-row",
		margin("0"),
		padding("var(--space-2) var(--space-3)"),
		borderRadius("var(--radius-sm)"),
		border("var(--border-hairline)"),
		background("var(--bg-elev)"),
		minHeight("42px"),
		gap("var(--space-2)"),
	)
	rule(".fx-grid",
		display("grid"),
		gridTemplateColumns("repeat(2, minmax(0, 1fr))"),
		gap("var(--space-3)"),
	)
	rule(".fx-grid .fx-card",
		display("flex"),
		flexDirection("column"),
		alignItems("stretch"),
		justifyContent("center"),
		gap("var(--space-2)"),
		margin("0"),
		padding("var(--space-3) var(--space-4)"),
		borderRadius("var(--radius-sm)"),
		border("var(--border-hairline)"),
		background("var(--bg-elev)"),
		minWidth("0"),
	)
	rule(".fx-card-main",
		display("flex"),
		flexWrap("wrap"),
		alignItems("center"),
		gap("var(--space-2)"),
		width("100%"),
	)
	rule(".fx-card-input",
		marginLeft("auto"),
		display("inline-flex"),
		alignItems("center"),
		gap("var(--space-2)"),
	)
	rule(".fx-code",
		display("inline-flex"),
		alignItems("center"),
		justifyContent("center"),
		minWidth("2.75rem"),
		padding("var(--space-1) var(--space-2)"),
		borderRadius("var(--radius-sm)"),
		border("var(--border-hairline)"),
		background("var(--bg-card)"),
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		fontFamily("var(--font-mono)"),
		color("var(--text)"),
	)
	rule(".fx-card .rate-in",
		width("6.5rem"),
		textAlign("right"),
		background("var(--bg-card)"),
		border("var(--border-hairline)"),
		borderRadius("var(--radius-sm)"),
		padding("var(--space-1) var(--space-2)"),
		color("var(--text)"),
		fontVariantNumeric("tabular-nums"),
	)
	rule(".fx-card-meta",
		display("flex"),
		flexWrap("wrap"),
		alignItems("center"),
		justifyContent("space-between"),
		gap("var(--space-2) var(--space-3)"),
		fontSize("var(--font-size-xs)"),
		color("var(--text-dim)"),
	)
	rule(".fx-stale-badge",
		padding("var(--space-1) var(--space-2)"),
		borderRadius("var(--radius-pill)"),
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		color("var(--warn)"),
		background("color-mix(in srgb, var(--warn) 14%, var(--bg-card))"),
		border("1px solid color-mix(in srgb, var(--warn) 40%, var(--border))"),
	)
	ruleMedia("(max-width: 960px)", ".screens-grid",
		gridTemplateColumns("repeat(2, minmax(0, 1fr))"),
	)
	ruleMedia("(max-width: 720px)", ".fx-grid",
		gridTemplateColumns("1fr"),
	)
	ruleMedia("(max-width: 640px)", ".theme-color-grid, .screens-grid",
		gridTemplateColumns("1fr"),
	)

	// ── Shared vertical stack, reveal animation, SectionHeader, FindingRow & DisclosureCard ──
	rule(".cf-stack",
		display("flex"),
		flexDirection("column"),
		gap("var(--gap-panel)"),
	)
	rule(".cf-stack > .card, .cf-stack > div > .card, .cf-tab-view .card, .settings-page .card",
		marginBottom("0"),
	)
	rule(".cf-stack > .mrev",
		marginBottom("0"),
	)
	rule(".set-tab-strip",
		marginBottom("var(--gap-panel)"),
	)
	keyframes("cf-panel-reveal",
		at("from",
			opacity("0"),
			transform("translateY(calc(-1 * var(--reveal-offset) * var(--wonder-on, 1)))"),
		),
		at("to",
			opacity("1"),
			transform("none"),
		),
	)
	rule(".cf-reveal",
		animation("cf-panel-reveal var(--reveal-duration) var(--reveal-ease) backwards"),
	)
	rule("[data-wonder=\"off\"] .cf-reveal",
		animation("none"),
	)
	ruleMedia("(prefers-reduced-motion: reduce)", ".cf-reveal",
		animation("none"),
	)

	// SectionHeader: standardized card/section header with optional badge pill and action slot.
	rule(".cf-section-head",
		display("flex"),
		flexWrap("wrap"),
		alignItems("flex-start"),
		justifyContent("space-between"),
		gap("var(--space-3) var(--space-4)"),
		marginBottom("var(--space-4)"),
	)
	rule(".cf-section-head-main",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-1)"),
		minWidth("0"),
		flex("1 1 14rem"),
	)
	rule(".cf-section-head-title-row",
		display("flex"),
		flexWrap("wrap"),
		alignItems("center"),
		gap("var(--space-2)"),
	)
	rule(".cf-section-head-title",
		display("inline-flex"),
		alignItems("center"),
		gap("var(--space-2)"),
		margin("0"),
		fontSize("var(--font-size-lg)"),
		fontWeight("var(--font-weight-semibold)"),
		lineHeight("1.25"),
		color("var(--text)"),
	)
	rule(".cf-section-head-icon",
		color("var(--accent)"),
		flexShrink("0"),
	)
	rule(".cf-section-head-sub",
		margin("0"),
		fontSize("var(--font-size-sm)"),
		lineHeight("1.45"),
		color("var(--text-dim)"),
	)
	rule(".cf-section-head-actions",
		display("flex"),
		flexWrap("wrap"),
		alignItems("center"),
		gap("var(--space-2)"),
		flexShrink("0"),
	)

	// FindingRow: reusable severity-coded finding/alert row across Automations, Insights, and Ask.
	rule(".cf-finding-list",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-2)"),
	)
	rule(".cf-finding",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-2)"),
		padding("var(--space-3) var(--space-4)"),
		borderRadius("var(--radius-sm)"),
		border("var(--border-hairline)"),
		borderLeft("3px solid var(--text-faint)"),
		background("var(--bg-elev)"),
		transition("var(--card-transition)"),
	)
	rule(".cf-finding:hover",
		borderColor("color-mix(in srgb, var(--accent) 32%, var(--border))"),
	)
	rule(".cf-finding.is-alert",
		borderLeftColor("var(--danger)"),
	)
	rule(".cf-finding.is-warn",
		borderLeftColor("var(--warn)"),
	)
	rule(".cf-finding.is-nudge",
		borderLeftColor("var(--accent)"),
	)
	rule(".cf-finding.is-info",
		borderLeftColor("var(--text-faint)"),
	)
	rule(".cf-finding.is-compact",
		padding("var(--space-2) var(--space-3)"),
		gap("var(--space-1)"),
	)
	rule(".cf-finding-head",
		display("flex"),
		alignItems("baseline"),
		justifyContent("space-between"),
		gap("var(--space-3)"),
	)
	rule(".cf-finding-lead",
		display("flex"),
		alignItems("baseline"),
		gap("var(--space-2)"),
		minWidth("0"),
		flex("1 1 auto"),
	)
	rule(".cf-finding-dot",
		width("0.45rem"),
		height("0.45rem"),
		borderRadius("var(--radius-pill)"),
		flexShrink("0"),
		background("var(--text-faint)"),
		transform("translateY(-0.08em)"),
	)
	rule(".cf-finding.is-alert .cf-finding-dot",
		background("var(--danger)"),
	)
	rule(".cf-finding.is-warn .cf-finding-dot",
		background("var(--warn)"),
	)
	rule(".cf-finding.is-nudge .cf-finding-dot",
		background("var(--accent)"),
	)
	rule(".cf-finding-title",
		fontSize("var(--font-size-md)"),
		fontWeight("var(--font-weight-semibold)"),
		color("var(--text)"),
		lineHeight("1.35"),
		overflowWrap("anywhere"),
	)
	rule(".cf-finding-amount",
		flexShrink("0"),
		fontSize("var(--font-size-md)"),
		fontWeight("var(--font-weight-semibold)"),
		fontVariantNumeric("tabular-nums"),
		color("var(--text)"),
		whiteSpace("nowrap"),
	)
	rule(".cf-finding-amount.is-alert",
		color("var(--danger)"),
	)
	rule(".cf-finding-amount.is-warn",
		color("var(--warn)"),
	)
	rule(".cf-finding-amount.is-nudge",
		color("var(--up, var(--accent))"),
	)
	rule(".cf-finding-detail",
		margin("0"),
		fontSize("var(--font-size-sm)"),
		lineHeight("1.45"),
		color("var(--text-dim)"),
		overflowWrap("anywhere"),
	)
	rule(".cf-finding-meta",
		display("flex"),
		flexWrap("wrap"),
		alignItems("center"),
		gap("var(--space-2)"),
		marginTop("var(--space-1)"),
	)
	rule(".cf-finding-actions",
		display("flex"),
		flexWrap("wrap"),
		alignItems("center"),
		justifyContent("space-between"),
		gap("var(--space-2)"),
		marginTop("var(--space-1)"),
	)

	// Disclosure card variant: bordered, hover-responsive accordion row used for
	// Automations page groups and Ask drawer sections.
	rule(".cf-disclosure-card",
		border("var(--border-hairline)"),
		borderRadius("var(--radius-sm)"),
		background("var(--bg-elev)"),
		transition("var(--card-transition)"),
	)
	rule(".cf-disclosure-card:hover",
		borderColor("color-mix(in srgb, var(--accent) 32%, var(--border))"),
	)
	rule(".cf-disclosure-card > .disclosure-btn",
		padding("var(--space-3) var(--space-4)"),
	)
	rule(".cf-disclosure-card > .disclosure-body",
		padding("0 var(--space-4) var(--space-3)"),
		borderTop("var(--border-hairline)"),
	)
	rule(".cf-disclosure-row-head",
		display("flex"),
		alignItems("center"),
		justifyContent("space-between"),
		gap("var(--space-3)"),
		width("100%"),
		paddingRight("var(--space-2)"),
	)
	rule(".cf-disclosure-row-title",
		fontSize("var(--font-size-md)"),
		fontWeight("var(--font-weight-semibold)"),
		color("var(--text)"),
	)

	// Hero/Section pill polish: prevent multi-word labels (e.g. "Full detail")
	// from wrapping and keep inline pill icons compact across every surface.
	rule(".cf-pill",
		whiteSpace("nowrap"),
		prop("line-height", "1.2"),
	)
	rule("button.cf-pill",
		border("var(--border-hairline)"),
		background("var(--bg-elev)"),
		cursor("pointer"),
		transition("var(--card-transition)"),
	)
	rule("button.cf-pill:hover",
		borderColor("color-mix(in srgb, var(--accent) 45%, var(--border))"),
		color("var(--text)"),
	)
	rule(".cf-pill svg",
		width("0.8rem"),
		height("0.8rem"),
		flexShrink("0"),
	)

	// Large display figure inside a StatusHero Meta/Footer slot (e.g. Insights spend).
	rule(".cf-hero-figure",
		fontFamily("var(--font-serif)"),
		fontSize("var(--font-size-hero)"),
		fontWeight("var(--font-weight-semibold)"),
		lineHeight("1.08"),
		letterSpacing("-0.02em"),
		fontVariantNumeric("tabular-nums"),
		color("var(--text)"),
		margin("var(--space-1) 0"),
	)
	rule(".cf-hero-range",
		margin("0"),
		fontSize("var(--font-size-xs)"),
		color("var(--text-dim)"),
	)
	rule(".cf-period-seg .seg",
		padding("var(--space-1)"),
	)
	rule(".cf-period-seg .seg-btn",
		padding("var(--space-1) var(--space-3)"),
		fontSize("var(--font-size-xs)"),
	)

	// PopoverTray (.cf-tray): reusable floating top-bar drawer shell with header,
	// scrollable body, and calm footer bar. 100% canonical theme tokens.
	rule(".cf-tray",
		position("absolute"),
		top("calc(100% + 8px)"),
		right("0"),
		zIndex("var(--z-dropdown)"),
		width("min(var(--tray-width), calc(100vw - 1.5rem))"),
		maxHeight("var(--tray-max-h)"),
		display("flex"),
		flexDirection("column"),
		borderRadius("var(--tray-radius)"),
		border("var(--border-hairline)"),
		background("var(--bg-card)"),
		boxShadow("0 14px 36px color-mix(in srgb, var(--bg) 58%, transparent)"),
		overflow("hidden"),
		padding("0"),
		gap("0"),
	)
	rule(".cf-tray-head",
		padding("var(--tray-pad) var(--tray-pad) var(--space-3)"),
		borderBottom("1px solid color-mix(in srgb, var(--border) 68%, transparent)"),
		background("color-mix(in srgb, var(--bg-elev) 45%, var(--bg-card))"),
	)
	rule(".cf-tray-head .cf-section-head",
		margin("0"),
	)
	rule(".cf-tray-body",
		flex("1 1 auto"),
		overflowY("auto"),
		padding("var(--space-3) var(--tray-pad)"),
		display("flex"),
		flexDirection("column"),
		gap("var(--gap-item)"),
	)
	rule(".cf-tray-body .notify-preview-list",
		display("flex"),
		flexDirection("column"),
		gap("var(--gap-item)"),
		minWidth("0"),
		maxWidth("none"),
	)
	rule(".cf-tray-empty",
		display("flex"),
		flexDirection("column"),
		alignItems("center"),
		textAlign("center"),
		gap("var(--space-2)"),
		padding("var(--space-5) var(--space-3)"),
		color("var(--text-dim)"),
	)
	rule(".cf-tray-empty-icon",
		display("inline-flex"),
		alignItems("center"),
		justifyContent("center"),
		width("36px"),
		height("36px"),
		borderRadius("var(--radius-pill)"),
		background("color-mix(in srgb, var(--up) 12%, var(--bg-elev))"),
		color("var(--up)"),
	)
	rule(".cf-tray-more",
		margin("0"),
		paddingTop("var(--space-1)"),
		fontSize("var(--font-size-xs)"),
		color("var(--text-dim)"),
		textAlign("center"),
	)
	rule(".cf-tray-foot",
		display("flex"),
		alignItems("center"),
		justifyContent("space-between"),
		gap("var(--space-2)"),
		padding("var(--space-3) var(--tray-pad)"),
		borderTop("1px solid color-mix(in srgb, var(--border) 68%, transparent)"),
		background("color-mix(in srgb, var(--bg-elev) 40%, var(--bg-card))"),
	)
	rule(".cf-tray-foot .notify-panel-foot",
		width("100%"),
		display("flex"),
		alignItems("center"),
		justifyContent("flex-end"),
		gap("var(--space-2)"),
	)
}
