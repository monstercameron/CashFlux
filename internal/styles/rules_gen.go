// SPDX-License-Identifier: MIT
//
// The app design system as type-safe Go. Migrated once (losslessly) from the three
// <style> blocks that used to live in web/index.html, and now the canonical source —
// edit it directly as Go. Rules are emitted in source order so the CSS cascade is
// preserved exactly. See dsl.go for rule()/ruleMedia()/keyframes() and props_gen.go
// for the typed property constructors.

package styles

// registerGenerated emits the app design system (the former index.html <style>
// blocks) as typed rules, in source order so the cascade is preserved.
func registerGenerated() {
	rule(":root",
		customProp("--bg", "#0e0e0f"),
		customProp("--bg-elev", "#1a1a1d"),
		customProp("--bg-card", "#121214"),
		// Hover surface — a touch brighter than the card. Previously only defined in the
		// light theme, so `var(--hover)` was undefined in dark mode and every hover that
		// used it (kebab/overflow menu items, glyph toolbar buttons) had no background.
		customProp("--hover", "#26262b"),
		customProp("--border", "#2a2a2c"),
		customProp("--control-border", "#9a9aa2"),
		customProp("--text", "#f4f4f5"),
		// 2026-07-17 audit: secondary text ran below comfortable contrast (account
		// metadata, task notes, notification copy, chart labels). Both tiers rise
		// one step — dim ~9.1:1, faint ~6.3:1 on the near-black base — still
		// clearly subordinate to --text, no longer straining.
		customProp("--text-dim", "#b6b6be"),
		customProp("--text-faint", "#9a9aa2"),
		// --muted aliases the faint tier. It was defined ONLY in the light theme,
		// so dark-mode var(--muted) resolved to nothing and its two consumers
		// (chip close glyphs, the nav-alt hint) inherited whatever color cascaded
		// (UI/UX task #35 — the empty-token landmine class of bug).
		customProp("--muted", "#9a9aa2"),
		customProp("--accent", "#3aa36a"),
		customProp("--accent-dim", "#1f2c24"),
		customProp("--brand", "#7c83ff"),
		customProp("--danger", "#d8716f"),
		// NOT a legacy token (UI/UX task #34 finding): --radius is the THEME
		// EDITOR's corner-radius knob — internal/theme/theme.go re-emits it per
		// custom theme (t.Radius). The base default is square; surfaces that
		// should follow the user's theme use var(--radius), everything else uses
		// the fixed --radius-sm…xl scale below.
		customProp("--radius", "0px"),
		colorScheme("dark"),
		customProp("--banner-bg", "none"),
		customProp("--icon-stroke", "1.6"),
	)
	rule(".app-banner",
		display("none"),
	)
	rule(":root[data-banner=\"on\"] .app-banner",
		display("block"),
		height("132px"),
		marginBottom("var(--space-4)"),
		backgroundImage("var(--banner-bg, none)"),
		backgroundSize("cover"),
		backgroundPosition("center"),
		border("var(--border-hairline)"),
		borderRadius("var(--radius)"),
		boxShadow("inset 0 -44px 64px -34px rgba(0,0,0,0.55)"),
	)
	rule("*",
		boxSizing("border-box"),
	)
	rule("*, ::before, ::after",
		borderWidth("0"),
		borderStyle("solid"),
		borderColor("currentColor"),
	)
	rule("img, svg, video, canvas, audio, iframe, embed, object",
		display("block"),
		verticalAlign("middle"),
	)
	rule("img, video",
		maxWidth("100%"),
		height("auto"),
	)
	rule("button, input, optgroup, select, textarea",
		fontFamily("inherit"),
		fontFeatureSettings("inherit"),
		fontSize("100%"),
		fontWeight("inherit"),
		lineHeight("inherit"),
		color("inherit"),
		margin("0"),
		padding("0"),
	)
	rule("button, select",
		textTransform("none"),
	)
	rule("button, [type='button'], [type='reset'], [type='submit']",
		webkitAppearance("button"),
		backgroundColor("transparent"),
		backgroundImage("none"),
		cursor("pointer"),
	)
	rule(":-moz-focusring",
		outline("auto"),
	)
	rule("h1, h2, h3, h4, h5, h6",
		fontSize("inherit"),
		fontWeight("inherit"),
	)
	rule("a",
		color("inherit"),
		textDecoration("inherit"),
	)
	rule("ol, ul, menu",
		listStyle("none"),
		margin("0"),
		padding("0"),
	)
	rule("p, h1, h2, h3, h4, h5, h6, blockquote, figure, pre, fieldset, hr",
		margin("0"),
	)
	rule("table",
		borderCollapse("collapse"),
	)
	rule("html, body",
		margin("0"),
		height("100%"),
	)
	rule("::selection",
		background("color-mix(in srgb, var(--accent) 28%, transparent)"),
		color("var(--text)"),
	)
	rule("::-moz-selection",
		background("color-mix(in srgb, var(--accent) 28%, transparent)"),
		color("var(--text)"),
	)
	rule("body",
		fontFamily("var(--font-sans)"),
		background("var(--bg)"),
		color("var(--text)"),
		fontSize("var(--font-size-md)"),
		lineHeight("1.45"),
		webkitFontSmoothing("antialiased"),
	)
	ruleMedia("print", "html",
		customProp("--bg", "#fff !important"),
		customProp("--bg-base", "#fff !important"),
		customProp("--bg-card", "#fff !important"),
		customProp("--bg-elev", "#f6f6f6 !important"),
		customProp("--border", "#ccc !important"),
		customProp("--text", "#111 !important"),
		customProp("--text-dim", "#333 !important"),
		customProp("--text-faint", "#555 !important"),
		colorScheme("light !important"),
	)
	ruleMedia("print", "body",
		background("#fff !important"),
	)
	ruleMedia("print", ".cf-shell, main, main.cf-scroll, #cf-page-view, .bento, .card-alert, .w, .bento .w",
		background("#fff !important"),
	)
	ruleMedia("print", "aside.rail, .rail, .topbar, .mobile-tabbar, .skip-link, .sample-banner, .scope-banner,\n        .app-banner, .toast, .reso-control, .home-hero-actions, .filter-strip, .scope-selector,\n        input, select, textarea,\n        \n        button:not(.btn-link),\n        .txn-table .td-actions, .txn-table th.td-actions,\n        .txn-table .td-select, .txn-table th.td-select",
		display("none !important"),
	)
	ruleMedia("print", ".cf-shell",
		display("block !important"),
		height("auto !important"),
		overflow("visible !important"),
	)
	ruleMedia("print", "main.cf-scroll",
		overflow("visible !important"),
		height("auto !important"),
	)
	ruleMedia("print", ".card, .reports-hero, .w, .home-hero",
		boxShadow("none !important"),
		breakInside("avoid"),
		pageBreakInside("avoid"),
	)
	ruleMedia("print", ".txn-table tr",
		breakInside("avoid"),
		pageBreakInside("avoid"),
	)
	ruleMedia("print", ".txn-table thead",
		display("table-header-group"),
	)
	rawBlockMedia("print", "@page{margin: 1.5cm;}")
	rule("#boot",
		position("fixed"),
		inset("0"),
		display("grid"),
		placeItems("center"),
		background("var(--bg)"),
		zIndex("var(--z-sticky)"),
		transition("opacity var(--motion-overlay) var(--var(--ease-standard)-exit), transform var(--motion-overlay) var(--var(--ease-standard)-exit)"),
	)
	rule("#boot.hidden",
		opacity("0"),
		transform("scale(1.03)"),
		pointerEvents("none"),
	)
	rule(".boot-card",
		display("flex"),
		flexDirection("column"),
		alignItems("center"),
		gap("var(--space-4)"),
	)
	rule(".boot-mark",
		position("relative"),
		width("64px"),
		height("64px"),
		display("grid"),
		placeItems("center"),
	)
	rule(".boot-ring",
		position("absolute"),
		inset("0"),
		width("64px"),
		height("64px"),
		animation("boot-spin 1.15s linear infinite"),
	)
	rule(".boot-ring-track",
		fill("none"),
		stroke("var(--border)"),
		strokeWidth("3"),
	)
	rule(".boot-ring-arc",
		fill("none"),
		stroke("var(--accent)"),
		strokeWidth("3"),
		strokeLinecap("round"),
		strokeDasharray("70 126"),
		strokeDashoffset("0"),
	)
	rule(".boot-c",
		fontFamily("var(--font-serif)"),
		fontWeight("var(--font-weight-semibold)"),
		fontSize("var(--font-size-2xl)"),
		color("var(--text)"),
		lineHeight("1"),
		animation("boot-breathe 1.8s ease-in-out infinite"),
	)
	rule(".boot-word",
		fontFamily("var(--font-serif)"),
		fontSize("var(--font-size-xl)"),
		fontWeight("var(--font-weight-semibold)"),
		letterSpacing("0.01em"),
		color("var(--text)"),
		opacity("0"),
		animation("boot-fade-up var(--motion-narrative, 450ms) var(--ease-enter, ease) forwards"),
	)
	rule(".boot-sub",
		fontSize("var(--font-size-sm)"),
		color("var(--text-faint)"),
		opacity("0"),
		animation("boot-fade-up var(--motion-narrative, 450ms) var(--ease-enter, ease) 100ms forwards"),
	)
	keyframes("boot-spin",
		at("to",
			transform("rotate(360deg)"),
		),
	)
	keyframes("boot-breathe",
		at("0%,100%",
			opacity("0.55"),
			transform("scale(0.97)"),
		),
		at("50%",
			opacity("1"),
			transform("scale(1)"),
		),
	)
	keyframes("boot-fade-up",
		at("from",
			opacity("0"),
			transform("translateY(6px)"),
		),
		at("to",
			opacity("1"),
			transform("none"),
		),
	)
	rule("[data-theme=\"light\"] #boot",
		background("#f7f6f3"),
	)
	rule("[data-theme=\"light\"] .boot-card",
		background("transparent"),
	)
	rule("[data-theme=\"light\"] .boot-c, [data-theme=\"light\"] .boot-word",
		color("#1c1c1e"),
	)
	rule("[data-theme=\"light\"] .boot-sub",
		color("#56565c"),
	)
	rule("[data-theme=\"light\"] .boot-ring-track",
		stroke("#e4e2dd"),
	)
	rule("[data-theme=\"light\"] .boot-ring-arc",
		stroke("#56565c"),
	)
	rule("[data-theme=\"light\"] .insights-thinking",
		background("var(--border, #e4e2dd)"),
		color("var(--text, #1c1c1e)"),
	)
	rule("#app",
		zoom("var(--ui-scale, 1)"),
	)
	rule(".skip-link",
		position("absolute"),
		left("8px"),
		top("-48px"),
		zIndex("var(--z-popover)"),
		background("var(--bg-elev)"),
		color("var(--text)"),
		border("var(--border-hairline)"),
		borderRadius("var(--radius-md)"),
		padding("var(--space-2) var(--space-3)"),
		fontSize("var(--font-size-sm)"),
		textDecoration("none"),
		transition("top var(--motion-fast) var(--ease-standard)"),
	)
	rule(".skip-link:focus",
		top("8px"),
	)
	ruleMedia("(prefers-reduced-motion: reduce)", ".skip-link",
		transition("none"),
	)
	rule("a:focus-visible, button:focus-visible, input:focus-visible, select:focus-visible,\n      textarea:focus-visible, [tabindex]:focus-visible, [role=\"button\"]:focus-visible,\n      [role=\"switch\"]:focus-visible, [role=\"radio\"]:focus-visible",
		outline("2px solid var(--accent)"),
		outlineOffset("2px"),
		borderRadius("var(--radius-sm)"),
	)
	rule("#app.app-enter",
		animation("app-settle var(--motion-narrative, 450ms) var(--ease-enter, ease-out) both"),
	)
	keyframes("app-settle",
		at("from",
			opacity("0"),
			transform("translateY(10px) scale(0.992)"),
		),
		at("to",
			opacity("1"),
			transform("none"),
		),
	)
	ruleMedia("(prefers-reduced-motion: reduce)", "#boot, #boot.hidden",
		transition("opacity var(--motion-base) var(--ease-standard)"),
		transform("none"),
	)
	ruleMedia("(prefers-reduced-motion: reduce)", ".boot-ring, .boot-c, .boot-word, .boot-sub, #app.app-enter",
		animation("none"),
		opacity("1"),
	)
	ruleMedia("(prefers-reduced-motion: reduce)", ".flip-inner, .flip-backdrop",
		transition("none"),
	)
	ruleMedia("(prefers-reduced-motion: reduce)", ".toast",
		animation("none"),
	)
	ruleMedia("(prefers-reduced-motion: reduce)", "aside.rail",
		transition("none"),
	)
	ruleMedia("(prefers-reduced-motion: reduce)", "*, *::before, *::after",
		transitionDuration("0.001ms !important"),
	)
	ruleMedia("(prefers-reduced-motion: reduce)", ":root",
		customProp("--wonder-on", "0 !important"),
		customProp("--wonder-lift", "0px !important"),
		customProp("--wonder-press", "1 !important"),
		customProp("--wonder-shadow", "none !important"),
	)
	rule(":root",
		// Re-tuned onto the v1.2.3 motion scale: fast=120, standard=180, overlay=280.
		// Lift is capped at 1px (standalone cards only), press matches --pressed-scale,
		// and both easings resolve to the three sanctioned curves.
		customProp("--wonder-on", "1"),
		customProp("--wonder-dur-fast", "120ms"),
		customProp("--wonder-dur", "180ms"),
		customProp("--wonder-dur-slow", "280ms"),
		customProp("--wonder-ease", "cubic-bezier(0.2, 0, 0, 1)"),
		customProp("--wonder-ease-out", "cubic-bezier(0.16, 1, 0.3, 1)"),
		customProp("--wonder-lift", "1px"),
		customProp("--wonder-press", ".985"),
		customProp("--wonder-shadow", "0 3px 12px rgba(0,0,0,.12)"),
	)
	rule("[data-wonder=\"off\"]",
		customProp("--wonder-on", "0"),
		customProp("--wonder-dur-fast", "0ms"),
		customProp("--wonder-dur", "0ms"),
		customProp("--wonder-dur-slow", "0ms"),
		customProp("--wonder-lift", "0px"),
		customProp("--wonder-press", "1"),
		customProp("--wonder-shadow", "none"),
	)
	rule("[data-wonder=\"subtle\"]",
		customProp("--wonder-on", ".55"),
		customProp("--wonder-dur", "140ms"),
		customProp("--wonder-lift", "1px"),
		customProp("--wonder-press", ".99"),
		customProp("--wonder-shadow", "0 4px 14px rgba(0,0,0,.12)"),
	)
	rule(".card",
		transition("transform var(--wonder-dur) var(--wonder-var(--ease-standard)), box-shadow var(--wonder-dur) var(--wonder-var(--ease-standard)), border-color var(--wonder-dur-fast) var(--wonder-var(--ease-standard))"),
	)
	rule(".card:hover",
		transform("translateY(calc(-1 * var(--wonder-lift) * var(--wonder-on)))"),
		boxShadow("var(--wonder-shadow)"),
	)
	rule(".btn, .data-btn, .seg-btn, .add-item, .menu-btn, .icon-btn",
		transition("transform var(--wonder-dur-fast) var(--wonder-var(--ease-standard)), background-color var(--wonder-dur-fast) var(--ease-standard), color var(--wonder-dur-fast) var(--ease-standard)"),
	)
	// Press scale (spec §3): 0.985 for the micro window. Segmented controls and
	// table/list rows never scale, so .seg-btn is out and role=button is guarded.
	rule(".btn:active, .data-btn:active, .add-item:active, .menu-btn:active, .icon-btn:active,\n      [role=\"button\"]:not(.seg-btn):not(.row):not(tr):not(.nv):active",
		transform("scale(var(--wonder-press))"),
	)
	rule(".w:not(.drag)",
		transition("transform var(--wonder-dur) var(--wonder-var(--ease-standard)), box-shadow var(--wonder-dur) var(--wonder-var(--ease-standard)), border-color var(--motion-fast) var(--ease-standard)"),
	)
	rule(".w:not(.drag):hover",
		transform("translateY(calc(-1 * var(--wonder-lift) * var(--wonder-on)))"),
		boxShadow("var(--wonder-shadow)"),
	)
	// Rows lift one surface step on hover but never translate (spec §3: "Table/list
	// rows do not translate") — background only, at the fast token.
	rule(".row:not(.txn-table .row)",
		transition("background var(--motion-fast) var(--var(--ease-standard)-standard)"),
	)
	// Nav items crossfade background/color at the fast token (spec §4: previous
	// item's background fades out while the next fades in). No transform.
	rule(".nv",
		transition("background var(--motion-fast) var(--var(--ease-standard)-standard), color var(--motion-fast) var(--var(--ease-standard)-standard)"),
	)
	// Motion spec §4: ONE shared active-page indicator that slides vertically to
	// the selected item over the standard token (the old per-item ::before bar
	// re-animated from scratch on every selection). #cf-rail-ind lives inside the
	// nav scroll container (position:relative, below) and is placed by
	// positionRailIndicator(); it scrolls with its item. The item backgrounds
	// crossfade underneath via the .nv background transition.
	rule("aside.rail nav",
		position("relative"),
	)
	rule("#cf-rail-ind",
		position("absolute"),
		left("0"),
		top("0"),
		width("3px"),
		height("0"),
		background("var(--accent)"),
		borderRadius("0 var(--radius-sm) var(--radius-sm) 0"),
		opacity("0"),
		pointerEvents("none"),
		transition("top var(--motion-standard) var(--var(--ease-standard)-standard), height var(--motion-standard) var(--var(--ease-standard)-standard), opacity var(--motion-fast) var(--var(--ease-standard)-standard)"),
	)
	rule("[data-wonder=\"off\"] #cf-rail-ind",
		transition("none"),
	)
	ruleMedia("(prefers-reduced-motion: reduce)", "#cf-rail-ind",
		transition("none"),
	)
	// Nav items respond with surface/color only — no movement on hover (spec §3:
	// no vertical movement for toolbar-style buttons; §1: controls never shift
	// away from the pointer).
	rule(".nav-link",
		transition("background var(--motion-fast) var(--var(--ease-standard)-standard), color var(--motion-fast) var(--var(--ease-standard)-standard)"),
	)
	rule(".nv:hover svg, .nv:hover .nav-icon",
		transform("scale(calc(1 + 0.06 * var(--wonder-on)))"),
		transition("transform var(--wonder-dur-fast) var(--wonder-var(--ease-standard))"),
	)
	rule(".gear-inline:hover, .gear-abs:hover",
		transform("rotate(calc(38deg * var(--wonder-on)))"),
		color("#f4f4f5"),
	)
	// (Hover scale-growth on the +, bell, and muzak buttons removed — spec §3:
	// button hover is a surface/border response; a control never grows or shifts
	// under the pointer. The bell keeps its icon-state rotation.)
	rule(".notify-btn:hover",
		transform("rotate(calc(18deg * var(--wonder-on)))"),
	)
	// Focus ring behavior (spec §3): the ring appears INSTANTLY on focus and fades
	// out over the micro token when focus leaves. The base state keeps a transparent
	// 2px ring so outline-color can fade on blur; :focus-visible snaps it on with
	// transition:none.
	rule("a, button, input, select, textarea, [tabindex], [role=\"button\"],\n      [role=\"switch\"], [role=\"radio\"]",
		outline("2px solid transparent"),
		outlineOffset("2px"),
		transition("outline-color var(--motion-micro) var(--var(--ease-standard)-exit)"),
	)
	rule("a:focus-visible, button:focus-visible, input:focus-visible, select:focus-visible,\n      textarea:focus-visible, [tabindex]:focus-visible, [role=\"button\"]:focus-visible,\n      [role=\"switch\"]:focus-visible, [role=\"radio\"]:focus-visible",
		transition("none"),
		outlineOffset("2px"),
	)
	keyframes("wonder-page-enter",
		at("from",
			opacity("0"),
			transform("translateY(calc(8px * var(--wonder-on)))"),
		),
		at("to",
			opacity("1"),
			transform("none"),
		),
	)
	// Page-content transitions run at the Layout token (spec §2: 240ms). The fill is
	// backwards, not both: a forwards fill keeps the page's identity transform after the
	// entrance, and a transform makes the page the containing block for fixed overlays
	// such as the bulk bar. The end state matches the page's base style.
	rule("#cf-page-view.page-enter",
		animation("wonder-page-enter var(--motion-layout) var(--ease-enter) backwards"),
	)
	rule("[data-wonder=\"off\"] #cf-page-view.page-enter",
		animation("none"),
	)
	ruleMedia("(prefers-reduced-motion: reduce)", "#cf-page-view.page-enter",
		animation("none"),
	)
	rule("#cf-page-view",
		viewTransitionName("cf-page"),
	)
	keyframes("wonder-xfade-out",
		at("from",
			opacity("1"),
		),
		at("to",
			opacity("0"),
		),
	)
	keyframes("wonder-xfade-in",
		at("from",
			opacity("0"),
		),
		at("to",
			opacity("1"),
		),
	)
	rule("::view-transition-old(cf-page)",
		animation("wonder-xfade-out var(--wonder-dur, 160ms) var(--wonder-ease, ease) both"),
	)
	rule("::view-transition-new(cf-page)",
		animation("wonder-xfade-in var(--wonder-dur, 160ms) var(--wonder-ease, ease) both"),
	)
	rule("[data-wonder=\"off\"] #cf-page-view",
		viewTransitionName("none"),
	)
	ruleMedia("(prefers-reduced-motion: reduce)", "#cf-page-view",
		viewTransitionName("none"),
	)
	ruleMedia("(prefers-reduced-motion: reduce)", "::view-transition-old(cf-page),\n        ::view-transition-new(cf-page)",
		animation("none"),
	)
	rule(".btn, .btn-primary, .set-btn.save, .data-btn, .add-item",
		position("relative"),
		overflow("hidden"),
	)
	rule(".btn::after, .btn-primary::after, .set-btn.save::after, .data-btn::after, .add-item::after",
		content("''"),
		position("absolute"),
		inset("0"),
		background("radial-gradient(circle, rgba(255,255,255,0.35) 0%, transparent 70%)"),
		transform("scale(0)"),
		opacity("0"),
		transition("transform var(--wonder-dur) var(--wonder-var(--ease-standard)),\n                    opacity var(--wonder-dur) var(--wonder-var(--ease-standard))"),
		pointerEvents("none"),
		borderRadius("inherit"),
	)
	rule(".btn:active::after, .btn-primary:active::after, .set-btn.save:active::after,\n      .data-btn:active::after, .add-item:active::after",
		transform("scale(calc(2.2 * var(--wonder-on)))"),
		opacity("calc(1 * var(--wonder-on))"),
		transitionDuration("0ms"),
	)
	// Success mark settles exactly once (spec §2: no overshoot).
	keyframes("wonder-success-pulse",
		at("0%",
			transform("scale(.6)"),
			opacity(".4"),
		),
		at("100%",
			transform("scale(1)"),
			opacity("1"),
		),
	)
	rule(".toast:not(.toast-err)::before",
		animation("wonder-success-pulse calc(var(--wonder-dur-slow) * var(--wonder-on, 1)) var(--wonder-ease-out) both"),
	)
	rule("[data-wonder=\"off\"] .toast:not(.toast-err)::before",
		animation("none"),
	)
	ruleMedia("(prefers-reduced-motion: reduce)", ".toast:not(.toast-err)::before",
		animation("none"),
	)
	// (v1.2.3 motion spec §2: ledger/account/task/notification rows are never
	// staggered during ordinary filtering — the old wonder-row-enter entrance
	// cascade replayed on every list re-render, so it is gone entirely. Rows
	// appear with the page; the page-level transition is the only entrance.)
	keyframes("wonder-bento-enter",
		at("from",
			opacity("0"),
			transform("scale(calc(1 - 0.02 * var(--wonder-on)))"),
		),
		at("to",
			opacity("1"),
			transform("none"),
		),
	)
	// The tile's resting state is VISIBLE (opacity:1); the entrance is purely
	// additive motion layered on top. Fill-mode is `forwards`, not `both`: `both`
	// backfills the from{opacity:0} keyframe as the pre-animation state, so a tile
	// whose entrance animation never runs to completion — e.g. a cold deep-link
	// where the main thread is saturated by wasm boot, or a re-render that restarts
	// the animation mid-flight — could settle at opacity:0 and stay invisible with
	// nothing to re-trigger it (the "top tile doesn't render on a direct URL load"
	// bug). With a visible base + `forwards`, a dropped animation degrades to
	// "shown immediately" instead of "hidden forever".
	rule(".bento .w",
		opacity("1"),
		animation("wonder-bento-enter var(--wonder-dur-slow) var(--wonder-ease-out) forwards"),
	)
	rule("[data-wonder=\"off\"] .bento .w",
		animation("none"),
	)
	ruleMedia("(prefers-reduced-motion: reduce)", ".bento .w",
		animation("none"),
	)
	// Toasts rise and settle exactly once (spec §2: no overshoot) — the old
	// bounce midpoint + elastic bezier are gone; enter curve at the overlay token.
	keyframes("wonder-toast-in",
		at("from",
			opacity("0"),
			transform("translate(-50%, calc(0.6rem * var(--wonder-on)))"),
		),
		at("to",
			opacity("1"),
			transform("translate(-50%, 0)"),
		),
	)
	keyframes("toast-in",
		at("from",
			opacity("0"),
			transform("translate(-50%, calc(0.6rem * var(--wonder-on)))"),
		),
		at("to",
			opacity("1"),
			transform("translate(-50%, 0)"),
		),
	)
	rule(".toast",
		animation("toast-in var(--motion-overlay) var(--ease-enter) both"),
	)
	rule(".toast.hide",
		animation("none"),
		transition("opacity var(--wonder-dur-fast) var(--wonder-var(--ease-standard)),\n                    transform var(--wonder-dur-fast) var(--wonder-var(--ease-standard))"),
		opacity("0"),
		transform("translate(-50%, 0.3rem)"),
	)
	rule("[data-wonder=\"off\"] .toast",
		animation("none"),
	)
	rule("[data-wonder=\"off\"] .toast.hide",
		transition("none"),
	)
	ruleMedia("(prefers-reduced-motion: reduce)", ".toast",
		animation("none"),
	)
	ruleMedia("(prefers-reduced-motion: reduce)", ".toast.hide",
		transition("none"),
	)
	keyframes("wonder-shimmer",
		at("from",
			backgroundPosition("-200% 0"),
		),
		at("to",
			backgroundPosition("200% 0"),
		),
	)
	rule(".skeleton",
		background("var(--bg-elev, rgba(255,255,255,0.04))"),
		borderRadius("var(--radius-md)"),
		color("transparent !important"),
		pointerEvents("none"),
	)
	rule(".skeleton.shimmer,\n      .shimmer",
		background("linear-gradient(\n          90deg,\n          var(--bg-elev, rgba(255,255,255,0.04)) 25%,\n          rgba(255,255,255,0.08) 50%,\n          var(--bg-elev, rgba(255,255,255,0.04)) 75%\n        )"),
		backgroundSize("200% 100%"),
		animation("wonder-shimmer calc(var(--wonder-dur-slow) * 4) linear infinite"),
	)
	rule("[data-wonder=\"off\"] .shimmer,\n      [data-wonder=\"off\"] .skeleton.shimmer",
		animation("none"),
		background("var(--bg-elev, rgba(255,255,255,0.04))"),
	)
	ruleMedia("(prefers-reduced-motion: reduce)", ".shimmer, .skeleton.shimmer",
		animation("none"),
		background("var(--bg-elev, rgba(255,255,255,0.04))"),
	)
	rule(".wonder-reveal",
		opacity("0"),
		transform("translateY(calc(14px * var(--wonder-on, 1)))"),
		transition("opacity var(--wonder-dur-slow) var(--wonder-var(--ease-standard)),\n                    transform var(--wonder-dur-slow) var(--wonder-var(--ease-standard))"),
		willChange("opacity, transform"),
	)
	rule(".wonder-reveal.in-view",
		opacity("1"),
		transform("none"),
	)
	rule("[data-wonder=\"off\"] .wonder-reveal,\n      [data-wonder=\"off\"] .wonder-reveal.in-view",
		opacity("1 !important"),
		transform("none !important"),
		transition("none !important"),
		willChange("auto !important"),
	)
	ruleMedia("(prefers-reduced-motion: reduce)", ".wonder-reveal,\n        .wonder-reveal.in-view",
		opacity("1 !important"),
		transform("none !important"),
		transition("none !important"),
		willChange("auto !important"),
	)
	keyframes("wonder-chart-draw",
		at("from",
			strokeDashoffset("1"),
		),
		at("to",
			strokeDashoffset("0"),
		),
	)
	keyframes("wonder-chart-fade",
		at("from",
			opacity("0"),
		),
		at("to",
			opacity("1"),
		),
	)
	rule(".wonder-chart-line",
		strokeDasharray("1"),
		animation("wonder-chart-draw var(--wonder-dur-slow) var(--wonder-ease-out) both"),
	)
	rule(".wonder-chart-area",
		animation("wonder-chart-fade var(--wonder-dur-slow) var(--wonder-ease-out) both"),
	)
	rule("[data-wonder=\"off\"] .wonder-chart-line,\n      [data-wonder=\"off\"] .wonder-chart-area",
		animation("none"),
	)
	ruleMedia("(prefers-reduced-motion: reduce)", ".wonder-chart-line,\n        .wonder-chart-area",
		animation("none"),
	)
	rule("#boot-error",
		display("none"),
		position("fixed"),
		inset("auto 1rem 1rem 1rem"),
		zIndex("var(--z-sticky)"),
		background("#3b0d0d"),
		color("#fecaca"),
		border("1px solid #7f1d1d"),
		padding("var(--space-3) var(--space-4)"),
		borderRadius("var(--radius-lg)"),
		fontFamily("var(--font-mono)"),
		fontSize("var(--font-size-sm)"),
		whiteSpace("pre-wrap"),
	)
	rule(".app",
		minHeight("100vh"),
		display("flex"),
		flexDirection("column"),
	)
	rule(".topbar",
		position("sticky"),
		top("0"),
		zIndex("var(--z-overlay)"),
		display("flex"),
		alignItems("center"),
		gap("var(--space-5)"),
		padding("var(--space-3) var(--space-5)"),
		background("rgba(11,16,32,0.85)"),
		backdropFilter("blur(8px)"),
		borderBottom("var(--border-hairline)"),
		flexWrap("nowrap"),
		minHeight("3.5rem"),
	)
	rule(".topbar",
		// --tb-h matches the .btn-tool standard control height (38px) so the
		// header speaks the same control language as every page toolbar.
		customProp("--tb-h", "2.375rem"),
		gap("var(--space-4)"),
	)
	rule(".tb-title",
		minWidth("0"),
		// Shrink LAST — the page title (e.g. "Reports") was truncating to "Re…"
		// at ~1100px because the scope/period context yielded no space first.
		flexShrink("1"),
	)
	rule(".tb-context, .tb-actions",
		display("inline-flex"),
		alignItems("center"),
	)
	rule(".tb-context",
		gap("var(--space-2)"),
		// Yield width before the page title does (its member/period controls can
		// compress); keeps short titles from over-truncating on 13" laptops.
		minWidth("0"),
		flexShrink("4"),
	)
	rule(".tb-actions",
		gap("var(--space-2)"),
		// The actions cluster owns the row's slack: it pins to the right edge while
		// the context group (scope/period/status) sits LEFT-ANCHORED beside the
		// title, so those controls keep one stable position on every page instead
		// of drifting with the period pill's width/presence.
		marginLeft("auto"),
	)
	rule(".tb-actions::before",
		content("\"\""),
		alignSelf("center"),
		width("1px"),
		height("1.15rem"),
		margin("0 var(--space-2)"),
		background("var(--border)"),
	)
	rule(".period-control",
		position("relative"),
		display("inline-flex"),
		alignItems("center"),
		height("var(--tb-h)"),
		border("var(--border-hairline)"),
		borderRadius("var(--radius-lg)"),
		background("var(--bg-elev, transparent)"),
		overflow("visible"),
	)
	rule(".period-step",
		display("inline-flex"),
		alignItems("center"),
		justifyContent("center"),
		width("1.7rem"),
		height("100%"),
		border("0"),
		background("transparent"),
		color("var(--text-dim)"),
		cursor("pointer"),
		borderRadius("var(--radius-md)"),
	)
	rule(".period-step:hover",
		background("var(--hover, color-mix(in srgb, var(--text) 8%, transparent))"),
		color("var(--text)"),
	)
	rule(".period-pill",
		display("inline-flex"),
		alignItems("center"),
		justifyContent("center"),
		gap("var(--space-2)"),
		height("100%"),
		// A floor width so "May 2026" vs "September 2026" doesn't nudge the
		// neighbouring controls every month step.
		minWidth("6.5rem"),
		padding("0 var(--space-2)"),
		border("0"),
		borderInline("1px solid var(--border)"),
		background("transparent"),
		color("inherit"),
		font("inherit"),
		fontSize("var(--font-size-sm)"),
		fontVariantNumeric("tabular-nums"),
		cursor("pointer"),
		whiteSpace("nowrap"),
	)
	rule(".period-pill:hover",
		background("var(--hover, color-mix(in srgb, var(--text) 8%, transparent))"),
	)
	rule(".period-pill[aria-expanded=\"true\"]",
		background("color-mix(in srgb, var(--accent) 12%, transparent)"),
	)
	rule(".period-caret",
		color("var(--text-dim)"),
		transition("transform var(--motion-fast) var(--ease-standard)"),
	)
	rule(".period-pill[aria-expanded=\"true\"] .period-caret",
		transform("rotate(180deg)"),
	)
	rule(".period-pop",
		minWidth("17rem"),
		padding("var(--space-3)"),
		display("flex"),
		flexDirection("column"),
		gap("var(--space-2)"),
	)
	rule(".period-pop .seg",
		display("flex"),
		width("100%"),
	)
	rule(".period-pop .seg-btn",
		flex("1"),
		justifyContent("center"),
	)
	rule(".period-presets",
		display("flex"),
		flexWrap("wrap"),
		gap("var(--space-2)"),
	)
	rule(".period-preset",
		padding("var(--space-1) var(--space-3)"),
		border("var(--border-hairline)"),
		borderRadius("var(--radius-pill)"),
		background("transparent"),
		color("var(--text-dim)"),
		fontSize("var(--font-size-xs)"),
		cursor("pointer"),
		transition("background var(--motion-fast), color var(--motion-fast), border-color var(--motion-fast)"),
	)
	rule(".period-preset:hover",
		background("color-mix(in srgb, var(--accent) 10%, transparent)"),
		color("var(--text)"),
		borderColor("var(--accent)"),
	)
	rule(".period-rangetoggle",
		alignSelf("flex-start"),
		padding("var(--space-1) var(--space-1)"),
		border("0"),
		background("transparent"),
		color("var(--accent)"),
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		cursor("pointer"),
	)
	rule(".period-rangetoggle:hover",
		textDecoration("underline"),
	)
	rule(".period-rangerow",
		paddingTop("var(--space-1)"),
	)
	// Standalone action buttons (bell, ⋯ More) wear the standard .btn/.btn-tool
	// chrome — bordered bg-elev squares at the shared control height — so the
	// header uses the same control language as every page toolbar.
	rule(".topbar .tb-actions .notify-btn",
		width("var(--tb-h)"),
		height("var(--tb-h)"),
		borderRadius("var(--radius-lg)"),
		border("var(--border-hairline)"),
		background("var(--bg-elev)"),
		color("var(--text-dim)"),
		display("inline-flex"),
		alignItems("center"),
		justifyContent("center"),
		transition("background-color var(--motion-fast) var(--var(--ease-standard)-standard), border-color var(--motion-fast) var(--var(--ease-standard)-standard), color var(--motion-fast) var(--var(--ease-standard)-standard)"),
	)
	rule(".topbar .tb-actions .notify-btn:hover",
		background("color-mix(in srgb, var(--bg-elev) 94%, var(--text))"),
		borderColor("color-mix(in srgb, var(--border) 88%, var(--text))"),
		color("var(--text)"),
	)
	// The +Add is a true SPLIT BUTTON: one bordered accent-tinted container, the
	// one-click quick-add on the left and the open-the-menu caret behind an inner
	// divider. (Scoped :not(.topbar-more) — the ⋯ menu reuses .add-wrap for its
	// popover positioning but is a standalone icon button.)
	rule(".topbar .tb-actions .add-wrap:not(.topbar-more)",
		height("var(--tb-h)"),
		border("1px solid color-mix(in srgb, var(--accent) 45%, var(--border))"),
		borderRadius("var(--radius-lg)"),
		background("var(--bg-elev)"),
	)
	rule(".topbar .tb-actions .add-btn",
		width("calc(var(--tb-h) - 2px)"),
		height("100%"),
		border("0"),
		borderRadius("var(--radius-md) 0 0 var(--radius-md)"),
		background("transparent"),
		color("var(--accent)"),
		display("inline-flex"),
		alignItems("center"),
		justifyContent("center"),
		transition("background-color var(--motion-fast) var(--var(--ease-standard)-standard)"),
	)
	rule(".topbar .tb-actions .add-caret",
		width("1.4rem"),
		height("100%"),
		border("0"),
		borderLeft("1px solid color-mix(in srgb, var(--accent) 30%, var(--border))"),
		borderRadius("0 var(--radius-md) var(--radius-md) 0"),
		background("transparent"),
		color("var(--text-dim)"),
		display("inline-flex"),
		alignItems("center"),
		justifyContent("center"),
		transition("background-color var(--motion-fast) var(--var(--ease-standard)-standard), color var(--motion-fast) var(--var(--ease-standard)-standard)"),
	)
	rule(".topbar .tb-actions .add-btn:hover,\n      .topbar .tb-actions .add-caret:hover",
		background("color-mix(in srgb, var(--accent) 12%, transparent)"),
		color("var(--accent)"),
	)
	rule(".topbar-secondary",
		display("none !important"),
	)
	rule(".topbar-more",
		display("inline-flex !important"),
	)
	rule(".topbar .tb-context > *, .topbar .tb-actions > *",
		flex("none"),
	)
	ruleMedia("(max-width: 1000px)", ".topbar [data-testid=\"profile-switch-btn\"]",
		display("none !important"),
	)
	rule(".brand",
		display("flex"),
		alignItems("center"),
		gap("var(--space-2)"),
		fontWeight("var(--font-weight-semibold)"),
		whiteSpace("nowrap"),
	)
	rule(".brand-mark",
		display("grid"),
		placeItems("center"),
		width("1.6rem"),
		height("1.6rem"),
		background("color-mix(in srgb, var(--accent) 72%, #000 28%)"),
		color("#ffffff"),
		borderRadius("var(--radius-lg)"),
		fontWeight("var(--font-weight-semibold)"),
	)
	rule(".brand-name",
		fontSize("var(--font-size-lg)"),
		letterSpacing("-0.01em"),
	)
	rule(".nav",
		display("flex"),
		gap("var(--space-1)"),
		flexWrap("nowrap"),
	)
	rule(".nav-link",
		appearance("none"),
		border("0"),
		background("transparent"),
		color("var(--text-dim)"),
		font("inherit"),
		fontSize("var(--font-size-md)"),
		padding("var(--space-2) var(--space-3)"),
		borderRadius("var(--radius-lg)"),
		cursor("pointer"),
		whiteSpace("nowrap"),
		transition("background var(--motion-fast), color var(--motion-fast)"),
	)
	rule(".nav-link:hover",
		background("var(--bg-elev)"),
		color("var(--text)"),
	)
	rule(".nav-link.active",
		background("var(--accent-dim)"),
		color("var(--accent)"),
		fontWeight("var(--font-weight-semibold)"),
	)
	rule(".page",
		width("100%"),
		maxWidth("1040px"),
		margin("0 auto"),
		padding("var(--space-5) var(--space-5) var(--space-8)"),
	)
	ruleMedia("(min-width: 1441px)", "main.cf-scroll > :not(.topbar)",
		maxWidth("1440px"),
		marginInline("auto"),
	)
	rule(".page-head",
		marginBottom("var(--space-5)"),
	)
	rule(".page-title",
		margin("0"),
		fontSize("var(--font-size-2xl)"),
		letterSpacing("-0.02em"),
	)
	rule(".page-sub",
		margin("var(--space-1) 0 0"),
		color("var(--text-dim)"),
	)
	rule(".card",
		background("var(--bg-card)"),
		border("var(--border-hairline)"),
		borderRadius("var(--radius)"),
		padding("var(--space-5)"),
		marginBottom("var(--space-4)"),
	)
	rule(".card",
		boxShadow("0 1px 1px rgba(0,0,0,0.20), 0 10px 26px -18px rgba(0,0,0,0.55),\n                    inset 0 1px 0 rgba(255,255,255,0.035)"),
	)
	rule("[data-theme=\"light\"] .card",
		boxShadow("0 1px 2px rgba(17,24,39,0.05), 0 12px 28px -20px rgba(17,24,39,0.16),\n                    inset 0 1px 0 rgba(255,255,255,0.7)"),
	)
	rule(".insight-list",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-2)"),
		marginTop("var(--space-2)"),
	)
	rule(".insight-row",
		display("flex"),
		alignItems("flex-start"),
		gap("var(--space-3)"),
		margin("0"),
		lineHeight("1.45"),
	)
	rule(".insight-dot",
		flex("none"),
		fontWeight("var(--font-weight-semibold)"),
		fontSize("var(--font-size-lg)"),
		lineHeight("1.35"),
	)
	rule(".section-divider",
		display("flex"),
		alignItems("center"),
		gap("var(--space-3)"),
		margin("var(--space-5) 0 var(--space-3)"),
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		letterSpacing("0.06em"),
		textTransform("uppercase"),
		color("var(--text-dim)"),
	)
	rule(".section-divider::after",
		content("\"\""),
		flex("1"),
		height("1px"),
		background("var(--border)"),
	)
	rule(".section-divider:first-child",
		marginTop("0"),
	)
	rule("[data-theme=\"light\"] .section-divider",
		color("#686870"),
	)
	rule("[data-density=\"compact\"] .card",
		padding("var(--space-3) var(--space-3)"),
		marginBottom("var(--space-3)"),
	)
	rule("[data-density=\"compact\"] .card-title",
		marginBottom("var(--space-2)"),
	)
	rule("[data-density=\"compact\"] .row",
		paddingTop("var(--space-1)"),
		paddingBottom("var(--space-1)"),
	)
	rule("[data-density=\"compact\"] .field, [data-density=\"compact\"] .btn",
		paddingTop("var(--space-2)"),
		paddingBottom("var(--space-2)"),
		minHeight("40px"),
	)
	rule("[data-theme=\"light\"]",
		customProp("--bg", "#f7f6f3"),
		customProp("--bg-base", "#f7f6f3"),
		customProp("--bg-elev", "#efede8"),
		customProp("--bg-card", "#ffffff"),
		customProp("--border", "#e4e2dd"),
		customProp("--control-border", "#56565c"),
		customProp("--text", "#1c1c1e"),
		customProp("--text-dim", "#4e4e55"),
		// Audit contrast raise: the light faint tier steps from ~5.2:1 to ~6.1:1.
		customProp("--text-faint", "#5e5e66"),
		customProp("--muted", "#56565c"),
		customProp("--accent", "#1e7244"),
		customProp("--accent-dim", "#e4f3ea"),
		customProp("--warn", "#8f5000"),
		customProp("--hover", "#e8e6e1"),
		// Keep fallback theme colors usable when the preference writer is unavailable.
		customProp("--down", "#b3322f"),
		customProp("--accent-ink", "#102318"),
		customProp("--primary-button-ink", "#102318"),
		colorScheme("light"),
	)
	rule(":root[data-theme=\"light\"]",
		customProp("--money-positive", "#157a43"),
	)
	rule("[data-theme=\"light\"] .bg-base",
		backgroundColor("#f7f6f3"),
	)
	rule("[data-theme=\"light\"] .bg-tile",
		backgroundColor("#ffffff"),
	)
	rule("[data-theme=\"light\"] .bg-hover, [data-theme=\"light\"] .hover\\:bg-hover:hover",
		backgroundColor("#efede8"),
	)
	rule("[data-theme=\"light\"] .text-fg",
		color("#1c1c1e"),
	)
	rule("[data-theme=\"light\"] .text-dim",
		color("#56565c"),
	)
	rule("[data-theme=\"light\"] .text-faint",
		color("#5e5e66"),
	)
	rule("[data-theme=\"light\"] .text-warn",
		color("#8f5000"),
	)
	rule("[data-theme=\"light\"] .cal-head",
		color("#5e5e66"),
	)
	rule("[data-theme=\"light\"] .card-title, [data-theme=\"light\"] .page-title,\n      [data-theme=\"light\"] .row-desc, [data-theme=\"light\"] .stat-value,\n      [data-theme=\"light\"] .budget-amount,\n      [data-theme=\"light\"] .amount:not(.amount-income):not(.amount-expense),\n      [data-theme=\"light\"] .budget .row-desc",
		color("#1c1c1e"),
	)
	rule("[data-theme=\"light\"] .budget-drill, [data-theme=\"light\"] button.row-desc",
		color("#1c1c1e !important"),
	)
	rule("[data-theme=\"light\"] .bar",
		background("#efede8 !important"),
		borderColor("#e4e2dd !important"),
	)
	rule("[data-theme=\"light\"] .stat",
		background("#ffffff !important"),
		borderColor("#e4e2dd"),
	)
	rule("[data-theme=\"light\"] .hero-stat-value",
		color("#1c1c1e !important"),
	)
	rule("[data-theme=\"light\"] .reports-hero",
		background("#ffffff !important"),
		borderColor("#e4e2dd"),
	)
	rule("[data-theme=\"light\"] svg[id^=\"cf-mmd\"] text, [data-theme=\"light\"] .mermaid text",
		fill("#1c1c1e !important"),
	)
	rule("[data-theme=\"light\"] .cf-chart text",
		fill("#1c1c1e !important"),
	)
	rule("[data-theme=\"light\"] .cf-chart .x-axis text,\n      [data-theme=\"light\"] .cf-chart .y-axis text",
		fill("#686870 !important"),
	)
	rule("[data-theme=\"light\"] .budget",
		borderColor("#e4e2dd"),
	)
	rule("[data-theme=\"light\"] .muted, [data-theme=\"light\"] .row-meta,\n      [data-theme=\"light\"] .budget-sub,\n      [data-theme=\"light\"] .stat-label, [data-theme=\"light\"] .page-sub,\n      [data-theme=\"light\"] .set-label, [data-theme=\"light\"] .t-caption",
		color("#3c3c43"),
	)
	rule("[data-theme=\"light\"] .border-line, [data-theme=\"light\"] .border-r, [data-theme=\"light\"] .border-b",
		borderColor("#e4e2dd"),
	)
	rule("[data-theme=\"light\"] .bg-\\[\\#1c1c1e\\]",
		backgroundColor("#ececec"),
		color("#1c1c1e"),
	)
	rule("[data-theme=\"light\"] .bg-fg",
		backgroundColor("#1c1c1e"),
	)
	rule("[data-theme=\"light\"] .text-base",
		color("#f7f6f3"),
	)
	rule("[data-theme=\"light\"] .wh h2, [data-theme=\"light\"] .wh h3",
		color("#1c1c1e"),
	)
	rule("[data-theme=\"light\"] .wh .wh-title",
		color("#1c1c1e"),
	)
	rule("[data-theme=\"light\"] .wh .grip",
		color("#6a6a72"),
	)
	rule("[data-theme=\"light\"] .w",
		background("var(--bg-card, #ffffff) !important"),
		borderColor("#e4e2dd"),
	)
	rule("[data-theme=\"light\"] .bento > .w",
		padding("0"),
	)
	rule("[data-theme=\"light\"] .attention-item",
		background("var(--bg-card, #ffffff)"),
		color("#1c1c1e"),
		borderColor("#e4e2dd"),
	)
	rule("[data-theme=\"light\"] .attention-item.is-critical",
		background("color-mix(in srgb, var(--danger, #dc2626) 6%, #ffffff)"),
		borderColor("color-mix(in srgb, var(--danger, #dc2626) 30%, #e4e2dd)"),
	)
	rule("[data-theme=\"light\"] .attention-item.is-warning",
		background("color-mix(in srgb, var(--warn, #d97706) 6%, #ffffff)"),
		borderColor("color-mix(in srgb, var(--warn, #d97706) 30%, #e4e2dd)"),
	)
	rule("[data-theme=\"light\"] .bento, [data-theme=\"light\"] .bento + *, [data-theme=\"light\"] main > div",
		backgroundColor("var(--bg)"),
	)
	rule("[data-theme=\"light\"] .topbar",
		background("rgba(247,246,243,0.92) !important"),
		color("#1c1c1e"),
		borderColor("#e4e2dd"),
	)
	rule("[data-theme=\"light\"] aside.rail, [data-theme=\"light\"] .rail",
		background("var(--bg-elev) !important"),
		color("#1c1c1e"),
	)
	rule("[data-theme=\"light\"] main",
		background("var(--bg) !important"),
	)
	rule("[data-theme=\"light\"] aside.rail .nv.active, [data-theme=\"light\"] aside.rail .nv[aria-current=\"page\"]",
		background("var(--accent-dim) !important"),
		color("#1c1c1e !important"),
	)
	rule("[data-theme=\"light\"] aside.rail .nv",
		color("#3c3c43"),
	)
	rule("[data-theme=\"light\"] aside.rail .nv:hover",
		background("#efede8 !important"),
		color("#1c1c1e"),
	)
	rule("[data-theme=\"light\"] aside.rail .rail-section",
		color("#6a6a72"),
	)
	rule("[data-theme=\"light\"] .muzak-btn, [data-theme=\"light\"] .notify-btn, [data-theme=\"light\"] .add-btn",
		background("#ffffff !important"),
		color("#3c3c43"),
		border("1px solid #e4e2dd"),
	)
	rule("[data-theme=\"light\"] .muzak-btn:hover, [data-theme=\"light\"] .notify-btn:hover, [data-theme=\"light\"] .add-btn:hover",
		background("#efede8 !important"),
		color("#1c1c1e"),
	)
	rule("[data-theme=\"light\"] .add-menu, [data-theme=\"light\"] .notify-menu, [data-theme=\"light\"] .muzak-menu",
		background("#ffffff !important"),
		borderColor("#e4e2dd !important"),
		color("#1c1c1e"),
	)
	rule("[data-theme=\"light\"] .notify-item:hover",
		background("#efede8 !important"),
		color("#1c1c1e"),
	)
	rule("[data-theme=\"light\"] .empty, [data-theme=\"light\"] .w .empty, [data-theme=\"light\"] .card .empty",
		color("#4b4b52 !important"),
	)
	rule("[data-theme=\"light\"] .nav:hover",
		background("#efede8"),
		color("#1c1c1e"),
	)
	rule("[data-theme=\"light\"] .seg, [data-theme=\"light\"] .rpill",
		background("var(--bg-elev)"),
		borderColor("var(--border)"),
	)
	rule("[data-theme=\"light\"] .seg-btn, [data-theme=\"light\"] .rstep",
		color("var(--text-dim)"),
	)
	rule("[data-theme=\"light\"] .seg-btn:hover, [data-theme=\"light\"] .rstep:hover",
		color("var(--text)"),
	)
	rule("[data-theme=\"light\"] .seg-btn.active",
		background("color-mix(in srgb, var(--accent) 18%, var(--bg-card))"),
		borderColor("var(--accent)"),
		color("var(--text)"),
	)
	rule("[data-theme=\"light\"] .seg-pill",
		background("var(--bg-card)"),
		boxShadow("0 1px 2px rgba(0,0,0,0.08)"),
	)
	rule("[data-theme=\"light\"] .gear-inline, [data-theme=\"light\"] .gear-abs, [data-theme=\"light\"] .menu-btn, [data-theme=\"light\"] .set-close",
		color("var(--text-dim)"),
	)
	rule("[data-theme=\"light\"] .flip-face, [data-theme=\"light\"] .set-face",
		background("var(--bg-card)"),
		borderColor("var(--border)"),
	)
	rule("[data-theme=\"light\"] .flip-backdrop",
		background("color-mix(in srgb, var(--bg) 75%, transparent)"),
	)
	rule("[data-theme=\"light\"] .toggle-row span",
		color("var(--text)"),
	)
	rule("[data-theme=\"light\"] .set-input, [data-theme=\"light\"] .member-chip, [data-theme=\"light\"] .rate-row .rate-in, [data-theme=\"light\"] .data-btn",
		background("var(--bg-card)"),
		borderColor("var(--border)"),
		color("var(--text)"),
	)
	rule("[data-theme=\"light\"] .badge-soon",
		background("color-mix(in srgb, var(--accent) 12%, var(--bg-card))"),
		color("var(--accent)"),
		borderColor("color-mix(in srgb, var(--accent) 35%, var(--border))"),
	)
	rule("[data-theme=\"light\"] .switch",
		background("color-mix(in srgb, var(--text-dim) 28%, var(--bg-elev))"),
	)
	rule("[data-theme=\"light\"] .switch::after",
		background("var(--bg-card)"),
	)
	rule("[data-theme=\"light\"] .switch.on",
		background("var(--accent)"),
	)
	rule("[data-theme=\"light\"] .switch.on::after",
		background("var(--primary-button-ink, #ffffff)"),
	)
	rule("[data-theme=\"light\"] .set-h h3",
		color("var(--text)"),
	)
	rule("[data-theme=\"light\"] .set-btn.save",
		background("color-mix(in srgb, var(--accent) 72%, #000 28%)"),
		borderColor("color-mix(in srgb, var(--accent) 72%, #000 28%)"),
		color("#ffffff"),
	)
	rule("[data-theme=\"light\"] .set-btn.save:hover",
		filter("brightness(0.95)"),
	)
	rule("[data-theme=\"light\"] .set-btn.cancel",
		background("var(--bg-card)"),
		borderColor("var(--border)"),
		color("var(--text)"),
	)
	rule("[data-theme=\"light\"] .set-btn.cancel:hover",
		borderColor("var(--text-dim)"),
		color("var(--text)"),
	)
	rule("[data-theme=\"light\"] .set-h",
		borderBottomColor("var(--border)"),
	)
	rule("[data-theme=\"light\"] .set-foot",
		borderTopColor("var(--border)"),
	)
	rule("[data-theme=\"light\"] .add-btn",
		border("var(--border-hairline)"),
		borderRadius("var(--radius-md)"),
	)
	rule(".set-btn.close",
		background("transparent"),
		border("var(--border-hairline)"),
		color("var(--text-dim)"),
		fontWeight("var(--font-weight-medium)"),
	)
	rule(".set-btn.close:hover",
		color("var(--text)"),
		borderColor("var(--text-dim)"),
	)
	rule("[data-theme=\"light\"] .set-btn.close",
		background("var(--bg-card)"),
		borderColor("var(--border)"),
		color("var(--text)"),
	)
	rule("[data-theme=\"light\"] .set-btn.close:hover",
		borderColor("var(--text-dim)"),
		color("var(--text)"),
	)
	rule("[data-theme=\"light\"] .set-body",
		scrollbarColor("var(--border) transparent"),
	)
	rule("[data-theme=\"light\"] .set-body::-webkit-scrollbar-thumb",
		background("var(--border)"),
		borderColor("var(--bg-card)"),
	)
	rule("[data-theme=\"light\"] #cf-cmd-palette",
		background("rgba(239,237,232,0.72) !important"),
	)
	rule(".cf-dialog",
		boxShadow("0 12px 40px rgba(0,0,0,.35), 0 0 0 1px var(--border,#2a2a2c)"),
		padding("var(--space-5) var(--space-5) var(--space-5)"),
		minHeight("6rem"),
	)
	rule(".flip-wrap",
		maxWidth("min(760px, calc(100vw - 24px))"),
	)
	rule("[data-theme=\"light\"] main.cf-scroll::-webkit-scrollbar-thumb",
		background("#cfcdc7"),
		borderColor("#f7f6f3"),
	)
	// .card-title is the one card heading. Its size, weight, leading, tracking and colour come
	// from the heading tokens, so a page only overrides the tokens, never the heading itself.
	rule(".card-title",
		margin("0"),
		fontSize("var(--font-size-lg)"),
		fontWeight("var(--font-weight-semibold)"),
		lineHeight("var(--heading-line)"),
		letterSpacing("var(--heading-tracking)"),
		color("var(--heading-color)"),
	)
	rule(".hero-main",
		display("flex"),
		alignItems("baseline"),
		gap("var(--space-5)"),
		flexWrap("wrap"),
	)
	rule(".hero-flanker-label",
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-medium)"),
		textTransform("uppercase"),
		letterSpacing("0.05em"),
		color("var(--text-dim)"),
	)
	rule(".hero-stat",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-1)"),
	)
	rule(".hero-stat-label",
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-medium)"),
		textTransform("uppercase"),
		letterSpacing("0.05em"),
		color("var(--text-dim)"),
	)
	rule(".hero-stat-value",
		fontSize("var(--font-size-lg)"),
		fontWeight("var(--font-weight-semibold)"),
		fontVariantNumeric("tabular-nums"),
	)
	rule(".hero-stat-value.pos",
		color("var(--money-positive)"),
	)
	rule(".hero-stat-value.neg",
		color("var(--money-negative)"),
	)
	rule("[data-theme=\"light\"] .hero-stat-value.pos",
		color("var(--money-positive) !important"),
	)
	rule("[data-theme=\"light\"] .hero-stat-value.neg",
		color("var(--money-negative) !important"),
	)
	rule(".hero-stat-sub",
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		fontVariantNumeric("tabular-nums"),
		opacity("0.9"),
	)
	rule(".hero-stat-sub.pos",
		color("var(--money-positive)"),
	)
	rule(".hero-stat-sub.neg",
		color("var(--money-negative)"),
	)
	rule(".home-hero",
		position("relative"),
		overflow("hidden"),
		marginBottom("var(--space-5)"),
		padding("var(--space-5) var(--space-6) var(--space-5)"),
		borderRadius("var(--radius-lg)"),
		border("var(--border-hairline)"),
		background("radial-gradient(135% 130% at 0% 0%, color-mix(in srgb, var(--accent) 10%, transparent), transparent 52%),\n          radial-gradient(120% 130% at 100% 0%, color-mix(in srgb, var(--up, #54b884) 8%, transparent), transparent 48%),\n          var(--bg-card, #ffffff)"),
		boxShadow("0 1px 2px rgba(0,0,0,.04), 0 18px 42px -26px rgba(0,0,0,.30)"),
	)
	rule(".home-hero::before",
		content("\"\""),
		position("absolute"),
		inset("0 0 auto 0"),
		height("1px"),
		background("linear-gradient(90deg, transparent, color-mix(in srgb, var(--accent) 45%, transparent), transparent)"),
		opacity(".6"),
	)
	rule(".home-hero-top",
		marginBottom("var(--space-4)"),
	)
	rule(".home-hero-greeting",
		margin("0"),
	)
	rule(".home-hero-date",
		margin("var(--space-1) 0 0"),
		color("var(--text-faint)"),
		fontSize("var(--font-size-sm)"),
		letterSpacing("0.01em"),
	)
	rule(".home-hero-main",
		display("flex"),
		alignItems("flex-end"),
		justifyContent("space-between"),
		gap("var(--space-6)"),
		flexWrap("wrap"),
	)
	rule(".home-hero-nw-block",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-1)"),
		minWidth("0"),
	)
	rule(".home-hero-nw-label",
		display("inline-flex"),
		alignItems("center"),
		gap("var(--space-1)"),
		textTransform("uppercase"),
		letterSpacing("0.09em"),
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		color("var(--text-faint)"),
	)
	rule(".home-hero-nw-fig",
		lineHeight("1.04"),
		fontSize("var(--font-size-hero)"),
		fontWeight("var(--font-weight-semibold)"),
		letterSpacing("-0.025em"),
		whiteSpace("nowrap"),
		fontVariantNumeric("tabular-nums"),
	)
	ruleMedia("(max-width: 720px)", ".home-hero-nw-fig",
		fontSize("var(--font-size-hero)"),
	)
	rule(".home-hero-delta",
		alignSelf("flex-start"),
		display("inline-flex"),
		alignItems("center"),
		gap("var(--space-1)"),
		marginTop("var(--space-1)"),
		padding("var(--space-1) var(--space-3)"),
		borderRadius("var(--radius-pill)"),
		fontSize("var(--font-size-sm)"),
		fontWeight("var(--font-weight-semibold)"),
		fontVariantNumeric("tabular-nums"),
		background("color-mix(in srgb, currentColor 13%, transparent)"),
	)
	rule(".home-hero-spark",
		flex("1 1 200px"),
		maxWidth("360px"),
		minWidth("150px"),
		alignSelf("stretch"),
		display("flex"),
		alignItems("flex-end"),
		opacity("0.95"),
	)
	rule(".home-hero-spark svg",
		width("100%"),
		height("68px"),
	)
	rule(".home-hero-stats",
		display("flex"),
		flexWrap("wrap"),
		alignItems("stretch"),
		marginTop("var(--space-5)"),
		borderTop("var(--border-hairline)"),
		paddingTop("var(--space-4)"),
	)
	rule(".home-hero-stat",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-1)"),
		paddingRight("var(--space-5)"),
		marginRight("var(--space-5)"),
		borderRight("var(--border-hairline)"),
	)
	rule(".home-hero-stat:last-child",
		borderRight("0"),
		marginRight("0"),
		paddingRight("0"),
	)
	rule(".home-hero-stat-label",
		textTransform("uppercase"),
		letterSpacing("0.07em"),
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
	)
	rule(".home-hero-stat-value",
		fontSize("var(--font-size-xl)"),
	)
	rule(".home-hero-actions",
		display("flex"),
		gap("var(--space-3)"),
		flexWrap("wrap"),
		marginTop("var(--space-5)"),
	)
	rule(".home-hero-welcome-body",
		maxWidth("42rem"),
	)
	rule(".home-hero-quote",
		display("flex"),
		alignItems("center"),
		gap("var(--space-3)"),
		marginTop("var(--space-5)"),
		paddingTop("var(--space-4)"),
		borderTop("var(--border-hairline)"),
	)
	rule(".hero-quote-mark",
		flex("none"),
		color("var(--accent)"),
		fontSize("var(--font-size-md)"),
		opacity("0.85"),
	)
	rule(".hero-quote-text",
		flex("1"),
		minWidth("0"),
		fontFamily("var(--font-serif)"),
		fontStyle("italic"),
		fontSize("var(--font-size-lg)"),
		lineHeight("1.4"),
		color("var(--text)"),
	)
	rule(".hero-quote-cite",
		fontStyle("normal"),
		fontFamily("var(--font-sans)"),
		fontSize("var(--font-size-sm)"),
		fontWeight("var(--font-weight-medium)"),
		color("var(--text-faint)"),
		whiteSpace("nowrap"),
	)
	rule(".hero-quote-loading",
		color("var(--text-faint)"),
		animation("quoteShimmer 1.5s ease-in-out infinite"),
	)
	keyframes("quoteShimmer",
		at("0%, 100%",
			opacity("0.5"),
		),
		at("50%",
			opacity("0.95"),
		),
	)
	ruleMedia("(prefers-reduced-motion: reduce)", ".hero-quote-loading",
		animation("none"),
	)
	rule(".hero-quote-hint",
		flex("1"),
		color("var(--text-faint)"),
		fontSize("var(--font-size-md)"),
	)
	rule(".hero-quote-controls",
		flex("none"),
		display("inline-flex"),
		alignItems("center"),
		gap("var(--space-2)"),
		opacity("0.55"),
		transition("opacity var(--motion-fast) var(--ease-standard)"),
	)
	rule(".home-hero-quote:hover .hero-quote-controls",
		opacity("1"),
	)
	rule(".hero-quote-theme",
		height("1.85rem"),
		border("var(--border-hairline)"),
		borderRadius("var(--radius-md)"),
		background("var(--bg-elev, transparent)"),
		color("var(--text-dim)"),
		fontSize("var(--font-size-xs)"),
		padding("0 var(--space-5) 0 var(--space-2)"),
		cursor("pointer"),
	)
	rule(".hero-quote-refresh",
		width("1.85rem"),
		height("1.85rem"),
		border("var(--border-hairline)"),
		borderRadius("var(--radius-md)"),
		background("transparent"),
		color("var(--text-dim)"),
		cursor("pointer"),
		fontSize("var(--font-size-lg)"),
		display("inline-flex"),
		alignItems("center"),
		justifyContent("center"),
	)
	rule(".hero-quote-refresh:hover",
		color("var(--text)"),
		background("color-mix(in srgb, var(--text) 8%, transparent)"),
	)
	rule(".hero-quote-ctx",
		padding("var(--space-1) var(--space-3)"),
		border("var(--border-hairline)"),
		borderRadius("var(--radius-pill)"),
		background("transparent"),
		color("var(--text-dim)"),
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		cursor("pointer"),
		whiteSpace("nowrap"),
		transition("color var(--motion-fast), border-color var(--motion-fast), background var(--motion-fast)"),
	)
	rule(".hero-quote-ctx:hover",
		color("var(--text)"),
	)
	rule(".hero-quote-ctx.is-on",
		color("var(--accent)"),
		borderColor("var(--accent)"),
		background("color-mix(in srgb, var(--accent) 10%, transparent)"),
	)
	rule(".home-hero-quote--off",
		marginTop("var(--space-4)"),
		paddingTop("var(--space-4)"),
	)
	rule(".hero-quote-enable",
		display("inline-flex"),
		alignItems("center"),
		gap("var(--space-2)"),
		padding("var(--space-1) var(--space-3)"),
		border("var(--border-dashed)"),
		borderRadius("var(--radius-pill)"),
		background("transparent"),
		color("var(--text-faint)"),
		fontSize("var(--font-size-xs)"),
		cursor("pointer"),
		transition("color var(--motion-fast), border-color var(--motion-fast), background var(--motion-fast)"),
	)
	rule(".hero-quote-enable:hover",
		color("var(--accent)"),
		borderColor("var(--accent)"),
		background("color-mix(in srgb, var(--accent) 8%, transparent)"),
	)
	rule(".hero-quote-enable .hero-quote-mark",
		opacity("1"),
	)
	keyframes("heroRise",
		at("from",
			opacity("0"),
			transform("translateY(10px)"),
		),
		at("to",
			opacity("1"),
			transform("none"),
		),
	)
	// First-reveal hero cascade: narrative duration, 20ms sibling stagger (spec §2
	// caps: ≤20ms between siblings, ≤100ms total).
	rule(".home-hero-top, .home-hero-main, .home-hero-stats, .home-hero-actions",
		animation("heroRise var(--motion-narrative) var(--ease-enter) both"),
	)
	rule(".home-hero-main",
		animationDelay("20ms"),
	)
	rule(".home-hero-stats",
		animationDelay("40ms"),
	)
	rule(".home-hero-actions",
		animationDelay("60ms"),
	)
	ruleMedia("(prefers-reduced-motion: reduce)", ".home-hero-top, .home-hero-main, .home-hero-stats, .home-hero-actions",
		animation("none"),
	)
	rule(".card-alert",
		borderLeft("4px solid var(--danger)"),
		background("color-mix(in srgb, var(--danger) 6%, var(--bg-card))"),
	)
	rule(".budget-over-banner",
		padding("var(--space-3) var(--space-4)"),
		borderRadius("var(--radius-lg)"),
		margin("0 0 var(--space-3)"),
		background("color-mix(in srgb, var(--danger) 10%, var(--bg-elev))"),
	)
	rule(".budget-over-icon",
		color("var(--danger)"),
		fontSize("var(--font-size-lg)"),
		lineHeight("1"),
	)
	rule(".budget-over-text",
		fontWeight("var(--font-weight-semibold)"),
		color("var(--text)"),
		fontSize("var(--font-size-md)"),
	)
	rule(".muted",
		color("var(--text-dim)"),
		margin("var(--space-1) 0"),
	)
	rule(".empty",
		color("var(--text-faint)"),
		fontStyle("italic"),
	)
	rule(".empty-cta",
		display("flex"),
		flexDirection("column"),
		alignItems("center"),
		gap("var(--space-4)"),
		padding("var(--space-5) var(--space-4)"),
		textAlign("center"),
	)
	rule(".empty-cta .empty",
		margin("0"),
	)
	rule(".empty-cta .empty-icon",
		color("var(--accent)"),
		padding("var(--space-3)"),
		borderRadius("var(--radius-pill)"),
		boxSizing("content-box"),
		background("color-mix(in srgb, var(--accent) 12%, transparent)"),
	)
	rule(".cal-grid",
		display("grid"),
		gridTemplateColumns("repeat(7,1fr)"),
		gap("var(--space-1)"),
		marginTop("var(--space-2)"),
	)
	rule(".cal-head",
		textAlign("center"),
		fontSize("var(--font-size-xs)"),
		textTransform("uppercase"),
		letterSpacing(".04em"),
		color("var(--text-faint)"),
		padding("var(--space-1) 0"),
	)
	rule(".cal-cell",
		minHeight("46px"),
		border("var(--border-hairline)"),
		borderRadius("var(--radius-md)"),
		padding("var(--space-1) var(--space-1)"),
		position("relative"),
	)
	rule(".cal-cell.out",
		opacity(".35"),
	)
	rule(".cal-cell.today",
		borderColor("var(--accent)"),
		background("color-mix(in srgb, var(--accent) 12%, transparent)"),
	)
	rule(".cal-cell.today .cal-day",
		color("var(--text)"),
		fontWeight("var(--font-weight-semibold)"),
	)
	rule(".cal-day",
		fontSize("var(--font-size-xs)"),
		color("var(--text-dim)"),
	)
	rule(".cal-dot",
		position("absolute"),
		bottom("6px"),
		left("6px"),
		width("7px"),
		height("7px"),
		borderRadius("var(--radius-pill)"),
		background("var(--danger,#d8716f)"),
	)
	rule(".cal-dot--danger",
		background("var(--danger,#d8716f)"),
	)
	rule(".cal-dot--warn",
		background("var(--color-warn,#d6a23e)"),
	)
	rule(".cal-dot--soon",
		background("var(--accent,#2e8b57)"),
	)
	rule(".cal-dot--count",
		width("auto"),
		minWidth("14px"),
		height("14px"),
		padding("0 var(--space-1)"),
		bottom("5px"),
		display("inline-flex"),
		alignItems("center"),
		justifyContent("center"),
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		color("#fff"),
		lineHeight("1"),
	)
	rule(".bills-layout",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-4)"),
	)
	ruleContentMin(1024-railCollapsedPx, ".bills-layout",
		flexDirection("row"),
		alignItems("flex-start"),
	)
	ruleContentMin(1024-railCollapsedPx, ".bills-layout > .card:first-child",
		flex("1 1 auto"),
		minWidth("0"),
	)
	ruleContentMin(1024-railCollapsedPx, ".bills-layout > .card:last-child",
		flex("0 0 320px"),
	)
	rule(".bill-sub-actions",
		flex("none"),
		display("inline-flex"),
		alignItems("center"),
		gap("var(--space-2)"),
	)
	ruleMedia("(max-width: 760px)", ".bill-sub-actions",
		flexWrap("wrap"),
	)
	rule(".badge",
		display("inline-block"),
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		letterSpacing("0.04em"),
		textTransform("uppercase"),
		padding("var(--space-1) var(--space-2)"),
		borderRadius("var(--radius-pill)"),
	)
	rule(".badge-soon",
		background("#1e293b"),
		color("#93c5fd"),
		border("1px solid #334155"),
	)
	rule(".badge-split",
		background("#0f2a2a"),
		color("#5eead4"),
		border("1px solid #134e4a"),
		fontSize("var(--font-size-xs)"),
		verticalAlign("middle"),
		marginLeft("var(--space-2)"),
	)
	rule("[data-theme=\"light\"] .badge-split",
		background("#f0fdfa"),
		color("#0d9488"),
		borderColor("#99f6e4"),
	)
	rule(".stat-grid",
		display("grid"),
		gridTemplateColumns("repeat(auto-fit, minmax(160px, 1fr))"),
		gap("var(--space-3)"),
		marginBottom("var(--space-4)"),
	)
	rule(".stat",
		background("var(--bg-card)"),
		border("var(--border-hairline)"),
		borderRadius("var(--radius)"),
		padding("var(--space-4) var(--space-4)"),
	)
	rule(".stat-label",
		color("var(--text-dim)"),
		fontSize("var(--font-size-sm)"),
		textTransform("uppercase"),
		letterSpacing("0.05em"),
	)
	rule(".stat-label .smart-tip-wrap button.btn",
		padding("0"),
		border("0"),
		minHeight("0"),
		height("1em"),
		lineHeight("1"),
	)
	rule(".stat-label .smart-tip-wrap svg",
		width("0.95em"),
		height("0.95em"),
	)
	rule(".stat-value",
		fontSize("var(--font-size-2xl)"),
		fontWeight("var(--font-weight-semibold)"),
		marginTop("var(--space-1)"),
		whiteSpace("nowrap"),
		letterSpacing("-0.015em"),
		// Audit type system: every aligned financial value sets tabular numerals.
		fontVariantNumeric("tabular-nums"),
	)
	rule(".stat-value.is-hero",
		fontSize("var(--font-size-hero)"),
		fontWeight("var(--font-weight-semibold)"),
		letterSpacing("-0.02em"),
		minWidth("0"),
		maxWidth("100%"),
	)
	ruleMedia("(max-width: 720px)", ".stat-value.is-hero",
		fontSize("var(--font-size-2xl)"),
	)
	rule(".stat-value.pos",
		color("var(--money-positive)"),
	)
	rule(".stat-value.neg",
		color("var(--money-negative)"),
	)
	rule(".stat-sub",
		display("block"),
		marginTop("var(--space-1)"),
		fontSize("var(--font-size-sm)"),
	)
	rule(".nw-summary",
		display("grid"),
		gridTemplateColumns("1.6fr 1fr"),
		gridAutoRows("1fr"),
		gap("var(--space-3)"),
		marginBottom("var(--space-4)"),
	)
	rule(".nw-summary .stat-hero",
		gridRow("1 / 3"),
		display("flex"),
		flexDirection("column"),
		justifyContent("center"),
	)
	rule(".nw-summary .stat-hero .stat-value",
		fontSize("var(--font-size-hero)"),
	)
	ruleMedia("(max-width: 640px)", ".nw-summary",
		gridTemplateColumns("1fr"),
	)
	ruleMedia("(max-width: 640px)", ".nw-summary .stat-hero",
		gridRow("auto"),
	)
	rule(".btn-stale",
		border("1px solid #c2870b"),
		color("#d98c00"),
	)
	rule(".btn-stale:hover",
		background("rgba(245,158,11,0.12)"),
	)
	rule("[data-theme=\"light\"] .btn-stale",
		color("#92400e"),
		borderColor("#d39200"),
	)
	rule(".acct-type-icon",
		display("inline-flex"),
		alignItems("center"),
		flex("none"),
	)
	rule(".rows",
		display("flex"),
		flexDirection("column"),
	)
	rule(".row",
		display("flex"),
		alignItems("center"),
		justifyContent("space-between"),
		gap("var(--space-3)"),
		padding("var(--space-3) 0"),
		borderTop("var(--border-hairline)"),
		transition("background var(--motion-fast) var(--ease-standard)"),
	)
	rule(".row:hover",
		background("var(--bg-elev)"),
	)
	rule("[data-theme=\"light\"] .row:hover",
		background("#efede8"),
	)
	rule(".row:first-child",
		borderTop("0"),
	)
	ruleMedia("(max-width: 760px)", ".row",
		flexWrap("wrap"),
		rowGap("var(--space-2)"),
	)
	ruleMedia("(max-width: 760px)", ".row .row-main",
		flex("1 1 100%"),
	)
	ruleMedia("(max-width: 760px)", ".row .acct-type-icon",
		order("-1"),
	)
	rule(".row-edit",
		padding("var(--space-3) 0"),
		borderTop("var(--border-hairline)"),
	)
	rule(".row-edit:first-child",
		borderTop("0"),
	)
	rule("[data-density=\"compact\"] .row-edit",
		paddingTop("var(--space-1)"),
		paddingBottom("var(--space-1)"),
	)
	rule(".row-main",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-1)"),
		minWidth("0"),
		flex("1"),
	)
	rule(".row-desc",
		fontWeight("var(--font-weight-medium)"),
		color("var(--text)"),
		overflowWrap("anywhere"),
	)
	rule(".todo-summary",
		margin("0 0 var(--space-3)"),
		fontSize("var(--font-size-md)"),
		fontVariantNumeric("tabular-nums"),
	)
	rule(".row-meta",
		color("var(--text-dim)"),
		fontSize("var(--font-size-sm)"),
	)
	rule(".txn-table",
		width("100%"),
		borderCollapse("collapse"),
		fontSize("var(--font-size-md)"),
	)
	rule(".txn-table thead th",
		textAlign("left"),
		padding("var(--space-2) var(--space-3)"),
		borderBottom("var(--border-hairline)"),
		color("var(--text-dim)"),
		fontWeight("var(--font-weight-semibold)"),
		whiteSpace("nowrap"),
		position("sticky"),
		top("0"),
		background("var(--bg)"),
		zIndex("1"),
	)
	rule(".data-table.dt-sticky thead th",
		position("sticky"),
		top("var(--dt-sticky-top, 0px)"),
		zIndex("5"),
		background("var(--bg-card)"),
		boxShadow("0 1px 0 var(--border), 0 6px 10px -8px rgba(0,0,0,0.45)"),
	)
	rule(".dt-spin",
		display("inline-block"),
		borderRadius("var(--radius-pill)"),
		border("2px solid var(--border)"),
		borderTopColor("var(--accent)"),
		animation("dt-spin 0.65s linear infinite"),
	)
	rule(".dt-spin-sm",
		width("13px"),
		height("13px"),
		verticalAlign("middle"),
		marginLeft("var(--space-1)"),
	)
	keyframes("dt-spin",
		at("to",
			transform("rotate(360deg)"),
		),
	)
	rule(".txn-table .th-sort",
		background("transparent"),
		border("0"),
		color("inherit"),
		font("inherit"),
		fontWeight("var(--font-weight-semibold)"),
		cursor("pointer"),
		padding("var(--space-1) 0"),
		display("inline-flex"),
		alignItems("center"),
		gap("var(--space-1)"),
		minHeight("24px"),
	)
	rule(".txn-table .th-sort:hover",
		color("var(--text)"),
	)
	rule(".txn-table th[aria-sort=\"ascending\"] .th-sort, .txn-table th[aria-sort=\"descending\"] .th-sort",
		color("var(--accent)"),
	)
	rule(".txn-table tr",
		display("table-row"),
	)
	rule(".txn-table tbody tr.row",
		height("44px"),
		maxHeight("44px"),
	)
	rule(".txn-table tbody td",
		padding("var(--space-1) var(--space-3)"),
		borderBottom("var(--border-hairline)"),
		verticalAlign("middle"),
		overflow("hidden"),
		whiteSpace("nowrap"),
	)
	rule("[data-theme=\"light\"] .txn-table thead th",
		background("#f7f6f3 !important"),
		color("#3c3c43 !important"),
	)
	// The tone classes are excluded on purpose. This blanket `!important` was
	// painting EVERY cell near-black in light mode, the amount cells included, so
	// money-in and money-out rendered in identical ink — the ledger's one at-a-glance
	// signal, gone, and the only remaining cue for an expense was the parentheses.
	// The light palette already defines accessible tones (--up #157a43, --down
	// #b3322f); nothing was reaching them.
	rule("[data-theme=\"light\"] .txn-table tbody td:not(.text-up):not(.text-down):not(.text-warn), [data-theme=\"light\"] .txn-table tbody tr.row",
		color("#1c1c1e !important"),
	)
	rule("[data-theme=\"light\"] .txn-table tbody tr.row:hover",
		background("#efede8 !important"),
	)
	rule(".txn-table tbody tr.row:hover",
		background("var(--bg-elev)"),
	)
	rule(".txn-table tbody tr.row.selected, .txn-table tbody tr.row.selected:nth-child(even)",
		background("var(--accent-dim)"),
	)
	rule(".txn-table .txn-amount-expense",
		color("var(--money-negative)"),
	)
	rule(".txn-table .row-desc-inner .mtrend-chip",
		opacity("0"),
		pointerEvents("none"),
	)
	rule(".txn-table tbody tr.row:hover .row-desc-inner .mtrend-chip, .txn-table tbody tr.row:focus-within .row-desc-inner .mtrend-chip",
		opacity("1"),
		pointerEvents("auto"),
	)
	rule(".txn-table .td-date",
		whiteSpace("nowrap"),
		color("var(--text-dim)"),
	)
	// The count line carries the two direct cash-flow filters without making its
	// links look like a second toolbar. Upcoming is a disclosure in the same band;
	// its expanded list wraps below the summary.
	rule(".txn-count-filter",
		padding("0"),
		border("0"),
		background("transparent"),
		color("var(--text)"),
		font("inherit"),
		cursor("pointer"),
		whiteSpace("nowrap"),
	)
	rule(".txn-count-filter:hover",
		color("var(--accent)"),
		textDecoration("underline"),
	)
	rule(".txn-count-filter:focus-visible",
		outline("2px solid var(--accent)"),
		outlineOffset("2px"),
	)
	rule(".txn-count-upcoming",
		display("contents"),
	)
	rule(".txn-count-upcoming .txn-upcoming-disc",
		padding("0"),
		whiteSpace("nowrap"),
	)
	rule(".txn-countline .txn-count-upcoming-rows",
		flex("1 0 100%"),
		width("100%"),
		marginTop("var(--space-1)"),
		padding("var(--space-1) var(--space-2)"),
		border("var(--border-hairline)"),
		borderRadius("var(--radius-md)"),
	)
	rule(".txn-table .td-cat, .txn-table .td-acct, .txn-table .td-tags",
		color("var(--text-dim)"),
	)
	rule(".txn-table .td-amount",
		textAlign("right"),
		whiteSpace("nowrap"),
		fontVariantNumeric("tabular-nums"),
		fontWeight("var(--font-weight-semibold)"),
	)
	rule(".txn-table td.row-desc",
		maxWidth("none"),
		whiteSpace("nowrap"),
		overflow("hidden"),
		textOverflow("ellipsis"),
	)
	rule(".txn-table .td-tags-inline",
		color("var(--text-faint)"),
		fontSize("var(--font-size-sm)"),
	)
	rule(".txn-table .tx-2nd",
		transition("opacity var(--motion-fast) var(--ease-standard)"),
	)
	rule(".txn-table tbody tr:not(:hover):not(:focus-within) .tx-2nd",
		opacity("0"),
		pointerEvents("none"),
	)
	ruleMedia("(pointer: coarse)", ".txn-table .tx-2nd",
		opacity("1 !important"),
		pointerEvents("auto !important"),
	)
	rule(".txn-table .tx-2nd:focus-visible",
		opacity("1 !important"),
		pointerEvents("auto !important"),
	)
	rule(".row .row-2nd",
		transition("opacity var(--motion-fast) var(--ease-standard)"),
	)
	rule(".row:not(:hover):not(:focus-within) .row-2nd",
		opacity("0"),
		pointerEvents("none"),
	)
	ruleMedia("(pointer: coarse)", ".row .row-2nd",
		opacity("1 !important"),
		pointerEvents("auto !important"),
	)
	rule(".row .row-2nd:focus-visible",
		opacity("1 !important"),
		pointerEvents("auto !important"),
	)
	rule(".txn-table .td-actions",
		whiteSpace("nowrap"),
		textAlign("right"),
	)
	rule(".txn-table .clr-toggle",
		background("transparent"),
		border("0"),
		cursor("pointer"),
		fontSize("var(--font-size-lg)"),
		lineHeight("1"),
		color("var(--text-faint)"),
		width("1.6rem"),
		display("inline-flex"),
		alignItems("center"),
		justifyContent("center"),
		minHeight("1.5rem"),
	)
	rule(".txn-table .clr-toggle.is-cleared",
		color("var(--accent)"),
		fontWeight("var(--font-weight-semibold)"),
	)
	rule(".txn-table tbody tr.row.cleared .td-date, .txn-table tbody tr.row.cleared .row-desc",
		color("var(--text-dim)"),
	)
	rule(".txn-table .td-select .check",
		background("transparent"),
		border("0"),
		cursor("pointer"),
		fontSize("var(--font-size-lg)"),
		lineHeight("1"),
	)
	rule(".txn-table .row-edit td",
		padding("var(--space-2) var(--space-1)"),
	)
	rule(".txn-table thead th.td-amount, .txn-table thead th.td-actions",
		textAlign("right"),
	)
	rule(".data-pager",
		display("flex"),
		alignItems("center"),
		gap("var(--space-3)"),
		flexWrap("wrap"),
		padding("var(--space-3) var(--space-1) var(--space-1)"),
		fontSize("var(--font-size-md)"),
	)
	rule(".data-pager.data-pager-top",
		padding("var(--space-1) var(--space-1) var(--space-2)"),
		borderBottom("var(--border-hairline)"),
		marginBottom("var(--space-2)"),
	)
	rule(".data-pager .data-pos",
		fontVariantNumeric("tabular-nums"),
	)
	rule(".data-pager .data-pager-label",
		marginLeft("auto"),
	)
	rule(".data-pager .field",
		width("auto"),
		minWidth("4.5rem"),
	)
	rule(".data-pager .btn[disabled]",
		opacity("0.45"),
		cursor("default"),
	)
	// Ledger card mode keys on CONTENT width (breakpoints.go), not the viewport:
	// the table stays a table while the pane can hold its columns (≥ contentGrid4)
	// and becomes stacked cards below that — the same cutover whether the pane is
	// narrow because the window is, or because the expanded rail is eating 240px.
	// (Was a viewport ≤1200px rule, which carded a roomy collapsed-rail pane and
	// clipped an expanded-rail one at 1201+.)
	ruleContentMax(contentGrid4, ".txn-table, .txn-table tbody, .txn-table tr, .txn-table td",
		display("block"),
		width("100%"),
	)
	ruleContentMax(contentGrid4, ".txn-table thead",
		display("none"),
	)
	ruleContentMax(contentGrid4, ".txn-table tbody tr.row",
		border("var(--border-hairline)"),
		borderRadius("var(--radius)"),
		marginBottom("var(--space-2)"),
		padding("var(--space-1) var(--space-2)"),
	)
	ruleContentMax(contentGrid4, ".txn-table tbody td",
		border("0"),
		padding("var(--space-1) var(--space-1)"),
	)
	ruleContentMax(contentGrid4, ".txn-table .td-amount",
		textAlign("left"),
	)
	ruleContentMax(contentGrid4, ".txn-table td.row-desc",
		maxWidth("none"),
		whiteSpace("normal"),
	)
	rule(".amount",
		fontVariantNumeric("tabular-nums"),
		fontWeight("var(--font-weight-semibold)"),
		whiteSpace("nowrap"),
	)
	rule(".amount-income",
		color("var(--money-positive)"),
	)
	rule(".amount-expense",
		color("var(--money-negative)"),
	)
	// Two-row standard toolbar: primary row (search fills + Filters trigger), then an
	// actions row beneath. A column so the two rows stack; each row is its own flex line.
	// The toolbar keeps a gap under itself only when a chips row or the open panel follows, so
	// an empty row never leaves dead space under the search.
	rule(".filter-toolbar",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-2)"),
	)
	rule(".filter-toolbar:has(~ .filter-chips:not(:empty)), .filter-toolbar:has(~ .filter-inline-panel:not(:empty))",
		marginBottom("var(--space-3)"),
	)
	rule(".filter-chips:empty, .filter-inline-panel:empty",
		display("none"),
	)
	rule(".filter-toolbar-primary",
		display("flex"),
		alignItems("stretch"),
		gap("var(--space-2)"),
	)
	// The search pill grows to fill the WHOLE line; the Filters trigger holds its natural
	// size. The base .fctrl-search caps at max-width:22rem (to avoid premature wrap in the
	// old single-row toolbar) — here it's on its own row, so lift the cap and let it fill.
	rule(".filter-toolbar-primary .fctrl-search, .filter-toolbar-primary .todo-ctrl-search",
		flex("1 1 auto"),
		maxWidth("none"),
		minWidth("0"),
	)
	rule(".filter-toolbar-primary .filters-trigger",
		width("7.5rem"),
		flex("0 0 7.5rem"),
		boxSizing("border-box"),
		justifyContent("center"),
	)
	rule(".filter-toolbar-actions",
		display("flex"),
		flexWrap("wrap"),
		alignItems("center"),
		gap("var(--space-2)"),
	)
	rule(".filter-search",
		flex("1 1 220px"),
		minWidth("160px"),
	)
	rule(".filters-trigger",
		display("inline-flex"),
		alignItems("center"),
		gap("var(--space-2)"),
	)
	rule(".filter-badge",
		display("inline-flex"),
		alignItems("center"),
		justifyContent("center"),
		minWidth("1.25rem"),
		height("1.25rem"),
		padding("0 var(--space-2)"),
		borderRadius("var(--radius-pill)"),
		background("var(--accent)"),
		color("#fff"),
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		fontVariantNumeric("tabular-nums"),
	)
	rule(".filter-chips",
		display("flex"),
		flexWrap("wrap"),
		alignItems("center"),
		gap("var(--space-2)"),
		marginBottom("var(--space-3)"),
	)
	rule(".filter-chip",
		display("inline-flex"),
		alignItems("center"),
		gap("var(--space-1)"),
		padding("var(--space-1) var(--space-1) var(--space-1) var(--space-3)"),
		background("var(--bg-elev)"),
		border("var(--border-hairline)"),
		borderRadius("var(--radius-pill)"),
		fontSize("var(--font-size-sm)"),
	)
	rule(".filter-chip .chip-text",
		lineHeight("1.2"),
	)
	rule(".chip-x",
		display("inline-flex"),
		alignItems("center"),
		justifyContent("center"),
		width("1.1rem"),
		height("1.1rem"),
		padding("0"),
		border("none"),
		borderRadius("var(--radius-pill)"),
		background("transparent"),
		color("var(--muted)"),
		fontSize("var(--font-size-sm)"),
		lineHeight("1"),
		cursor("pointer"),
	)
	rule(".chip-x:hover",
		background("var(--action-danger)"),
		color("#fff"),
	)
	rule(".chip-clear-all",
		background("none"),
		border("none"),
		color("var(--accent)"),
		font("inherit"),
		cursor("pointer"),
		padding("var(--space-1) var(--space-1)"),
	)
	rule(".chip-clear-all:hover",
		textDecoration("underline"),
	)
	// Accounts + transactions filter panels: each labeled field is a "control pill" (the
	// same language as the /todo + /goals + /budgets toolbars) — a bordered capsule with a
	// small uppercase label tag and a borderless control, flowing in a wrap row.
	rule(".filter-fields",
		display("flex"),
		flexDirection("row"),
		flexWrap("wrap"),
		gap("var(--space-2)"),
	)
	rule(".filter-fields .field-label",
		display("flex"),
		flexDirection("row"),
		alignItems("center"),
		gap("var(--space-2)"),
		minHeight("38px"),
		padding("var(--space-1) var(--space-3)"),
		background("var(--bg-elev)"),
		border("var(--border-hairline)"),
		borderRadius("var(--radius-md)"),
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		letterSpacing("0.03em"),
		prop("text-transform", "uppercase"),
		color("var(--text-faint)"),
		whiteSpace("nowrap"),
	)
	rule(".filter-fields .field-label .field, .filter-fields .field-label select",
		width("auto"),
		minWidth("0"),
		minHeight("0"),
		padding("var(--space-1) var(--space-1)"),
		background("transparent"),
		border("0"),
		color("var(--text)"),
		fontSize("var(--font-size-md)"),
		fontWeight("var(--font-weight-medium)"),
		prop("text-transform", "none"),
		letterSpacing("normal"),
	)
	rule(".filter-fields .field-label .field:focus, .filter-fields .field-label select:focus",
		prop("outline", "none"),
		boxShadow("none"),
	)
	// Toggle buttons that sit inside a filter pill (archived / formulas) read as the pill's
	// value — strip their own chrome so they don't look like a button-in-a-button.
	rule(".filter-fields .field-label .btn",
		minHeight("0"),
		padding("var(--space-1) var(--space-1)"),
		background("transparent"),
		border("0"),
		color("var(--text)"),
		fontSize("var(--font-size-md)"),
		fontWeight("var(--font-weight-medium)"),
		prop("text-transform", "none"),
		letterSpacing("normal"),
	)
	rule(".filter-inline-panel",
		background("var(--bg-elev)"),
		border("var(--border-hairline)"),
		borderRadius("var(--radius-lg)"),
		marginBottom("var(--space-3)"),
		overflow("hidden"),
	)
	// Fading panels (the Filters panel and the More menu) fade in while they grow and fade out
	// while they collapse, over 250ms to match panelFadeMs. Content is clipped while they move
	// so nothing spills out; the open animation fills only forwards, so each panel returns to
	// its own overflow rule (the More menu's submenus stay unclipped). Reduced motion turns
	// all of this off.
	keyframes("panel-fade-in",
		at("0%", prop("opacity", "0"), prop("height", "0px"), prop("overflow", "hidden")),
		at("99%", prop("overflow", "hidden")),
		at("100%", prop("opacity", "1"), prop("height", "auto")),
	)
	keyframes("panel-fade-out",
		at("0%", prop("opacity", "1"), prop("height", "auto"), prop("overflow", "hidden")),
		at("100%", prop("opacity", "0"), prop("height", "0px"), prop("overflow", "hidden")),
	)
	ruleMedia("(prefers-reduced-motion: no-preference)", ".fade-panel",
		prop("interpolate-size", "allow-keywords"),
		prop("animation", "panel-fade-in 250ms ease-out backwards"),
	)
	ruleMedia("(prefers-reduced-motion: no-preference)", ".fade-panel.is-leaving",
		prop("animation", "panel-fade-out 250ms ease-in both"),
		prop("pointer-events", "none"),
	)
	// The shared Overlay portals the sheet to the page body and gives it the viewport, so the
	// panel fills that surface rather than fixing itself to the window.
	rule(".filter-inline-panel.filter-sheet",
		position("static"),
		width("100%"),
		height("100%"),
		minHeight("0"),
		margin("0"),
		borderRadius("0"),
		boxShadow("none"),
		display("flex"),
		flexDirection("column"),
	)
	rule(".filter-inline-panel.filter-sheet .filter-inline-body",
		flex("1 1 0"),
		minHeight("0"),
		overflowY("auto"),
		alignContent("flex-start"),
	)
	rule(".filter-sheet-footer",
		display("flex"),
		alignItems("center"),
		justifyContent("space-between"),
		gap("var(--space-3)"),
		padding("var(--space-3) var(--space-4)"),
		borderTop("var(--border-hairline)"),
		background("var(--bg-elev)"),
	)
	rule(".filter-sheet-clear",
		color("var(--text-dim)"),
	)
	rule(".filter-sheet-done",
		minWidth("6rem"),
	)
	rule(".filter-inline-panel.filter-sheet .filter-inline-body .filter-fields",
		gridTemplateColumns("minmax(0, 1fr)"),
		alignContent("start"),
		gap("var(--space-4)"),
	)
	rule(".filter-inline-panel.filter-sheet .filter-inline-body .filter-fields .field-label",
		flexDirection("column"),
		alignItems("stretch"),
		gap("var(--space-2)"),
		padding("0"),
		background("transparent"),
		border("0"),
		borderRadius("0"),
		fontSize("var(--font-size-md)"),
		fontWeight("var(--font-weight-medium)"),
		letterSpacing("normal"),
		prop("text-transform", "none"),
		color("var(--text-dim)"),
		whiteSpace("normal"),
	)
	rule(".filter-inline-panel.filter-sheet .filter-inline-body .filter-fields .field-label .field",
		width("100%"),
		minHeight("44px"),
		padding("var(--space-2) var(--space-3)"),
		background("var(--bg-card)"),
		border("var(--border-hairline)"),
		borderRadius("var(--radius-md)"),
	)
	rule(".filter-inline-panel.filter-sheet .filter-panel",
		border("0"),
		padding("0"),
		background("transparent"),
	)
	rule(".filter-inline-panel.filter-sheet .filter-groups",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-4)"),
	)
	rule(".filter-inline-panel.filter-sheet .filter-group",
		border("0"),
		padding("0"),
	)
	rule(".filter-inline-panel.filter-sheet .filter-group-label",
		fontSize("var(--font-size-md)"),
		letterSpacing("normal"),
		textTransform("none"),
	)
	rule(".filter-inline-panel.filter-sheet .txn-presets-label",
		fontSize("var(--font-size-xs)"),
		letterSpacing("normal"),
		textTransform("none"),
	)
	rule(".filter-inline-panel.filter-sheet .filter-group-search",
		width("100%"),
		minHeight("44px"),
	)
	rule(".filter-inline-panel.filter-sheet .filter-search-options",
		alignContent("start"),
	)
	rule(".filter-inline-panel.filter-sheet .filter-amount-control",
		position("relative"),
		display("flex"),
		alignItems("center"),
	)
	rule(".filter-inline-panel.filter-sheet .filter-amount-prefix",
		position("absolute"),
		left(".7rem"),
		color("var(--muted)"),
		pointerEvents("none"),
	)
	rule(".filter-inline-panel.filter-sheet .filter-amount-control .field",
		paddingLeft("var(--space-5)"),
	)
	rule(".txn-period-custom",
		position("absolute"),
		top("calc(100% + .35rem)"),
		left("0"),
		zIndex("var(--z-dropdown)"),
		width("min(20rem, 90vw)"),
		display("grid"),
		gridTemplateColumns("1fr 1fr"),
		gap("var(--space-2)"),
		padding("var(--space-3)"),
		background("var(--bg-elev)"),
		border("var(--border-hairline)"),
		borderRadius("var(--radius-lg)"),
		boxShadow("0 8px 28px rgba(0,0,0,.22)"),
	)
	rule(".txn-period-date",
		display("grid"),
		gap("var(--space-1)"),
		fontSize("var(--font-size-xs)"),
		color("var(--text-dim)"),
	)
	rule(".filter-inline-header",
		display("flex"),
		alignItems("center"),
		justifyContent("space-between"),
		padding("var(--space-2) var(--space-4)"),
		borderBottom("var(--border-hairline)"),
	)
	rule(".filter-inline-title",
		margin("0"),
		fontSize("var(--font-size-md)"),
		fontWeight("var(--font-weight-semibold)"),
	)
	rule(".filter-inline-body",
		padding("var(--space-4)"),
		display("flex"),
		flexWrap("wrap"),
		gap("var(--space-3)"),
	)
	rule(".filter-inline-body .filter-fields",
		flex("1 1 auto"),
		display("grid"),
		gridTemplateColumns("repeat(auto-fill, minmax(180px, 1fr))"),
		gap("var(--space-3)"),
	)
	// Inside the filter flyout, keep the same inline control-pill look as the base
	// .filter-fields rule (this selector is more specific, so it must re-assert row layout).
	rule(".filter-inline-body .filter-fields .field-label",
		display("flex"),
		flexDirection("row"),
		alignItems("center"),
		gap("var(--space-2)"),
	)
	rule(".filter-inline-body .filter-fields .field-label .field",
		color("var(--text)"),
	)
	// The filter fields are standard labelled fields: a sentence-case label above a control
	// with the shared field height, border and radius, so values never clip to the pill.
	rule(".filter-inline-body .filter-fields .field-label",
		flexDirection("column"),
		alignItems("stretch"),
		gap("var(--space-2)"),
		minHeight("0"),
		padding("0"),
		background("transparent"),
		border("0"),
		borderRadius("0"),
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-medium)"),
		letterSpacing("normal"),
		prop("text-transform", "none"),
		color("var(--text-dim)"),
		whiteSpace("normal"),
	)
	// The panel's select is the standard field: the same padding, height, border, background
	// and radius as every other field, with the native select's own chevron.
	rule(".filter-inline-body .filter-fields .field-label .field, .filter-inline-body .filter-fields .field-label select",
		width("100%"),
		minWidth("0"),
		boxSizing("border-box"),
		minHeight("44px"),
		padding("var(--space-2) var(--space-3)"),
		background("var(--bg-elev)"),
		border("1px solid var(--control-border)"),
		borderRadius("var(--radius-lg)"),
		color("var(--text)"),
		font("inherit"),
		prop("text-transform", "none"),
		letterSpacing("normal"),
	)
	rule(".form-grid",
		display("grid"),
		gridTemplateColumns("repeat(auto-fit, minmax(150px, 1fr))"),
		gap("var(--space-3)"),
		alignItems("end"),
	)
	// The Edit-transaction flip modal: the labeled fields pair up in two calm columns,
	// but the checkbox / attach / actions / error rows span the full width (they were
	// getting squeezed into single grid columns and misaligning). Top-aligned so the
	// paired fields line up by their labels. Scoped to .txn-edit so other .form-grid
	// forms are untouched.
	rule(".txn-edit",
		gridTemplateColumns("repeat(auto-fit, minmax(190px, 1fr))"),
		alignItems("start"),
		gap("var(--space-3) var(--space-4)"),
	)
	rule(".txn-edit > :not(.labeled-field)",
		gridColumn("1 / -1"),
	)
	rule(".txn-edit .txn-check",
		display("flex"),
		flexDirection("row"),
		alignItems("center"),
		gap("var(--space-2)"),
		cursor("pointer"),
	)
	rule(".txn-edit .form-actions",
		display("flex"),
		alignItems("center"),
		flexWrap("wrap"),
		gap("var(--space-2)"),
		marginTop("var(--space-1)"),
	)
	// Quick-add ("Add a transaction") at the large flip size: same discipline as
	// .txn-edit — the labeled fields pair up in two calm columns; everything else
	// (kind segmented, assists, budget impact, checkbox block, More-details
	// disclosure, rapid-entry button, templates zone) spans the full width, so
	// nothing gets squeezed into a 150px auto-fit cell.
	rule(".qa-grid",
		gridTemplateColumns("repeat(2, minmax(0, 1fr))"),
		alignItems("start"),
		gap("var(--space-3) var(--space-4)"),
	)
	rule(".qa-grid > :not(.labeled-field)",
		gridColumn("1 / -1"),
	)
	// .qa-pair opts a non-labeled-field block back into a single cell so it can
	// share a row (kind segmented beside Account, reviewed-checkbox beside Date).
	rule(".qa-grid > .qa-pair",
		gridColumn("auto"),
		alignSelf("end"),
	)
	// Add-budget modal: a flex-column shell so the fields sit at the top and the action
	// bar pins to the bottom (breathing room above the CTA, never dead space below it).
	rule(".budget-add-shell",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-4)"),
		height("100%"),
		minHeight("0"),
	)
	// Two-column field grid (wider cells than the default 150px min, so selects don't
	// truncate and the form reads calmly); identity fields + rollover span the full width.
	rule(".budget-add-grid",
		gridTemplateColumns("repeat(auto-fit, minmax(224px, 1fr))"),
		gap("var(--space-3) var(--space-4)"),
		alignItems("end"),
	)
	rule(".budget-add-grid .ba-full",
		prop("grid-column", "1 / -1"),
	)
	// Rollover: a calm full-width toggle line, not a boxed field.
	rule(".budget-add-grid .ba-check",
		display("flex"),
		alignItems("center"),
		gap("var(--space-2)"),
		flexWrap("nowrap"),
		padding("var(--space-2) var(--space-1)"),
		fontSize("var(--font-size-md)"),
		color("var(--text)"),
		prop("cursor", "pointer"),
	)
	// Action bar pinned to the modal's bottom: a quiet Cancel + a prominent primary. Sticky
	// so it stays visible (with a solid backing) even if a field-heavy form has to scroll;
	// margin-top:auto pins it to the bottom when the form is short.
	// Pinned custom footer button sizing (shared by every .modal-foot action bar), so
	// the primary "Add"/"Save" button reads as a comfortable, prominent target.
	rule(".modal-foot .ba-submit",
		minWidth("150px"),
	)
	// Unify semi-custom footer buttons (.modal-foot .btn / .btn-primary / .btn-del) with
	// the standard footer (.set-btn) so every modal's Cancel/Save/Delete look identical —
	// same size, the muted-green primary, the ghost secondary, the danger delete.
	// A pinned footer (alias of .modal-foot) for forms converted via FlushBody + a
	// .modal-scroll field region: a flex-shrink:0 bar so it never scrolls with the fields.
	// (position:sticky can't pin a last-child footer — its containing block has no room
	// below it — so the reliable pin is this flex sibling of the scroll region.)
	rule(".modal-sticky-foot",
		flexShrink("0"),
		marginTop("auto"),
		display("flex"),
		justifyContent("flex-end"),
		alignItems("center"),
		gap("var(--space-2)"),
		padding("var(--space-3) var(--space-4)"),
		borderTop("1px solid #2a2a2c"),
		background("#121214"),
	)
	// A left-pushed Delete (destructive) so it sits apart from Cancel/Save on the right.
	rule(".modal-sticky-foot .btn-del, .modal-foot .btn-del",
		marginRight("auto"),
	)
	// Unify footer buttons across the standard (.set-btn), flex (.modal-foot) and sticky
	// (.modal-sticky-foot) footers so every modal's Cancel/Save/Delete look identical.
	rule(".modal-foot .btn, .modal-foot .btn-primary, .modal-foot .btn-del, .modal-sticky-foot .btn, .modal-sticky-foot .btn-primary, .modal-sticky-foot .btn-del",
		minWidth("96px"),
		minHeight("44px"),
		padding("var(--btn-py, var(--space-2)) var(--space-4)"),
		borderRadius("var(--radius-sm)"),
		fontSize("var(--font-size-md)"),
		display("inline-flex"),
		alignItems("center"),
		justifyContent("center"),
	)
	// The footer colours come from the theme tokens, so the light theme reads as well as the
	// dark one. The old literals were dark-only: grey on white in light mode.
	// The flush-body rule makes every direct child a column, which stretched a footer's buttons
	// across the bar. A direct-child footer is a row again, so its buttons keep their natural width
	// at the end, like the Accounts footers.
	rule(".set-body-flush > .modal-foot",
		flexDirection("row"),
		alignItems("center"),
		justifyContent("flex-end"),
	)
	rule(".modal-foot .btn, .modal-sticky-foot .btn",
		background("transparent"),
		border("var(--border-hairline)"),
		color("var(--text-dim)"),
		fontWeight("var(--font-weight-medium)"),
	)
	rule(".modal-foot .btn:hover, .modal-sticky-foot .btn:hover",
		color("var(--text)"),
		borderColor("var(--control-border)"),
	)
	rule(".modal-foot .btn-primary, .modal-sticky-foot .btn-primary",
		background("color-mix(in srgb, var(--accent) 72%, #000 28%)"),
		border("1px solid color-mix(in srgb, var(--accent) 72%, #000 28%)"),
		color("#ffffff"),
		fontWeight("var(--font-weight-semibold)"),
	)
	rule(".modal-foot .btn-primary:hover, .modal-sticky-foot .btn-primary:hover",
		background("color-mix(in srgb, var(--accent) 62%, #000 38%)"),
		borderColor("color-mix(in srgb, var(--accent) 62%, #000 38%)"),
		color("#ffffff"),
	)
	rule(".modal-foot .btn-del, .modal-sticky-foot .btn-del",
		background("transparent"),
		border("1px solid color-mix(in srgb, var(--danger) 45%, var(--border))"),
		color("var(--danger)"),
		fontWeight("var(--font-weight-medium)"),
	)
	rule(".modal-foot .btn-del:hover, .modal-sticky-foot .btn-del:hover",
		background("color-mix(in srgb, var(--danger) 10%, transparent)"),
		color("var(--danger)"),
	)
	rule(".field",
		width("100%"),
		padding("var(--space-2) var(--space-3)"),
		minHeight("44px"),
		background("var(--bg-elev)"),
		border("1px solid var(--control-border)"),
		borderRadius("var(--radius-md)"),
		color("var(--text)"),
		font("inherit"),
	)
	rule(".field",
		transition("border-color var(--motion-fast) var(--ease-standard), box-shadow var(--motion-fast) var(--ease-standard)"),
	)
	rule(".field:focus",
		borderColor("var(--accent)"),
		boxShadow("var(--shadow-focus)"),
	)
	rule("select:not(.set-input):not(.seg-btn)",
		minHeight("44px"),
		padding("var(--space-2) var(--space-3)"),
		background("var(--bg-elev)"),
		border("1px solid var(--control-border)"),
		borderRadius("var(--radius-md)"),
		color("var(--text)"),
		font("inherit"),
		cursor("pointer"),
		transition("border-color var(--motion-fast) var(--ease-standard), box-shadow var(--motion-fast) var(--ease-standard)"),
	)
	// Theme the native dropdown option list (Chromium honours these) so an opened
	// <select> — including the transparent to-do Sort/Show filter pills — reads on the
	// dark theme instead of falling back to unstyled white-on-white. Uses theme tokens so
	// it flips correctly on the light theme too.
	rule("select option",
		background("var(--bg-elev)"),
		color("var(--text)"),
	)
	rule("select optgroup",
		background("var(--bg-elev)"),
		color("var(--text-dim)"),
	)
	rule("select:not(.set-input):not(.seg-btn):focus",
		borderColor("var(--accent)"),
		boxShadow("var(--shadow-focus)"),
	)
	rule("select:not(.set-input):not(.seg-btn):focus-visible,\n      .field:focus-visible",
		outline("2px solid var(--accent)"),
		outlineOffset("1px"),
	)
	rule(".color-input",
		width("44px"),
		height("44px"),
		padding("var(--space-1)"),
		background("var(--bg-elev)"),
		border("var(--border-hairline)"),
		borderRadius("var(--radius-lg)"),
		cursor("pointer"),
	)
	rule(".color-input::-webkit-color-swatch-wrapper",
		padding("0"),
	)
	rule(".color-input::-webkit-color-swatch",
		border("none"),
		borderRadius("var(--radius-sm)"),
	)
	rule(".cat-swatch",
		width("11px"),
		height("11px"),
		borderRadius("var(--radius-sm)"),
		flexShrink("0"),
		display("inline-block"),
		alignSelf("center"),
	)
	// Link treatment (spec §3): color strengthens and the underline grows
	// left-to-right over the fast token. The underline is a bottom-aligned
	// gradient so its width can animate; the text itself never moves.
	rule(".btn-link",
		border("none"),
		padding("0"),
		font("inherit"),
		color("color-mix(in srgb, var(--accent) 85%, var(--text))"),
		textDecoration("none"),
		cursor("pointer"),
		background("linear-gradient(currentColor, currentColor) no-repeat 0 100% / 0% 1px"),
		transition("background-size var(--motion-fast) var(--var(--ease-standard)-standard), color var(--motion-fast) var(--var(--ease-standard)-standard)"),
	)
	rule(".btn-link:hover, .btn-link:focus-visible",
		color("var(--accent)"),
		backgroundSize("100% 1px"),
	)
	rule(".cat-child-row",
		background("rgba(255,255,255,0.02)"),
	)
	rule("[data-theme=\"light\"] .cat-child-row",
		background("rgba(0,0,0,0.02)"),
	)
	rule(".cat-zero-usage",
		opacity("0.55 !important"),
	)
	rule(".cat-map",
		display("flex"),
		flexWrap("wrap"),
		gap("var(--space-3)"),
	)
	rule(".cat-map-group",
		display("flex"),
		flexWrap("wrap"),
		alignItems("center"),
		gap("var(--space-2)"),
		padding("var(--space-2) var(--space-3)"),
		border("var(--border-hairline)"),
		borderRadius("var(--radius-lg)"),
		background("var(--bg-elev)"),
	)
	rule(".cat-map-chip",
		fontSize("var(--font-size-md)"),
		fontWeight("var(--font-weight-semibold)"),
		color("var(--text)"),
	)
	rule(".cat-map-sub",
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-medium)"),
		color("var(--text-dim)"),
		padding("var(--space-1) var(--space-2)"),
		borderRadius("var(--radius-pill)"),
		background("color-mix(in srgb, var(--text) 6%, transparent)"),
		border("1px solid color-mix(in srgb, var(--text) 14%, transparent)"),
	)
	rule(".cat-map-sub2",
		opacity("0.8"),
	)
	rule(":root",
		customProp("--btn-py", "0.5rem"),
		customProp("--btn-px", "0.8rem"),
	)
	rule(".btn",
		padding("var(--btn-py) var(--btn-px)"),
		minHeight("44px"),
		borderRadius("var(--radius-md)"),
		border("var(--border-hairline)"),
		background("var(--bg-elev)"),
		color("var(--text)"),
		font("inherit"),
		fontWeight("var(--font-weight-medium)"),
		cursor("pointer"),
		// Spec §3 hover: surface lifts one step and the border gains ~12% contrast
		// over the fast token; press transform runs in the micro window. Mixing
		// toward --text keeps "one step more contrast" true in both themes.
		transition("background-color var(--motion-fast) var(--var(--ease-standard)-standard), border-color var(--motion-fast) var(--var(--ease-standard)-standard), color var(--motion-fast) var(--var(--ease-standard)-standard), transform var(--motion-micro) var(--var(--ease-standard)-standard)"),
		display("inline-flex"),
		alignItems("center"),
		justifyContent("center"),
	)
	rule(".btn:hover",
		background("color-mix(in srgb, var(--bg-elev) 94%, var(--text))"),
		borderColor("color-mix(in srgb, var(--border) 88%, var(--text))"),
	)
	rule(".btn:disabled, .btn[aria-disabled=\"true\"]",
		opacity("var(--disabled-opacity)"),
		cursor("not-allowed"),
		filter("none"),
	)
	// .btn-tool is the standard toolbar-action-button treatment (paired with .btn): the same
	// 38px height as the pill controls next to it, a tidy gap, and a SINGLE leading glyph
	// rendered slightly grayed (like the select-tag icons) so the label leads. Applied to
	// every page's toolbar action buttons for one consistent control language.
	// An icon-only tool button is a square the height of the tool row, so the header's ⋯,
	// theme, music and profile buttons sit at the same size as the Filters button.
	rule(".btn-tool.is-icon-only",
		width("var(--tool-h)"),
		padding("0"),
		justifyContent("center"),
	)
	rule(".btn-tool",
		minHeight("var(--tool-h)"),
		padding("var(--btn-py) var(--btn-px)"),
		fontSize("var(--font-size-md)"),
		gap("var(--space-2)"),
		borderRadius("var(--radius-lg)"),
	)
	rule(".btn-tool svg",
		opacity("0.6"),
	)
	// Danger-tinted toolbar button (e.g. Delete selected): red text + border, still the
	// same .btn-tool footprint so it lines up with its neighbours.
	rule(".btn-tool.bt-danger",
		color("var(--danger)"),
		borderColor("color-mix(in srgb, var(--danger) 45%, var(--border))"),
	)
	rule(".btn-tool.bt-danger:hover",
		background("color-mix(in srgb, var(--danger) 10%, var(--bg-elev))"),
	)
	// Stale/amber-tinted toolbar button (e.g. Mark all updated when balances are stale).
	rule(".btn-tool.bt-stale",
		color("var(--warn, #d97706)"),
		borderColor("color-mix(in srgb, var(--warn, #d97706) 45%, var(--border))"),
	)
	rule(".btn-tool.bt-stale:hover",
		background("color-mix(in srgb, var(--warn, #d97706) 12%, var(--bg-elev))"),
	)
	// A muted or disabled ToolButton (the audio toggle while sound is off) uses the disabled tokens.
	rule(".btn-tool.is-disabled",
		color("var(--tool-disabled-fg)"),
		borderColor("var(--tool-disabled-border)"),
	)
	// A modal-opening toolbar button stays highlighted while its flip modal is showing.
	rule(".btn-tool.is-open, .btn-tool.active",
		borderColor("color-mix(in srgb, var(--accent) 55%, var(--border))"),
		background("color-mix(in srgb, var(--accent) 12%, var(--bg-elev))"),
		color("var(--text)"),
	)
	// .bt-kind is the small muted trailing badge on a toolbar button that signals its
	// behaviour (⧉ opens a dialog, ↗ navigates) without a hover.
	rule(".bt-kind",
		marginLeft("var(--space-1)"),
		fontSize("var(--font-size-md)"),
		opacity("0.45"),
		color("var(--text-dim)"),
	)
	rule(".btn-primary",
		background("linear-gradient(180deg, color-mix(in srgb, var(--accent) 76%, #000 24%), color-mix(in srgb, var(--accent) 66%, #000 34%))"),
		color("#ffffff"),
		borderColor("color-mix(in srgb, var(--accent) 66%, #000 34%)"),
		fontWeight("var(--font-weight-semibold)"),
		boxShadow("0 1px 2px rgba(0,0,0,0.28), inset 0 1px 0 rgba(255,255,255,0.16)"),
	)
	rule(".btn-del",
		background("transparent"),
		border("0"),
		color("var(--text-faint)"),
		cursor("pointer"),
		fontSize("var(--font-size-lg)"),
		padding("var(--space-1) var(--space-2)"),
	)
	rule(".btn-del:hover",
		color("var(--danger)"),
	)
	rule(".btn-del, .toast-x, .rstep, .set-close",
		minWidth("24px"),
		minHeight("24px"),
		display("inline-grid"),
		placeItems("center"),
	)
	rule(".btn-del",
		minWidth("32px"),
		minHeight("32px"),
	)
	ruleMedia("(prefers-reduced-motion: no-preference)", ".btn:active, .btn-primary:active, .nav-link:active, .data-btn:active,\n        .seg-btn:active, .menu-btn:active, .check:active, .btn-del:active,\n        .member-add:active, .member-chip:active, .set-btn:active, .rstep:active,\n        .toast-x:active, .nav:active, .nv:active",
		transform("translateY(1px)"),
	)
	rule(".err",
		color("#fca5a5"),
		margin("var(--space-3) 0 0"),
		fontSize("var(--font-size-md)"),
	)
	rule(".sr-only",
		position("absolute"),
		width("1px"),
		height("1px"),
		padding("0"),
		margin("calc(var(--space-1) * -1)"),
		overflow("hidden"),
		clip("rect(0, 0, 0, 0)"),
		whiteSpace("nowrap"),
		border("0"),
	)
	rule(".toast",
		position("fixed"),
		left("50%"),
		bottom("1.25rem"),
		transform("translateX(-50%)"),
		zIndex("var(--z-toast)"),
		maxWidth("min(92vw, 32rem)"),
		display("flex"),
		alignItems("center"),
		gap("var(--space-3)"),
		padding("var(--space-3) var(--space-4)"),
		borderRadius("var(--radius-lg)"),
		background("var(--bg-elev)"),
		color("var(--text)"),
		border("var(--border-hairline)"),
		boxShadow("0 8px 28px rgba(0,0,0,0.35)"),
		fontSize("var(--font-size-md)"),
		animation("toast-in 160ms ease-out"),
	)
	rule(".toast-err",
		borderColor("var(--danger)"),
	)
	rule(".toast-err .toast-msg",
		color("var(--danger)"),
	)
	rule("[data-theme=\"light\"] .toast",
		background("#ffffff"),
		borderColor("#d1cfc9"),
		boxShadow("0 6px 20px rgba(0,0,0,0.16)"),
	)
	rule(".toast::before",
		content("\"\\2713\""),
		color("var(--accent)"),
		fontWeight("var(--font-weight-semibold)"),
		fontSize("var(--font-size-lg)"),
		lineHeight("1"),
	)
	rule(".toast-err::before",
		content("\"\\26A0\""),
		color("var(--danger)"),
	)
	rule("[data-theme=\"light\"] section.card",
		background("#ffffff !important"),
		border("1px solid #e4e2dd !important"),
	)
	rule(".toast-msg",
		flex("1"),
	)
	rule(".toast-x",
		flex("none"),
		border("0"),
		background("transparent"),
		color("inherit"),
		cursor("pointer"),
		fontSize("var(--font-size-xl)"),
		lineHeight("1"),
		opacity("0.7"),
		padding("0 var(--space-1)"),
	)
	rule(".toast-x:hover",
		opacity("1"),
	)
	keyframes("toast-in",
		at("from",
			opacity("0"),
			transform("translate(-50%, 0.5rem)"),
		),
		at("to",
			opacity("1"),
			transform("translate(-50%, 0)"),
		),
	)
	rule(".budget",
		padding("var(--space-3) 0"),
		borderTop("var(--border-hairline)"),
	)
	rule(".budget:first-child",
		borderTop("0"),
	)
	rule(".budget-head",
		display("flex"),
		alignItems("baseline"),
		justifyContent("space-between"),
		gap("var(--space-3)"),
	)
	rule(".budget-amount",
		fontVariantNumeric("tabular-nums"),
		color("var(--text)"),
		whiteSpace("nowrap"),
	)
	rule(".budget-sub",
		display("block"),
		color("var(--text-dim)"),
		fontSize("var(--font-size-sm)"),
		marginTop("var(--space-1)"),
	)
	// Zero-based budgeting: the "To Assign" hero, its four-figure breakdown, the
	// income-basis control, and the Savings & investments section.
	rule(".zbb-hero",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-1)"),
		padding("var(--space-4) 0 var(--space-2)"),
	)
	rule(".zbb-label",
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		letterSpacing("0.06em"),
		textTransform("uppercase"),
		color("var(--text-faint)"),
	)
	rule(".zbb-figrow",
		display("flex"),
		alignItems("baseline"),
		flexWrap("wrap"),
		gap("var(--space-1) var(--space-3)"),
	)
	rule(".zbb-figure",
		fontSize("var(--font-size-hero)"),
		fontWeight("var(--font-weight-semibold)"),
		lineHeight("1.03"),
		letterSpacing("-0.01em"),
		color("var(--text)"),
	)
	rule(".zbb-figure.is-done", color("var(--money-positive)"))
	rule(".zbb-figure.is-left", color("var(--accent)"))
	rule(".zbb-figure.is-over", color("var(--money-negative)"))
	rule(".zbb-status",
		fontSize("var(--font-size-md)"),
		fontWeight("var(--font-weight-semibold)"),
		color("var(--text-dim)"),
	)
	rule(".zbb-status-over", color("var(--money-negative)"))
	rule(".zbb-breakdown",
		display("flex"),
		flexWrap("wrap"),
		gap("var(--space-1) var(--space-5)"),
		marginTop("var(--space-2)"),
		paddingTop("var(--space-2)"),
		borderTop("var(--border-hairline)"),
	)
	rule(".zbb-chip",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-1)"),
	)
	rule(".zbb-chip-label",
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		letterSpacing("0.04em"),
		textTransform("uppercase"),
		color("var(--text-faint)"),
	)
	rule(".zbb-chip-val",
		fontSize("var(--font-size-lg)"),
		fontWeight("var(--font-weight-semibold)"),
		color("var(--text)"),
	)
	rule(".zbb-basis",
		display("flex"),
		flexWrap("wrap"),
		alignItems("flex-end"),
		gap("var(--space-3) var(--space-4)"),
		marginTop("var(--space-3)"),
	)
	rule(".zbb-basis-main, .zbb-basis-extra",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-1)"),
	)
	rule(".zbb-basis-label, .zbb-basis-sub",
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		color("var(--text-dim)"),
	)
	rule(".zbb-basis .field",
		minWidth("11rem"),
	)
	rule(".zbb-basis-wrap",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-2)"),
	)
	rule(".zbb-rollover",
		display("flex"),
		alignItems("flex-start"),
		gap("var(--space-2)"),
	)
	rule(".zbb-savings-head",
		display("flex"),
		alignItems("baseline"),
		justifyContent("space-between"),
		gap("var(--space-3)"),
	)
	rule(".zbb-savings-title",
		fontSize("var(--font-size-sm)"),
		fontWeight("var(--font-weight-semibold)"),
		color("var(--text-dim)"),
	)
	rule(".zbb-savings-total",
		fontSize("var(--font-size-xl)"),
		fontWeight("var(--font-weight-semibold)"),
		color("var(--money-positive)"),
	)
	rule(".zbb-savings-rows",
		display("flex"),
		flexDirection("column"),
		marginTop("var(--space-2)"),
	)
	rule(".zbb-savings-row",
		display("flex"),
		flexDirection("column"),
		alignItems("stretch"),
		gap("var(--space-2)"),
		padding("var(--space-3) 0"),
		borderTop("var(--border-hairline)"),
	)
	rule(".zbb-savings-row:first-child", borderTop("0"))
	rule(".zbb-savings-main",
		display("flex"),
		alignItems("center"),
		justifyContent("space-between"),
		gap("var(--space-3)"),
	)
	rule(".zbb-savings-id",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-1)"),
		minWidth("0"),
	)
	rule(".zbb-savings-name",
		fontWeight("var(--font-weight-semibold)"),
		color("var(--text)"),
		overflow("hidden"),
		textOverflow("ellipsis"),
		whiteSpace("nowrap"),
	)
	rule(".zbb-savings-type",
		fontSize("var(--font-size-xs)"),
		color("var(--text-faint)"),
	)
	rule(".zbb-savings-edit",
		display("flex"),
		alignItems("center"),
		gap("var(--space-1)"),
		prop("flex-shrink", "0"),
	)
	rule(".zbb-savings-input",
		width("7rem"),
		textAlign("right"),
	)
	rule(".zbb-savings-per",
		fontSize("var(--font-size-xs)"),
		color("var(--text-faint)"),
	)
	// Plan-vs-reality sub-line: an indented, accent-bordered strip under the account
	// row showing how this monthly rate lands against the goal's timeline. The left
	// border and the time figure take on a positive/negative tone from the delta.
	rule(".zbb-savings-goal",
		display("flex"),
		alignItems("center"),
		flexWrap("wrap"),
		gap("var(--space-2)"),
		marginLeft("var(--space-1)"),
		paddingLeft("var(--space-3)"),
		borderLeft("2px solid var(--border)"),
		fontSize("var(--font-size-xs)"),
	)
	rule(".zbb-savings-goal.is-ontrack", borderLeftColor("var(--money-positive)"))
	rule(".zbb-savings-goal.is-ahead", borderLeftColor("var(--money-positive)"))
	rule(".zbb-savings-goal.is-behind", borderLeftColor("var(--money-negative)"))
	rule(".zbb-savings-goal-name",
		fontWeight("var(--font-weight-medium)"),
		color("var(--text-dim)"),
	)
	rule(".zbb-savings-goal-time", color("var(--text-dim)"))
	rule(".zbb-savings-more",
		fontSize("var(--font-size-xs)"),
		color("var(--text-faint)"),
		whiteSpace("nowrap"),
	)
	rule(".zbb-savings-goal.is-ontrack .zbb-savings-goal-time",
		color("var(--money-positive)"),
		fontWeight("var(--font-weight-semibold)"),
	)
	rule(".zbb-savings-goal.is-ahead .zbb-savings-goal-time",
		color("var(--money-positive)"),
		fontWeight("var(--font-weight-semibold)"),
	)
	rule(".zbb-savings-goal.is-behind .zbb-savings-goal-time",
		color("var(--money-negative)"),
		fontWeight("var(--font-weight-semibold)"),
	)
	rule(".zbb-savings-sync",
		marginLeft("auto"),
		padding("var(--space-1) var(--space-2)"),
		fontSize("var(--font-size-xs)"),
	)
	rule(".zbb-savings-synced",
		marginLeft("auto"),
		fontSize("var(--font-size-xs)"),
		color("var(--money-positive)"),
		fontWeight("var(--font-weight-semibold)"),
	)
	rule(".zbb-savings-foot",
		display("flex"),
		alignItems("center"),
		justifyContent("space-between"),
		flexWrap("wrap"),
		gap("var(--space-3)"),
		marginTop("var(--space-3)"),
	)
	rule(".zbb-savings-foot-links",
		display("flex"),
		gap("var(--space-2)"),
		flexWrap("wrap"),
	)
	rule(".zbb-savings-spread",
		display("inline-flex"),
		alignItems("center"),
		gap("var(--space-2)"),
		background("var(--accent)"),
		color("#fff"),
		borderColor("transparent"),
		fontWeight("var(--font-weight-semibold)"),
	)
	// The spend-progress bar is DEMOTED in the zero-based view (spending is context,
	// not the headline), so its figures shrink and sit under a quiet caption below
	// the To-Assign hero.
	rule(".zbb-spend",
		marginTop("var(--space-4)"),
	)
	rule(".zbb-spend-cap",
		margin("0 0 var(--space-2)"),
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		letterSpacing("0.05em"),
		textTransform("uppercase"),
		color("var(--text-faint)"),
	)
	rule(".zbb-spend .budget-loader-value",
		fontSize("var(--font-size-lg)"),
	)
	rule(".zbb-spend .budget-loader-value.is-hero",
		fontSize("var(--font-size-xl)"),
	)
	rule(".plan-compare-select--compact",
		maxWidth("220px"),
		fontSize("var(--font-size-md)"),
	)
	rule(".alloc-list-header",
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		color("var(--text-dim)"),
		textTransform("uppercase"),
		letterSpacing("0.04em"),
		padding("var(--space-1) 0 var(--space-2)"),
	)
	rule(".alloc-algo-summary",
		marginTop("var(--space-2)"),
	)
	rule(".alloc-apply-hint",
		color("var(--text-dim)"),
		fontStyle("italic"),
	)
	rule(".split-summary",
		fontWeight("var(--font-weight-semibold)"),
		color("var(--text)"),
		marginTop("var(--space-2)"),
	)
	rule(".cadence-badge",
		display("inline-block"),
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		color("var(--text-dim)"),
		background("var(--bg-elev, rgba(255,255,255,0.04))"),
		padding("var(--space-1) var(--space-2)"),
		borderRadius("var(--radius-md)"),
		margin("0 var(--space-1)"),
		verticalAlign("middle"),
	)
	rule(".subs-select-all-bar",
		display("flex"),
		alignItems("center"),
		flexWrap("wrap"),
		gap("var(--space-2)"),
		marginBottom("var(--space-2)"),
	)
	rule(".artifact-thumb-wrap",
		position("relative"),
		width("2.5rem"),
		height("2.5rem"),
		flexShrink("0"),
	)
	rule(".artifact-thumb-fallback",
		display("none"),
		alignItems("center"),
		justifyContent("center"),
		width("2.5rem"),
		height("2.5rem"),
		background("var(--bg-elev, rgba(255,255,255,0.04))"),
		borderRadius("var(--radius-sm)"),
		color("var(--text-dim)"),
	)
	rule(".artifact-list-footer",
		borderTop("var(--border-hairline)"),
		paddingTop("var(--space-3)"),
		marginTop("var(--space-2)"),
	)
	rule(".card-step-active",
		borderLeft("3px solid var(--accent)"),
	)
	rule(".doc-section-sep",
		display("flex"),
		alignItems("center"),
		gap("var(--space-3)"),
		margin("var(--space-5) 0 var(--space-2)"),
		color("var(--text-dim, #9aa0a6)"),
		fontSize("var(--font-size-sm)"),
	)
	rule(".doc-section-sep::before, .doc-section-sep::after",
		content("\"\""),
		flex("1 1 auto"),
		height("1px"),
		background("var(--border, rgba(255,255,255,0.1))"),
	)
	// Statement-import review header: a sticky two-tier bar — an in/out/net summary
	// above the account picker + Import action.
	rule(".draft-actionbar",
		position("sticky"),
		top("0"),
		zIndex("5"),
		display("flex"),
		flexDirection("column"),
		gap("var(--space-2)"),
		padding("var(--space-3) 0 var(--space-3)"),
		margin("0 0 var(--space-2)"),
		background("var(--bg-card)"),
		borderBottom("var(--border-hairline)"),
	)
	rule(".draft-actionrow",
		display("flex"),
		gap("var(--space-2)"),
		alignItems("center"),
	)
	rule(".draft-actionrow .field",
		flex("1 1 auto"),
		minWidth("0"),
	)
	rule(".draft-actionrow .btn",
		flex("0 0 auto"),
	)
	// The money-in / money-out / net summary strip. Net is pushed to the right so it
	// foots the amount column like a statement's bottom line.
	rule(".draft-summary",
		display("flex"),
		flexWrap("wrap"),
		alignItems("baseline"),
		gap("var(--space-2) var(--space-5)"),
	)
	rule(".draft-sum-item",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-1)"),
	)
	rule(".draft-sum-item-net",
		marginLeft("auto"),
		textAlign("right"),
	)
	rule(".draft-sum-label",
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		letterSpacing("0.05em"),
		textTransform("uppercase"),
		color("var(--text-faint)"),
	)
	rule(".draft-sum-val",
		fontSize("var(--font-size-lg)"),
		fontWeight("var(--font-weight-semibold)"),
		color("var(--text)"),
	)
	rule(".draft-sum-net",
		fontSize("var(--font-size-xl)"),
	)
	// Ledger layout for the reviewed rows: date/description on the left, a
	// right-aligned amount column, then the row actions — so a statement's figures
	// scan like the statement they came from.
	rule(".draft-ledger .row",
		display("grid"),
		gridTemplateColumns("minmax(0, 1fr) auto auto"),
		alignItems("center"),
		prop("column-gap", "var(--space-4)"),
	)
	rule(".draft-ledger .row .amount",
		justifySelf("end"),
		fontSize("var(--font-size-lg)"),
	)
	rule(".draft-subline",
		display("flex"),
		alignItems("center"),
		flexWrap("wrap"),
		gap("var(--space-2)"),
		marginTop("var(--space-1)"),
	)
	rule(".draft-row-actions",
		display("flex"),
		alignItems("center"),
		gap("var(--space-1)"),
	)
	// Category as a chip on the row; a dashed "+ Category" ghost when the AI left it
	// blank, so unmapped rows read as an action rather than an absence.
	rule(".draft-cat-chip",
		display("inline-flex"),
		alignItems("center"),
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		lineHeight("1"),
		padding("var(--space-1) var(--space-2)"),
		borderRadius("var(--radius-pill)"),
		background("var(--bg-elev)"),
		color("var(--text-dim)"),
		border("var(--border-hairline)"),
	)
	rule(".draft-cat-add",
		display("inline-flex"),
		alignItems("center"),
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		lineHeight("1"),
		padding("var(--space-1) var(--space-2)"),
		borderRadius("var(--radius-pill)"),
		background("transparent"),
		color("var(--text-faint)"),
		border("var(--border-dashed)"),
		cursor("pointer"),
	)
	rule(".draft-cat-add:hover",
		color("var(--accent)"),
		borderColor("var(--accent)"),
	)
	// Purpose-built inline editor: one aligned row of fields, actions right-aligned
	// below — steadier than the generic auto-fit form grid in the modal width.
	rule(".draft-edit-grid",
		display("grid"),
		gridTemplateColumns("9.5rem minmax(0, 1fr) 7.5rem 11rem"),
		gap("var(--space-2)"),
		alignItems("end"),
	)
	rule(".draft-edit-actions",
		prop("grid-column", "1 / -1"),
		display("flex"),
		gap("var(--space-2)"),
		justifyContent("flex-end"),
	)
	ruleMedia("(max-width: 640px)", ".draft-edit-grid",
		gridTemplateColumns("1fr 1fr"),
	)
	rule(".badge-warn",
		display("inline-block"),
		background("#b45309"),
		color("#fff"),
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		padding("var(--space-1) var(--space-2)"),
		borderRadius("var(--radius-md)"),
	)
	rule(".goal-sub",
		marginTop("var(--space-2)"),
	)
	rule(".goal-sub-dim",
		color("var(--text-dim)"),
		fontSize("var(--font-size-sm)"),
	)
	rule(".budget",
		minHeight("100px"),
	)
	rule(".budget:not(:hover):not(:focus-within) .btn-del-hover",
		opacity("0"),
		pointerEvents("none"),
	)
	ruleMedia("(pointer: coarse)", ".budget .btn-del-hover",
		opacity("1 !important"),
		pointerEvents("auto !important"),
	)
	rule(".btn-del-hover:focus-visible",
		opacity("1 !important"),
		pointerEvents("auto !important"),
	)
	rule(".cover-form",
		marginTop("var(--space-3)"),
		padding("var(--space-3)"),
		border("var(--border-hairline)"),
		borderRadius("var(--radius)"),
		background("var(--bg-elev, rgba(255,255,255,0.02))"),
	)
	rule(".cover-form .form-grid",
		marginTop("var(--space-2)"),
	)
	rule(".bar",
		height("8px"),
		background("var(--bg-elev)"),
		border("var(--border-hairline)"),
		borderRadius("var(--radius-pill)"),
		overflow("hidden"),
		margin("var(--space-2) 0 var(--space-2)"),
	)
	rule(".bar-fill",
		height("100%"),
		background("var(--accent)"),
		borderRadius("var(--radius-pill)"),
		boxShadow("inset 0 1px 0 rgba(255,255,255,0.28), inset 0 -1px 1px rgba(0,0,0,0.14)"),
	)
	ruleMedia("(prefers-reduced-motion: no-preference)", ".bar-fill",
		transition("width var(--motion-data) var(--var(--ease-standard)-standard)"),
	)
	rule(".bar-fill.near",
		background("#f59e0b"),
	)
	rule(".bar-fill.over",
		background("var(--danger)"),
	)
	rule(".bar-fill.done",
		background("var(--up, #54b884)"),
	)
	rule(".bar-fill.final",
		background("linear-gradient(90deg, var(--accent), var(--up, #54b884))"),
	)
	rule(".bar-fill.overdue",
		background("var(--danger)"),
	)
	rule(".bar-fill.soon",
		background("#f59e0b"),
	)
	rule(".pill",
		display("inline-flex"),
		alignItems("center"),
		gap("var(--space-1)"),
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		letterSpacing("0.02em"),
		padding("var(--space-1) var(--space-2)"),
		borderRadius("var(--radius-pill)"),
		background("var(--bg-elev)"),
		border("var(--border-hairline)"),
		whiteSpace("nowrap"),
	)
	rule(".pill.is-warn",
		background("color-mix(in srgb, var(--warn) 16%, var(--bg-elev))"),
		borderColor("color-mix(in srgb, var(--warn) 40%, var(--border))"),
		color("var(--text)"),
	)
	rule(".pill.is-danger",
		background("color-mix(in srgb, var(--danger) 14%, var(--bg-elev))"),
		borderColor("color-mix(in srgb, var(--danger) 40%, var(--border))"),
		color("var(--text)"),
	)
	rule(".chip-suggest",
		borderRadius("var(--radius-pill)"),
		background("var(--bg-elev)"),
		border("var(--border-hairline)"),
		color("var(--text-dim)"),
		fontSize("var(--font-size-sm)"),
		padding("var(--space-1) var(--space-3)"),
		fontWeight("var(--font-weight-medium)"),
	)
	rule(".chip-suggest:hover",
		background("var(--accent-dim)"),
		color("var(--accent)"),
		borderColor("var(--accent-dim)"),
	)
	rule(".chat-pill",
		borderColor("var(--border) !important"),
	)
	rule(".sub-row .row-main",
		minWidth("9rem"),
		flex("1 1 auto"),
	)
	rule(".sub-actions",
		flex("none"),
		display("inline-flex"),
		alignItems("center"),
		gap("var(--space-2)"),
	)
	rule(".smart-highlight-row",
		outline("2px solid var(--accent)"),
		borderRadius("var(--radius-md)"),
		transition("outline var(--motion-slow) var(--ease-standard)"),
	)
	rule(".btn-sm",
		padding("var(--space-1) var(--space-2)"),
		fontSize("var(--font-size-sm)"),
		minHeight("0"),
	)
	rule(".btn-ghost-danger",
		color("var(--danger)"),
		border("var(--border-hairline)"),
		background("transparent"),
	)
	rule(".btn-ghost-danger:hover",
		background("var(--action-danger)"),
		color("#fff"),
		borderColor("var(--action-danger)"),
	)
	ruleMedia("(max-width: 760px)", ".sub-row .sub-actions",
		flexWrap("wrap"),
	)
	rule(".rank-badge",
		display("inline-flex"),
		alignItems("center"),
		justifyContent("center"),
		minWidth("1.5rem"),
		height("1.5rem"),
		padding("0 var(--space-2)"),
		borderRadius("var(--radius-pill)"),
		background("var(--accent)"),
		color("#ffffff"),
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		fontVariantNumeric("tabular-nums"),
		flex("none"),
	)
	rule(".disclosure-toggle",
		background("transparent"),
		border("0"),
		color("var(--accent)"),
		font("inherit"),
		padding("var(--space-2) 0"),
		cursor("pointer"),
		textAlign("left"),
	)
	rule(".disclosure-toggle:hover",
		textDecoration("underline"),
	)
	rule(".btn.fit",
		width("fit-content"),
	)
	rule(".card-head",
		display("flex"),
		alignItems("center"),
		justifyContent("space-between"),
		gap("var(--space-3)"),
		marginBottom("var(--space-3)"),
	)
	rule(".card-head .card-title",
		margin("0"),
	)
	rule(".pace-badge",
		display("inline-block"),
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		letterSpacing("0.02em"),
		padding("var(--space-1) var(--space-2)"),
		borderRadius("var(--radius-pill)"),
		whiteSpace("nowrap"),
		lineHeight("1.5"),
		border("var(--border-hairline)"),
	)
	rule(".pace-final",
		background("var(--bg-elev)"),
		color("var(--accent)"),
	)
	rule(".pace-overdue",
		background("rgba(216,113,111,0.18)"),
		color("var(--danger)"),
	)
	rule(".pace-soon",
		background("rgba(245,158,11,0.18)"),
		color("#d98c00"),
	)
	rule("[data-theme=\"light\"] .pace-soon",
		color("#b45309"),
	)
	rule(".pace-ontrack",
		background("var(--bg-elev)"),
		color("var(--text-dim)"),
	)
	// "Review due" chip — an attention (amber) tone distinct from the pace states, so a
	// goal that's gone stale under its review cadence reads at a glance.
	rule(".pace-review",
		background("rgba(245,158,11,0.16)"),
		color("#d98c00"),
		borderColor("rgba(245,158,11,0.4)"),
	)
	rule("[data-theme=\"light\"] .pace-review",
		color("#b45309"),
	)
	// "Paused until …" chip (GL7) — a calm, neutral tone (never an alarm): pausing is a
	// chosen state, so it reads as a quiet status, not a warning.
	rule(".pace-paused",
		background("var(--bg-elev)"),
		color("var(--text-dim)"),
		borderColor("var(--border)"),
	)
	// Goal vision image banner (GL6): a small rounded photo atop the card.
	rule(".goal-card-photo",
		marginBottom("var(--space-2)"),
		borderRadius("var(--radius-lg)"),
		overflow("hidden"),
	)
	rule(".goal-card-photo.is-missing",
		display("flex"),
		alignItems("center"),
		justifyContent("center"),
		height("88px"),
		border("var(--border-dashed)"),
		background("var(--bg-elev)"),
		fontSize("var(--font-size-xs)"),
	)
	rule(".sev-pill",
		display("inline-block"),
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		letterSpacing("0.04em"),
		textTransform("uppercase"),
		padding("var(--space-1) var(--space-2)"),
		borderRadius("var(--radius-pill)"),
		whiteSpace("nowrap"),
		lineHeight("1.5"),
		border("1px solid transparent"),
		verticalAlign("middle"),
	)
	rule(".sev-info",
		background("var(--bg-elev)"),
		color("var(--text-dim)"),
		borderColor("var(--border)"),
	)
	rule(".sev-warning",
		background("rgba(217,140, 0,0.14)"),
		color("#a16207"),
		borderColor("rgba(217,140,0,0.35)"),
	)
	rule(".sev-critical",
		background("rgba(220, 38,38,0.12)"),
		color("#b91c1c"),
		borderColor("rgba(220,38,38,0.30)"),
	)
	rule("[data-theme=\"light\"] .sev-warning",
		color("#92400e"),
	)
	rule("[data-theme=\"light\"] .sev-critical",
		color("#991b1b"),
	)
	// The collapsed Smart "peek" bar: a slim rounded pill signalling there are alerts for
	// the page, with near-zero vertical footprint (replaces the always-open Smart card).
	rule(".smart-peek",
		display("inline-flex"),
		alignItems("center"),
		gap("var(--space-2)"),
		minHeight("30px"),
		padding("var(--space-1) var(--space-3)"),
		marginBottom("var(--space-3)"),
		background("var(--bg-elev)"),
		border("var(--border-hairline)"),
		borderRadius("var(--radius-pill)"),
		color("var(--text-dim)"),
		fontSize("var(--font-size-sm)"),
		fontWeight("var(--font-weight-medium)"),
		cursor("pointer"),
		transition("border-color var(--motion-fast) var(--ease-standard), background var(--motion-fast) var(--ease-standard)"),
	)
	rule(".smart-peek:hover",
		borderColor("color-mix(in srgb, var(--accent) 40%, var(--border))"),
		background("color-mix(in srgb, var(--bg-elev) 82%, transparent)"),
	)
	rule(".smart-peek-title",
		color("var(--text)"),
		fontWeight("var(--font-weight-semibold)"),
	)
	rule(".smart-peek-badge",
		minWidth("1.2rem"),
		padding("var(--space-1) var(--space-2)"),
		borderRadius("var(--radius-pill)"),
		background("color-mix(in srgb, currentColor 16%, transparent)"),
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		fontVariantNumeric("tabular-nums"),
		textAlign("center"),
	)
	rule(".smart-peek-chev",
		opacity("0.55"),
	)
	// Top-bar variant of the Smart trigger (audit P0): icon + count in the title
	// row — no bottom margin (it's not a bar above content any more) and tighter
	// padding so it sits flush with the other top-bar chips.
	rule(".smart-peek.smart-peek-tb",
		marginBottom("0"),
		minHeight("26px"),
		padding("var(--space-1) var(--space-2)"),
		gap("var(--space-1)"),
	)
	// Stable wrapper for the Smart strip: keeps the component root a <div> across the
	// peek↔card swap so the reconciler updates in place (see smartStripSlot). Purely
	// structural — no box of its own.
	rule(".smart-strip-slot",
		display("block"),
	)
	ruleMedia("(max-width: 760px)", ".budget-head",
		flexWrap("wrap"),
		alignItems("baseline"),
	)
	ruleMedia("(max-width: 760px)", ".budget-head .row-desc",
		flex("1 1 100%"),
	)
	ruleMedia("(max-width: 760px)", ".budget-head .budget-amount",
		flex("0 0 auto"),
	)
	rule(".stat-value",
		color("var(--text)"),
	)
	rule(".budget .row-desc",
		color("var(--text)"),
	)
	rule(".text-up",
		color("var(--money-positive, #54b884)"),
	)
	rule(".text-down",
		color("var(--money-negative, #d8716f)"),
	)
	rule(".text-warn",
		color("#cfa14e"),
	)
	rule(".text-dim",
		color("#ababb3"),
	)
	rule(".text-faint",
		color("#7d7d85"),
	)
	rule(".text-fg",
		color("#f4f4f5"),
	)
	rule(".bg-up",
		backgroundColor("#54b884"),
	)
	rule(".bg-down",
		backgroundColor("#d8716f"),
	)
	rule(".bg-warn",
		backgroundColor("#cfa14e"),
	)
	rule(".bg-dim",
		backgroundColor("#ababb3"),
	)
	rule("[data-state=\"selected\"]",
		background("var(--surface-selected)"),
	)
	rule("[data-state=\"dirty\"]",
		borderColor("var(--severity-warn)"),
	)
	rule("[data-state=\"error\"]",
		borderColor("var(--severity-alert)"),
	)
	rule("[aria-busy=\"true\"]",
		cursor("progress"),
	)
	rule(".bg-fg",
		backgroundColor("#f4f4f5"),
	)
	rule(".bg-line",
		backgroundColor("#232325"),
	)
	rule(".notice",
		padding("var(--space-2) var(--space-3)"),
		borderRadius("var(--radius-md)"),
		fontSize("var(--font-size-md)"),
		border("var(--border-hairline)"),
		background("var(--bg-elev)"),
		color("var(--text-dim)"),
	)
	rule(".notice-warn",
		borderColor("#d39200"),
		background("rgba(211,146,0,0.08)"),
		color("#cfa14e"),
	)
	rule("[data-theme=\"light\"] .notice-warn",
		color("#92620a"),
		background("#fff8e1"),
		borderColor("#d39200"),
	)
	rule(".storage-bar",
		height("6px"),
		background("var(--bg-elev)"),
		border("var(--border-hairline)"),
		borderRadius("var(--radius-pill)"),
		overflow("hidden"),
	)
	rule(".storage-bar-fill",
		height("100%"),
		background("var(--accent)"),
		borderRadius("var(--radius-pill)"),
		boxShadow("inset 0 1px 0 rgba(255,255,255,0.28), inset 0 -1px 1px rgba(0,0,0,0.14)"),
		transition("width var(--motion-slow) var(--ease-standard)"),
	)
	rule(".storage-bar-fill.storage-bar-warn",
		background("#f59e0b"),
	)
	rule(".csv-preview",
		borderCollapse("collapse"),
		fontSize("var(--font-size-xs)"),
		width("100%"),
	)
	rule(".csv-preview th, .csv-preview td",
		padding("var(--space-1) var(--space-2)"),
		border("var(--border-hairline)"),
		textAlign("left"),
		whiteSpace("nowrap"),
	)
	rule(".csv-preview thead",
		background("var(--bg-elev)"),
		color("var(--text-dim)"),
	)
	rule(".ref-positive",
		color("var(--accent)"),
	)
	rule("[data-theme=\"light\"] .ref-positive",
		color("#1a7a47"),
	)
	rule(".field-wide",
		gridColumn("1 / -1"),
	)
	rule(".check",
		background("transparent"),
		border("1px solid transparent"),
		color("var(--text-dim)"),
		cursor("pointer"),
		fontSize("var(--font-size-xl)"),
		lineHeight("1"),
		minWidth("24px"),
		minHeight("24px"),
		display("inline-grid"),
		placeItems("center"),
		marginRight("var(--space-2)"),
		boxSizing("border-box"),
	)
	rule(".check:hover",
		color("var(--accent)"),
	)
	rule(".row.selected .check",
		background("var(--accent-dim)"),
		borderColor("var(--accent)"),
		color("var(--accent)"),
	)
	rule(".row.done .row-desc",
		textDecoration("line-through"),
		color("var(--text-faint)"),
	)
	rule(".task-meta",
		display("flex"),
		gap("var(--space-3)"),
		alignItems("center"),
		marginTop("var(--space-1)"),
	)
	rule(".badge-prio",
		fontSize("var(--font-size-xs)"),
	)
	rule(".prio-high",
		background("#3b0d0d"),
		color("#fca5a5"),
		border("1px solid #7f1d1d"),
	)
	rule(".prio-med",
		background("#2a230c"),
		color("#fcd34d"),
		border("1px solid #854d0e"),
	)
	rule(".prio-low",
		background("#0c2a17"),
		color("#86efac"),
		border("1px solid #166534"),
	)
	rule("html .card:hover",
		transform("translateY(calc(-1 * var(--wonder-lift) * var(--wonder-on)))"),
		boxShadow("var(--wonder-shadow)"),
	)
	rule("html .w:not(.drag):hover",
		transform("translateY(calc(-1 * var(--wonder-lift) * var(--wonder-on))) !important"),
		boxShadow("var(--wonder-shadow) !important"),
	)
	rule("html .w:not(.drag)",
		boxShadow("0 1px 1px rgba(0,0,0,0.20), 0 10px 26px -18px rgba(0,0,0,0.55),\n                    inset 0 1px 0 rgba(255,255,255,0.035) !important"),
	)
	rule("html[data-theme=\"light\"] .w:not(.drag)",
		boxShadow("0 1px 2px rgba(17,24,39,0.05), 0 12px 28px -20px rgba(17,24,39,0.16),\n                    inset 0 1px 0 rgba(255,255,255,0.7) !important"),
	)
	// (Row hover translate removed — spec §3: table/list rows do not translate.)
	rule("html .btn,\n      html .data-btn, html .seg-btn, html .add-item, html .menu-btn, html .icon-btn",
		transition("transform var(--wonder-dur-fast) var(--wonder-var(--ease-standard)),\n                    filter var(--motion-fast) var(--ease-standard),\n                    background-color var(--wonder-dur-fast) var(--ease-standard),\n                    color var(--wonder-dur-fast) var(--ease-standard)"),
	)
	rule(".sev-pill",
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		letterSpacing("0.05em"),
		textTransform("uppercase"),
		whiteSpace("nowrap"),
		lineHeight("1.4"),
		padding("var(--space-1) var(--space-2)"),
		borderRadius("var(--radius-pill)"),
		border("1px solid transparent"),
		display("inline-block"),
		verticalAlign("middle"),
		boxShadow("inset 0 1px 0 rgba(255,255,255,0.06)"),
	)
	rule(".sev-info",
		background("var(--bg-elev)"),
		color("var(--text-dim)"),
		borderColor("var(--border)"),
	)
	rule(".sev-warning",
		background("rgba(217,140,0,0.13)"),
		color("#d4a017"),
		borderColor("rgba(217,140,0,0.30)"),
	)
	rule(".sev-critical",
		background("rgba(220,38,38,0.11)"),
		color("#f87171"),
		borderColor("rgba(220,38,38,0.28)"),
	)
	rule("[data-theme=\"light\"] .sev-warning",
		color("#92400e"),
		background("rgba(245,158,11,0.12)"),
	)
	rule("[data-theme=\"light\"] .sev-critical",
		color("#991b1b"),
		background("rgba(220,38,38,0.09)"),
	)
	rule(".notif-ctrl-btn",
		display("inline-grid"),
		placeItems("center"),
		minWidth("28px"),
		minHeight("28px"),
		padding("var(--space-1) var(--space-1)"),
		background("transparent"),
		border("1px solid transparent"),
		borderRadius("var(--radius-md)"),
		color("var(--text-faint)"),
		fontSize("var(--font-size-sm)"),
		lineHeight("1"),
		cursor("pointer"),
		transition("color var(--wonder-dur-fast) var(--ease-standard),\n                    background-color var(--wonder-dur-fast) var(--ease-standard),\n                    border-color var(--wonder-dur-fast) var(--ease-standard)"),
	)
	rule(".notif-ctrl-btn:hover",
		color("var(--text)"),
		background("var(--bg-elev)"),
		borderColor("var(--border)"),
	)
	rule(".notif-ctrl-btn:focus-visible",
		outline("2px solid var(--accent)"),
		outlineOffset("1px"),
	)
	rule(".notif-ctrl-dismiss:hover",
		color("var(--danger)"),
		background("rgba(216,113,111,0.10)"),
		borderColor("rgba(216,113,111,0.28)"),
	)
	rule("[data-theme=\"light\"] .notif-ctrl-btn:hover",
		background("#f3f2ef"),
		borderColor("#d1cfc9"),
	)
	rule("[data-theme=\"light\"] .notif-ctrl-dismiss:hover",
		background("rgba(185,28,28,0.07)"),
		borderColor("rgba(185,28,28,0.22)"),
	)
	rule("[data-testid=\"members-single-device-note\"]",
		fontSize("var(--font-size-sm)"),
		color("var(--text-faint)"),
		paddingLeft("var(--space-3)"),
		borderLeft("2px solid var(--border)"),
		marginTop("var(--space-1)"),
		marginBottom("var(--space-2)"),
		lineHeight("1.5"),
	)
	rule("[data-theme=\"light\"] [data-testid=\"members-single-device-note\"]",
		color("#636369"),
		borderLeftColor("#d1cfc9"),
	)
	rule(".badge",
		background("var(--bg-elev)"),
		color("var(--text-dim)"),
		border("var(--border-hairline)"),
	)
	rule(".badge-muted",
		background("transparent"),
		color("var(--text-faint)"),
		border("var(--border-hairline)"),
		opacity("0.8"),
	)
	rule("[data-theme=\"light\"] .badge",
		background("#f3f2ef"),
		color("#636369"),
		borderColor("#d1cfc9"),
	)
	rule("[data-theme=\"light\"] .badge-muted",
		color("#9a9a9f"),
		borderColor("#d1cfc9"),
	)
	rule("[data-testid=\"settings-notifications\"]",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-4)"),
	)
	rule("[data-testid=\"settings-notifications\"] h4.set-label",
		marginTop("var(--space-4)"),
	)
	rule("[data-testid=\"settings-manage-alerts\"] .toggle-row + .toggle-row",
		borderTop("none"),
	)
	rule(".btn-ghost",
		background("transparent"),
		borderColor("transparent"),
		color("var(--text-dim)"),
		fontWeight("var(--font-weight-regular)"),
	)
	rule(".btn-ghost:hover",
		background("var(--bg-elev)"),
		borderColor("var(--border)"),
		color("var(--text)"),
	)
	rule("[data-theme=\"light\"] .btn-ghost",
		color("#636369"),
	)
	rule("[data-theme=\"light\"] .btn-ghost:hover",
		background("#f3f2ef"),
		borderColor("#d1cfc9"),
		color("#1c1c1e"),
	)
	rule("[role=\"tablist\"] .btn:not(.btn-ghost)",
		borderBottomColor("var(--accent)"),
		borderBottomWidth("2px"),
		fontWeight("var(--font-weight-semibold)"),
	)
	rule(".smart-card",
		background("var(--bg-card)"),
		border("var(--border-hairline) !important"),
		borderRadius("var(--radius-md) !important"),
		boxShadow("0 1px 3px rgba(0,0,0,0.18), inset 0 1px 0 rgba(255,255,255,0.03)"),
		transition("box-shadow var(--wonder-dur) var(--wonder-var(--ease-standard))"),
	)
	rule(".smart-card:hover",
		boxShadow("0 3px 10px rgba(0,0,0,0.24), inset 0 1px 0 rgba(255,255,255,0.04)"),
	)
	rule(".smart-card[data-severity=\"alert\"]",
		borderLeft("3px solid var(--danger)  !important"),
	)
	rule(".smart-card[data-severity=\"warn\"]",
		borderLeft("3px solid #cfa14e !important"),
	)
	rule(".smart-card[data-severity=\"nudge\"]",
		borderLeft("3px solid var(--accent)  !important"),
	)
	rule("[data-theme=\"light\"] .smart-card",
		background("#ffffff"),
		boxShadow("0 1px 3px rgba(17,24,39,0.07), inset 0 1px 0 rgba(255,255,255,0.9)"),
	)
	rule("[data-theme=\"light\"] .smart-card:hover",
		boxShadow("0 3px 8px rgba(17,24,39,0.11)"),
	)
	rule(".notif-catchup-banner",
		display("flex"),
		alignItems("baseline"),
		gap("var(--space-2)"),
		flexWrap("wrap"),
		padding("var(--space-2) var(--space-3)"),
		marginBottom("var(--space-3)"),
		background("var(--accent-dim)"),
		border("1px solid rgba(46,139,87,0.28)"),
		borderRadius("var(--radius-md)"),
	)
	rule("[data-theme=\"light\"] .notif-catchup-banner",
		background("#edf7f1"),
		borderColor("rgba(46,139,87,0.30)"),
	)
	rule(".notif-catchup-label",
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		textTransform("uppercase"),
		letterSpacing("0.06em"),
		color("var(--accent)"),
	)
	rule("[data-theme=\"light\"] .notif-catchup-label",
		color("#1a7a47"),
	)
	rule(".notif-catchup-count",
		fontSize("var(--font-size-md)"),
		color("var(--text-dim)"),
	)
	rule("[data-theme=\"light\"] .notif-catchup-count",
		color("#3c3c43"),
	)
	rawBlockMedia("(prefers-reduced-motion: no-preference)", "@keyframes catchup-fadeslide{from { opacity: 0; transform: translateY(6px); }\n          to   { opacity: 1; transform: translateY(0); }}")
	ruleMedia("(prefers-reduced-motion: no-preference)", ".notif-catchup-banner .notif-catchup-label",
		animation("catchup-fadeslide 220ms var(--wonder-ease-out) both"),
		animationDelay("0ms"),
	)
	ruleMedia("(prefers-reduced-motion: no-preference)", ".notif-catchup-banner .notif-catchup-count",
		animation("catchup-fadeslide 220ms var(--wonder-ease-out) both"),
		animationDelay("80ms"),
	)
	// The "While you were away" catch-up card reads as a full-width dashboard tile
	// (matching the .card / bento tile chrome) rather than an unstyled floating block,
	// so it sits cleanly above the bento grid instead of breaking its rhythm (C271).
	rule(".catchup-card",
		display("flex"),
		alignItems("center"),
		justifyContent("space-between"),
		gap("var(--space-4)"),
		flexWrap("wrap"),
		background("var(--bg-card)"),
		border("var(--border-hairline)"),
		borderRadius("var(--radius)"),
		padding("var(--space-4) var(--space-5)"),
		marginBottom("var(--space-4)"),
		boxShadow("0 1px 1px rgba(0,0,0,0.20), 0 10px 26px -18px rgba(0,0,0,0.55),\n                    inset 0 1px 0 rgba(255,255,255,0.035)"),
	)
	rule("[data-theme=\"light\"] .catchup-card",
		boxShadow("0 1px 2px rgba(17,24,39,0.05), 0 12px 28px -20px rgba(17,24,39,0.16),\n                    inset 0 1px 0 rgba(255,255,255,0.7)"),
	)
	rule(".catchup-card-body",
		display("flex"),
		alignItems("center"),
		gap("var(--space-3)"),
		flex("1"),
		minWidth("0"),
	)
	rule(".catchup-card-icon",
		flex("none"),
		fontSize("var(--font-size-xl)"),
		lineHeight("1"),
	)
	rule(".catchup-card-text",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-1)"),
		minWidth("0"),
	)
	rule(".catchup-card-text strong",
		fontWeight("var(--font-weight-semibold)"),
		color("var(--text)"),
	)
	rule(".catchup-card-text p",
		margin("0"),
		fontSize("var(--font-size-md)"),
		color("var(--text-dim)"),
	)
	rule(".catchup-card-actions",
		display("flex"),
		alignItems("center"),
		gap("var(--space-2)"),
		flex("none"),
	)
	rawBlockMedia("(prefers-reduced-motion: no-preference)", "@keyframes catchup-card-in{from { opacity: 0; transform: translateY(10px); }\n          to   { opacity: 1; transform: translateY(0); }}")
	ruleMedia("(prefers-reduced-motion: no-preference)", ".catchup-card",
		animation("catchup-card-in 280ms var(--wonder-ease-out) 60ms both"),
	)
	rule(":root",
		customProp("--surface-page", "var(--bg-base)"),
		customProp("--surface-card", "var(--bg-card)"),
		customProp("--surface-raised", "var(--bg-elev)"),
		customProp("--surface-sunken", "color-mix(in srgb, var(--bg-base) 88%, #000 12%)"),
		customProp("--surface-selected", "color-mix(in srgb, var(--accent) 16%, var(--bg-card))"),
		customProp("--border-subtle", "color-mix(in srgb, var(--border) 70%, transparent)"),
		customProp("--border-strong", "color-mix(in srgb, var(--border) 72%, var(--text) 28%)"),
		customProp("--border-selected", "var(--accent)"),
		customProp("--text-primary", "var(--text)"),
		customProp("--text-secondary", "var(--text-dim)"),
		customProp("--text-tertiary", "var(--text-faint)"),
		customProp("--text-inverse", "#ffffff"),
		customProp("--interactive", "var(--accent)"),
		customProp("--interactive-hover", "color-mix(in srgb, var(--accent) 84%, var(--text) 16%)"),
		customProp("--interactive-muted", "var(--accent-dim)"),
		customProp("--focus-ring", "var(--accent)"),
		customProp("--money-positive", "var(--up)"),
		customProp("--money-negative", "var(--down)"),
		customProp("--money-neutral", "var(--text-primary)"),
		customProp("--severity-info", "var(--accent)"),
		customProp("--severity-nudge", "var(--accent)"),
		customProp("--severity-warn", "var(--warn)"),
		customProp("--severity-alert", "var(--danger)"),
		customProp("--bg", "var(--surface-page)"),
		customProp("--action-danger", "#c0392b"),
		customProp("--chart-1", "var(--accent)"),
		customProp("--chart-2", "var(--up)"),
		customProp("--chart-3", "var(--warn)"),
		customProp("--chart-4", "#52a3ff"),
		customProp("--chart-5", "#b88cff"),
		customProp("--chart-negative", "var(--down)"),
		customProp("--control-h", "36px"),
		// The tool button is one height whether it carries a label or only a glyph, so every page
		// action lines up with the Filters button.
		customProp("--tool-h", "38px"),
		// Section headings: one set of tokens, read by .card-title and every page that shows a
		// card heading, so the same heading looks the same wherever it appears.
		customProp("--heading-line", "1.35"),
		customProp("--heading-tracking", "-0.01em"),
		customProp("--heading-color", "var(--text)"),
		customProp("--control-h-compact", "32px"),
		customProp("--field-h", "36px"),
		customProp("--icon-button-size", "32px"),
		customProp("--focus-ring-width", "2px"),
		customProp("--focus-ring-offset", "2px"),
		customProp("--hover-tint", "color-mix(in srgb, var(--interactive) 8%, transparent)"),
		customProp("--pressed-scale", "0.985"),
		customProp("--disabled-opacity", "0.6"),
		// Tool-button disabled look (a muted or unavailable control): a faint foreground and a
		// quiet border, so an off toggle reads as off without fading the whole footprint.
		customProp("--tool-disabled-fg", "color-mix(in srgb, var(--text-faint) 85%, transparent)"),
		customProp("--tool-disabled-border", "color-mix(in srgb, var(--text-faint) 30%, var(--border))"),
		// Extended motion tokens (core --motion-fast/base/slow & --ease-standard live in internal/tokens).
		customProp("--motion-instant", "0ms"),
		customProp("--motion-micro", "80ms"),
		customProp("--motion-standard", "180ms"),
		customProp("--motion-layout", "240ms"),
		customProp("--motion-overlay", "280ms"),
		customProp("--motion-data", "320ms"),
		customProp("--motion-narrative", "450ms"),
		customProp("--motion-medium", "var(--motion-layout)"),
		customProp("--ease-enter", "cubic-bezier(0.16, 1, 0.3, 1)"),
		customProp("--ease-exit", "cubic-bezier(0.4, 0, 1, 1)"),
		customProp("--ease-emphasized", "var(--ease-standard)"),
	)
	ruleMedia("(pointer: coarse)", ":root",
		customProp("--control-h", "44px"),
		customProp("--field-h", "44px"),
		customProp("--icon-button-size", "44px"),
	)
	rule("body.cf",
		webkitFontSmoothing("antialiased"),
	)
	rule(".fig",
		fontVariantNumeric("tabular-nums lining-nums"),
	)
	rule(".t-caption",
		fontSize("var(--font-size-xs)"),
	)
	rule(".t-body",
		fontSize("var(--font-size-sm)"),
	)
	rule(".t-figure",
		fontSize("var(--font-size-2xl)"),
	)
	rule(".t-figure-lg",
		fontSize("var(--font-size-hero)"),
		letterSpacing("-0.025em"),
	)
	rule(".nav:hover",
		background("#161617"),
		color("#f4f4f5"),
	)
	rule(".trend-body",
		display("flex"),
		flexDirection("column"),
		minHeight("0"),
		height("100%"),
		gap("var(--space-2)"),
		overflow("hidden"),
	)
	rule(".trend-head",
		flex("0 0 auto"),
	)
	rule(".trend-figure",
		flex("0 0 auto"),
		lineHeight("1.05"),
	)
	rule(".trend-standard",
		marginTop("var(--space-1)"),
	)
	rule(".trend-expanded",
		display("none"),
		flex("0 0 auto"),
		gridTemplateColumns("repeat(2,minmax(0,1fr))"),
		gap("var(--space-2)"),
	)
	rule(".trend-stat",
		minWidth("0"),
		border("1px solid rgba(244,244,245,.08)"),
		background("rgba(244,244,245,.025)"),
		padding("var(--space-2) var(--space-2)"),
	)
	rule(".trend-stat span",
		display("block"),
		overflow("hidden"),
		textOverflow("ellipsis"),
		whiteSpace("nowrap"),
	)
	rule(".trend-chart",
		flex("1 1 auto"),
		minHeight("0"),
	)
	rule(".w[data-widget=\"trend\"][data-row-span=\"1\"] .trend-body",
		gap("var(--space-1)"),
		justifyContent("flex-end"),
	)
	rule(".w[data-widget=\"trend\"][data-row-span=\"1\"] .trend-head",
		display("flex"),
		alignItems("baseline"),
		justifyContent("space-between"),
		gap("var(--space-2)"),
	)
	rule(".w[data-widget=\"trend\"][data-row-span=\"1\"] .trend-figure",
		fontSize("var(--font-size-lg)"),
		minWidth("0"),
		overflow("hidden"),
		textOverflow("ellipsis"),
		whiteSpace("nowrap"),
	)
	rule(".w[data-widget=\"trend\"][data-col-span=\"1\"][data-row-span=\"1\"] .trend-head",
		display("block"),
	)
	rule(".w[data-widget=\"trend\"][data-col-span=\"1\"][data-row-span=\"1\"] .trend-standard,\n      .w[data-widget=\"trend\"][data-row-span=\"1\"] .trend-expanded",
		display("none"),
	)
	rule(".w[data-widget=\"trend\"][data-row-span=\"1\"] .trend-chart",
		flex("0 0 54px"),
		minHeight("54px"),
	)
	rule(".w[data-widget=\"trend\"][data-row-span=\"1\"] .trend-chart .tick,\n      .w[data-widget=\"trend\"][data-row-span=\"1\"] .trend-chart .domain",
		display("none"),
	)
	rule(".w[data-widget=\"trend\"][data-col-span=\"1\"][data-row-span=\"1\"] .trend-chart",
		flexBasis("58px"),
		minHeight("58px"),
	)
	rule(".w[data-widget=\"trend\"][data-col-span=\"1\"][data-row-span=\"1\"] .trend-chart svg",
		overflow("visible"),
	)
	rule(".w[data-widget=\"trend\"][data-row-span=\"2\"] .trend-chart",
		flexBasis("0"),
		minHeight("118px"),
	)
	rule(".w[data-widget=\"trend\"][data-row-span=\"3\"] .trend-chart",
		flexBasis("0"),
		minHeight("220px"),
		marginTop("auto"),
	)
	rule(".w[data-widget=\"trend\"][data-col-span=\"2\"] .trend-body,\n      .w[data-widget=\"trend\"][data-col-span=\"3\"] .trend-body,\n      .w[data-widget=\"trend\"][data-col-span=\"4\"] .trend-body",
		gap("var(--space-3)"),
	)
	rule(".w[data-widget=\"trend\"][data-col-span=\"2\"] .trend-figure,\n      .w[data-widget=\"trend\"][data-col-span=\"3\"] .trend-figure,\n      .w[data-widget=\"trend\"][data-col-span=\"4\"] .trend-figure",
		fontSize("var(--font-size-2xl)"),
	)
	rule(".w[data-widget=\"trend\"][data-col-span=\"1\"][data-row-span=\"3\"] .trend-figure",
		fontSize("var(--font-size-2xl)"),
	)
	rule(".w[data-widget=\"trend\"][data-col-span=\"2\"][data-row-span=\"2\"] .trend-expanded,\n      .w[data-widget=\"trend\"][data-col-span=\"2\"][data-row-span=\"3\"] .trend-expanded,\n      .w[data-widget=\"trend\"][data-col-span=\"3\"][data-row-span=\"2\"] .trend-expanded,\n      .w[data-widget=\"trend\"][data-col-span=\"3\"][data-row-span=\"3\"] .trend-expanded,\n      .w[data-widget=\"trend\"][data-col-span=\"4\"][data-row-span=\"2\"] .trend-expanded,\n      .w[data-widget=\"trend\"][data-col-span=\"4\"][data-row-span=\"3\"] .trend-expanded",
		display("grid"),
	)
	rule(".w[data-widget=\"trend\"][data-col-span=\"2\"][data-row-span=\"3\"] .trend-body,\n      .w[data-widget=\"trend\"][data-col-span=\"3\"][data-row-span=\"3\"] .trend-body,\n      .w[data-widget=\"trend\"][data-col-span=\"4\"][data-row-span=\"3\"] .trend-body",
		display("grid"),
		gridTemplateRows("auto auto minmax(0,1fr)"),
		alignContent("stretch"),
	)
	rule(".studio-design",
		marginTop("var(--space-4)"),
	)
	rule(".studio-design-head",
		marginBottom("var(--space-4)"),
	)
	rule(".studio-eyebrow",
		display("block"),
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		letterSpacing(".14em"),
		textTransform("uppercase"),
		color("var(--accent)"),
	)
	rule(".studio-design-title",
		fontFamily("var(--font-serif)"),
		fontSize("var(--font-size-2xl)"),
		lineHeight("1.1"),
		margin("var(--space-1) 0 var(--space-1)"),
		color("var(--text)"),
	)
	rule(".studio-design-sub",
		color("var(--text-dim)"),
		fontSize("var(--font-size-lg)"),
		maxWidth("46ch"),
	)
	rule(".studio-design-grid",
		display("grid"),
		gridTemplateColumns("minmax(0,400px) minmax(0,1fr)"),
		gap("var(--space-5)"),
		alignItems("start"),
	)
	ruleContentMax(contentTwoCol, ".studio-design-grid",
		gridTemplateColumns("1fr"),
	)
	rule(".studio-form",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-4)"),
	)
	rule(".studio-section",
		borderTop("var(--border-hairline)"),
		paddingTop("var(--space-4)"),
	)
	rule(".studio-section:first-of-type",
		borderTop("0"),
		paddingTop("0"),
	)
	rule(".studio-section-title",
		display("block"),
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		letterSpacing(".06em"),
		textTransform("uppercase"),
		color("var(--text-faint)"),
		marginBottom("var(--space-3)"),
	)
	rule(".studio-section-body",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-4)"),
	)
	rule(".field-label",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-2)"),
	)
	rule(".studio-label",
		fontSize("var(--font-size-sm)"),
		fontWeight("var(--font-weight-semibold)"),
		color("var(--text-dim)"),
	)
	rule(".studio-hint",
		fontSize("var(--font-size-xs)"),
		color("var(--text-faint)"),
		lineHeight("1.4"),
	)
	rule(".studio-formula",
		fontSize("var(--font-size-xs)"),
		color("var(--accent)"),
		fontFamily("var(--font-mono)"),
		background("color-mix(in srgb, var(--accent) 8%, transparent)"),
		border("1px solid color-mix(in srgb, var(--accent) 22%, var(--border))"),
		borderRadius("var(--radius-md)"),
		padding("var(--space-1) var(--space-2)"),
		alignSelf("flex-start"),
	)
	rule(".studio-field, .field-label > .field, .field-label select, .field-label .seg",
		width("100%"),
	)
	rule(".studio-field-lg",
		fontSize("var(--font-size-xl)"),
		fontWeight("var(--font-weight-semibold)"),
		padding("var(--space-3) var(--space-3)"),
	)
	rule(".studio-section-body > .studio-type-grid, .studio-type-grid",
		display("grid"),
		gridTemplateColumns("repeat(2, minmax(0,1fr))"),
		gap("var(--space-3)"),
	)
	rule(".studio-type-card",
		display("flex"),
		flexDirection("column"),
		alignItems("flex-start"),
		gap("var(--space-1)"),
		textAlign("left"),
		padding("var(--space-3) var(--space-4)"),
		border("var(--border-hairline)"),
		borderRadius("var(--radius-lg)"),
		background("var(--bg-card)"),
		color("var(--text)"),
		cursor("pointer"),
		transition("border-color var(--motion-fast), background var(--motion-fast), transform var(--motion-fast)"),
	)
	rule(".studio-type-card:hover",
		borderColor("color-mix(in srgb, var(--accent) 50%, var(--border))"),
		transform("translateY(-1px)"),
	)
	rule(".studio-type-card.is-selected",
		borderColor("var(--accent)"),
		background("color-mix(in srgb, var(--accent) 12%, var(--bg-card))"),
		boxShadow("inset 0 0 0 1px var(--accent)"),
	)
	rule(".studio-type-icon",
		color("var(--accent)"),
		display("inline-flex"),
		marginBottom("var(--space-1)"),
	)
	rule(".studio-type-icon svg",
		width("26px"),
		height("26px"),
	)
	rule(".studio-type-label",
		fontWeight("var(--font-weight-semibold)"),
		fontSize("var(--font-size-lg)"),
	)
	rule(".studio-type-desc",
		fontSize("var(--font-size-xs)"),
		color("var(--text-faint)"),
	)
	rule(".studio-size-row",
		display("grid"),
		gridTemplateColumns("1fr 1fr"),
		gap("var(--space-4)"),
	)
	rule(".studio-blocks",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-2)"),
	)
	rule(".studio-block-head, .studio-block-row",
		display("grid"),
		gridTemplateColumns("26px minmax(110px,1fr) minmax(150px,1.9fr) 84px auto"),
		gap("var(--space-3)"),
		alignItems("center"),
	)
	rule(".studio-block-head",
		padding("0 var(--space-3)"),
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		textTransform("uppercase"),
		letterSpacing(".05em"),
		color("var(--text-faint)"),
	)
	rule(".studio-block-row",
		padding("var(--space-2) var(--space-3)"),
		border("var(--border-hairline)"),
		borderRadius("var(--radius-lg)"),
		background("var(--bg-card)"),
	)
	rule(".studio-block-row .field-compact",
		minWidth("0"),
	)
	rule(".studio-block-row .field-compact select, .studio-block-row .field-compact .field",
		width("100%"),
	)
	rule(".studio-block-shows",
		display("flex"),
		gap("var(--space-2)"),
		minWidth("0"),
		alignItems("end"),
	)
	rule(".studio-block-shows > *",
		flex("1 1 0"),
		minWidth("0"),
	)
	rule(".studio-microfield",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-1)"),
	)
	rule(".studio-microlabel",
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		textTransform("uppercase"),
		letterSpacing(".04em"),
		color("var(--text-faint)"),
	)
	rule(".studio-addblock",
		width("100%"),
		borderStyle("dashed !important"),
		color("var(--text-dim)"),
	)
	rule(".studio-addblock:hover",
		borderColor("var(--accent)"),
		color("var(--text)"),
	)
	rule(".studio-toggle",
		alignSelf("flex-start"),
		background("transparent !important"),
		border("0 !important"),
		padding("var(--space-1) 0 !important"),
		color("var(--accent)"),
		fontSize("var(--font-size-sm)"),
		textDecoration("none"),
	)
	rule(".studio-toggle:hover",
		textDecoration("underline"),
	)
	rule(".studio-block-num",
		width("1.6rem"),
		height("1.6rem"),
		display("grid"),
		placeItems("center"),
		borderRadius("var(--radius-md)"),
		background("var(--bg-elev)"),
		color("var(--text-faint)"),
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
	)
	rule(".studio-block-actions",
		display("flex"),
		gap("var(--space-2)"),
		alignItems("center"),
		justifySelf("end"),
	)
	rule(".studio-block-move-group",
		display("flex"),
		gap("var(--space-1)"),
	)
	rule(".btn-icon, .studio-block-move",
		background("var(--bg-elev)"),
		border("var(--border-hairline)"),
		borderRadius("var(--radius-md)"),
		color("var(--text-dim)"),
		cursor("pointer"),
		padding("var(--space-1) var(--space-2)"),
		height("2rem"),
		transition("border-color var(--motion-fast), color var(--motion-fast)"),
	)
	rule(".btn-icon:hover, .studio-block-move:hover",
		borderColor("var(--accent)"),
		color("var(--text)"),
	)
	rule(".field-compact",
		gap("0"),
	)
	rule(".studio-list-root",
		display("flex"),
		flexDirection("column"),
		flex("1 1 auto"),
		minHeight("0"),
		height("100%"),
	)
	rule(".studio-list-body",
		flex("1 1 auto"),
		minHeight("0"),
		overflowY("auto"),
	)
	rule(".studio-list-footer",
		flex("0 0 auto"),
		display("flex"),
		flexDirection("column"),
		gap("var(--space-2)"),
		paddingTop("var(--space-2)"),
		marginTop("var(--space-2)"),
		borderTop("var(--border-hairline)"),
	)
	rule(".dash-paged",
		display("flex"),
		flexDirection("column"),
		height("100%"),
		minHeight("0"),
	)
	rule(".dash-paged-body",
		flex("1 1 auto"),
		minHeight("0"),
		overflowY("auto"),
	)
	rule(".dash-paged .studio-list-pager",
		flex("0 0 auto"),
		paddingTop("var(--space-2)"),
		marginTop("var(--space-2)"),
		borderTop("var(--border-hairline)"),
	)
	rule(".studio-list-pager",
		display("flex"),
		alignItems("center"),
		justifyContent("center"),
		gap("var(--space-4)"),
	)
	rule(".studio-list-pager .btn-icon",
		width("1.8rem"),
		height("1.8rem"),
		display("grid"),
		placeItems("center"),
		padding("0"),
	)
	rule(".studio-list-pager .btn-icon svg",
		width("1rem"),
		height("1rem"),
	)
	rule(".studio-list-pager .t-caption",
		minWidth("4.5rem"),
		textAlign("center"),
		fontVariantNumeric("tabular-nums"),
	)
	rule(".btn-icon.is-disabled",
		opacity("var(--disabled-opacity)"),
		pointerEvents("none"),
	)
	rule(".studio-list-link",
		color("var(--accent)"),
		alignSelf("flex-start"),
		fontSize("var(--font-size-sm)"),
		background("transparent"),
		border("0"),
		cursor("pointer"),
		padding("0"),
	)
	rule(".studio-list-link:hover",
		textDecoration("underline"),
	)
	rule(".fb-groups",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-4)"),
	)
	rule(".fb-group-title",
		display("block"),
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		textTransform("uppercase"),
		letterSpacing(".06em"),
		color("var(--accent)"),
		marginBottom("var(--space-2)"),
	)
	rule(".fb-meta",
		fontFamily("var(--font-mono)"),
		fontSize("var(--font-size-xs)"),
		color("var(--text-faint)"),
	)
	// ---- Formula workbench (the reusable FormulaBuilder / "Budget metrics" panel) ----
	// One cohesive panel: a header, the expression bar with the live result read out
	// inline, quick presets, a save row, and a dense click-to-insert variable palette.
	rule(".fb",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-4)"),
	)
	rule(".fb-workbench",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-3)"),
	)
	rule(".fb-head",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-1)"),
	)
	rule(".fb-title",
		fontFamily("var(--font-serif)"),
		fontSize("var(--font-size-xl)"),
		fontWeight("var(--font-weight-semibold)"),
		letterSpacing("-0.01em"),
		color("var(--text)"),
	)
	rule(".fb-sub",
		fontSize("var(--font-size-xs)"),
		color("var(--text-dim)"),
	)
	// Expression is the hero: a wide monospace input with the live result to its right.
	rule(".fb-exprbar",
		display("flex"),
		alignItems("stretch"),
		gap("var(--space-3)"),
		flexWrap("wrap"),
	)
	rule(".fb-expr",
		flex("1 1 260px"),
		minHeight("54px"),
		fontFamily("var(--font-mono)"),
		fontSize("var(--font-size-lg)"),
	)
	rule(".fb-result",
		display("flex"),
		alignItems("center"),
		gap("var(--space-2)"),
		flex("0 1 auto"),
		minWidth("140px"),
		maxWidth("48%"),
		padding("0 var(--space-4)"),
		borderRadius("var(--radius-lg)"),
		border("1px solid color-mix(in srgb, var(--accent) 30%, var(--border))"),
		background("color-mix(in srgb, var(--accent) 9%, transparent)"),
	)
	rule(".fb-result-eq",
		fontSize("var(--font-size-xl)"),
		color("var(--text-dim)"),
		fontVariantNumeric("tabular-nums"),
	)
	rule(".fb-result-val",
		fontFamily("var(--font-serif)"),
		fontSize("var(--font-size-2xl)"),
		fontWeight("var(--font-weight-semibold)"),
		color("var(--accent)"),
		fontVariantNumeric("tabular-nums"),
		whiteSpace("nowrap"),
		overflow("hidden"),
		textOverflow("ellipsis"),
	)
	rule(".fb-result.is-empty",
		borderStyle("dashed"),
		background("transparent"),
	)
	rule(".fb-result.is-empty .fb-result-val",
		color("var(--text-faint)"),
	)
	rule(".fb-result.is-err",
		borderColor("color-mix(in srgb, var(--danger) 42%, var(--border))"),
		background("color-mix(in srgb, var(--danger) 9%, transparent)"),
	)
	rule(".fb-result-err",
		color("var(--danger)"),
		fontSize("var(--font-size-sm)"),
		fontWeight("var(--font-weight-medium)"),
		whiteSpace("normal"),
	)
	rule(".fb-presets",
		display("flex"),
		flexWrap("wrap"),
		alignItems("center"),
		gap("var(--space-2)"),
	)
	rule(".fb-presets-lead",
		fontSize("var(--font-size-xs)"),
		color("var(--text-dim)"),
		marginRight("var(--space-1)"),
	)
	rule(".fb-save",
		display("flex"),
		alignItems("center"),
		gap("var(--space-2)"),
		flexWrap("wrap"),
	)
	rule(".fb-save-name",
		flex("1 1 220px"),
		maxWidth("360px"),
	)
	rule(".fb-save-btn",
		flexShrink("0"),
	)
	rule(".fb-msg",
		fontSize("var(--font-size-sm)"),
		color("var(--text-dim)"),
	)
	// Palette: dense grid of variable chips, grouped and separated from the workbench by
	// a hairline. Click a chip to insert its variable into the expression.
	rule(".fb-palette",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-3)"),
		paddingTop("var(--space-4)"),
		borderTop("var(--border-hairline)"),
	)
	rule(".fb-palette-lead",
		fontSize("var(--font-size-xs)"),
		color("var(--text-dim)"),
	)
	rule(".fb-pal-groups",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-4)"),
	)
	rule(".fb-pal-group",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-2)"),
	)
	rule(".fb-pal-title",
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		textTransform("uppercase"),
		letterSpacing("0.07em"),
		color("var(--accent)"),
	)
	rule(".fb-pal-grid",
		display("grid"),
		gridTemplateColumns("repeat(auto-fill, minmax(184px, 1fr))"),
		gap("var(--space-2)"),
	)
	rule(".fb-chip",
		display("flex"),
		flexDirection("column"),
		alignItems("flex-start"),
		gap("var(--space-1)"),
		textAlign("left"),
		padding("var(--space-2) var(--space-3)"),
		border("var(--border-hairline)"),
		borderRadius("var(--radius-md)"),
		background("var(--bg-elev)"),
		prop("cursor", "pointer"),
		transition("border-color var(--motion-fast) var(--ease-standard), background var(--motion-fast) var(--ease-standard), transform var(--motion-fast) var(--ease-standard)"),
	)
	rule(".fb-chip:hover",
		borderColor("color-mix(in srgb, var(--accent) 45%, var(--border))"),
		background("color-mix(in srgb, var(--accent) 9%, var(--bg-elev))"),
		transform("translateY(-1px)"),
	)
	rule(".fb-chip-label",
		fontSize("var(--font-size-sm)"),
		fontWeight("var(--font-weight-semibold)"),
		color("var(--text)"),
		whiteSpace("nowrap"),
		overflow("hidden"),
		textOverflow("ellipsis"),
		maxWidth("100%"),
	)
	rule(".fb-chip-val",
		fontSize("var(--font-size-sm)"),
		color("var(--text-dim)"),
		fontVariantNumeric("tabular-nums"),
	)
	rule(".studio-stage-wrap",
		position("sticky"),
		top("16px"),
		display("flex"),
		flexDirection("column"),
		gap("var(--space-3)"),
		padding("var(--space-4)"),
		border("var(--border-hairline)"),
		borderRadius("var(--radius-lg)"),
		background("var(--bg-elev)"),
	)
	rule(".studio-stage-head",
		display("flex"),
		alignItems("baseline"),
		justifyContent("space-between"),
	)
	rule(".studio-stage-hint",
		fontSize("var(--font-size-xs)"),
		color("var(--text-faint)"),
	)
	rule(".studio-stage",
		borderRadius("var(--radius-lg)"),
		padding("var(--space-4)"),
		background("linear-gradient(0deg, color-mix(in srgb, var(--accent) 4%, transparent), transparent),\n          repeating-linear-gradient(0deg, transparent, transparent 37px, color-mix(in srgb, var(--text) 5%, transparent) 37px, color-mix(in srgb, var(--text) 5%, transparent) 38px),\n          repeating-linear-gradient(90deg, transparent, transparent 37px, color-mix(in srgb, var(--text) 5%, transparent) 37px, color-mix(in srgb, var(--text) 5%, transparent) 38px),\n          var(--bg)"),
		border("var(--border-hairline)"),
		minHeight("180px"),
		display("grid"),
		placeItems("stretch"),
	)
	rule(".studio-stage-inner",
		display("grid"),
		gridTemplateColumns("repeat(4, minmax(0,1fr))"),
		gridAutoRows("152px"),
		gap("var(--space-3)"),
		alignContent("start"),
	)
	rule(".studio-stage-cell",
		display("grid"),
	)
	rule(".studio-stage-cell .w",
		minHeight("0"),
		height("100%"),
	)
	rule(".studio-publish",
		width("100%"),
		justifyContent("center"),
		padding("var(--space-3) var(--space-4)"),
		fontWeight("var(--font-weight-semibold)"),
	)
	rule(".studio-status",
		fontSize("var(--font-size-md)"),
		color("var(--accent)"),
		display("flex"),
		alignItems("center"),
		gap("var(--space-2)"),
		flexWrap("wrap"),
	)
	rule(".studio-status a",
		color("var(--accent)"),
		textDecoration("underline"),
	)
	rule(".studio-starter-row",
		display("flex"),
		flexWrap("wrap"),
		gap("var(--space-2)"),
	)
	rule(".studio-starter",
		fontSize("var(--font-size-sm)"),
		padding("var(--space-2) var(--space-3)"),
		border("1px solid color-mix(in srgb, var(--accent) 22%, var(--border))"),
		borderRadius("var(--radius-pill)"),
		background("var(--bg-elev)"),
		color("var(--text)"),
		cursor("pointer"),
		transition("border-color var(--motion-fast), color var(--motion-fast), background var(--motion-fast)"),
	)
	rule(".studio-starter:hover",
		borderColor("var(--accent)"),
		color("var(--text)"),
	)
	rule(".studio-starter.is-active",
		borderColor("var(--accent)"),
		color("var(--text)"),
		background("color-mix(in srgb, var(--accent) 14%, var(--bg-card))"),
	)
	rule(".studio-verb",
		fontSize("var(--font-size-xs)"),
		padding("var(--space-1) var(--space-2)"),
		border("var(--border-hairline)"),
		borderRadius("var(--radius-md)"),
		background("var(--bg-card)"),
		color("var(--text-dim)"),
		cursor("pointer"),
		fontFamily("var(--font-mono)"),
	)
	rule(".studio-verb:hover",
		borderColor("var(--accent)"),
		color("var(--text)"),
	)
	rule(".bento",
		display("grid"),
		customProp("--cell", "152px"),
		gridTemplateColumns("repeat(4, minmax(0,1fr))"),
		// No explicit row template: rows are created by content via auto-rows.
		// A fixed repeat(8, --cell) floor kept the grid 1286px tall even when a
		// focus preset filled only 4 rows, leaving ~740px of phantom scroll
		// below the last widget (QA task #45).
		gridAutoRows("var(--cell)"),
		gap("var(--space-3)"),
		overflowAnchor("none"),
	)
	rule(".bento.bento-ledger",
		gridTemplateRows("auto"),
		gridAutoRows("auto"),
		customProp("--dt-sticky-top", "var(--topbar-h, 3.5rem)"),
	)
	rule(".bento.bento-ledger > .w",
		height("auto"),
		minHeight("0"),
		overflow("visible"),
	)
	rule(".bento.bento-accounts",
		gridTemplateRows("auto"),
		gridAutoRows("auto"),
	)
	rule(".bento.bento-accounts > .w",
		height("auto"),
		minHeight("0"),
		overflow("visible"),
	)
	rule(".bento.bento-budgets",
		gridTemplateRows("auto"),
		gridAutoRows("auto"),
	)
	rule(".bento.bento-budgets > .w",
		height("auto"),
		minHeight("0"),
		overflow("visible"),
	)
	// Deterministic budget-surface tile order. budget-summary (the income/To-Assign banner)
	// and budget-savings self-hide by rendering nothing until data loads / the method is
	// zero-based; a keyed child that renders empty first then fills can lose its DOM anchor
	// and get appended after the later tiles, so the income summary would sometimes land
	// below the budget cards. CSS grid auto-placement uses order-modified document order, so
	// pinning `order` fixes the visual sequence no matter when each tile's node arrives.
	rule(".bento-budgets > .w[data-widget=\"budget-summary\"]", order("1"))
	rule(".bento-budgets > .w[data-widget=\"budget-toolbar\"]", order("2"))
	rule(".bento-budgets > .w[data-widget=\"budget-list\"]", order("3"))
	rule(".bento-budgets > .w[data-widget=\"budget-savings\"]", order("4"))
	rule(".bento-budgets > .w[data-widget=\"budget-formula\"]", order("5"))
	// /goals is the same widgetized surface as /budgets: full-width tiles that size to
	// their content (not the fixed dashboard bento cells).
	rule(".bento.bento-goals",
		gridTemplateRows("auto"),
		gridAutoRows("auto"),
	)
	rule(".bento.bento-goals > .w",
		height("auto"),
		minHeight("0"),
		overflow("visible"),
	)
	// Same deterministic-order fix as /budgets: goal-summary self-hides until goals load,
	// so pin the surface tile order so the summary can't land below the goal list on a
	// slow/racy first paint.
	rule(".bento-goals > .w[data-widget=\"goal-summary\"]", order("1"))
	rule(".bento-goals > .w[data-widget=\"goal-toolbar\"]", order("2"))
	rule(".bento-goals > .w[data-widget=\"goal-list\"]", order("3"))
	rule(".bento-goals > .w[data-widget=\"goal-formula\"]", order("4"))
	// /debt is the widgetized payoff-ladder surface: full-width tiles that size to their
	// content, the same layout family as /goals and /budgets.
	rule(".bento.bento-debt",
		gridTemplateRows("auto"),
		gridAutoRows("auto"),
	)
	rule(".bento.bento-debt > .w",
		height("auto"),
		minHeight("0"),
		overflow("visible"),
	)
	// /investments is the same widgetized surface family.
	rule(".bento.bento-invest",
		gridTemplateRows("auto"),
		gridAutoRows("auto"),
	)
	rule(".bento.bento-invest > .w",
		height("auto"),
		minHeight("0"),
		overflow("visible"),
	)
	// Summary hero (mirrors the debt hero).
	rule(".inv-hero",
		display("flex"),
		alignItems("flex-end"),
		justifyContent("space-between"),
		flexWrap("wrap"),
		gap("var(--space-4)"),
	)
	rule(".inv-hero-main",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-1)"),
	)
	rule(".inv-hero-label",
		fontSize("var(--font-size-xs)"),
		prop("text-transform", "uppercase"),
		prop("letter-spacing", "0.08em"),
	)
	rule(".inv-hero-value",
		fontSize("var(--font-size-hero)"),
		fontWeight("var(--font-weight-semibold)"),
		prop("line-height", "1.05"),
		fontVariantNumeric("tabular-nums"),
		prop("text-shadow", "0 0 34px color-mix(in srgb, var(--accent) 22%, transparent)"),
	)
	rule(".inv-hero-sub",
		fontSize("var(--font-size-md)"),
		prop("margin-top", "var(--space-1)"),
	)
	rule(".inv-hero-main .debt-owner-link",
		prop("margin-top", "var(--space-2)"),
	)
	// Holding / traditional cards.
	rule(".inv-list",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-3)"),
	)
	rule(".inv-card",
		position("relative"),
		display("flex"),
		alignItems("center"),
		width("100%"),
		gap("var(--space-4)"),
		padding("var(--space-4) var(--space-5)"),
		border("var(--border-hairline)"),
		borderRadius("var(--radius-lg)"),
		background("color-mix(in srgb, var(--bg-elev) 48%, transparent)"),
		transition("transform var(--motion-base) var(--ease-standard), border-color var(--motion-base) var(--ease-standard)"),
	)
	rule(".inv-card:hover",
		borderColor("color-mix(in srgb, var(--accent) 34%, var(--border))"),
		transform("translateY(-1px)"),
	)
	rule(".inv-card-body",
		flex("1 1 auto"),
		minWidth("0"),
		display("flex"),
		flexDirection("column"),
		gap("var(--space-2)"),
	)
	rule(".inv-head",
		display("flex"),
		alignItems("center"),
		flexWrap("wrap"),
		gap("var(--space-2)"),
	)
	rule(".inv-name",
		fontWeight("var(--font-weight-semibold)"),
		fontSize("var(--font-size-lg)"),
	)
	rule(".inv-ticker",
		fontFamily("var(--font-mono)"),
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		padding("var(--space-1) var(--space-2)"),
		borderRadius("var(--radius-md)"),
		color("color-mix(in srgb, var(--accent) 55%, var(--text))"),
		background("color-mix(in srgb, var(--accent) 12%, transparent)"),
	)
	rule(".inv-chip",
		display("inline-flex"),
		alignItems("center"),
		padding("var(--space-1) var(--space-2)"),
		borderRadius("var(--radius-pill)"),
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		border("var(--border-hairline)"),
		color("var(--text-dim)"),
	)
	rule(".inv-sec-badge",
		display("inline-flex"),
		alignItems("center"),
		padding("var(--space-1) var(--space-2)"),
		borderRadius("var(--radius-pill)"),
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		prop("text-transform", "uppercase"),
		prop("letter-spacing", "0.05em"),
		border("var(--border-hairline)"),
		color("var(--text-dim)"),
	)
	rule(".inv-sec-badge.inv-sec-stock",
		borderColor("color-mix(in srgb, var(--accent) 45%, var(--border))"),
		color("color-mix(in srgb, var(--accent) 55%, var(--text))"),
		background("color-mix(in srgb, var(--accent) 8%, transparent)"),
	)
	rule(".inv-sec-badge.inv-sec-crypto",
		borderColor("color-mix(in srgb, #f59e0b 45%, var(--border))"),
		color("color-mix(in srgb, #f59e0b 70%, var(--text))"),
	)
	rule(".inv-meta",
		fontSize("var(--font-size-sm)"),
	)
	rule(".inv-weight",
		display("flex"),
		alignItems("center"),
		gap("var(--space-2)"),
	)
	rule(".inv-weight-track",
		position("relative"),
		flex("1 1 auto"),
		height("6px"),
		borderRadius("var(--radius-pill)"),
		overflow("hidden"),
		background("var(--bg-elev)"),
		border("var(--border-hairline)"),
		maxWidth("220px"),
	)
	rule(".inv-weight-fill",
		height("100%"),
		borderRadius("var(--radius-pill)"),
		background("linear-gradient(90deg, color-mix(in srgb, var(--accent) 65%, #000), var(--accent))"),
	)
	rule(".inv-weight-label",
		fontSize("var(--font-size-xs)"),
		fontVariantNumeric("tabular-nums"),
	)
	rule(".inv-side",
		display("flex"),
		flexDirection("column"),
		alignItems("flex-end"),
		gap("var(--space-1)"),
		prop("flex", "0 0 auto"),
	)
	rule(".inv-value",
		fontSize("var(--font-size-xl)"),
		fontWeight("var(--font-weight-semibold)"),
		fontVariantNumeric("tabular-nums"),
	)
	rule(".inv-gain",
		fontSize("var(--font-size-md)"),
		fontVariantNumeric("tabular-nums"),
	)
	rule(".inv-gain-pct",
		fontSize("var(--font-size-xs)"),
	)
	// Allocation columns.
	rule(".inv-alloc-cols",
		display("grid"),
		gridTemplateColumns("repeat(auto-fit, minmax(240px, 1fr))"),
		gap("var(--space-4)"),
	)
	rule(".inv-alloc-title",
		fontSize("var(--font-size-xs)"),
		prop("text-transform", "uppercase"),
		prop("letter-spacing", "0.06em"),
		marginBottom("var(--space-2)"),
	)
	rule(".inv-alloc-list",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-2)"),
	)
	rule(".inv-alloc-head",
		display("flex"),
		justifyContent("space-between"),
		gap("var(--space-2)"),
		fontSize("var(--font-size-sm)"),
		marginBottom("var(--space-1)"),
	)
	rule(".inv-alloc-label",
		fontWeight("var(--font-weight-semibold)"),
	)
	rule(".inv-alloc-val",
		fontVariantNumeric("tabular-nums"),
	)
	rule(".inv-alloc-track",
		height("8px"),
		borderRadius("var(--radius-pill)"),
		overflow("hidden"),
		background("var(--bg-elev)"),
		border("var(--border-hairline)"),
	)
	rule(".inv-alloc-fill",
		height("100%"),
		borderRadius("var(--radius-pill)"),
		background("linear-gradient(90deg, color-mix(in srgb, var(--accent) 60%, #000), var(--accent))"),
	)
	rule(".inv-add",
		marginBottom("var(--space-3)"),
	)
	// Growth chart: a header with the current value + a toned delta, a segmented window
	// toggle on the right, and the area chart below.
	rule(".inv-growth",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-3)"),
	)
	rule(".inv-growth-head",
		display("flex"),
		alignItems("flex-end"),
		justifyContent("space-between"),
		flexWrap("wrap"),
		gap("var(--space-3)"),
	)
	rule(".inv-growth-vals",
		display("flex"),
		alignItems("baseline"),
		flexWrap("wrap"),
		gap("var(--space-3)"),
	)
	rule(".inv-growth-now",
		fontSize("var(--font-size-2xl)"),
		fontWeight("var(--font-weight-semibold)"),
		fontVariantNumeric("tabular-nums"),
	)
	rule(".inv-growth-delta",
		fontSize("var(--font-size-md)"),
		fontWeight("var(--font-weight-semibold)"),
		fontVariantNumeric("tabular-nums"),
	)
	// Pools bar: chips for each custom group, each showing its value + variable name.
	rule(".inv-pools-bar",
		display("flex"),
		alignItems("center"),
		flexWrap("wrap"),
		gap("var(--space-2)"),
		marginBottom("var(--space-4)"),
		paddingBottom("var(--space-4)"),
		borderBottom("var(--border-hairline)"),
	)
	rule(".inv-pools-bar-label",
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		prop("text-transform", "uppercase"),
		prop("letter-spacing", "0.07em"),
		prop("margin-right", "var(--space-1)"),
	)
	rule(".inv-pool-chip",
		display("inline-flex"),
		alignItems("center"),
		gap("var(--space-2)"),
		padding("var(--space-1) var(--space-2) var(--space-1) var(--space-3)"),
		borderRadius("var(--radius-pill)"),
		border("1px solid color-mix(in srgb, var(--accent) 35%, var(--border))"),
		background("color-mix(in srgb, var(--accent) 8%, transparent)"),
	)
	rule(".inv-pool-chip-main",
		display("inline-flex"),
		alignItems("baseline"),
		gap("var(--space-2)"),
	)
	rule(".inv-pool-chip-name",
		fontWeight("var(--font-weight-semibold)"),
		fontSize("var(--font-size-md)"),
	)
	rule(".inv-pool-chip-val",
		fontSize("var(--font-size-xs)"),
		fontVariantNumeric("tabular-nums"),
	)
	rule(".inv-pool-var",
		fontFamily("var(--font-mono)"),
		fontSize("var(--font-size-xs)"),
		padding("var(--space-1) var(--space-2)"),
		borderRadius("var(--radius-md)"),
		color("color-mix(in srgb, var(--accent) 55%, var(--text))"),
		background("color-mix(in srgb, var(--accent) 14%, transparent)"),
	)
	// Per-account card header: title row + a pool selector beneath it.
	rule(".inv-acct-head",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-1)"),
	)
	rule(".inv-acct-view",
		prop("margin-left", "auto"),
	)
	// A custom-chart (pool) card is accent-outlined and carries a small "Chart" tag so it
	// reads as an aggregate distinct from the single-account cards beside it.
	rule(".inv-chart-card .inv-pool-card",
		borderColor("color-mix(in srgb, var(--accent) 45%, var(--border))"),
		background("color-mix(in srgb, var(--accent) 6%, var(--bg-elev))"),
	)
	rule(".inv-chart-tag",
		display("inline-flex"),
		alignItems("center"),
		padding("var(--space-1) var(--space-2)"),
		borderRadius("var(--radius-pill)"),
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		prop("text-transform", "uppercase"),
		prop("letter-spacing", "0.06em"),
		background("var(--accent)"),
		color("var(--bg)"),
	)
	rule(".inv-acct-head .field.inv-acct-pool, .inv-acct-head select",
		prop("align-self", "flex-start"),
		width("auto"),
		minWidth("8rem"),
		fontSize("var(--font-size-xs)"),
		padding("var(--space-1) var(--space-2)"),
		background("var(--bg-elev)"),
		border("var(--border-hairline)"),
		borderRadius("var(--radius-lg)"),
	)
	rule(".inv-pool-grid",
		display("grid"),
		gridTemplateColumns("repeat(auto-fill, minmax(320px, 1fr))"),
		gap("var(--space-3)"),
	)
	rule(".inv-pool-card",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-2)"),
		padding("var(--space-4) var(--space-4)"),
		border("var(--border-hairline)"),
		borderRadius("var(--radius-lg)"),
		background("color-mix(in srgb, var(--bg-elev) 45%, transparent)"),
		transition("border-color var(--motion-fast) var(--ease-standard)"),
	)
	rule(".inv-pool-card:hover",
		borderColor("color-mix(in srgb, var(--accent) 30%, var(--border))"),
	)
	rule(".inv-pool-card-head",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-1)"),
	)
	rule(".inv-pool-title-row",
		display("flex"),
		alignItems("center"),
		gap("var(--space-2)"),
	)
	rule(".inv-pool-name",
		fontWeight("var(--font-weight-semibold)"),
		fontSize("var(--font-size-lg)"),
		overflow("hidden"),
		textOverflow("ellipsis"),
		whiteSpace("nowrap"),
	)
	rule(".inv-pool-count",
		fontSize("var(--font-size-xs)"),
	)
	rule(".inv-pool-actions",
		display("inline-flex"),
		gap("var(--space-1)"),
		prop("margin-left", "auto"),
	)
	rule(".inv-pool-figs",
		display("flex"),
		alignItems("baseline"),
		flexWrap("wrap"),
		gap("var(--space-2)"),
	)
	rule(".inv-pool-val",
		fontSize("var(--font-size-xl)"),
		fontWeight("var(--font-weight-semibold)"),
		fontVariantNumeric("tabular-nums"),
	)
	rule(".inv-pool-delta",
		fontSize("var(--font-size-sm)"),
		fontWeight("var(--font-weight-semibold)"),
		fontVariantNumeric("tabular-nums"),
	)
	// Create/edit-pool modal: a name field + a checkable list of accounts to include.
	rule(".inv-pool-modal-form",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-3)"),
	)
	rule(".pool-acct-list-label",
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		prop("text-transform", "uppercase"),
		prop("letter-spacing", "0.06em"),
		marginTop("var(--space-1)"),
	)
	rule(".pool-acct-list",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-1)"),
		maxHeight("15rem"),
		overflowY("auto"),
	)
	rule(".pool-acct-toggle",
		display("flex"),
		alignItems("center"),
		gap("var(--space-3)"),
		width("100%"),
		padding("var(--space-2) var(--space-3)"),
		borderRadius("var(--radius-lg)"),
		border("var(--border-hairline)"),
		background("transparent"),
		color("var(--text)"),
		cursor("pointer"),
		prop("text-align", "left"),
		transition("border-color var(--motion-fast) var(--ease-standard), background var(--motion-fast) var(--ease-standard)"),
	)
	rule(".pool-acct-toggle:hover",
		borderColor("color-mix(in srgb, var(--accent) 30%, var(--border))"),
	)
	rule(".pool-acct-toggle.is-checked",
		borderColor("color-mix(in srgb, var(--accent) 50%, var(--border))"),
		background("color-mix(in srgb, var(--accent) 9%, transparent)"),
	)
	rule(".pool-acct-check",
		display("inline-flex"),
		alignItems("center"),
		justifyContent("center"),
		prop("flex", "0 0 auto"),
		width("1.3rem"),
		height("1.3rem"),
		borderRadius("var(--radius-md)"),
		border("var(--border-hairline)"),
		color("var(--bg)"),
	)
	rule(".pool-acct-toggle.is-checked .pool-acct-check",
		background("var(--accent)"),
		borderColor("var(--accent)"),
	)
	rule(".pool-acct-name",
		flex("1 1 auto"),
		minWidth("0"),
		fontWeight("var(--font-weight-semibold)"),
		fontSize("var(--font-size-md)"),
		overflow("hidden"),
		textOverflow("ellipsis"),
		whiteSpace("nowrap"),
	)
	rule(".pool-acct-toggle:focus-visible",
		prop("outline", "2px solid var(--accent)"),
		prop("outline-offset", "1px"),
	)
	// ---- /allocate: widgetized "put money to work" surface ----
	// ---- /planning: widgetized runway + forecast + afford + scenarios surface ----
	rule(".bento.bento-planning",
		prop("grid-template-rows", "auto"),
		prop("grid-auto-rows", "auto"),
	)
	rule(".bento.bento-planning > .w",
		prop("height", "auto"),
		prop("min-height", "0"),
		prop("overflow", "visible"),
	)
	// The planning tiles reuse the debt section chrome + stat grid; give the lead figures a
	// touch more presence and keep the forms tidy on the wide bento column.
	rule(".bento-planning .stat-grid",
		prop("display", "grid"),
		prop("grid-template-columns", "repeat(auto-fit, minmax(9rem, 1fr))"),
		prop("gap", "var(--space-4)"),
		prop("margin-bottom", "var(--space-2)"),
	)
	rule(".bento-planning .stat-value.is-hero",
		prop("font-size", "var(--font-size-hero)"),
		prop("line-height", "1.05"),
	)
	// The runway Safe-to-spend hero sits above the secondary stat grid; its bottom margin
	// matches the grid gutter so the vertical gap equals the gap between the cards.
	rule(".plan-runway-hero",
		prop("margin-bottom", "var(--space-4)"),
	)
	rule(".bento-planning .form-grid",
		prop("margin-top", "var(--space-3)"),
	)
	// A single control after results (e.g. the runway buffer / forecast trim) shouldn't claim
	// the full grid width like the multi-input forms do — cap it so it reads as one field.
	rule(".plan-inline-field",
		prop("margin-top", "var(--space-3)"),
		prop("max-width", "14rem"),
	)
	rule(".plan-inline-field .field",
		prop("font-variant-numeric", "tabular-nums"),
	)
	// Saved what-if scenario cards.
	rule(".bento-planning .rows",
		prop("display", "flex"),
		prop("flex-direction", "column"),
		prop("gap", "var(--space-3)"),
	)
	rule(".plan-scenario",
		prop("display", "flex"),
		prop("flex-direction", "column"),
		prop("gap", "var(--space-2)"),
		prop("padding", "var(--space-4) var(--space-4)"),
		prop("border", "var(--border-hairline)"),
		prop("border-radius", "var(--radius-lg)"),
		prop("background", "color-mix(in srgb, var(--bg-elev) 48%, transparent)"),
		prop("transition", "border-color var(--motion-fast) var(--ease-standard)"),
	)
	rule(".plan-scenario:hover",
		prop("border-color", "color-mix(in srgb, var(--accent) 30%, var(--border))"),
	)
	rule(".plan-scenario-head",
		prop("display", "flex"),
		prop("align-items", "flex-start"),
		prop("justify-content", "space-between"),
		prop("gap", "var(--space-4)"),
	)
	rule(".plan-scenario-title",
		prop("display", "flex"),
		prop("flex-direction", "column"),
		prop("gap", "var(--space-1)"),
		prop("min-width", "0"),
		prop("flex", "1 1 auto"),
	)
	rule(".plan-scenario-name",
		prop("font-weight", "var(--font-weight-semibold)"),
		prop("font-size", "var(--font-size-lg)"),
		prop("overflow", "hidden"),
		prop("text-overflow", "ellipsis"),
		prop("white-space", "nowrap"),
	)
	rule(".plan-scenario-meta",
		prop("font-size", "var(--font-size-sm)"),
	)
	rule(".plan-scenario-figs",
		prop("display", "flex"),
		prop("flex-direction", "column"),
		prop("align-items", "flex-end"),
		prop("gap", "var(--space-1)"),
		prop("flex", "0 0 auto"),
	)
	rule(".plan-scenario-menu",
		prop("flex", "0 0 auto"),
		prop("margin-top", "calc(var(--space-1) * -1)"),
	)
	rule(".plan-scenario-end",
		prop("font-size", "var(--font-size-xl)"),
		prop("font-weight", "var(--font-weight-semibold)"),
		prop("font-variant-numeric", "tabular-nums"),
		prop("line-height", "1.05"),
	)
	rule(".plan-scenario-runway",
		prop("font-size", "var(--font-size-xs)"),
		prop("display", "inline-flex"),
		prop("align-items", "center"),
		prop("gap", "var(--space-1)"),
	)
	rule(".plan-scenario-runway.is-danger",
		prop("padding", "var(--space-1) var(--space-2)"),
		prop("border-radius", "var(--radius-pill)"),
		prop("background", "color-mix(in srgb, var(--danger) 14%, transparent)"),
	)
	// Constrain the projected sparkline so it reads as a compact card chart (the AreaChart is a
	// full-width component that otherwise renders 120px tall and swamps the row).
	rule(".plan-scenario-chart",
		prop("width", "100%"),
	)
	rule(".plan-scenario-chart svg",
		prop("height", "52px"),
	)
	rule(".bento.bento-allocate",
		prop("grid-template-rows", "auto"),
		prop("grid-auto-rows", "auto"),
	)
	rule(".bento.bento-allocate > .w",
		prop("height", "auto"),
		prop("min-height", "0"),
		prop("overflow", "visible"),
	)
	// Hero: the amount to put to work + the split figures.
	rule(".alloc-hero",
		prop("display", "flex"),
		prop("align-items", "flex-end"),
		prop("justify-content", "space-between"),
		prop("flex-wrap", "wrap"),
		prop("gap", "var(--space-5)"),
	)
	rule(".alloc-hero-main",
		prop("display", "flex"),
		prop("flex-direction", "column"),
		prop("gap", "var(--space-2)"),
		prop("min-width", "16rem"),
		prop("flex", "1 1 auto"),
	)
	rule(".alloc-hero-label",
		prop("font-size", "var(--font-size-xs)"),
		prop("text-transform", "uppercase"),
		prop("letter-spacing", "0.08em"),
	)
	// The amount field is the centrepiece: a serif figure with an accent underline, sized to sit
	// comfortably beside the figure chips (a short "0.00" placeholder — the label says the rest).
	rule(".alloc-amount-field",
		prop("display", "inline-flex"),
		prop("align-items", "baseline"),
		prop("gap", "var(--space-1)"),
		prop("border-bottom", "2px solid color-mix(in srgb, var(--accent) 50%, var(--border))"),
		prop("padding", "var(--space-1) var(--space-1) var(--space-1)"),
		prop("width", "min(100%, 15rem)"),
		prop("transition", "border-color var(--motion-base) var(--ease-standard)"),
	)
	rule(".alloc-amount-field:focus-within",
		prop("border-bottom-color", "var(--accent)"),
	)
	// Zero-state: the amount hasn't been set yet, so mute the big figure — an inert
	// bright "$0.00" otherwise reads as "there's nothing to allocate" when the income
	// nudge below is offering money to put to work.
	rule(".alloc-amount-field.is-zero .alloc-amount-affix",
		prop("color", "var(--text-faint)"),
	)
	rule(".alloc-amount-field.is-zero .alloc-amount-input",
		prop("color", "var(--text-faint)"),
	)
	rule(".alloc-amount-affix",
		prop("font-size", "var(--font-size-2xl)"),
		prop("font-weight", "var(--font-weight-semibold)"),
		prop("color", "var(--text-dim)"),
		prop("line-height", "1"),
		prop("flex", "0 0 auto"),
	)
	rule(".alloc-amount-input",
		prop("font-size", "var(--font-size-hero)"),
		prop("font-weight", "var(--font-weight-semibold)"),
		prop("line-height", "1.1"),
		prop("font-variant-numeric", "tabular-nums"),
		prop("width", "100%"),
		prop("min-width", "0"),
		prop("border", "0"),
		prop("outline", "none"),
		prop("background", "transparent"),
		prop("color", "var(--text)"),
		prop("padding", "0"),
	)
	rule(".alloc-amount-input::placeholder",
		prop("color", "var(--text-faint)"),
		prop("opacity", "1"),
	)
	rule(".alloc-income-nudge",
		prop("display", "flex"),
		prop("flex-direction", "column"),
		prop("gap", "var(--space-2)"),
		prop("margin-top", "var(--space-2)"),
		prop("padding", "var(--space-3) var(--space-4)"),
		prop("border-radius", "var(--radius-lg)"),
		prop("border", "1px solid color-mix(in srgb, var(--accent) 32%, var(--border))"),
		prop("background", "color-mix(in srgb, var(--accent) 8%, transparent)"),
	)
	rule(".alloc-kept",
		prop("margin", "var(--space-2) 0 0"),
		prop("font-size", "var(--font-size-sm)"),
	)
	// Ranked destination cards.
	rule(".alloc-plan-list",
		prop("display", "flex"),
		prop("flex-direction", "column"),
		prop("gap", "var(--space-3)"),
	)
	rule(".alloc-dest",
		prop("position", "relative"),
		prop("display", "flex"),
		prop("align-items", "center"),
		prop("gap", "var(--space-4)"),
		prop("padding", "var(--space-4) var(--space-4)"),
		prop("border", "var(--border-hairline)"),
		prop("border-radius", "var(--radius-lg)"),
		prop("background", "color-mix(in srgb, var(--bg-elev) 48%, transparent)"),
		prop("transition", "transform var(--motion-base) var(--ease-standard), border-color var(--motion-base) var(--ease-standard)"),
	)
	rule(".alloc-dest:hover",
		prop("border-color", "color-mix(in srgb, var(--accent) 34%, var(--border))"),
		prop("transform", "translateY(-1px)"),
	)
	// The #1 destination gets an accent focus treatment so the order reads at a glance.
	rule(".alloc-dest.is-first",
		prop("border-color", "color-mix(in srgb, var(--accent) 50%, var(--border))"),
		prop("background", "color-mix(in srgb, var(--accent) 7%, var(--bg-elev))"),
		prop("box-shadow", "0 0 26px -10px color-mix(in srgb, var(--accent) 45%, transparent)"),
	)
	rule(".alloc-dest-rank",
		prop("flex", "0 0 auto"),
		prop("display", "flex"),
		prop("align-items", "center"),
		prop("justify-content", "center"),
		prop("width", "2.1rem"),
		prop("height", "2.1rem"),
		prop("border-radius", "var(--radius-pill)"),
		prop("border", "var(--border-hairline)"),
		prop("font-size", "var(--font-size-xl)"),
		prop("font-weight", "var(--font-weight-semibold)"),
		prop("color", "var(--text-dim)"),
		prop("font-variant-numeric", "tabular-nums"),
	)
	rule(".alloc-dest.is-first .alloc-dest-rank",
		prop("background", "var(--accent)"),
		prop("border-color", "var(--accent)"),
		prop("color", "var(--bg)"),
	)
	rule(".alloc-dest-body",
		prop("flex", "1 1 auto"),
		prop("min-width", "0"),
		prop("display", "flex"),
		prop("flex-direction", "column"),
		prop("gap", "var(--space-2)"),
	)
	rule(".alloc-dest-head",
		prop("display", "flex"),
		prop("align-items", "baseline"),
		prop("justify-content", "space-between"),
		prop("gap", "var(--space-3)"),
	)
	rule(".alloc-dest-name",
		prop("font-weight", "var(--font-weight-semibold)"),
		prop("font-size", "var(--font-size-lg)"),
		prop("overflow", "hidden"),
		prop("text-overflow", "ellipsis"),
		prop("white-space", "nowrap"),
	)
	rule(".alloc-dest-figs",
		prop("display", "inline-flex"),
		prop("align-items", "baseline"),
		prop("gap", "var(--space-2)"),
		prop("flex", "0 0 auto"),
	)
	rule(".alloc-dest-amount",
		prop("font-size", "var(--font-size-xl)"),
		prop("font-weight", "var(--font-weight-semibold)"),
		prop("font-variant-numeric", "tabular-nums"),
		prop("color", "color-mix(in srgb, var(--accent) 55%, var(--text))"),
	)
	rule(".alloc-dest-score",
		prop("font-size", "var(--font-size-sm)"),
		prop("font-variant-numeric", "tabular-nums"),
	)
	rule(".alloc-dest-breakdown",
		prop("display", "flex"),
		prop("flex-wrap", "wrap"),
		prop("align-items", "center"),
		prop("gap", "var(--space-2)"),
	)
	rule(".alloc-dest-chip",
		prop("display", "inline-flex"),
		prop("align-items", "baseline"),
		prop("gap", "var(--space-1)"),
		prop("padding", "var(--space-1) var(--space-2)"),
		prop("border-radius", "var(--radius-pill)"),
		prop("border", "var(--border-hairline)"),
		prop("font-size", "var(--font-size-xs)"),
	)
	rule(".alloc-dest-chip-label",
		prop("text-transform", "uppercase"),
		prop("letter-spacing", "0.04em"),
		prop("font-size", "var(--font-size-xs)"),
	)
	rule(".alloc-dest-chip-val",
		prop("font-weight", "var(--font-weight-semibold)"),
		prop("font-variant-numeric", "tabular-nums"),
	)
	rule(".alloc-dest-tag",
		prop("display", "inline-flex"),
		prop("align-items", "center"),
		prop("padding", "var(--space-1) var(--space-2)"),
		prop("border-radius", "var(--radius-pill)"),
		prop("font-size", "var(--font-size-xs)"),
		prop("font-weight", "var(--font-weight-semibold)"),
		prop("text-transform", "uppercase"),
		prop("letter-spacing", "0.05em"),
		prop("color", "color-mix(in srgb, var(--accent) 60%, var(--text))"),
		prop("background", "color-mix(in srgb, var(--accent) 12%, transparent)"),
	)
	rule(".alloc-dest-menu",
		prop("margin-left", "auto"),
		prop("flex", "0 0 auto"),
	)
	// Excluded / restore.
	rule(".alloc-excluded",
		prop("margin-top", "var(--space-4)"),
		prop("display", "flex"),
		prop("flex-direction", "column"),
		prop("gap", "var(--space-2)"),
	)
	rule(".alloc-excluded-label",
		prop("font-size", "var(--font-size-xs)"),
		prop("font-weight", "var(--font-weight-semibold)"),
		prop("text-transform", "uppercase"),
		prop("letter-spacing", "0.07em"),
	)
	rule(".alloc-excluded-list",
		prop("display", "flex"),
		prop("flex-wrap", "wrap"),
		prop("gap", "var(--space-2)"),
	)
	rule(".alloc-excluded-chip",
		prop("display", "inline-flex"),
		prop("align-items", "center"),
		prop("gap", "var(--space-2)"),
		prop("padding", "var(--space-1) var(--space-2) var(--space-1) var(--space-3)"),
		prop("border-radius", "var(--radius-pill)"),
		prop("border", "var(--border-hairline)"),
		prop("background", "var(--bg-elev)"),
		prop("font-size", "var(--font-size-sm)"),
	)
	rule(".alloc-hidden-note, .alloc-apply-hint",
		prop("margin-top", "var(--space-3)"),
		prop("font-size", "var(--font-size-sm)"),
	)
	// Advanced weight tuning.
	rule(".alloc-weights",
		prop("margin-top", "var(--space-3)"),
		prop("display", "flex"),
		prop("flex-direction", "column"),
		prop("gap", "var(--space-2)"),
		prop("padding-top", "var(--space-3)"),
		prop("border-top", "var(--border-hairline)"),
	)
	rule(".alloc-weights-label",
		prop("font-size", "var(--font-size-xs)"),
		prop("font-weight", "var(--font-weight-semibold)"),
		prop("text-transform", "uppercase"),
		prop("letter-spacing", "0.06em"),
	)
	rule(".alloc-weights-grid",
		prop("grid-template-columns", "repeat(auto-fit, minmax(6rem, 1fr))"),
	)
	rule(".alloc-save-profile",
		prop("display", "flex"),
		prop("align-items", "center"),
		prop("flex-wrap", "wrap"),
		prop("gap", "var(--space-2)"),
		prop("margin-top", "var(--space-1)"),
	)
	// Why / AI.
	rule(".alloc-algo",
		prop("margin", "0 0 var(--space-3)"),
		prop("font-size", "var(--font-size-lg)"),
	)
	rule(".alloc-ai",
		prop("display", "flex"),
		prop("flex-direction", "column"),
		prop("gap", "var(--space-2)"),
	)
	rule(".alloc-ai-result",
		prop("margin", "0"),
		prop("padding", "var(--space-3) var(--space-4)"),
		prop("border-radius", "var(--radius-lg)"),
		prop("border", "1px solid color-mix(in srgb, var(--accent) 28%, var(--border))"),
		prop("background", "color-mix(in srgb, var(--accent) 6%, transparent)"),
		prop("line-height", "1.55"),
	)
	// Apply / confirm.
	rule(".alloc-confirm",
		prop("display", "flex"),
		prop("flex-direction", "column"),
		prop("gap", "var(--space-2)"),
	)
	rule(".alloc-confirm-rows",
		prop("display", "flex"),
		prop("flex-direction", "column"),
		prop("gap", "var(--space-1)"),
		prop("padding", "var(--space-3) var(--space-3)"),
		prop("border-radius", "var(--radius-lg)"),
		prop("background", "color-mix(in srgb, var(--bg-elev) 45%, transparent)"),
		prop("border", "var(--border-hairline)"),
	)
	// Strategy summary chips (read-only; the modal edits them).
	rule(".alloc-strategy-chips",
		prop("display", "flex"),
		prop("flex-wrap", "wrap"),
		prop("gap", "var(--space-2)"),
		prop("margin", "var(--space-1) 0 var(--space-3)"),
	)
	rule(".alloc-strategy-chip",
		prop("display", "inline-flex"),
		prop("align-items", "baseline"),
		prop("gap", "var(--space-2)"),
		prop("padding", "var(--space-2) var(--space-3)"),
		prop("border-radius", "var(--radius-pill)"),
		prop("border", "var(--border-hairline)"),
		prop("background", "color-mix(in srgb, var(--bg-elev) 45%, transparent)"),
	)
	rule(".alloc-strategy-chip-label",
		prop("font-size", "var(--font-size-xs)"),
		prop("text-transform", "uppercase"),
		prop("letter-spacing", "0.05em"),
	)
	rule(".alloc-strategy-chip-val",
		prop("font-weight", "var(--font-weight-semibold)"),
		prop("font-size", "var(--font-size-md)"),
		prop("font-variant-numeric", "tabular-nums"),
	)
	// Strategy flip-modal body.
	rule(".alloc-profile-form",
		prop("display", "flex"),
		prop("flex-direction", "column"),
		prop("gap", "var(--space-3)"),
	)
	// Summary hero: the total owed in the display serif beside the engine ratio chips.
	rule(".debt-hero",
		display("flex"),
		alignItems("flex-end"),
		justifyContent("space-between"),
		flexWrap("wrap"),
		gap("var(--space-4)"),
	)
	rule(".debt-hero-main",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-1)"),
	)
	rule(".debt-hero-label",
		fontSize("var(--font-size-xs)"),
		prop("text-transform", "uppercase"),
		prop("letter-spacing", "0.08em"),
	)
	rule(".debt-hero-value",
		fontSize("var(--font-size-hero)"),
		fontWeight("var(--font-weight-semibold)"),
		prop("line-height", "1.05"),
		fontVariantNumeric("tabular-nums"),
	)
	rule(".debt-hero-value.neg",
		color("color-mix(in srgb, var(--danger) 78%, var(--text))"),
	)
	rule(".debt-hero-sub",
		fontSize("var(--font-size-lg)"),
		color("var(--text-dim)"),
		prop("margin-top", "var(--space-1)"),
	)
	// Engine ratio chips.
	rule(".debt-chips",
		display("flex"),
		flexWrap("wrap"),
		gap("var(--space-2)"),
	)
	rule(".debt-stat",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-1)"),
		minWidth("104px"),
		padding("var(--space-2) var(--space-3)"),
		border("var(--border-hairline)"),
		borderRadius("var(--radius-lg)"),
		background("color-mix(in srgb, var(--bg-elev) 48%, transparent)"),
	)
	rule(".debt-stat-label",
		fontSize("var(--font-size-xs)"),
		prop("text-transform", "uppercase"),
		prop("letter-spacing", "0.06em"),
	)
	rule(".debt-stat-value",
		fontSize("var(--font-size-xl)"),
		fontWeight("var(--font-weight-semibold)"),
		fontVariantNumeric("tabular-nums"),
	)
	// Band tinting — shared by summary stats and debt cards. Good = seagreen accent,
	// warn = amber, high = danger. The thresholds live in DebtConfig, not here.
	rule(".debt-stat.debt-band-warn",
		borderColor("color-mix(in srgb, #f59e0b 55%, var(--border))"),
	)
	rule(".debt-stat.debt-band-high",
		borderColor("color-mix(in srgb, var(--danger) 60%, var(--border))"),
		background("color-mix(in srgb, var(--danger) 10%, var(--bg-elev))"),
	)
	// The payoff ladder: full-width rows stacked in payoff order (a real ladder), so the
	// sequence reads top-to-bottom.
	rule(".debt-list",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-3)"),
	)
	rule(".debt-card",
		position("relative"),
		display("flex"),
		alignItems("center"),
		width("100%"),
		gap("var(--space-4)"),
		padding("var(--space-4) var(--space-5) var(--space-4) var(--space-5)"),
		border("var(--border-hairline)"),
		borderRadius("var(--radius-lg)"),
		background("color-mix(in srgb, var(--bg-elev) 48%, transparent)"),
		transition("transform var(--motion-base) var(--ease-standard), border-color var(--motion-base) var(--ease-standard), background var(--motion-base) var(--ease-standard)"),
	)
	rule(".debt-card:hover",
		borderColor("color-mix(in srgb, var(--accent) 34%, var(--border))"),
		background("color-mix(in srgb, var(--bg-elev) 85%, transparent)"),
		transform("translateY(-1px)"),
	)
	rule(".debt-card.is-excluded",
		prop("opacity", "0.62"),
		prop("border-style", "dashed"),
	)
	// The APR/utilization-banded left rail — the at-a-glance "how hot is this debt" cue.
	rule(".debt-rail",
		position("absolute"),
		left("0"),
		top("0"),
		bottom("0"),
		width("5px"),
		prop("border-top-left-radius", "var(--radius-lg)"),
		prop("border-bottom-left-radius", "var(--radius-lg)"),
		background("var(--accent)"),
	)
	rule(".debt-card.debt-band-warn .debt-rail",
		background("#f59e0b"),
	)
	rule(".debt-card.debt-band-high .debt-rail",
		background("var(--danger)"),
	)
	// Payoff-rank medallion — the ladder position, emphasized: a large serif numeral so the
	// order (1, 2, 3 …) is the first thing you read down the ladder.
	rule(".debt-rank",
		prop("flex", "0 0 auto"),
		display("flex"),
		alignItems("center"),
		justifyContent("center"),
		width("2.7rem"),
		height("2.7rem"),
		borderRadius("var(--radius-pill)"),
		border("1px solid color-mix(in srgb, var(--accent) 30%, var(--border))"),
		background("var(--bg)"),
		fontFamily("var(--font-serif)"),
		fontWeight("var(--font-weight-semibold)"),
		fontSize("var(--font-size-xl)"),
		fontVariantNumeric("tabular-nums"),
		color("var(--text)"),
	)
	rule(".debt-card.debt-band-high .debt-rank",
		borderColor("color-mix(in srgb, var(--danger) 55%, var(--border))"),
		color("color-mix(in srgb, var(--danger) 78%, var(--text))"),
	)
	rule(".debt-card.is-excluded .debt-rank",
		borderColor("var(--border)"),
		color("var(--text-dim)"),
	)
	// Focus treatment for the #1 debt — the one to attack first.
	rule(".debt-card.is-focus",
		borderColor("color-mix(in srgb, var(--accent) 55%, var(--border))"),
		background("color-mix(in srgb, var(--accent) 9%, var(--bg-elev))"),
	)
	rule(".debt-card.is-focus .debt-rank",
		background("var(--accent)"),
		borderColor("var(--accent)"),
		color("var(--bg)"),
		fontWeight("var(--font-weight-semibold)"),
	)
	rule(".debt-focus-tag",
		display("inline-flex"),
		alignItems("center"),
		padding("var(--space-1) var(--space-2)"),
		borderRadius("var(--radius-pill)"),
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		prop("text-transform", "uppercase"),
		prop("letter-spacing", "0.06em"),
		background("var(--accent)"),
		color("var(--bg)"),
	)
	rule(".debt-body",
		flex("1 1 auto"),
		minWidth("0"),
		display("flex"),
		flexDirection("column"),
		gap("var(--space-1)"),
	)
	rule(".debt-head",
		display("flex"),
		alignItems("center"),
		flexWrap("wrap"),
		gap("var(--space-2)"),
	)
	rule(".debt-name",
		fontWeight("var(--font-weight-semibold)"),
		fontSize("var(--font-size-lg)"),
		overflow("hidden"),
		textOverflow("ellipsis"),
		whiteSpace("nowrap"),
		prop("max-width", "100%"),
	)
	rule(".debt-chip",
		display("inline-flex"),
		alignItems("center"),
		padding("var(--space-1) var(--space-2)"),
		borderRadius("var(--radius-pill)"),
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		border("var(--border-hairline)"),
		color("var(--text-dim)"),
	)
	rule(".debt-chip.debt-apr",
		borderColor("color-mix(in srgb, var(--accent) 40%, var(--border))"),
		color("color-mix(in srgb, var(--accent) 55%, var(--text))"),
	)
	// Utilization meter.
	rule(".debt-util",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-1)"),
	)
	rule(".debt-util-track",
		position("relative"),
		height("8px"),
		borderRadius("var(--radius-pill)"),
		overflow("hidden"),
		background("var(--bg-elev)"),
		border("var(--border-hairline)"),
	)
	rule(".debt-util-fill",
		height("100%"),
		borderRadius("var(--radius-pill)"),
		background("var(--accent)"),
		transition("width var(--motion-slow) var(--ease-standard)"),
	)
	rule(".debt-util-fill.debt-util-warn",
		background("#f59e0b"),
	)
	rule(".debt-util-fill.debt-util-high",
		background("var(--danger)"),
	)
	rule(".debt-util-label",
		fontSize("var(--font-size-xs)"),
		fontVariantNumeric("tabular-nums"),
	)
	rule(".debt-meta",
		fontSize("var(--font-size-xs)"),
	)
	rule(".debt-side",
		display("flex"),
		flexDirection("column"),
		alignItems("flex-end"),
		gap("var(--space-2)"),
		prop("flex", "0 0 auto"),
	)
	rule(".debt-owed",
		fontSize("var(--font-size-xl)"),
		fontWeight("var(--font-weight-semibold)"),
		fontVariantNumeric("tabular-nums"),
		color("color-mix(in srgb, var(--danger) 72%, var(--text))"),
	)
	rule(".debt-actions",
		display("flex"),
		flexWrap("wrap"),
		justifyContent("flex-end"),
		gap("var(--space-2)"),
	)
	// Cohesion pass — lift the reused strategy / credit / loans / payoff-calculator panels
	// into the debt page's visual language. Scoped to .bento-debt. The debt tiles drop the
	// redundant EntityListSection frame (see debtSection) so the only .card left is a
	// panel's own grouping card (the credit hero ring, the per-card breakdown, …); style
	// those as soft grouping cards — elevated surface, hairline border, no heavy shadow.
	rule(".bento-debt .card",
		background("color-mix(in srgb, var(--bg-elev) 40%, transparent)"),
		border("var(--border-hairline)"),
		borderRadius("var(--radius-lg)"),
		padding("var(--space-4) var(--space-4)"),
		marginBottom("0"),
		prop("box-shadow", "none"),
	)
	rule(".bento-debt .card:hover",
		transform("none"),
		prop("box-shadow", "none"),
	)
	// A debt tile's section title (serif) + a comfortable gap above the body.
	rule(".debt-section-title",
		fontFamily("var(--font-serif)"),
		fontWeight("var(--font-weight-semibold)"),
		fontSize("var(--font-size-lg)"),
		letterSpacing("-0.01em"),
		marginBottom("var(--space-1)"),
	)
	// Section header: the serif title on the left, the owning-page link on the right.
	rule(".debt-section-head",
		display("flex"),
		alignItems("center"),
		justifyContent("space-between"),
		flexWrap("wrap"),
		gap("var(--space-2) var(--space-4)"),
	)
	// Owning-page link — a quiet "manage this on its source page" anchor.
	rule(".debt-owner-link",
		display("inline-flex"),
		alignItems("center"),
		gap("var(--space-1)"),
		fontSize("var(--font-size-sm)"),
		fontWeight("var(--font-weight-semibold)"),
		color("var(--text-dim)"),
		prop("text-decoration", "none"),
		prop("white-space", "nowrap"),
		transition("color var(--motion-fast) var(--ease-standard)"),
	)
	rule(".debt-owner-link:hover",
		color("color-mix(in srgb, var(--accent) 55%, var(--text))"),
	)
	rule(".debt-hero-main .debt-owner-link",
		prop("margin-top", "var(--space-2)"),
	)
	rule(".debt-owner-link svg",
		transition("transform var(--motion-fast) var(--ease-standard)"),
	)
	rule(".debt-owner-link:hover svg",
		transform("translateX(2px)"),
	)
	rule(".debt-section > * + *",
		prop("margin-top", "var(--space-3)"),
	)

	// ---- A little life: depth, accent moments, and orchestrated motion (design pass) ----
	// Signature detail — a seagreen tick before every section title, tying the page together.
	rule(".debt-section-title, .bento-debt .card-title",
		prop("border-left", "3px solid var(--accent)"),
		prop("padding-left", "var(--space-3)"),
	)
	// Hero: a soft glow under the total-owed figure gives the number presence + atmosphere.
	rule(".debt-hero-value.neg",
		prop("text-shadow", "0 0 34px color-mix(in srgb, var(--danger) 30%, transparent)"),
	)
	// Ratio chips: a faint top-lit gradient for depth + a lift on hover so they feel alive.
	rule(".debt-stat",
		prop("background", "linear-gradient(180deg, color-mix(in srgb, var(--bg-elev) 60%, transparent), color-mix(in srgb, var(--bg-elev) 35%, transparent))"),
		transition("transform var(--motion-fast) var(--ease-standard), border-color var(--motion-fast) var(--ease-standard)"),
	)
	rule(".debt-stat:hover",
		transform("translateY(-2px)"),
		borderColor("color-mix(in srgb, var(--accent) 35%, var(--border))"),
	)
	// Utilization meters read as lit bars (gradient) rather than flat fills.
	rule(".debt-util-fill",
		prop("background", "linear-gradient(90deg, color-mix(in srgb, var(--accent) 65%, #000) 0%, var(--accent) 100%)"),
	)
	rule(".debt-util-fill.debt-util-warn",
		prop("background", "linear-gradient(90deg, color-mix(in srgb, #f59e0b 65%, #000) 0%, #f59e0b 100%)"),
	)
	rule(".debt-util-fill.debt-util-high",
		prop("background", "linear-gradient(90deg, color-mix(in srgb, var(--danger) 65%, #000) 0%, var(--danger) 100%)"),
	)
	// The APR/utilization rail fades along its length for a softer, more crafted edge.
	rule(".debt-rail",
		prop("background", "linear-gradient(180deg, var(--accent), color-mix(in srgb, var(--accent) 55%, transparent))"),
	)
	rule(".debt-card.debt-band-warn .debt-rail",
		prop("background", "linear-gradient(180deg, #f59e0b, color-mix(in srgb, #f59e0b 55%, transparent))"),
	)
	rule(".debt-card.debt-band-high .debt-rail",
		prop("background", "linear-gradient(180deg, var(--danger), color-mix(in srgb, var(--danger) 55%, transparent))"),
	)
	// Focus (the debt to pay first) + the recommended strategy get a soft accent glow.
	rule(".debt-card.is-focus",
		boxShadow("0 0 0 1px color-mix(in srgb, var(--accent) 25%, transparent), 0 10px 34px -14px color-mix(in srgb, var(--accent) 55%, transparent)"),
	)
	rule(".strat-card.is-winner",
		boxShadow("0 10px 34px -16px color-mix(in srgb, var(--accent) 55%, transparent)"),
	)
	rule(".debt-card.is-focus .debt-rank",
		boxShadow("0 0 16px -2px color-mix(in srgb, var(--accent) 65%, transparent)"),
	)
	// Strategy comparison cards lift on hover.
	rule(".strat-card",
		transition("transform var(--motion-base) var(--ease-standard), border-color var(--motion-base) var(--ease-standard), box-shadow var(--motion-base) var(--ease-standard)"),
	)
	rule(".strat-card:hover",
		transform("translateY(-2px)"),
	)
	// A gentle pulse ring on the "Pay first" / "Recommended" badges draws the eye to the
	// single most important call to action without shouting.
	keyframes("debt-badge-pulse",
		at("0%", boxShadow("0 0 0 0 color-mix(in srgb, var(--accent) 55%, transparent)")),
		at("70%", boxShadow("0 0 0 6px color-mix(in srgb, var(--accent) 0%, transparent)")),
		at("100%", boxShadow("0 0 0 0 color-mix(in srgb, var(--accent) 0%, transparent)")),
	)
	rule(".debt-focus-tag, .strat-badge",
		animation("debt-badge-pulse 2.6s ease-out infinite"),
	)
	// Cards reveal in a quick staggered cascade down the ladder on load.
	keyframes("debt-card-in",
		at("from", opacity("0"), transform("translateY(9px)")),
		at("to", opacity("1"), transform("none")),
	)
	// Spec §2 stagger caps: 20ms between siblings, 100ms total, ≤6 animated.
	rule(".debt-list .debt-card",
		animation("debt-card-in 0.42s var(--wonder-ease-out, cubic-bezier(0.16,1,0.3,1)) both"),
	)
	rule(".debt-list .debt-card:nth-child(2)", prop("animation-delay", "20ms"))
	rule(".debt-list .debt-card:nth-child(3)", prop("animation-delay", "40ms"))
	rule(".debt-list .debt-card:nth-child(4)", prop("animation-delay", "60ms"))
	rule(".debt-list .debt-card:nth-child(5)", prop("animation-delay", "80ms"))
	rule(".debt-list .debt-card:nth-child(n+6)", prop("animation-delay", "100ms"))
	// Respect users who prefer less motion: no cascade, no badge pulse.
	ruleMedia("(prefers-reduced-motion: reduce)", ".debt-list .debt-card",
		animation("none"),
	)
	ruleMedia("(prefers-reduced-motion: reduce)", ".debt-focus-tag, .strat-badge",
		animation("none"),
	)
	rule(".bento-debt .card-title, .bento-debt h2, .bento-debt h3",
		fontFamily("var(--font-serif)"),
		fontWeight("var(--font-weight-semibold)"),
		letterSpacing("-0.01em"),
	)
	rule(".bento-debt .muted, .bento-debt .budget-sub",
		prop("max-width", "72ch"),
		prop("line-height", "1.5"),
	)
	rule(".bento-debt .stat-grid",
		gap("var(--space-3)"),
		marginBottom("var(--space-3)"),
		gridTemplateColumns("repeat(auto-fit, minmax(150px, 1fr))"),
	)
	rule(".bento-debt .stat",
		background("color-mix(in srgb, var(--bg-elev) 48%, transparent)"),
		border("var(--border-hairline)"),
		borderRadius("var(--radius-lg)"),
		padding("var(--space-3) var(--space-4)"),
	)
	rule(".bento-debt .stat-value",
		fontFamily("var(--font-serif)"),
		fontSize("var(--font-size-2xl)"),
		fontVariantNumeric("tabular-nums"),
		prop("margin-top", "var(--space-1)"),
	)
	// Inputs: keep single-field forms from stretching edge-to-edge; give fields the elevated
	// surface treatment so they don't read as bare boxes.
	rule(".bento-debt .form-grid",
		gridTemplateColumns("repeat(auto-fit, minmax(180px, 280px))"),
		justifyContent("start"),
		gap("var(--space-3)"),
	)
	rule(".bento-debt .field",
		background("var(--bg-elev)"),
		border("var(--border-hairline)"),
		borderRadius("var(--radius-lg)"),
	)
	rule(".bento-debt .field:focus",
		borderColor("var(--accent)"),
		prop("outline", "none"),
	)
	// Progress / burn-down bars match the utilization meter.
	rule(".bento-debt .bar",
		height("10px"),
		borderRadius("var(--radius-pill)"),
		overflow("hidden"),
		background("var(--bg-elev)"),
		border("var(--border-hairline)"),
	)
	rule(".bento-debt .bar-fill",
		background("var(--accent)"),
		borderRadius("var(--radius-pill)"),
	)
	// Tables: quiet uppercase header, tabular figures, hairline rows.
	rule(".bento-debt .t-body th",
		fontSize("var(--font-size-xs)"),
		prop("text-transform", "uppercase"),
		prop("letter-spacing", "0.05em"),
		color("var(--text-dim)"),
		fontWeight("var(--font-weight-semibold)"),
	)
	rule(".bento-debt .t-body td",
		fontVariantNumeric("tabular-nums"),
	)
	// Grouping cards inside a debt tile get vertical rhythm when stacked.
	rule(".bento-debt .card + .card",
		prop("margin-top", "var(--space-3)"),
	)
	// Credit-health demerits ("what's holding you back") + advice ("how to improve") lists:
	// scannable rows with a leading factor icon and a point-impact chip on the right.
	rule(".credit-list",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-2)"),
	)
	rule(".credit-item",
		display("flex"),
		alignItems("flex-start"),
		gap("var(--space-2)"),
	)
	rule(".credit-item-icon",
		display("inline-flex"),
		prop("flex", "0 0 auto"),
		marginTop("var(--space-1)"),
	)
	rule(".credit-item-icon.is-down",
		color("color-mix(in srgb, #f59e0b 70%, var(--text))"),
	)
	rule(".credit-item-icon.is-up",
		color("var(--accent)"),
	)
	rule(".credit-item-text",
		flex("1 1 auto"),
		minWidth("0"),
		fontSize("var(--font-size-md)"),
		prop("line-height", "1.45"),
	)
	rule(".credit-pts",
		prop("flex", "0 0 auto"),
		display("inline-flex"),
		alignItems("center"),
		padding("var(--space-1) var(--space-2)"),
		borderRadius("var(--radius-pill)"),
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		fontVariantNumeric("tabular-nums"),
		border("var(--border-hairline)"),
	)
	rule(".credit-pts-down",
		color("color-mix(in srgb, var(--danger) 78%, var(--text))"),
		borderColor("color-mix(in srgb, var(--danger) 40%, var(--border))"),
		background("color-mix(in srgb, var(--danger) 8%, transparent)"),
	)
	rule(".credit-pts-up",
		color("color-mix(in srgb, var(--accent) 55%, var(--text))"),
		borderColor("color-mix(in srgb, var(--accent) 40%, var(--border))"),
		background("color-mix(in srgb, var(--accent) 8%, transparent)"),
	)
	// Global "back to top" floating button — hidden until #main scrolls down, then fades in
	// at the bottom-right and smooth-scrolls to the top on click.
	rule(".cf-scrolltop",
		position("fixed"),
		prop("right", "1.25rem"),
		prop("bottom", "1.25rem"),
		prop("z-index", "var(--z-cell)"),
		display("flex"),
		alignItems("center"),
		justifyContent("center"),
		width("2.75rem"),
		height("2.75rem"),
		borderRadius("var(--radius-pill)"),
		border("1px solid color-mix(in srgb, var(--accent) 40%, var(--border))"),
		background("var(--bg-elev)"),
		color("var(--text)"),
		cursor("pointer"),
		prop("opacity", "0"),
		prop("pointer-events", "none"),
		transform("translateY(12px)"),
		boxShadow("0 8px 22px -8px rgba(0,0,0,0.6)"),
		transition("opacity var(--motion-base) var(--ease-standard), transform var(--motion-base) var(--ease-standard), background var(--motion-fast) var(--ease-standard), border-color var(--motion-fast) var(--ease-standard), color var(--motion-fast) var(--ease-standard)"),
	)
	rule(".cf-scrolltop.is-visible",
		prop("opacity", "1"),
		prop("pointer-events", "auto"),
		transform("translateY(0)"),
	)
	rule(".cf-scrolltop:hover",
		borderColor("var(--accent)"),
		background("color-mix(in srgb, var(--accent) 14%, var(--bg-elev))"),
		color("color-mix(in srgb, var(--accent) 55%, var(--text))"),
	)
	rule(".cf-scrolltop:focus-visible",
		prop("outline", "2px solid var(--accent)"),
		prop("outline-offset", "2px"),
	)
	// Section anchors leave room under the sticky topbar when a jump-nav link scrolls to
	// them (block:start would otherwise tuck the heading right against the top edge).
	rule("#sec-overview, #sec-ladder, #sec-strategy, #sec-credit, #sec-loans, #sec-calculator",
		prop("scroll-margin-top", "1.25rem"),
	)
	// Jump-nav: a row of quick section links in the toolbar so a user can skip to a widget.
	rule(".debt-jump",
		display("flex"),
		alignItems("center"),
		flexWrap("wrap"),
		gap("var(--space-2)"),
		marginBottom("var(--space-3)"),
		prop("padding-bottom", "var(--space-3)"),
		prop("border-bottom", "var(--border-hairline)"),
	)
	rule(".debt-jump-label",
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		prop("text-transform", "uppercase"),
		prop("letter-spacing", "0.07em"),
		color("var(--text-dim)"),
		prop("margin-right", "var(--space-1)"),
	)
	rule(".debt-jump-link",
		display("inline-flex"),
		alignItems("center"),
		padding("var(--space-1) var(--space-3)"),
		borderRadius("var(--radius-pill)"),
		border("var(--border-hairline)"),
		background("color-mix(in srgb, var(--bg-elev) 45%, transparent)"),
		color("var(--text)"),
		fontSize("var(--font-size-sm)"),
		fontWeight("var(--font-weight-semibold)"),
		cursor("pointer"),
		transition("background var(--motion-fast) var(--ease-standard), border-color var(--motion-fast) var(--ease-standard), color var(--motion-fast) var(--ease-standard)"),
	)
	rule(".debt-jump-link:hover",
		borderColor("color-mix(in srgb, var(--accent) 45%, var(--border))"),
		background("color-mix(in srgb, var(--accent) 12%, var(--bg-elev))"),
		color("color-mix(in srgb, var(--accent) 45%, var(--text))"),
	)
	rule(".debt-jump-link:focus-visible",
		prop("outline", "2px solid var(--accent)"),
		prop("outline-offset", "2px"),
	)
	// Strategy panel: the extra-payment control row (input + one-tap suggestion).
	rule(".strat-extra",
		display("flex"),
		alignItems("flex-end"),
		flexWrap("wrap"),
		gap("var(--space-3)"),
		marginBottom("var(--space-4)"),
	)
	rule(".strat-extra .field",
		width("14rem"),
		background("var(--bg-elev)"),
		border("var(--border-hairline)"),
		borderRadius("var(--radius-lg)"),
	)
	// Snowball vs avalanche — a clear two-up decision with the winner badged.
	rule(".strat-compare",
		display("grid"),
		gridTemplateColumns("repeat(auto-fit, minmax(220px, 1fr))"),
		gap("var(--space-3)"),
	)
	rule(".strat-card",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-2)"),
		padding("var(--space-4) var(--space-4)"),
		border("var(--border-hairline)"),
		borderRadius("var(--radius-lg)"),
		background("color-mix(in srgb, var(--bg-elev) 45%, transparent)"),
	)
	rule(".strat-card.is-winner",
		borderColor("color-mix(in srgb, var(--accent) 55%, var(--border))"),
		background("color-mix(in srgb, var(--accent) 9%, var(--bg-elev))"),
	)
	rule(".strat-card-head",
		display("flex"),
		alignItems("center"),
		justifyContent("space-between"),
		gap("var(--space-2)"),
	)
	rule(".strat-card-name",
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		prop("text-transform", "uppercase"),
		prop("letter-spacing", "0.07em"),
		color("var(--text-dim)"),
	)
	rule(".strat-badge",
		display("inline-flex"),
		alignItems("center"),
		padding("var(--space-1) var(--space-2)"),
		borderRadius("var(--radius-pill)"),
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		prop("text-transform", "uppercase"),
		prop("letter-spacing", "0.06em"),
		background("var(--accent)"),
		color("var(--bg)"),
	)
	rule(".strat-card-months",
		fontSize("var(--font-size-2xl)"),
		fontWeight("var(--font-weight-semibold)"),
		prop("line-height", "1.1"),
		fontVariantNumeric("tabular-nums"),
	)
	rule(".strat-card-stats",
		display("flex"),
		flexWrap("wrap"),
		gap("var(--space-1) var(--space-5)"),
		prop("margin-top", "var(--space-1)"),
	)
	rule(".strat-card-stat",
		display("flex"),
		flexDirection("column"),
	)
	rule(".strat-card-stat-label",
		fontSize("var(--font-size-xs)"),
		prop("text-transform", "uppercase"),
		prop("letter-spacing", "0.05em"),
	)
	rule(".strat-card-stat-value",
		fontSize("var(--font-size-lg)"),
		fontWeight("var(--font-weight-semibold)"),
		fontVariantNumeric("tabular-nums"),
	)
	// Payoff order — a readable sequence line, not buried in prose.
	rule(".strat-order",
		prop("margin-top", "var(--space-2)"),
	)
	rule(".strat-order-label",
		fontSize("var(--font-size-xs)"),
		prop("text-transform", "uppercase"),
		prop("letter-spacing", "0.06em"),
	)
	rule(".strat-order-seq",
		prop("margin", "var(--space-1) 0 0"),
		prop("line-height", "1.6"),
		color("var(--text)"),
	)
	// Per-card utilization rows read as separated line-items inside the breakdown card,
	// and the inline credit-limit editor input no longer sprawls edge-to-edge.
	rule(".bento-debt .credit-card-item + .credit-card-item",
		prop("margin-top", "var(--space-4)"),
		prop("padding-top", "var(--space-4)"),
		prop("border-top", "var(--border-hairline)"),
	)
	rule(".bento-debt .credit-card-item .field, .bento-debt .credit-card-item input",
		prop("max-width", "13rem"),
	)
	rule(".bento-debt .credit-card-item .labeled-field",
		prop("flex-direction", "row"),
		alignItems("center"),
		gap("var(--space-2)"),
	)
	// To-do surface: same full-width, auto-height stacked-tile layout as /goals so the
	// summary / toolbar / list tiles flow top-to-bottom instead of into a fixed grid.
	rule(".bento.bento-todo",
		gridTemplateRows("auto"),
		gridAutoRows("auto"),
	)
	rule(".bento.bento-todo > .w",
		height("auto"),
		minHeight("0"),
		overflow("visible"),
	)
	// Notifications surface: same full-width, auto-height stacked-tile layout as /todo.
	rule(".bento.bento-notif",
		gridTemplateRows("auto"),
		gridAutoRows("auto"),
	)
	rule(".bento.bento-notif > .w",
		height("auto"),
		minHeight("0"),
		overflow("visible"),
	)
	// --- Notifications "signal feed" -------------------------------------------------
	// Summary tile: a Fraunces hero count + a severity breakdown + the catch-up line.
	rule(".notif-summary",
		display("flex"),
		alignItems("center"),
		gap("var(--space-5)"),
		flexWrap("wrap"),
	)
	rule(".notif-summary-lead",
		display("flex"),
		alignItems("baseline"),
		gap("var(--space-3)"),
	)
	rule(".notif-summary-count",
		fontFamily("var(--font-serif)"),
		fontSize("var(--font-size-hero)"),
		fontWeight("var(--font-weight-semibold)"),
		lineHeight("1"),
		color("var(--text)"),
		fontVariantNumeric("tabular-nums"),
	)
	rule(".notif-summary-label",
		display("flex"),
		flexDirection("column"),
	)
	rule(".notif-summary-word",
		fontSize("var(--font-size-lg)"),
		color("var(--text)"),
	)
	rule(".notif-summary-sub",
		fontSize("var(--font-size-sm)"),
		color("var(--text-dim)"),
	)
	rule(".notif-summary-sevs",
		display("flex"),
		gap("var(--space-2)"),
		flexWrap("wrap"),
		marginLeft("auto"),
	)
	rule(".notif-sev-chip",
		display("inline-flex"),
		alignItems("center"),
		gap("var(--space-2)"),
		padding("var(--space-1) var(--space-3)"),
		borderRadius("var(--radius-pill)"),
		background("var(--bg)"),
		border("var(--border-hairline)"),
		fontSize("var(--font-size-sm)"),
	)
	rule(".notif-sev-dot",
		width("9px"),
		height("9px"),
		borderRadius("var(--radius-pill)"),
		flex("none"),
	)
	rule(".notif-sev-chip.sev-critical .notif-sev-dot",
		background("#ef4444"),
	)
	rule(".notif-sev-chip.sev-warning .notif-sev-dot",
		background("#f59e0b"),
	)
	rule(".notif-sev-chip.sev-info .notif-sev-dot",
		background("var(--accent)"),
	)
	rule(".notif-sev-n",
		fontWeight("var(--font-weight-semibold)"),
		color("var(--text)"),
		fontVariantNumeric("tabular-nums"),
	)
	rule(".notif-sev-name",
		color("var(--text-dim)"),
	)
	rule(".notif-catchup",
		display("flex"),
		alignItems("center"),
		gap("var(--space-2)"),
		flexBasis("100%"),
		marginTop("var(--space-1)"),
		fontSize("var(--font-size-sm)"),
		color("var(--accent)"),
	)
	rule(".notif-catchup-dot",
		width("7px"),
		height("7px"),
		borderRadius("var(--radius-pill)"),
		background("var(--accent)"),
		flex("none"),
	)
	// Feed list + cards. A severity-tinted left rail + a colored icon medallion; unread
	// items carry a dot and full weight, read items dim.
	rule(".notif-list",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-2)"),
	)
	rule(".notif",
		display("flex"),
		alignItems("flex-start"),
		gap("var(--space-3)"),
		padding("var(--space-3) var(--space-4)"),
		background("var(--bg-elev)"),
		border("var(--border-hairline)"),
		borderLeft("3px solid var(--border-strong)"),
		borderRadius("var(--radius-lg)"),
		transition("border-color var(--motion-fast) var(--ease-standard), opacity var(--motion-fast) var(--ease-standard)"),
	)
	rule(".notif:hover",
		borderColor("var(--border-strong)"),
	)
	// The badge + body is a single clickable region that navigates to the alerting
	// resource; the title lights + a chevron appears on hover when it's linked.
	rule(".notif-main",
		flex("1"),
		minWidth("0"),
		display("flex"),
		alignItems("flex-start"),
		gap("var(--space-4)"),
	)
	rule(".notif-main.is-linked",
		cursor("pointer"),
		prop("outline", "none"),
	)
	rule(".notif-main.is-linked:hover .notif-title",
		color("var(--accent)"),
	)
	rule(".notif-go",
		flex("none"),
		marginLeft("auto"),
		color("var(--text-faint)"),
		transition("color var(--motion-fast) var(--ease-standard), transform var(--motion-fast) var(--ease-standard)"),
	)
	rule(".notif-main.is-linked:hover .notif-go",
		color("var(--accent)"),
		transform("translateX(2px)"),
	)
	rule(".notif-main.is-linked:focus-visible",
		prop("outline", "2px solid var(--accent)"),
		prop("outline-offset", "2px"),
		borderRadius("var(--radius-lg)"),
	)
	// 2026-07-17 audit: read ≠ resolved. A gentler dim for read rows, and a
	// critical alert keeps nearly full ink even after it's been seen — "read"
	// must never file away unresolved urgency.
	rule(".notif.is-read",
		opacity("0.78"),
	)
	rule(".notif.is-read.sev-critical",
		opacity("0.95"),
	)
	rule(".notif.sev-critical",
		borderLeftColor("#ef4444"),
	)
	rule(".notif.sev-warning",
		borderLeftColor("#f59e0b"),
	)
	rule(".notif.sev-info",
		borderLeftColor("var(--accent)"),
	)
	rule(".notif-badge",
		flex("none"),
		width("34px"),
		height("34px"),
		borderRadius("var(--radius-pill)"),
		display("grid"),
		placeItems("center"),
		marginTop("var(--space-1)"),
	)
	rule(".notif.sev-critical .notif-badge",
		background("#3b0d0d"),
		color("#fca5a5"),
	)
	rule(".notif.sev-warning .notif-badge",
		background("#2a230c"),
		color("#fcd34d"),
	)
	rule(".notif.sev-info .notif-badge",
		background("var(--accent-dim)"),
		color("var(--accent)"),
	)
	rule(".notif-body",
		flex("1"),
		minWidth("0"),
		display("flex"),
		flexDirection("column"),
		gap("var(--space-1)"),
	)
	rule(".notif-top",
		display("flex"),
		alignItems("center"),
		gap("var(--space-2)"),
	)
	rule(".notif-dot",
		flex("none"),
		width("8px"),
		height("8px"),
		borderRadius("var(--radius-pill)"),
		background("var(--accent)"),
	)
	rule(".notif.sev-critical .notif-dot",
		background("#ef4444"),
	)
	rule(".notif.sev-warning .notif-dot",
		background("#f59e0b"),
	)
	rule(".notif-title",
		fontWeight("var(--font-weight-semibold)"),
		fontSize("var(--font-size-lg)"),
		color("var(--text)"),
		overflowWrap("anywhere"),
	)
	rule(".notif.is-read .notif-title",
		fontWeight("var(--font-weight-medium)"),
	)
	rule(".notif-text",
		margin("0"),
		fontSize("var(--font-size-md)"),
		lineHeight("1.45"),
		color("var(--text-dim)"),
		overflowWrap("anywhere"),
	)
	rule(".notif-foot",
		display("flex"),
		alignItems("center"),
		gap("var(--space-2)"),
		fontSize("var(--font-size-xs)"),
		color("var(--text-faint)"),
	)
	rule(".notif-sev-tag",
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		letterSpacing("0.04em"),
		prop("text-transform", "uppercase"),
	)
	rule(".notif-sev-tag.sev-critical",
		color("#fca5a5"),
	)
	rule(".notif-sev-tag.sev-warning",
		color("#fcd34d"),
	)
	rule(".notif-sev-tag.sev-info",
		color("var(--accent)"),
	)
	rule(".notif-time",
		fontVariantNumeric("tabular-nums"),
	)
	rule(".notif-clear:hover",
		borderColor("#7f1d1d"),
		color("#fca5a5"),
	)
	// Inline per-item actions (mark-read / snooze / dismiss) — always visible + one click
	// each; no ⋯ menu (a menu is an extra click for actions you take constantly). Faint by
	// default, they brighten on hover.
	rule(".notif-actions",
		flex("none"),
		alignSelf("flex-start"),
		display("flex"),
		alignItems("center"),
		gap("var(--space-1)"),
		marginTop("var(--space-1)"),
	)
	rule(".notif-icon-btn",
		background("transparent"),
		// v1.0: the resting affordance was invisible (border blended into the
		// card, glyph too faint). Give the icon full text contrast and the
		// border a perceptible presence; hover still brightens the background.
		border("1px solid var(--text-dim)"),
		color("var(--text)"),
		cursor("pointer"),
		padding("var(--space-2)"),
		borderRadius("var(--radius-lg)"),
		display("grid"),
		placeItems("center"),
		transition("background var(--motion-fast) var(--ease-standard), color var(--motion-fast) var(--ease-standard), border-color var(--motion-fast) var(--ease-standard)"),
	)
	rule(".notif-icon-btn:hover",
		background("var(--bg)"),
		color("var(--text)"),
	)
	rule(".notif-icon-btn.notif-dismiss:hover",
		background("#3b0d0d"),
		color("#fca5a5"),
	)
	// To-do line items — an EDITORIAL AGENDA, not cards. Borderless rows on a hairline
	// rhythm: a circular check-off ring whose COLOUR encodes priority (red high / accent
	// medium / faint low — so you scan urgency by the rings, no badges), the title as the
	// hero, a quiet right-aligned due date (red overdue / amber today), and a single dim
	// secondary line for repeat / linked entity / notes. A linked goal is the one accent
	// note in that line. Actions fade in on hover. Scoped to /todo so the shared .row
	// style elsewhere is untouched.
	rule(".bento-todo .rows",
		display("flex"),
		flexDirection("column"),
	)
	rule(".todo-item",
		display("flex"),
		alignItems("flex-start"),
		gap("var(--space-4)"),
		padding("var(--space-3) var(--space-2)"),
		borderBottom("var(--border-hairline)"),
		borderRadius("var(--radius-lg)"),
		transition("background var(--motion-fast) var(--ease-standard)"),
		// A row scrolled to the top (e.g. the "Remind me" freshness nudge's
		// SetDeepLinkFocus(`[id="`+task.ID+`"]`) landing on /todo, or any anchor
		// jump/keyboard-focus scroll) can otherwise come to rest flush under the
		// sticky topbar, which then visually covers .todo-actions — the Edit
		// button looks like a normal, enabled control but sits underneath the
		// header and isn't reachable by a click there (BUG: To-do row Edit
		// control visually enabled but not normally clickable). 80px (the
		// bento-todo widget's own scroll-margin-top, below) clears the DESKTOP
		// topbar but the topbar wraps taller on mobile (~108px measured at
		// 390px wide) and still covers the row there — 8.5rem matches the
		// clearance rules_reportsannual.go already uses for the same problem.
		prop("scroll-margin-top", "8.5rem"),
	)
	rule(".todo-item:last-child",
		borderBottom("0"),
	)
	rule(".todo-item:hover",
		background("var(--bg-elev)"),
	)
	rule(".todo-item.is-done",
		opacity("0.5"),
	)
	// A nested sub-task reads clearly as a child: indented (inline margin-left by depth),
	// with a left guide rail, a leading ↳ connector, a smaller check ring, and a slightly
	// smaller/dimmer title.
	rule(".todo-item.is-subtask",
		borderLeft("2px solid var(--accent-dim)"),
		background("rgba(255,255,255,0.02)"),
		gap("var(--space-3)"),
	)
	rule(".todo-item.is-subtask:hover",
		background("var(--bg-elev)"),
	)
	rule(".todo-subarrow",
		flex("none"),
		alignSelf("center"),
		color("var(--text-faint)"),
		fontSize("var(--font-size-lg)"),
		lineHeight("1"),
		marginRight("calc(var(--space-1) * -1)"),
	)
	// Disclosure chevron on parent rows (collapse/expand sub-tasks) + an equal-width
	// spacer on leaves so every checkbox lines up. The chevron rotates down when open.
	// Drag handle for "Custom order" reordering — a dim grip that brightens on hover; the
	// row it leads is the drop target.
	rule(".todo-grip",
		flex("none"),
		alignSelf("center"),
		display("grid"),
		placeItems("center"),
		width("20px"),
		height("22px"),
		marginRight("calc(var(--space-1) * -1)"),
		color("var(--text-faint)"),
		cursor("grab"),
	)
	rule(".todo-grip:hover",
		color("var(--text)"),
	)
	rule(".todo-grip:active",
		cursor("grabbing"),
	)
	rule(".bento-todo .todo-item[data-testid]:has(.todo-grip)",
		prop("scroll-margin-top", "80px"),
	)
	rule(".todo-disclose",
		flex("none"),
		alignSelf("center"),
		display("grid"),
		placeItems("center"),
		width("22px"),
		height("22px"),
		marginTop("var(--space-1)"),
		marginLeft("calc(var(--space-2) * -1)"),
		padding("0"),
		background("transparent"),
		border("0"),
		borderRadius("var(--radius-md)"),
		color("var(--text-dim)"),
		cursor("pointer"),
		transition("background var(--motion-fast) var(--ease-standard), color var(--motion-fast) var(--ease-standard)"),
	)
	rule(".todo-disclose:hover",
		background("var(--bg)"),
		color("var(--text)"),
	)
	rule(".todo-disclose svg",
		transition("transform var(--motion-fast) var(--ease-standard)"),
		transform("rotate(90deg)"),
	)
	rule(".todo-disclose.is-collapsed svg",
		transform("rotate(0deg)"),
	)
	rule(".todo-disclose-spacer",
		flex("none"),
		width("22px"),
		marginLeft("calc(var(--space-2) * -1)"),
	)
	// Sub-task summary chip on a parent ("2/3"): a quiet pill so a collapsed parent still
	// shows there's hidden work under it.
	rule(".todo-substat",
		display("inline-flex"),
		alignItems("center"),
		gap("var(--space-1)"),
		fontVariantNumeric("tabular-nums"),
		color("var(--text-dim)"),
	)
	rule(".todo-item.is-subtask .todo-check",
		width("20px"),
		height("20px"),
	)
	rule(".todo-item.is-subtask .todo-title",
		fontSize("var(--font-size-md)"),
		color("var(--text-dim)"),
	)
	// The check-off ritual: a circular ring, coloured by priority; fills accent-green
	// with a check that pops in on done.
	rule(".todo-check",
		flex("none"),
		width("24px"),
		height("24px"),
		marginTop("var(--space-1)"),
		borderRadius("var(--radius-pill)"),
		border("2px solid var(--border-strong)"),
		background("transparent"),
		cursor("pointer"),
		display("grid"),
		placeItems("center"),
		color("#04140c"),
		transition("border-color var(--motion-fast) var(--var(--ease-standard)-standard), background var(--motion-fast) var(--var(--ease-standard)-standard)"),
	)
	// Hover strengthens the border only — no scale; a control never moves under
	// the pointer (spec §1/§3).
	rule(".todo-check:hover",
		borderColor("var(--accent)"),
	)
	rule(".todo-check.p-high",
		borderColor("#ef4444"),
	)
	rule(".todo-check.p-med",
		borderColor("var(--accent)"),
	)
	rule(".todo-check.p-low",
		borderColor("var(--border-strong)"),
	)
	// Checked state lands in the Instant band (spec §2: 0–50ms): the fill snaps,
	// and the glyph gets only a micro settle.
	rule(".todo-check.is-done",
		background("var(--accent)"),
		borderColor("var(--accent)"),
		transition("none"),
	)
	rule(".todo-check svg",
		animation("todo-check-pop var(--motion-micro) var(--ease-enter)"),
	)
	keyframes("todo-check-pop",
		at("from",
			opacity("0"),
			transform("scale(0.8)"),
		),
		at("to",
			opacity("1"),
			transform("scale(1)"),
		),
	)
	rule(".todo-main",
		flex("1"),
		minWidth("0"),
		display("flex"),
		flexDirection("column"),
		gap("var(--space-1)"),
	)
	rule(".todo-headline",
		display("flex"),
		alignItems("baseline"),
		justifyContent("space-between"),
		gap("var(--space-4)"),
	)
	rule(".todo-title",
		fontWeight("var(--font-weight-medium)"),
		fontSize("var(--font-size-lg)"),
		color("var(--text)"),
		lineHeight("1.35"),
		overflowWrap("anywhere"),
	)
	rule(".todo-item.is-done .todo-title",
		textDecoration("line-through"),
		color("var(--text-faint)"),
	)
	rule(".todo-due",
		flex("none"),
		fontSize("var(--font-size-sm)"),
		color("var(--text-dim)"),
		fontVariantNumeric("tabular-nums"),
		whiteSpace("nowrap"),
	)
	rule(".todo-due.is-overdue",
		color("#fca5a5"),
		fontWeight("var(--font-weight-semibold)"),
	)
	rule(".todo-due.is-today",
		color("#fcd34d"),
		fontWeight("var(--font-weight-semibold)"),
	)
	rule(".todo-meta",
		display("flex"),
		flexWrap("wrap"),
		alignItems("center"),
		gap("var(--space-2)"),
		fontSize("var(--font-size-sm)"),
		color("var(--text-dim)"),
	)
	rule(".todo-sep",
		color("var(--text-faint)"),
	)
	rule(".todo-meta-item",
		display("inline-flex"),
		alignItems("center"),
		gap("var(--space-1)"),
	)
	rule(".todo-meta-note",
		color("var(--text-faint)"),
		overflow("hidden"),
		whiteSpace("nowrap"),
		maxWidth("26rem"),
		prop("text-overflow", "ellipsis"),
	)
	// Linked entity → a quiet inline text-link; a goal is the one accent note.
	rule(".todo-link",
		display("inline-flex"),
		alignItems("center"),
		gap("var(--space-1)"),
		background("transparent"),
		border("0"),
		padding("0"),
		margin("0"),
		font("inherit"),
		fontSize("var(--font-size-sm)"),
		color("var(--text-dim)"),
		cursor("pointer"),
		transition("color var(--motion-fast) var(--ease-standard)"),
	)
	rule(".todo-link:hover",
		color("var(--text)"),
		prop("text-decoration", "underline"),
		prop("text-underline-offset", "3px"),
	)
	rule(".todo-link.is-goal",
		color("var(--accent)"),
	)
	// Actions: hidden until the row is hovered / focused.
	rule(".todo-actions",
		flex("none"),
		display("flex"),
		alignItems("center"),
		gap("var(--space-1)"),
		opacity("0"),
		transition("opacity var(--motion-fast) var(--ease-standard)"),
	)
	rule(".todo-item:hover .todo-actions, .todo-item:focus-within .todo-actions",
		opacity("1"),
	)
	ruleMedia("(pointer: coarse)", ".todo-actions",
		opacity("1"),
	)
	rule(".todo-icon-btn",
		background("transparent"),
		border("0"),
		color("var(--text-dim)"),
		cursor("pointer"),
		padding("var(--space-2)"),
		borderRadius("var(--radius-lg)"),
		display("grid"),
		placeItems("center"),
		transition("background var(--motion-fast) var(--ease-standard), color var(--motion-fast) var(--ease-standard)"),
	)
	rule(".todo-icon-btn:hover",
		background("var(--bg)"),
		color("var(--text)"),
	)
	// Pager: a quiet footer under the list — a tabular range caption on the left, and
	// Prev / "Page X of Y" / Next on the right. Matches the calm agenda tone.
	rule(".todo-pager",
		display("flex"),
		alignItems("center"),
		justifyContent("space-between"),
		gap("var(--space-4)"),
		flexWrap("wrap"),
		marginTop("var(--space-4)"),
		paddingTop("var(--space-4)"),
		borderTop("var(--border-hairline)"),
	)
	rule(".todo-pager-range",
		fontSize("var(--font-size-sm)"),
		color("var(--text-dim)"),
		fontVariantNumeric("tabular-nums"),
	)
	rule(".todo-pager-nav",
		display("flex"),
		alignItems("center"),
		gap("var(--space-2)"),
	)
	rule(".todo-pager-page",
		fontSize("var(--font-size-sm)"),
		color("var(--text-dim)"),
		fontVariantNumeric("tabular-nums"),
		minWidth("6.5rem"),
		textAlign("center"),
	)
	rule(".todo-page-btn",
		display("inline-flex"),
		alignItems("center"),
		gap("var(--space-1)"),
		fontSize("var(--font-size-sm)"),
		padding("var(--space-2) var(--space-3)"),
		borderRadius("var(--radius-lg)"),
		border("var(--border-hairline)"),
		background("transparent"),
		color("var(--text)"),
		cursor("pointer"),
		transition("border-color var(--motion-fast) var(--ease-standard), background var(--motion-fast) var(--ease-standard)"),
	)
	rule(".todo-page-btn:hover:not(:disabled)",
		borderColor("var(--accent)"),
		background("var(--bg-elev)"),
	)
	rule(".todo-page-btn:disabled",
		opacity("var(--disabled-opacity)"),
		cursor("not-allowed"),
	)
	// --- The app-standard Pager (.std-pager): the /todo pager look, extended with a
	// rows-per-page control + a jump-to-page box, mirrored above and below every paged list. ---
	rule(".std-pager",
		display("flex"),
		alignItems("center"),
		justifyContent("space-between"),
		gap("var(--space-4)"),
		flexWrap("wrap"),
		marginTop("var(--space-4)"),
		paddingTop("var(--space-4)"),
		borderTop("var(--border-hairline)"),
	)
	rule(".std-pager.std-pager-top",
		marginTop("0"),
		marginBottom("var(--space-4)"),
		paddingTop("0"),
		paddingBottom("var(--space-4)"),
		borderTop("0"),
		borderBottom("var(--border-hairline)"),
	)
	rule(".std-pager-info",
		display("flex"),
		alignItems("center"),
		flexWrap("wrap"),
		gap("var(--space-2) var(--space-4)"),
	)
	rule(".std-pager-range",
		fontSize("var(--font-size-sm)"),
		color("var(--text-dim)"),
		fontVariantNumeric("tabular-nums"),
		whiteSpace("nowrap"),
	)
	rule(".std-pager-sizes",
		display("flex"),
		alignItems("center"),
		gap("var(--space-1)"),
		flexWrap("wrap"),
	)
	rule(".std-pager-size-label",
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		letterSpacing("0.03em"),
		prop("text-transform", "uppercase"),
		color("var(--text-faint)"),
		marginRight("var(--space-1)"),
	)
	rule(".std-pager .pager-size",
		minHeight("0"),
		padding("var(--space-1) var(--space-2)"),
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		borderRadius("var(--radius-md)"),
		border("var(--border-hairline)"),
		background("transparent"),
		color("var(--text-dim)"),
		cursor("pointer"),
		fontVariantNumeric("tabular-nums"),
	)
	rule(".std-pager .pager-size:hover",
		borderColor("var(--accent)"),
		color("var(--text)"),
	)
	rule(".std-pager .pager-size.active",
		background("var(--accent)"),
		color("#04140c"),
		borderColor("var(--accent)"),
	)
	rule("[data-theme=\"light\"] .std-pager .pager-size.active",
		color("#ffffff"),
	)
	rule(".std-pager-nav",
		display("flex"),
		alignItems("center"),
		gap("var(--space-2)"),
	)
	rule(".std-page-btn",
		display("inline-flex"),
		alignItems("center"),
		gap("var(--space-1)"),
		fontSize("var(--font-size-sm)"),
		padding("var(--space-2) var(--space-3)"),
		borderRadius("var(--radius-lg)"),
		border("var(--border-hairline)"),
		background("transparent"),
		color("var(--text)"),
		cursor("pointer"),
		transition("border-color var(--motion-fast) var(--ease-standard), background var(--motion-fast) var(--ease-standard)"),
	)
	rule(".std-page-btn:hover:not(:disabled)",
		borderColor("var(--accent)"),
		background("var(--bg-elev)"),
	)
	rule(".std-page-btn:disabled",
		opacity("var(--disabled-opacity)"),
		cursor("not-allowed"),
	)
	rule(".std-pager-jump",
		display("inline-flex"),
		alignItems("center"),
		gap("var(--space-2)"),
		fontSize("var(--font-size-sm)"),
		color("var(--text-dim)"),
	)
	rule(".std-pager-jump-input",
		width("3.4rem"),
		minHeight("0"),
		padding("var(--space-1) var(--space-2)"),
		textAlign("center"),
		borderRadius("var(--radius-md)"),
		border("var(--border-hairline)"),
		background("var(--bg-elev)"),
		color("var(--text)"),
		fontVariantNumeric("tabular-nums"),
		fontSize("var(--font-size-sm)"),
	)
	rule(".std-pager-jump-total",
		whiteSpace("nowrap"),
	)
	// Toolbar row (to-do, goals, and the other list pages): ONE left-justified group of
	// controls — pill selects, toggles, and the primary action — packed together from the
	// left with a uniform gap (no split into a left cluster and a far-right cluster). The
	// primary "+ Add" button is placed last in each toolbar's markup, so it sits at the
	// right end OF THE GROUP rather than floated to the window edge.
	rule(".filter-strip",
		display("flex"),
		alignItems("center"),
		justifyContent("flex-start"),
		gap("var(--space-2)"),
		flexWrap("wrap"),
	)
	rule(".filter-strip-controls",
		display("flex"),
		alignItems("center"),
		gap("var(--space-2)"),
		flexWrap("wrap"),
	)
	// .fctrl is the reusable "control pill" (shared with .todo-ctrl): a bordered, auto-width
	// capsule holding an icon + uppercase label + a borderless select or search input. Used
	// on the to-do, goals, budgets, accounts, and transactions toolbars for one calm control
	// language across pages (instead of full-width field bars).
	rule(".todo-ctrl, .fctrl",
		display("inline-flex"),
		alignItems("center"),
		gap("var(--space-2)"),
		minHeight("38px"),
		padding("var(--space-2) var(--space-3)"),
		background("var(--bg-elev)"),
		border("var(--border-hairline)"),
		borderRadius("var(--radius-md)"),
		color("var(--text-faint)"),
	)
	rule(".todo-ctrl-label, .fctrl-label",
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		letterSpacing("0.03em"),
		prop("text-transform", "uppercase"),
		color("var(--text-faint)"),
		whiteSpace("nowrap"),
	)
	// The search box (a .todo-ctrl variant): a borderless input inside the pill, an accent
	// ring when it holds a query, and a small clear (×) affordance.
	rule(".todo-ctrl-search, .fctrl-search",
		// A smaller flex-basis than the search's comfortable width: it still GROWS to fill
		// (flex-grow 1, up to max-width) on roomy toolbars, but the smaller basis stops a
		// crowded toolbar (transactions has the most actions) from wrapping the trailing
		// primary button to a second row — flex-wrap breaks at the basis, so a large basis
		// forced a premature wrap even though everything fits once the search shrinks.
		flex("1 1 10rem"),
		maxWidth("22rem"),
		minWidth("9rem"),
		minHeight("var(--field-h)"),
		border("var(--border-hairline)"),
		borderRadius("var(--radius-lg)"),
		background("var(--bg-elev)"),
		transition("border-color var(--motion-fast) var(--ease-standard), box-shadow var(--motion-fast) var(--ease-standard)"),
	)
	rule(".todo-ctrl-search.is-active, .fctrl-search.is-active",
		borderColor("color-mix(in srgb, var(--accent) 45%, var(--border))"),
	)
	// Focus shows on the search box, not on the borderless input inside it, so the
	// field reads as one edge with the accent ring the other inputs use.
	rule(".fctrl-search:focus-within",
		// The same border the Filters button takes when it is open, so focus reads as one state.
		borderColor("color-mix(in srgb, var(--accent) 55%, var(--border))"),
	)
	rule(".fctrl-input:focus, .fctrl-input:focus-visible",
		outline("0"),
		borderRadius("0"),
	)
	rule(".todo-search-input, .fctrl-input",
		flex("1 1 auto"),
		minWidth("0"),
		border("0"),
		outline("0"),
		background("transparent"),
		color("var(--text)"),
		fontSize("var(--font-size-md)"),
	)
	rule(".todo-search-input::placeholder, .fctrl-input::placeholder",
		color("var(--text-faint)"),
	)
	// C619: the "Searching…" note inside the search pill, shown while a debounced
	// query has not yet been applied. Quiet by design — it reports a transient
	// state, so it must not out-shout the query the user is typing.
	rule(".fctrl-pending",
		flex("none"),
		fontSize("var(--font-size-xs)"),
		color("var(--text-faint)"),
		whiteSpace("nowrap"),
	)
	// C628: the note lives in the DOM at all times so the keystroke can reveal it
	// without waiting for a re-render. display:none rather than opacity, so a
	// screen reader does not announce a status that is not currently true.
	rule(".fctrl-pending.is-idle",
		display("none"),
	)
	rule(".todo-search-clear, .fctrl-clear",
		display("grid"),
		placeItems("center"),
		flex("none"),
		width("18px"),
		height("18px"),
		border("0"),
		borderRadius("var(--radius-pill)"),
		background("transparent"),
		color("var(--text-faint)"),
		cursor("pointer"),
	)
	rule(".todo-search-clear:hover, .fctrl-clear:hover",
		background("var(--bg)"),
		color("var(--text)"),
	)
	rule(".todo-ctrl select.todo-select, .fctrl select.fctrl-select",
		width("auto"),
		height("auto"),
		minWidth("0"),
		minHeight("0"),
		lineHeight("1.35"),
		padding("var(--space-1) var(--space-2) var(--space-1) var(--space-1)"),
		background("transparent"),
		border("0"),
		color("var(--text)"),
		font("inherit"),
		fontSize("var(--font-size-md)"),
		fontWeight("var(--font-weight-medium)"),
		cursor("pointer"),
	)
	rule(".todo-ctrl select.todo-select:focus, .todo-ctrl select.todo-select:focus-visible, .fctrl select.fctrl-select:focus, .fctrl select.fctrl-select:focus-visible",
		prop("outline", "none"),
		boxShadow("none"),
	)
	rule(".strip-toggle",
		display("inline-flex"),
		alignItems("center"),
		minHeight("38px"),
		padding("var(--space-2) var(--space-4)"),
		borderRadius("var(--radius-md)"),
		border("var(--border-hairline)"),
		background("var(--bg-elev)"),
		color("var(--text-dim)"),
		fontSize("var(--font-size-md)"),
		cursor("pointer"),
		transition("border-color var(--motion-fast) var(--ease-standard), color var(--motion-fast) var(--ease-standard), background var(--motion-fast) var(--ease-standard)"),
	)
	rule(".strip-toggle:hover",
		color("var(--text)"),
		borderColor("var(--border-strong)"),
	)
	rule(".strip-toggle.is-on",
		background("var(--accent-dim)"),
		borderColor("var(--accent)"),
		color("var(--accent)"),
	)
	// Add-task "compose slip" — a two-zone editorial modal, NOT a labelled-field stack.
	// LEFT: a writing zone with a large Fraunces title + notes, and a live priority
	// "spine" (coloured left edge) that glows faint/green/red with the chosen priority.
	// RIGHT: a compact Details rail. A footer reads back a live summary + the actions.
	// The form bleeds to the flip panel's .set-body padding (1rem sides/top, 1.5rem bottom).
	rule(".tc",
		margin("calc(var(--space-4) * -1) calc(var(--space-4) * -1) calc(var(--space-5) * -1)"),
		height("calc(100% + 2.5rem)"),
		display("flex"),
		flexDirection("column"),
		overflow("hidden"),
	)
	rule(".tc-main",
		display("grid"),
		gridTemplateColumns("1.5fr 1fr"),
		flex("1"),
		minHeight("0"),
	)
	// Writing zone + priority spine.
	rule(".tc-write",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-3)"),
		padding("var(--space-5) var(--space-5) var(--space-5)"),
		overflowY("auto"),
		boxShadow("inset 4px 0 0 var(--border-strong)"),
		transition("box-shadow var(--motion-slow) var(--ease-standard)"),
	)
	rule(".tc-write.p-low",
		boxShadow("inset 4px 0 0 var(--text-faint)"),
	)
	rule(".tc-write.p-med",
		boxShadow("var(--rail-accent)"),
	)
	rule(".tc-write.p-high",
		boxShadow("inset 4px 0 0 #ef4444"),
	)
	rule(".tc-title",
		width("100%"),
		background("transparent"),
		border("0"),
		borderBottom("2px solid var(--border)"),
		prop("outline", "none"),
		color("var(--text)"),
		fontFamily("var(--font-serif)"),
		fontSize("var(--font-size-2xl)"),
		fontWeight("var(--font-weight-medium)"),
		lineHeight("1.25"),
		padding("0 0 var(--space-2)"),
		prop("text-overflow", "ellipsis"),
		transition("border-color var(--motion-fast) var(--ease-standard)"),
	)
	// Kill the global focus-ring box on the borderless hero field — an underline is the
	// editorial focus indicator instead.
	rule(".tc-title:focus, .tc-title:focus-visible",
		prop("outline", "none"),
		boxShadow("none"),
		borderBottomColor("var(--accent)"),
	)
	rule(".tc-title::placeholder",
		color("var(--text-faint)"),
		fontStyle("italic"),
	)
	rule(".tc-notes",
		flex("1"),
		minHeight("6rem"),
		width("100%"),
		background("var(--bg)"),
		border("var(--border-hairline)"),
		borderRadius("var(--radius-lg)"),
		prop("outline", "none"),
		prop("resize", "none"),
		color("var(--text)"),
		fontFamily("inherit"),
		fontSize("var(--font-size-md)"),
		lineHeight("1.55"),
		padding("var(--space-3) var(--space-4)"),
		transition("border-color var(--motion-fast) var(--ease-standard)"),
	)
	rule(".tc-notes:focus, .tc-notes:focus-visible",
		prop("outline", "none"),
		boxShadow("none"),
		borderColor("var(--accent)"),
	)
	rule(".tc-notes::placeholder",
		color("var(--text-faint)"),
	)
	// Details rail (inspector).
	rule(".tc-rail",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-4)"),
		padding("var(--space-5) var(--space-5)"),
		background("var(--bg)"),
		borderLeft("var(--border-hairline)"),
		overflowY("auto"),
	)
	rule(".tc-rail-head",
		margin("0"),
		fontFamily("var(--font-serif)"),
		fontSize("var(--font-size-lg)"),
		fontWeight("var(--font-weight-semibold)"),
		color("var(--text)"),
	)
	rule(".tc-rail-row",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-2)"),
		minWidth("0"),
	)
	rule(".tc-rail-label",
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-medium)"),
		color("var(--text-dim)"),
	)
	// Footer — live summary + actions, spanning both zones.
	rule(".tc-foot",
		display("flex"),
		alignItems("center"),
		justifyContent("space-between"),
		gap("var(--space-4)"),
		padding("var(--space-4) var(--space-5)"),
		borderTop("var(--border-hairline)"),
		background("var(--bg-elev)"),
	)
	rule(".tc-summary",
		// Fill the footer's free width so the live summary shows in full (it was
		// truncating to a dangling "· …" while empty space sat before the actions).
		flex("1 1 auto"),
		minWidth("0"),
		marginRight("var(--space-3)"),
		fontSize("var(--font-size-sm)"),
		color("var(--text-dim)"),
		fontVariantNumeric("tabular-nums"),
		overflow("hidden"),
		whiteSpace("nowrap"),
		prop("text-overflow", "ellipsis"),
	)
	rule(".tc-foot-actions",
		display("flex"),
		alignItems("center"),
		gap("var(--space-3)"),
		flex("none"),
	)
	ruleMedia("(max-width: 620px)", ".tc-main",
		gridTemplateColumns("1fr"),
	)
	// Segmented priority control.
	rule(".task-seg",
		display("inline-flex"),
		gap("var(--space-1)"),
		padding("var(--space-1)"),
		background("var(--bg-elev)"),
		border("var(--border-hairline)"),
		borderRadius("var(--radius-lg)"),
		width("fit-content"),
	)
	// Rail variant: fill the row, segments share the width equally.
	rule(".task-seg.is-rail",
		display("flex"),
		width("100%"),
	)
	rule(".task-seg.is-rail .task-seg-btn",
		flex("1"),
		justifyContent("center"),
		padding("var(--space-2) var(--space-1)"),
	)
	rule(".task-seg-btn",
		display("inline-flex"),
		alignItems("center"),
		gap("var(--space-2)"),
		padding("var(--space-2) var(--space-4)"),
		border("0"),
		background("transparent"),
		color("var(--text-dim)"),
		borderRadius("var(--radius-md)"),
		cursor("pointer"),
		fontSize("var(--font-size-md)"),
		transition("background var(--motion-fast) var(--ease-standard), color var(--motion-fast) var(--ease-standard)"),
	)
	rule(".task-seg-btn:hover",
		color("var(--text)"),
	)
	rule(".task-seg-btn.is-active",
		background("var(--bg-elev)"),
		color("var(--text)"),
		boxShadow("0 1px 2px rgba(0,0,0,0.25)"),
	)
	rule(".task-seg-dot",
		width("9px"),
		height("9px"),
		borderRadius("var(--radius-pill)"),
		background("var(--border-strong)"),
		flex("none"),
	)
	rule(".task-seg-btn.p-low .task-seg-dot",
		background("var(--text-faint)"),
	)
	rule(".task-seg-btn.p-med .task-seg-dot",
		background("var(--accent)"),
	)
	rule(".task-seg-btn.p-high .task-seg-dot",
		background("#ef4444"),
	)
	// Quick-date chips.
	rule(".task-quick",
		display("flex"),
		gap("var(--space-2)"),
		marginTop("var(--space-1)"),
	)
	rule(".task-quick-chip",
		fontSize("var(--font-size-xs)"),
		padding("var(--space-1) var(--space-3)"),
		borderRadius("var(--radius-pill)"),
		border("var(--border-hairline)"),
		background("transparent"),
		color("var(--text-dim)"),
		cursor("pointer"),
		transition("border-color var(--motion-fast) var(--ease-standard), color var(--motion-fast) var(--ease-standard), background var(--motion-fast) var(--ease-standard)"),
	)
	rule(".task-quick-chip:hover",
		borderColor("var(--accent)"),
		color("var(--text)"),
	)
	rule(".task-quick-chip.is-clear",
		marginLeft("auto"),
	)
	// Goal cards: a responsive grid of compact cards (like /budgets), each a self-
	// contained card with a saved-of-target "loader" bar holding the amount + percent,
	// a pace-tinted accent stripe, and footer actions.
	rule(".bento-goals .goal-list",
		display("grid"),
		gridTemplateColumns("repeat(auto-fill, minmax(460px, 1fr))"),
		gap("var(--space-3)"),
		// Cards stretch to the tallest in their row so every card in a row shares one
		// height — the footer actions pin to the bottom (margin-top:auto) rather than
		// floating mid-card. Capping the steps list at 3 keeps that shared height sane.
		alignItems("stretch"),
	)
	rule(".bento-goals .goal-card",
		position("relative"),
		display("flex"),
		flexDirection("column"),
		minHeight("288px"),
		padding("var(--space-4) var(--space-4) var(--space-4)"),
		border("var(--border-hairline)"),
		borderRadius("var(--radius-lg)"),
		background("color-mix(in srgb, var(--bg-elev) 48%, transparent)"),
		boxShadow("inset 5px 0 0 var(--accent)"),
		transition("transform var(--motion-base) var(--ease-standard), border-color var(--motion-base) var(--ease-standard), background var(--motion-base) var(--ease-standard), box-shadow var(--motion-base) var(--ease-standard)"),
	)
	rule(".bento-goals .goal-card:hover",
		borderColor("color-mix(in srgb, var(--accent) 34%, var(--border))"),
		background("color-mix(in srgb, var(--bg-elev) 85%, transparent)"),
		transform("translateY(-1px)"),
	)
	// When a card's ⋯ menu is open, lift the whole card above its neighbours so the
	// popover paints over sibling cards instead of being covered by a later card in the
	// grid (the hover transform makes each card its own stacking context). The card is
	// position:relative, so z-index applies.
	rule(".bento-goals .goal-card:has(.add-wrap > .add-menu:not(.hidden-menu))",
		zIndex("var(--z-lift)"),
	)
	rule(".bento-goals .goal-card.is-soon",
		boxShadow("inset 5px 0 0 #f59e0b"),
	)
	rule(".bento-goals .goal-card.is-overdue",
		boxShadow("inset 5px 0 0 var(--danger)"),
		background("color-mix(in srgb, var(--danger) 10%, var(--bg-elev))"),
	)
	rule(".bento-goals .goal-card.is-done",
		boxShadow("inset 5px 0 0 color-mix(in srgb, var(--accent) 55%, var(--text-dim))"),
	)
	rule(".bento-goals .goal-card-head",
		display("flex"),
		alignItems("center"),
		flexWrap("wrap"),
		gap("var(--space-2)"),
		marginBottom("var(--space-1)"),
	)
	rule(".bento-goals .goal-card-title",
		flex("1 1 auto"),
		minWidth("0"),
		overflow("hidden"),
		textOverflow("ellipsis"),
		whiteSpace("nowrap"),
		fontWeight("var(--font-weight-semibold)"),
		fontSize("var(--font-size-lg)"),
		color("var(--text)"),
	)
	// The loader: a taller progress bar holding the amount (left) + percent (right).
	rule(".bento-goals .goal-card-loader",
		position("relative"),
		overflow("hidden"),
		height("42px"),
		margin("var(--space-2) 0 var(--space-3)"),
		borderRadius("var(--radius-lg)"),
		border("var(--border-hairline)"),
		background("var(--bg-elev)"),
	)
	rule(".bento-goals .goal-card-loader .bar-fill",
		position("absolute"),
		top("0"),
		left("0"),
		bottom("0"),
		height("100%"),
		borderRadius("0"),
		boxShadow("none"),
		zIndex("0"),
	)
	// The earmark band: the reserved-but-not-moved slice, drawn as a quiet diagonal
	// hatch in the accent so it reads as "backed, pledged" rather than solid cash. It
	// runs out to COVERAGE beneath the solid saved fill; only the saved..coverage gap
	// shows through. Deliberately muted so the committed segment still leads.
	rule(".bento-goals .goal-card-loader .bar-fill.bar-earmark",
		background("repeating-linear-gradient(-45deg, color-mix(in srgb, var(--accent) 30%, transparent) 0, color-mix(in srgb, var(--accent) 30%, transparent) 5px, color-mix(in srgb, var(--accent) 12%, transparent) 5px, color-mix(in srgb, var(--accent) 12%, transparent) 10px)"),
		borderRight("1px solid color-mix(in srgb, var(--accent) 45%, transparent)"),
	)
	// Secondary goal-card action ("Log saved"): a quiet ghost next to the primary
	// "Set aside" — transparent, dim, no border weight, so it defers to the primary.
	rule(".bento-goals .goal-action-ghost",
		background("transparent"),
		borderColor("transparent"),
		color("var(--text-dim)"),
		fontWeight("var(--font-weight-medium)"),
	)
	rule(".bento-goals .goal-action-ghost:hover",
		background("var(--hover)"),
		color("var(--text)"),
		filter("none"),
	)
	rule(".bento-goals .goal-card-loader-figs",
		position("relative"),
		zIndex("1"),
		display("flex"),
		alignItems("center"),
		justifyContent("space-between"),
		height("100%"),
		padding("0 var(--space-3)"),
		gap("var(--space-2)"),
	)
	rule(".bento-goals .goal-card-loader .budget-amount",
		fontVariantNumeric("tabular-nums"),
		fontSize("var(--font-size-md)"),
		fontWeight("var(--font-weight-regular)"),
		color("var(--text-dim)"),
		prop("text-shadow", "0 1px 3px rgba(0,0,0,0.5)"),
	)
	rule(".bento-goals .goal-card-loader .budget-amount .budget-spent",
		color("var(--text)"),
		fontWeight("var(--font-weight-semibold)"),
	)
	rule(".bento-goals .goal-card-loader .budget-pct",
		fontVariantNumeric("tabular-nums"),
		fontWeight("var(--font-weight-semibold)"),
		fontSize("var(--font-size-sm)"),
		color("color-mix(in srgb, var(--accent) 40%, #ffffff)"),
		prop("text-shadow", "0 1px 3px rgba(0,0,0,0.5)"),
		whiteSpace("nowrap"),
	)
	// The pale-accent-on-dark-track tint above is unreadable on light theme's
	// pale track (~1.2:1). In light mode, darken the accent and drop the dark
	// text-shadow so the percentage is legible (WCAG AA).
	rule("[data-theme=\"light\"] .bento-goals .goal-card-loader .budget-pct",
		color("color-mix(in srgb, var(--accent) 78%, #000000)"),
		prop("text-shadow", "none"),
	)
	// Footer actions pinned to the card bottom with a hairline separator.
	rule(".bento-goals .goal-card-actions",
		display("flex"),
		alignItems("center"),
		flexWrap("wrap"),
		gap("var(--space-2)"),
		marginTop("auto"),
		paddingTop("var(--space-3)"),
		borderTop("1px solid color-mix(in srgb, var(--border) 70%, transparent)"),
	)
	rule(".bento-goals .goal-sub",
		marginTop("0"),
	)
	// Linked to-dos ("steps") on a goal card: a compact checklist between the sub-line and
	// the footer. A hairline separates it; the list scrolls if it grows so cards stay bounded.
	rule(".goal-todos",
		marginTop("var(--space-3)"),
		paddingTop("var(--space-3)"),
		borderTop("1px solid color-mix(in srgb, var(--border) 70%, transparent)"),
		display("flex"),
		flexDirection("column"),
		gap("var(--space-2)"),
	)
	rule(".goal-todos-head",
		display("flex"),
		alignItems("center"),
		justifyContent("space-between"),
		gap("var(--space-2)"),
	)
	rule(".goal-todos-title",
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		letterSpacing("0.03em"),
		prop("text-transform", "uppercase"),
		color("var(--text-dim)"),
	)
	rule(".goal-todos-count",
		fontSize("var(--font-size-xs)"),
		color("var(--text-dim)"),
		fontVariantNumeric("tabular-nums"),
	)
	rule(".goal-todos-list",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-1)"),
		maxHeight("9rem"),
		overflowY("auto"),
	)
	rule(".goal-todos-empty",
		margin("0"),
		fontSize("var(--font-size-sm)"),
		color("var(--text-faint)"),
	)
	// "+N more" line under a capped (top-3) steps list — a quiet count of the remainder.
	rule(".goal-todos-more",
		margin("var(--space-1) 0 0 var(--space-1)"),
		fontSize("var(--font-size-xs)"),
		color("var(--text-faint)"),
		fontVariantNumeric("tabular-nums"),
	)
	// GL4 contribution planner, GL5 pledge split-bar, GL3 emergency sizer: three
	// optional card sections between the sub-line and the steps, each set off by a
	// hairline and using the same quiet, uppercase section head as goal-todos.
	rule(".goal-plan, .goal-pledge, .goal-essential",
		marginTop("var(--space-3)"),
		paddingTop("var(--space-3)"),
		borderTop("1px solid color-mix(in srgb, var(--border) 70%, transparent)"),
		display("flex"),
		flexDirection("column"),
		gap("var(--space-2)"),
	)
	rule(".goal-plan-head, .goal-pledge-head, .goal-essential-head",
		display("flex"),
		alignItems("center"),
		justifyContent("space-between"),
		gap("var(--space-2)"),
	)
	rule(".goal-plan-title, .goal-pledge-title, .goal-essential-title",
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		letterSpacing("0.03em"),
		prop("text-transform", "uppercase"),
		color("var(--text-dim)"),
	)
	rule(".goal-plan-amt",
		fontSize("var(--font-size-md)"),
		fontWeight("var(--font-weight-semibold)"),
		color("var(--text)"),
		fontVariantNumeric("tabular-nums"),
	)
	rule(".goal-plan-readout",
		fontSize("var(--font-size-sm)"),
		color("var(--text)"),
		display("flex"),
		alignItems("center"),
		gap("var(--space-2)"),
	)
	rule(".goal-plan-actions, .goal-essential-actions",
		display("flex"),
		alignItems("center"),
		gap("var(--space-2)"),
		flexWrap("wrap"),
	)
	// GL5 split bar: a rounded track of proportional member segments, tinted by the
	// accent with per-index opacity so members read apart without a hardcoded palette.
	rule(".goal-pledge-bar",
		display("flex"),
		height("0.55rem"),
		borderRadius("var(--radius-pill)"),
		overflow("hidden"),
		background("var(--bg-elev)"),
	)
	rule(".goal-pledge-seg-0", background("var(--accent)"))
	rule(".goal-pledge-seg-1", background("color-mix(in srgb, var(--accent) 72%, var(--bg-card))"))
	rule(".goal-pledge-seg-2", background("color-mix(in srgb, var(--accent) 52%, var(--bg-card))"))
	rule(".goal-pledge-seg-3", background("color-mix(in srgb, var(--accent) 36%, var(--bg-card))"))
	rule(".goal-pledge-seg-4", background("color-mix(in srgb, var(--accent) 24%, var(--bg-card))"))
	rule(".goal-pledge-seg-5", background("color-mix(in srgb, var(--accent) 16%, var(--bg-card))"))
	rule(".goal-pledge-legend",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-1)"),
	)
	rule(".goal-pledge-line",
		display("flex"),
		alignItems("center"),
		gap("var(--space-2)"),
		fontSize("var(--font-size-sm)"),
	)
	rule(".goal-pledge-dot",
		width("0.6rem"),
		height("0.6rem"),
		borderRadius("var(--radius-pill)"),
		flexShrink("0"),
	)
	rule(".goal-pledge-name",
		fontWeight("var(--font-weight-semibold)"),
		color("var(--text)"),
	)
	rule(".goal-essential-body",
		margin("0"),
		fontSize("var(--font-size-sm)"),
		color("var(--text)"),
	)
	rule(".goal-essential-hint",
		margin("0"),
		fontSize("var(--font-size-xs)"),
	)
	// Multi-link checklists in the goal editor (accounts / budgets). A bounded, scrolling
	// column of checkbox rows so a household with many accounts doesn't blow out the modal.
	rule(".goal-link-list",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-1)"),
		maxHeight("11rem"),
		overflowY("auto"),
		padding("var(--space-1)"),
		border("var(--border-hairline)"),
		borderRadius("var(--radius-lg)"),
	)
	rule(".goal-link-row",
		display("flex"),
		alignItems("center"),
		gap("var(--space-2)"),
		padding("var(--space-2) var(--space-2)"),
		borderRadius("var(--radius-md)"),
		cursor("pointer"),
	)
	rule(".goal-link-row:hover",
		background("var(--bg-elev)"),
	)
	// Virtual-allocation modal: one row per linked account (name + free balance, then an
	// amount input), and a summary line totalling the earmark against the target.
	rule(".goal-alloc-list",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-2)"),
		margin("var(--space-1) 0"),
	)
	rule(".goal-alloc-row",
		display("flex"),
		alignItems("center"),
		justifyContent("space-between"),
		gap("var(--space-3)"),
		padding("var(--space-2) var(--space-3)"),
		border("var(--border-hairline)"),
		borderRadius("var(--radius-md)"),
		background("color-mix(in srgb, var(--bg-elev) 45%, transparent)"),
	)
	// An amount over the account's free balance: warn tint on the row + input (the
	// save button errors on it — never a silent clamp).
	rule(".goal-alloc-row.is-over",
		borderColor("color-mix(in srgb, var(--warn, #d8a24a) 55%, var(--border))"),
		background("color-mix(in srgb, var(--warn, #d8a24a) 7%, transparent)"),
	)
	rule(".goal-alloc-row.is-over .goal-alloc-input",
		borderColor("var(--warn, #d8a24a)"),
	)
	rule(".goal-alloc-over",
		fontSize("var(--font-size-xs)"),
	)
	// The uncheck-all affordance sits quietly under the list.
	rule(".goal-alloc-clear",
		alignSelf("flex-start"),
		marginTop("var(--space-2)"),
	)
	rule(".goal-alloc-row-main",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-1)"),
		minWidth("0"),
	)
	rule(".goal-alloc-acct",
		fontWeight("var(--font-weight-semibold)"),
		color("var(--text)"),
		overflow("hidden"),
		textOverflow("ellipsis"),
		whiteSpace("nowrap"),
	)
	rule(".goal-alloc-avail",
		fontSize("var(--font-size-xs)"),
		fontVariantNumeric("tabular-nums"),
	)
	// Held-asset tag on non-liquid earmark rows ("Retirement · held asset").
	rule(".goal-alloc-type",
		fontSize("var(--font-size-xs)"),
		whiteSpace("nowrap"),
	)
	// Specific enough (0,3,0) to beat the form's ".acct-edit-form .field { width:100% }"
	// rule, which would otherwise stretch the amount field over the account name.
	rule(".goal-allocate .goal-alloc-row .goal-alloc-input",
		width("9rem"),
		minWidth("9rem"),
		flex("0 0 9rem"),
		textAlign("right"),
		fontVariantNumeric("tabular-nums"),
	)
	rule(".goal-alloc-summary",
		display("flex"),
		alignItems("center"),
		justifyContent("space-between"),
		gap("var(--space-2)"),
		marginTop("var(--space-3)"),
		paddingTop("var(--space-3)"),
		borderTop("1px solid color-mix(in srgb, var(--border) 70%, transparent)"),
		fontWeight("var(--font-weight-semibold)"),
		color("var(--text)"),
	)
	rule(".goal-alloc-cover",
		fontVariantNumeric("tabular-nums"),
		color("var(--up)"),
	)
	// Allocate modal: the master enable toggle row + selectable per-account rows.
	rule(".goal-alloc-enable",
		display("flex"),
		alignItems("flex-start"),
		gap("var(--space-3)"),
		padding("var(--space-3) var(--space-3)"),
		margin("0 0 var(--space-3)"),
		border("var(--border-hairline)"),
		borderRadius("var(--radius-lg)"),
		background("color-mix(in srgb, var(--bg-elev) 40%, transparent)"),
		cursor("pointer"),
	)
	rule(".goal-alloc-enable input",
		marginTop("var(--space-1)"),
		flex("none"),
	)
	rule(".goal-alloc-enable-txt",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-1)"),
	)
	rule(".goal-alloc-enable-title",
		fontWeight("var(--font-weight-semibold)"),
		color("var(--text)"),
	)
	rule(".goal-alloc-row.is-on",
		borderColor("color-mix(in srgb, var(--accent) 45%, var(--border))"),
		background("color-mix(in srgb, var(--accent) 8%, var(--bg-elev))"),
	)
	// Smart-split control: a "total to earmark" field + even/proportional buttons.
	rule(".goal-alloc-split",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-1)"),
		margin("0 0 var(--space-3)"),
		padding("var(--space-3) var(--space-3)"),
		border("var(--border-dashed)"),
		borderRadius("var(--radius-lg)"),
	)
	rule(".goal-alloc-split-row",
		display("flex"),
		alignItems("flex-end"),
		justifyContent("space-between"),
		flexWrap("wrap"),
		gap("var(--space-3)"),
	)
	rule(".goal-alloc-split-field",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-1)"),
		flex("1 1 12rem"),
		minWidth("0"),
	)
	rule(".goal-allocate .goal-alloc-split-field .goal-alloc-total",
		width("100%"),
	)
	rule(".goal-alloc-split-btns",
		display("flex"),
		gap("var(--space-2)"),
		flexShrink("0"),
	)
	rule(".goal-alloc-pick",
		display("flex"),
		alignItems("center"),
		gap("var(--space-3)"),
		flex("1 1 auto"),
		minWidth("0"),
		cursor("pointer"),
	)
	rule(".goal-alloc-pick input",
		flex("none"),
	)
	rule(".goal-alloc-input:disabled",
		opacity("var(--disabled-opacity)"),
		cursor("not-allowed"),
	)
	// Earmark status badge tones (pace-badge base): none = quiet outline, partial = amber,
	// full = accent-green — a glanceable read of how reserved a goal is.
	rule(".earmark-none",
		background("transparent"),
		color("var(--text-faint)"),
		borderColor("var(--border)"),
	)
	rule(".earmark-partial",
		background("rgba(245,158,11,0.14)"),
		color("#d98c00"),
		borderColor("rgba(245,158,11,0.35)"),
	)
	rule("[data-theme=\"light\"] .earmark-partial",
		color("#b45309"),
	)
	rule(".earmark-full",
		background("color-mix(in srgb, var(--up) 16%, transparent)"),
		color("var(--up)"),
		borderColor("color-mix(in srgb, var(--up) 40%, var(--border))"),
	)
	// Goals-page tab strip (Goals · Earmarks) — a pill-segmented control.
	rule(".goals-tabs",
		display("inline-flex"),
		gap("var(--space-1)"),
		padding("var(--space-1)"),
		background("var(--bg-elev)"),
		border("var(--border-hairline)"),
		borderRadius("var(--radius-lg)"),
	)
	rule(".goals-tab",
		padding("var(--space-2) var(--space-4)"),
		border("0"),
		borderRadius("var(--radius-lg)"),
		background("transparent"),
		color("var(--text-dim)"),
		fontSize("var(--font-size-md)"),
		fontWeight("var(--font-weight-semibold)"),
		cursor("pointer"),
		transition("background var(--motion-fast) var(--ease-standard), color var(--motion-fast) var(--ease-standard)"),
	)
	rule(".goals-tab:hover",
		color("var(--text)"),
	)
	rule(".goals-tab.is-active",
		background("var(--accent)"),
		color("#04140c"),
	)
	rule("[data-theme=\"light\"] .goals-tab.is-active",
		color("#ffffff"),
	)
	// --- Earmarks manager (the "Earmarks" tab) ---
	rule(".earmarks-mgr",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-4)"),
	)
	rule(".ea-exp-list",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-1)"),
	)
	rule(".ea-exp-row",
		display("grid"),
		gridTemplateColumns("1fr auto auto"),
		alignItems("center"),
		gap("var(--space-4)"),
		padding("var(--space-2) var(--space-1)"),
		borderBottom("1px solid color-mix(in srgb, var(--border) 55%, transparent)"),
	)
	rule(".ea-exp-head",
		fontSize("var(--font-size-xs)"),
		letterSpacing("0.03em"),
		prop("text-transform", "uppercase"),
		color("var(--text-dim)"),
		fontWeight("var(--font-weight-semibold)"),
	)
	rule(".ea-exp-name",
		fontWeight("var(--font-weight-semibold)"),
		color("var(--text)"),
		overflow("hidden"),
		textOverflow("ellipsis"),
		whiteSpace("nowrap"),
	)
	rule(".ea-exp-earmarked",
		fontVariantNumeric("tabular-nums"),
		color("var(--up)"),
		fontWeight("var(--font-weight-semibold)"),
	)
	rule(".ea-exp-free",
		fontVariantNumeric("tabular-nums"),
		color("var(--text-dim)"),
		fontSize("var(--font-size-md)"),
	)
	rule(".ea-goals",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-3)"),
	)
	rule(".ea-goal",
		border("var(--border-hairline)"),
		borderRadius("var(--radius-lg)"),
		padding("var(--space-3) var(--space-3)"),
		background("color-mix(in srgb, var(--bg-elev) 40%, transparent)"),
	)
	rule(".ea-goal-head",
		display("flex"),
		alignItems("center"),
		flexWrap("wrap"),
		gap("var(--space-2)"),
		marginBottom("var(--space-2)"),
	)
	rule(".ea-goal-name",
		flex("1 1 auto"),
		minWidth("0"),
		fontWeight("var(--font-weight-semibold)"),
		color("var(--text)"),
		overflow("hidden"),
		textOverflow("ellipsis"),
		whiteSpace("nowrap"),
	)
	rule(".ea-goal-rows",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-1)"),
	)
	rule(".ea-row",
		display("grid"),
		gridTemplateColumns("1fr auto auto"),
		alignItems("center"),
		gap("var(--space-3)"),
		padding("var(--space-1) var(--space-2)"),
		borderRadius("var(--radius-md)"),
	)
	rule(".ea-row:hover",
		background("var(--bg)"),
	)
	rule(".ea-row-acct",
		color("var(--text)"),
		overflow("hidden"),
		textOverflow("ellipsis"),
		whiteSpace("nowrap"),
	)
	rule(".ea-row-amt",
		fontVariantNumeric("tabular-nums"),
		fontWeight("var(--font-weight-semibold)"),
		color("var(--text)"),
	)
	rule(".ea-row-del",
		display("grid"),
		placeItems("center"),
		width("26px"),
		height("26px"),
		border("0"),
		borderRadius("var(--radius-md)"),
		background("transparent"),
		color("var(--text-faint)"),
		cursor("pointer"),
		transition("background var(--motion-fast) var(--ease-standard), color var(--motion-fast) var(--ease-standard)"),
	)
	rule(".ea-row-del:hover",
		background("color-mix(in srgb, var(--danger) 14%, transparent)"),
		color("var(--danger)"),
	)
	rule(".ea-empty",
		display("flex"),
		flexDirection("column"),
		alignItems("center"),
		gap("var(--space-2)"),
		padding("var(--space-5) var(--space-4)"),
		textAlign("center"),
	)
	rule(".ea-empty-title",
		margin("0"),
		fontWeight("var(--font-weight-semibold)"),
		fontSize("var(--font-size-lg)"),
		color("var(--text)"),
	)
	// Add-goal modal: a calm 2-column grid, top-aligned so a tall hint never bottom-shifts
	// its row-mates; the lead + hint-bearing fields span the full width via .fg-span.
	rule(".goal-add .form-grid",
		gridTemplateColumns("repeat(2, minmax(0, 1fr))"),
		alignItems("start"),
		gap("var(--space-3) var(--space-4)"),
	)
	rule(".goal-add .fg-span",
		gridColumn("1 / -1"),
	)
	// A checkbox + inline hint row (sinking fund, contribute ledger) with proper spacing
	// and a normal-weight label — replaces the cramped bold .ba-check block.
	rule(".goal-check-row",
		display("flex"),
		alignItems("flex-start"),
		gap("var(--space-2)"),
		cursor("pointer"),
		fontWeight("var(--font-weight-regular)"),
		color("var(--text-dim)"),
		lineHeight("1.4"),
	)
	rule(".goal-check-row input",
		marginTop("var(--space-1)"),
		flex("none"),
	)
	// Contribute modal: a self-contained progress bar (the modal isn't under .bento-goals,
	// so the card-loader styles don't reach it), a quick-fill chip, and the amount row.
	rule(".contrib-loader",
		position("relative"),
		overflow("hidden"),
		height("40px"),
		margin("0 0 var(--space-3)"),
		borderRadius("var(--radius-lg)"),
		border("var(--border-hairline)"),
		background("var(--bg-elev)"),
	)
	rule(".contrib-loader .bar-fill",
		position("absolute"),
		top("0"),
		left("0"),
		bottom("0"),
		height("100%"),
		background("var(--accent)"),
		zIndex("0"),
	)
	rule(".contrib-loader-figs",
		position("relative"),
		zIndex("1"),
		display("flex"),
		alignItems("center"),
		justifyContent("space-between"),
		height("100%"),
		padding("0 var(--space-3)"),
		gap("var(--space-2)"),
	)
	rule(".contrib-saved",
		fontVariantNumeric("tabular-nums"),
		fontSize("var(--font-size-md)"),
		color("var(--text-dim)"),
		prop("text-shadow", "0 1px 3px rgba(0,0,0,0.5)"),
	)
	rule(".contrib-saved .budget-spent",
		color("var(--text)"),
		fontWeight("var(--font-weight-semibold)"),
	)
	rule(".contrib-pct",
		fontVariantNumeric("tabular-nums"),
		fontWeight("var(--font-weight-semibold)"),
		fontSize("var(--font-size-sm)"),
		color("color-mix(in srgb, var(--accent) 40%, #ffffff)"),
		prop("text-shadow", "0 1px 3px rgba(0,0,0,0.5)"),
	)
	rule("[data-theme=\"light\"] .contrib-pct",
		color("color-mix(in srgb, var(--accent) 78%, #000000)"),
		prop("text-shadow", "none"),
	)
	rule(".contrib-amount-row",
		display("flex"),
		alignItems("center"),
		gap("var(--space-2)"),
	)
	rule(".contrib-amount-row .field",
		flex("1 1 auto"),
	)
	rule(".contrib-chip",
		flex("none"),
		padding("var(--space-2) var(--space-3)"),
		border("1px solid color-mix(in srgb, var(--accent) 40%, var(--border))"),
		borderRadius("var(--radius-lg)"),
		background("color-mix(in srgb, var(--accent) 10%, transparent)"),
		color("var(--accent)"),
		fontWeight("var(--font-weight-semibold)"),
		fontSize("var(--font-size-md)"),
		whiteSpace("nowrap"),
		cursor("pointer"),
		transition("background var(--motion-fast) var(--ease-standard), border-color var(--motion-fast) var(--ease-standard)"),
	)
	rule(".contrib-chip:hover",
		background("color-mix(in srgb, var(--accent) 18%, transparent)"),
		borderColor("var(--accent)"),
	)
	rule(".goal-todo",
		display("flex"),
		alignItems("center"),
		gap("var(--space-2)"),
		padding("var(--space-1) var(--space-1)"),
		borderRadius("var(--radius-md)"),
	)
	rule(".goal-todo:hover",
		background("var(--bg)"),
	)
	rule(".goal-todo-check",
		flex("none"),
		width("18px"),
		height("18px"),
		borderRadius("var(--radius-pill)"),
		border("1.5px solid var(--border-strong)"),
		background("transparent"),
		cursor("pointer"),
		display("grid"),
		placeItems("center"),
		color("#04140c"),
		transition("border-color var(--motion-fast) var(--ease-standard), background var(--motion-fast) var(--ease-standard)"),
	)
	rule(".goal-todo-check:hover",
		borderColor("var(--accent)"),
	)
	rule(".goal-todo-check.is-done",
		background("var(--accent)"),
		borderColor("var(--accent)"),
	)
	rule(".goal-todo-title",
		fontSize("var(--font-size-md)"),
		color("var(--text)"),
		overflowWrap("anywhere"),
	)
	rule(".goal-todo-title.is-done",
		textDecoration("line-through"),
		color("var(--text-faint)"),
	)
	rule(".goal-todo-add",
		display("inline-flex"),
		alignItems("center"),
		gap("var(--space-1)"),
		alignSelf("flex-start"),
		marginTop("var(--space-1)"),
		padding("var(--space-1) var(--space-2)"),
		background("transparent"),
		border("var(--border-dashed)"),
		borderRadius("var(--radius-md)"),
		color("var(--text-dim)"),
		fontSize("var(--font-size-sm)"),
		cursor("pointer"),
		transition("border-color var(--motion-fast) var(--ease-standard), color var(--motion-fast) var(--ease-standard)"),
	)
	rule(".goal-todo-add:hover",
		borderColor("var(--accent)"),
		color("var(--accent)"),
	)
	// --- /budgets visual polish. Scoped to .bento-budgets so the shared .budget /
	// .bar / .budget-sub styles used on other screens (allocate, goals, reports) stay
	// untouched. Each budget becomes an elevated meter-card with a state-colored left
	// stripe, a prominent gradient progress bar over a visible track (so 0%/low budgets
	// no longer vanish into the background), and a tinted percent chip. ---
	// The summary "loader": a big spent-of-budgeted progress bar with the spent/budgeted/
	// left figures rendered inside it. The fill sits behind the figures (z-index) and its
	// width tracks the spent percentage; the figures stay legible over both fill and track.
	rule(".budget-loader",
		position("relative"),
		overflow("hidden"),
		borderRadius("var(--radius-lg)"),
		border("var(--border-hairline)"),
		background("color-mix(in srgb, var(--bg-elev) 42%, transparent)"),
		minHeight("104px"),
		marginBottom("var(--space-4)"),
	)
	rule(".budget-loader.is-over",
		borderColor("color-mix(in srgb, var(--danger) 32%, var(--border))"),
	)
	rule(".budget-loader-fill",
		position("absolute"),
		top("0"),
		left("0"),
		bottom("0"),
		width("0"),
		background("linear-gradient(90deg, color-mix(in srgb, var(--accent) 30%, transparent), color-mix(in srgb, var(--accent) 15%, transparent))"),
		borderRight("2px solid color-mix(in srgb, var(--accent) 70%, transparent)"),
		transition("width var(--motion-data) var(--var(--ease-standard)-standard)"),
		zIndex("0"),
	)
	rule(".budget-loader-fill.is-near",
		background("linear-gradient(90deg, color-mix(in srgb, #f59e0b 30%, transparent), color-mix(in srgb, #f59e0b 15%, transparent))"),
		borderRight("2px solid #f59e0b"),
	)
	rule(".budget-loader-fill.is-over",
		background("linear-gradient(90deg, color-mix(in srgb, var(--danger) 34%, transparent), color-mix(in srgb, var(--danger) 18%, transparent))"),
		borderRight("2px solid var(--danger)"),
	)
	rule(".budget-loader-figs",
		position("relative"),
		zIndex("1"),
		display("flex"),
		alignItems("center"),
		justifyContent("space-between"),
		gap("var(--space-4)"),
		minHeight("104px"),
		padding("0 var(--space-5)"),
	)
	rule(".budget-loader-fig",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-1)"),
		minWidth("0"),
	)
	rule(".budget-loader-fig.is-right",
		alignItems("flex-end"),
		textAlign("right"),
	)
	rule(".budget-loader-label",
		color("var(--text-dim)"),
		fontSize("var(--font-size-xs)"),
		textTransform("uppercase"),
		letterSpacing("0.06em"),
	)
	rule(".budget-loader-value",
		// Serif display numerals, matching the hero figures on every other page
		// (rpt-hero-value etc.) — this is the app's clearest typographic signature,
		// so the budgets/goals summary tiles must speak it too.
		prop("font-family", "var(--font-serif)"),
		fontSize("var(--font-size-2xl)"),
		fontWeight("var(--font-weight-semibold)"),
		letterSpacing("-0.015em"),
		prop("font-variant-numeric", "tabular-nums"),
		whiteSpace("nowrap"),
		prop("text-shadow", "0 1px 4px rgba(0,0,0,0.35)"),
	)
	rule(".budget-loader-value.is-hero",
		fontSize("var(--font-size-hero)"),
		fontWeight("var(--font-weight-semibold)"),
	)
	rule(".budget-loader-value.pos",
		color("var(--money-positive)"),
	)
	rule(".budget-loader-value.neg",
		color("var(--money-negative)"),
	)
	// Per-card "loader": a taller progress bar that holds the spent/limit amount (left)
	// and the percent (right) inside it, so the card header is free for just the title.
	rule(".bento-budgets .budget-card-loader",
		position("relative"),
		overflow("hidden"),
		height("42px"),
		margin("var(--space-2) 0 var(--space-3)"),
		borderRadius("var(--radius-lg)"),
		border("var(--border-hairline)"),
		background("var(--bg-elev)"),
	)
	rule(".bento-budgets .budget-card-loader .bar-fill",
		position("absolute"),
		top("0"),
		left("0"),
		bottom("0"),
		height("100%"),
		borderRadius("0"),
		boxShadow("none"),
		zIndex("0"),
	)
	// XC4: the committed segment — a muted, hatched accent band sitting just past the
	// spent fill, showing the slice of remaining money already claimed by recurring
	// commitments. Deliberately quiet so the primary fill still reads at a glance.
	rule(".bento-budgets .budget-card-loader .bar-committed",
		position("absolute"),
		top("0"),
		bottom("0"),
		height("100%"),
		zIndex("0"),
		prop("background", "repeating-linear-gradient(45deg, color-mix(in srgb, var(--accent) 30%, transparent) 0, color-mix(in srgb, var(--accent) 30%, transparent) 6px, color-mix(in srgb, var(--accent) 16%, transparent) 6px, color-mix(in srgb, var(--accent) 16%, transparent) 12px)"),
	)
	rule(".bento-budgets .budget-card-loader-figs",
		position("relative"),
		zIndex("1"),
		display("flex"),
		alignItems("center"),
		justifyContent("space-between"),
		height("100%"),
		padding("0 var(--space-3)"),
		gap("var(--space-2)"),
	)
	rule(".bento-budgets .budget-card-loader .budget-amount",
		fontVariantNumeric("tabular-nums"),
		fontSize("var(--font-size-md)"),
		fontWeight("var(--font-weight-regular)"),
		color("var(--text-dim)"),
		prop("text-shadow", "0 1px 3px rgba(0,0,0,0.5)"),
	)
	rule(".bento-budgets .budget-card-loader .budget-amount .budget-spent",
		color("var(--text)"),
		fontWeight("var(--font-weight-semibold)"),
	)
	// Budget cards lay out in a responsive grid — each a compact 1-column block (several
	// per row) instead of a full-width bar. auto-fill + minmax keeps them readable and
	// reflows to fewer columns as the surface narrows.
	rule(".bento-budgets .budget-grid",
		display("grid"),
		gridTemplateColumns("repeat(auto-fill, minmax(320px, 1fr))"),
		gap("var(--space-3)"),
	)
	rule(".bento-budgets .budget",
		position("relative"),
		display("flex"),
		flexDirection("column"),
		minHeight("210px"),
		padding("var(--space-4) var(--space-4) var(--space-4)"),
		margin("0"),
		border("var(--border-hairline)"),
		borderRadius("var(--radius-lg)"),
		background("color-mix(in srgb, var(--bg-elev) 48%, transparent)"),
		boxShadow("inset 5px 0 0 var(--accent)"),
		transition("transform var(--motion-base) var(--ease-standard), border-color var(--motion-base) var(--ease-standard), background var(--motion-base) var(--ease-standard), box-shadow var(--motion-base) var(--ease-standard)"),
	)
	// "Last month's spend" overline tag: a small accent chip above the main bar that names
	// it as last month's — so when the overlay is on, the tile reads as last month's
	// picture (the big bar carries last period's figures) rather than this month's.
	rule(".bento-budgets .budget-lastmonth-tag",
		alignSelf("flex-start"),
		margin("var(--space-1) 0 var(--space-1)"),
		padding("var(--space-1) var(--space-2)"),
		borderRadius("var(--radius-md)"),
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		letterSpacing("0.09em"),
		textTransform("uppercase"),
		color("var(--accent)"),
		background("color-mix(in srgb, var(--accent) 13%, transparent)"),
	)
	rule(".bento-budgets .budget:first-child",
		borderTop("var(--border-hairline)"),
	)
	rule(".bento-budgets .budget:hover",
		borderColor("color-mix(in srgb, var(--accent) 34%, var(--border))"),
		background("color-mix(in srgb, var(--bg-elev) 85%, transparent)"),
		transform("translateY(-1px)"),
		boxShadow("inset 5px 0 0 var(--accent), 0 10px 28px -16px rgba(0,0,0,0.75)"),
	)
	rule(".bento-budgets .budget.is-near, .bento-budgets .budget.is-risk",
		boxShadow("inset 5px 0 0 #f59e0b"),
	)
	rule(".bento-budgets .budget.is-near:hover, .bento-budgets .budget.is-risk:hover",
		boxShadow("inset 5px 0 0 #f59e0b, 0 10px 28px -16px rgba(0,0,0,0.75)"),
	)
	rule(".bento-budgets .budget.is-over",
		// Confine "over budget" to the left accent bar + the progress fill — a full-card
		// red wash otherwise fights the amber pace copy ("Running $X hot") layered on top.
		// This mirrors the at-risk (amber) card, which keeps a neutral body.
		boxShadow("inset 5px 0 0 var(--danger)"),
	)
	rule(".bento-budgets .budget.is-over:hover",
		borderColor("color-mix(in srgb, var(--danger) 36%, var(--border))"),
		boxShadow("inset 5px 0 0 var(--danger), 0 10px 28px -16px rgba(0,0,0,0.75)"),
	)
	rule(".bento-budgets .budget-head",
		display("flex"),
		alignItems("center"),
		justifyContent("space-between"),
		flexWrap("wrap"),
		gap("var(--space-2) var(--space-3)"),
		marginBottom("var(--space-2)"),
	)
	rule(".bento-budgets .budget-head-main",
		display("flex"),
		alignItems("baseline"),
		gap("var(--space-2)"),
		minWidth("0"),
		flex("1 1 auto"),
	)
	// Actions are the card's footer: pinned to the bottom (margin-top:auto) with a hairline
	// separator, wrapping within the compact card. Slightly dimmed at rest, full on hover.
	rule(".bento-budgets .budget-actions",
		display("flex"),
		alignItems("center"),
		flexWrap("wrap"),
		gap("var(--space-2)"),
		marginTop("auto"),
		paddingTop("var(--space-3)"),
		borderTop("1px solid color-mix(in srgb, var(--border) 70%, transparent)"),
		opacity("0.85"),
		transition("opacity var(--motion-fast) var(--ease-standard)"),
	)
	rule(".bento-budgets .budget:hover .budget-actions, .bento-budgets .budget:focus-within .budget-actions",
		opacity("1"),
	)
	rule(".bento-budgets .budget-actions .btn, .bento-budgets .budget-actions .btn-del",
		flexShrink("0"),
		whiteSpace("nowrap"),
	)
	// The ⋯ overflow (destructive actions) anchors the far right of the action row.
	rule(".bento-budgets .budget-actions .add-wrap",
		marginLeft("auto"),
	)
	// Name-first hierarchy: the category name is the card title.
	rule(".bento-budgets .budget .row-desc",
		flex("1 1 auto"),
		minWidth("0"),
		overflow("hidden"),
		textOverflow("ellipsis"),
		whiteSpace("nowrap"),
		fontWeight("var(--font-weight-semibold)"),
		fontSize("var(--font-size-lg)"),
		color("var(--text)"),
	)
	// The spent/limit amount is secondary context: muted, tabular, pushed right of the
	// title; only the spent figure carries foreground weight.
	rule(".bento-budgets .budget-head-main .budget-amount",
		flexShrink("0"),
		marginLeft("auto"),
		fontVariantNumeric("tabular-nums"),
		fontSize("var(--font-size-md)"),
		fontWeight("var(--font-weight-regular)"),
		color("var(--text-dim)"),
	)
	rule(".bento-budgets .budget-amount .budget-spent",
		color("var(--text)"),
		fontWeight("var(--font-weight-semibold)"),
	)
	rule(".bento-budgets .budget-drill",
		textDecoration("underline dotted"),
		textUnderlineOffset("3px"),
	)
	rule(".bento-budgets .budget-drill:hover",
		color("var(--accent)"),
	)
	// Percent chip: brighter, legible text on a stronger health tint (the old dark-green
	// on dark-green failed at a glance).
	rule(".bento-budgets .budget-pct",
		display("inline-flex"),
		alignItems("center"),
		fontVariantNumeric("tabular-nums"),
		fontWeight("var(--font-weight-semibold)"),
		fontSize("var(--font-size-xs)"),
		letterSpacing("0.01em"),
		padding("var(--space-1) var(--space-2)"),
		borderRadius("var(--radius-pill)"),
		flexShrink("0"),
		color("color-mix(in srgb, var(--accent) 45%, #ffffff)"),
		background("color-mix(in srgb, var(--accent) 26%, transparent)"),
		whiteSpace("nowrap"),
	)
	rule(".bento-budgets .budget.is-near .budget-pct, .bento-budgets .budget.is-risk .budget-pct",
		color("#fbbf24"),
		background("color-mix(in srgb, #f59e0b 26%, transparent)"),
	)
	rule(".bento-budgets .budget.is-over .budget-pct",
		color("color-mix(in srgb, var(--danger) 42%, #ffffff)"),
		background("color-mix(in srgb, var(--danger) 26%, transparent)"),
	)
	// The progress bar is the card's centerpiece: tall, rounded, over a clearly visible
	// track so even a 0%/low budget reads at a glance.
	rule(".bento-budgets .bar",
		height("16px"),
		background("color-mix(in srgb, var(--text) 9%, transparent)"),
		border("0"),
		borderRadius("var(--radius-lg)"),
		margin("0 0 var(--space-2)"),
	)
	rule(".bento-budgets .bar-fill",
		borderRadius("var(--radius-lg)"),
		background("linear-gradient(90deg, color-mix(in srgb, var(--accent) 70%, #000000), var(--accent))"),
		boxShadow("0 0 12px -1px color-mix(in srgb, var(--accent) 55%, transparent)"),
	)
	rule(".bento-budgets .bar-fill.near",
		background("linear-gradient(90deg, #d97706, #f59e0b)"),
		boxShadow("0 0 12px -1px color-mix(in srgb, #f59e0b 50%, transparent)"),
	)
	rule(".bento-budgets .bar-fill.over",
		background("linear-gradient(90deg, color-mix(in srgb, var(--danger) 70%, #000000), var(--danger))"),
		boxShadow("0 0 12px -1px color-mix(in srgb, var(--danger) 55%, transparent)"),
	)
	// A single quiet metadata line below the bar (status · remaining · period); the
	// redundant "% used" line is gone (the bar + chip carry that).
	rule(".bento-budgets .budget > .budget-sub:first-of-type",
		fontSize("var(--font-size-sm)"),
		color("var(--text-dim)"),
		marginTop("0"),
	)
	// Make "Left" the dominant summary figure — it's the number that matters most, so
	// it outsizes Spent/Budgeted (critique #4).
	rule(".bento-budgets .stat-value.is-hero",
		fontSize("var(--font-size-hero)"),
	)
	// Toolbar: ONE left-justified group — the method + sort pickers and the actions all
	// packed together from the left with a uniform gap (not split into a left picker
	// cluster and a right action cluster). The primary "+ Add budget" is last in the
	// markup, so it sits at the right end of the group.
	rule(".bento-budgets .budgets-toolbar",
		display("flex"),
		alignItems("center"),
		justifyContent("flex-start"),
		flexWrap("wrap"),
		gap("var(--space-2)"),
	)
	rule(".bento-budgets .budgets-toolbar-method, .bento-goals .budgets-toolbar-method",
		display("flex"),
		alignItems("center"),
		gap("var(--space-2)"),
		minWidth("0"),
		flexShrink("1"),
	)
	rule(".bento-budgets .budgets-toolbar-label, .bento-goals .budgets-toolbar-label",
		fontSize("var(--font-size-sm)"),
		fontWeight("var(--font-weight-semibold)"),
		color("var(--text-dim)"),
		whiteSpace("nowrap"),
	)
	rule(".bento-budgets .budgets-method-select, .bento-goals .budgets-method-select",
		width("auto"),
		minWidth("0"),
		maxWidth("280px"),
	)
	rule(".bento-budgets .budgets-toolbar-actions",
		display("flex"),
		alignItems("center"),
		flexWrap("nowrap"),
		flexShrink("0"),
		gap("var(--space-2)"),
	)
	rule(".bento-ledger .txn-table",
		tableLayout("fixed"),
		width("100%"),
	)
	rule(".bento-ledger .txn-table th, .bento-ledger .txn-table td",
		overflow("hidden"),
		textOverflow("ellipsis"),
		whiteSpace("nowrap"),
	)
	rule(".w",
		position("relative"),
		background("#121214"),
		border("1px solid #34343a"),
		overflow("hidden"),
		display("flex"),
		flexDirection("column"),
		transition("border-color var(--motion-fast) var(--ease-standard)"),
		willChange("transform"),
	)
	rule(".w:hover",
		borderColor("#44444c"),
	)
	rule(".w.drag",
		opacity(".35 !important"),
		cursor("grabbing"),
	)
	rule("[data-bento-dragging] .bento",
		cursor("grabbing"),
	)
	rule("[data-bento-dragging] .bento .w:not(.drag)",
		transition("border-color var(--motion-fast) var(--ease-standard), box-shadow var(--motion-fast) var(--ease-standard)"),
	)
	rule(".ghandle",
		position("absolute"),
		top("7px"),
		right("40px"),
		zIndex("3"),
		color("#5a5a64"),
		cursor("grab"),
		fontSize("var(--font-size-lg)"),
		lineHeight("1"),
	)
	rule(".ghandle:active",
		cursor("grabbing"),
	)
	rule(".gear-inline",
		marginLeft("auto"),
		color("#5a5a64"),
		background("transparent"),
		border("0"),
		cursor("pointer"),
		fontSize("var(--font-size-lg)"),
		lineHeight("1"),
		transition("color var(--motion-fast) var(--ease-standard)"),
	)
	rule(".w:hover .gear-inline, .w:focus-within .gear-inline",
		color("#9a9aa2"),
	)
	rule(".gear-inline:hover",
		color("#f4f4f5"),
	)
	rule(".gear-abs",
		position("absolute"),
		top("7px"),
		right("16px"),
		zIndex("3"),
		color("#5a5a64"),
		background("transparent"),
		border("0"),
		cursor("pointer"),
		fontSize("var(--font-size-lg)"),
		lineHeight("1"),
	)
	rule(".gear-abs:hover",
		color("#f4f4f5"),
	)
	rule(".gear-inline, .gear-abs",
		transition("color var(--motion-fast) var(--ease-standard), transform var(--wonder-dur-fast) var(--wonder-var(--ease-standard))"),
	)
	rule(".seg",
		display("inline-flex"),
		background("var(--bg-elev)"),
		border("var(--border-hairline)"),
		borderRadius("var(--radius-sm)"),
		padding("var(--space-1)"),
		position("relative"),
	)
	rule(".seg-pill",
		position("absolute"),
		top("2px"),
		bottom("2px"),
		left("0"),
		width("0"),
		background("color-mix(in srgb, var(--accent) 18%, var(--bg-card))"),
		borderRadius("var(--radius-sm)"),
		opacity("0"),
		pointerEvents("none"),
		zIndex("0"),
		transition("transform var(--motion-base) var(--ease-standard), width var(--motion-base) var(--ease-standard), opacity var(--motion-fast) var(--ease-standard)"),
		boxShadow("0 1px 2px rgba(0,0,0,0.18)"),
	)
	rule(".seg-btn",
		padding("var(--space-1) var(--space-3)"),
		borderRadius("var(--radius-sm)"),
		fontSize("var(--font-size-md)"),
		color("var(--text-dim)"),
		background("transparent"),
		border("0"),
		cursor("pointer"),
		position("relative"),
		zIndex("1"),
	)
	rule(".seg-btn:hover",
		color("var(--text)"),
	)
	rule(".seg-btn.active",
		background("transparent"),
		color("var(--text)"),
	)
	ruleMedia("(prefers-reduced-motion: reduce)", ".seg-pill",
		transition("none"),
	)
	rule(".rcap",
		fontSize("var(--font-size-xs)"),
		textTransform("uppercase"),
		letterSpacing(".12em"),
		color("var(--text-faint)"),
	)
	rule(".rpill",
		display("inline-flex"),
		alignItems("center"),
		background("var(--bg-elev)"),
		border("var(--border-hairline)"),
		borderRadius("var(--radius-sm)"),
		padding("var(--space-1) var(--space-1)"),
	)
	rule(".rstep",
		background("transparent"),
		border("0"),
		color("var(--text-dim)"),
		cursor("pointer"),
		padding("0 var(--space-1)"),
		fontSize("var(--font-size-lg)"),
		lineHeight("1"),
	)
	rule(".rstep:hover",
		color("var(--text)"),
	)
	rule(".rlabel",
		minWidth("128px"),
		textAlign("center"),
		fontSize("var(--font-size-sm)"),
	)
	rule(".rz",
		position("absolute"),
		zIndex("6"),
		opacity("0"),
		pointerEvents("none"),
		border("0"),
		padding("0"),
		background("transparent"),
		color("#d4d4d8"),
		transition("opacity var(--motion-fast) var(--ease-standard), background var(--motion-fast) var(--ease-standard), color var(--motion-fast) var(--ease-standard)"),
	)
	rule(".w:hover .rz, .w:focus-within .rz, .w:focus-visible .rz",
		opacity(".9"),
		pointerEvents("auto"),
	)
	rule(".rz[data-dir=\"l\"], .rz[data-dir=\"r\"]",
		top("24px"),
		bottom("8px"),
		width("16px"),
		cursor("ew-resize"),
	)
	rule(".rz[data-dir=\"l\"]",
		left("0"),
	)
	rule(".rz[data-dir=\"r\"]",
		right("0"),
	)
	rule(".rz[data-dir=\"t\"], .rz[data-dir=\"b\"]",
		left("34px"),
		right("34px"),
		height("16px"),
		cursor("ns-resize"),
	)
	rule(".rz[data-dir=\"t\"]",
		top("0"),
	)
	rule(".rz[data-dir=\"b\"]",
		bottom("0"),
	)
	rule(".rz::before",
		content("\"\""),
		position("absolute"),
		borderRadius("var(--radius-pill)"),
		background("rgba(212,212,216,.62)"),
		boxShadow("0 0 0 1px rgba(244,244,245,.12), 0 6px 18px rgba(0,0,0,.28)"),
	)
	rule(".rz[data-dir=\"l\"]::before, .rz[data-dir=\"r\"]::before",
		top("50%"),
		width("3px"),
		height("min(44px,42%)"),
		transform("translateY(-50%)"),
	)
	rule(".rz[data-dir=\"l\"]::before",
		left("4px"),
	)
	rule(".rz[data-dir=\"r\"]::before",
		right("4px"),
	)
	rule(".rz[data-dir=\"t\"]::before, .rz[data-dir=\"b\"]::before",
		left("50%"),
		width("min(48px,42%)"),
		height("3px"),
		transform("translateX(-50%)"),
	)
	rule(".rz[data-dir=\"t\"]::before",
		top("4px"),
	)
	rule(".rz[data-dir=\"b\"]::before",
		bottom("4px"),
	)
	rule(".rz[data-dir=\"l\"]::after, .rz[data-dir=\"r\"]::after",
		content("\"\""),
		position("absolute"),
		top("50%"),
		width("0"),
		height("0"),
		transform("translateY(-50%)"),
		borderTop("4px solid transparent"),
		borderBottom("4px solid transparent"),
	)
	rule(".rz[data-dir=\"l\"]::after",
		left("3px"),
		borderRight("5px solid currentColor"),
	)
	rule(".rz[data-dir=\"r\"]::after",
		right("3px"),
		borderLeft("5px solid currentColor"),
	)
	rule(".rz[data-dir=\"t\"]::after, .rz[data-dir=\"b\"]::after",
		content("\"\""),
		position("absolute"),
		left("50%"),
		width("0"),
		height("0"),
		transform("translateX(-50%)"),
		borderLeft("4px solid transparent"),
		borderRight("4px solid transparent"),
	)
	rule(".rz[data-dir=\"t\"]::after",
		top("3px"),
		borderBottom("5px solid currentColor"),
	)
	rule(".rz[data-dir=\"b\"]::after",
		bottom("3px"),
		borderTop("5px solid currentColor"),
	)
	rule(".rz:hover, .rz:focus-visible",
		opacity("1"),
		color("#fff"),
		background("rgba(244,244,245,.045)"),
	)
	rule(".rz:focus-visible",
		outline("2px solid var(--accent)"),
		outlineOffset("2px"),
	)
	rule(".rz:hover::before, .rz:focus-visible::before",
		background("rgba(244,244,245,.78)"),
	)
	rule(".rz.off",
		opacity("0 !important"),
		pointerEvents("none !important"),
	)
	rule("main.cf-scroll",
		scrollbarWidth("thin"),
		scrollbarColor("#34343a transparent"),
		scrollBehavior("smooth"),
		// Bottom clearance for the fixed corner controls (scroll-to-top, the PWA
		// install button): without it they sit ON the last row of content —
		// e.g. covering a pager's Next button at the end of a page.
		prop("padding-bottom", "var(--space-8)"),
	)
	rule("main.cf-scroll::-webkit-scrollbar",
		width("11px"),
	)
	rule("main.cf-scroll::-webkit-scrollbar-track",
		background("transparent"),
	)
	rule("main.cf-scroll::-webkit-scrollbar-thumb",
		background("#2d2d33"),
		borderRadius("var(--radius-pill)"),
		border("3px solid #0e0e0f"),
		backgroundClip("padding-box"),
	)
	rule("main.cf-scroll::-webkit-scrollbar-thumb:hover",
		background("#44444c"),
	)
	rule("main.cf-scroll::-webkit-scrollbar-thumb:active",
		background("#55555e"),
	)
	rule(".flip-backdrop",
		position("fixed"),
		inset("0"),
		background("rgba(4,4,6,.6)"),
		backdropFilter("blur(0px)"),
		display("grid"),
		placeItems("center"),
		opacity("0"),
		pointerEvents("none"),
		transition("opacity var(--motion-slow) var(--wonder-var(--ease-standard)), backdrop-filter var(--wonder-dur-slow) var(--wonder-var(--ease-standard))"),
	)
	rule(".flip-backdrop.show",
		opacity("1"),
		pointerEvents("auto"),
		backdropFilter("blur(calc(3px * var(--wonder-on)))"),
	)
	rule(".flip-wrap",
		width("384px"),
		maxWidth("92vw"),
		height("470px"),
		maxHeight("86vh"),
		perspective("1500px"),
		// The shadow belongs to the wrap, not the flipping face. The face sits in a preserve-3d
		// layer, which clips its box-shadow to a hard-edged rectangle just outside the card.
		borderRadius("var(--radius-sm)"),
		boxShadow("0 30px 70px -20px rgba(0,0,0,.75)"),
	)
	rule(".flip-inner",
		position("relative"),
		width("100%"),
		height("100%"),
		transformStyle("preserve-3d"),
		transition("transform var(--motion-narrative) var(--var(--ease-standard)-standard)"),
		transform("rotateY(0) scale(.86)"),
	)
	rule(".flip-inner.flipped",
		transform("rotateY(180deg) scale(1)"),
	)
	rule(".flip-face",
		position("absolute"),
		inset("0"),
		backfaceVisibility("hidden"),
		border("1px solid #34343a"),
		borderRadius("var(--radius-sm)"),
		background("#121214"),
		overflow("hidden"),
		display("flex"),
		flexDirection("column"),
	)
	rule(".flip-back",
		transform("rotateY(180deg)"),
	)
	rule(".set-h",
		display("flex"),
		alignItems("center"),
		gap("var(--space-2)"),
		padding("var(--space-4) var(--space-4)"),
		borderBottom("var(--border-hairline)"),
	)
	rule(".set-h h3",
		fontFamily("var(--font-serif)"),
		fontSize("var(--font-size-lg)"),
		fontWeight("var(--font-weight-semibold)"),
		flex("1"),
		textAlign("center"),
	)
	rule(".set-close",
		background("transparent"),
		border("0"),
		color("var(--text-dim)"),
		cursor("pointer"),
		fontSize("var(--font-size-lg)"),
		width("1.5rem"),
		lineHeight("1"),
	)
	rule(".set-close:hover",
		color("var(--text)"),
	)
	rule(".set-body",
		flex("1"),
		overflowY("auto"),
		padding("var(--space-4) var(--space-4) var(--space-5)"),
		scrollbarWidth("thin"),
		scrollbarColor("var(--border) transparent"),
	)
	rule(".set-body::-webkit-scrollbar",
		width("9px"),
	)
	rule(".set-body::-webkit-scrollbar-thumb",
		background("var(--border)"),
		borderRadius("var(--radius-pill)"),
		border("2px solid var(--bg-card)"),
	)
	// Flush body: the scroll padding is dropped and the single form/body child fills the
	// full height as a flex column, so it can split into a scrolling field region
	// (.modal-scroll) and a pinned action bar (.modal-foot) that never scrolls off.
	rule(".set-body-flush",
		padding("0"),
		overflow("hidden"),
		display("flex"),
		flexDirection("column"),
	)
	rule(".set-body-flush > *",
		flex("1"),
		minHeight("0"),
		display("flex"),
		flexDirection("column"),
		gap("0"),
	)
	// The form roots carry their own min-height:100%/gap for the non-flush layout; inside
	// a flush body the flex chain owns sizing, so neutralize them or the fields overflow
	// and push the footer off the panel.
	rule(".set-body-flush > .acct-edit-form, .set-body-flush > form, .set-body-flush > .form-grid",
		minHeight("0"),
		gap("0"),
	)
	rule(".modal-scroll",
		flex("1"),
		minHeight("0"),
		overflowY("auto"),
		display("flex"),
		flexDirection("column"),
		gap("var(--space-3)"),
		padding("var(--space-4) var(--space-4) var(--space-4)"),
		scrollbarWidth("thin"),
		scrollbarColor("#34343a transparent"),
	)
	rule(".modal-scroll::-webkit-scrollbar",
		width("9px"),
	)
	rule(".modal-scroll::-webkit-scrollbar-thumb",
		background("#2d2d33"),
		borderRadius("var(--radius-pill)"),
		border("2px solid #121214"),
	)
	// The pinned modal footer hardcoded dark hexes, so in LIGHT mode it painted a
	// black bar under a white panel — every FlushBody modal, not just one. Tokens
	// resolve per theme; a literal cannot (the token-fallback landmine class).
	rule(".modal-foot",
		flexShrink("0"),
		display("flex"),
		justifyContent("flex-end"),
		gap("var(--space-2)"),
		padding("var(--space-3) var(--space-4)"),
		borderTop("var(--border-hairline)"),
		background("var(--bg-card)"),
	)
	// When a category/auto-budget list is the modal body's own scroll content (a direct
	// child of .modal-scroll), drop its independent max-height/scroll so .modal-scroll is
	// the single scroll region — no nested scrollbars. Nested pickers inside the add/edit
	// forms are NOT direct children, so they keep their own bounded box.
	rule(".modal-scroll > .autobudget-rows, .modal-scroll > .budgetcats-list",
		maxHeight("none"),
		overflowY("visible"),
	)
	rule(".set-label",
		fontSize("var(--font-size-xs)"),
		textTransform("uppercase"),
		letterSpacing(".12em"),
		color("var(--text-faint)"),
		margin("var(--space-3) 0 var(--space-1)"),
	)
	rule(".toggle-row",
		display("flex"),
		alignItems("center"),
		justifyContent("space-between"),
		padding("var(--space-2) 0"),
		// The standard hairline token — the old near-black #1f1f22 was invisible on the
		// dark surface, so long toggle lists read as one undivided wall.
		borderBottom("var(--border-hairline)"),
		fontSize("var(--font-size-md)"),
	)
	// A bounded, ruled block for the settings module-visibility list (top cap; the rows
	// carry their own dividers) so it scans as a discrete group, not loose text.
	rule(".set-toggle-list",
		borderTop("var(--border-hairline)"),
		marginTop("var(--space-2)"),
	)
	rule(".switch",
		width("40px"),
		height("24px"),
		borderRadius("var(--radius-pill)"),
		background("color-mix(in srgb, var(--text-dim) 28%, var(--bg-elev))"),
		outline("1px solid var(--control-border)"),
		position("relative"),
		cursor("pointer"),
		transition("background var(--motion-base)"),
		flexShrink("0"),
	)
	rule(".switch::after",
		content("\"\""),
		position("absolute"),
		top("3px"),
		left("3px"),
		width("18px"),
		height("18px"),
		borderRadius("var(--radius-pill)"),
		background("color-mix(in srgb, var(--text) 78%, var(--bg-card))"),
		transition("var(--motion-base)"),
	)
	rule(".switch::after",
		transition("left var(--motion-standard) var(--var(--ease-standard)-standard), background var(--motion-standard) var(--var(--ease-standard)-standard)"),
	)
	rule(".switch.on",
		background("var(--accent)"),
		outline("1px solid color-mix(in srgb, var(--accent) 60%, transparent)"),
	)
	rule(".switch.on::after",
		left("19px"),
		background("var(--primary-button-ink, #ffffff)"),
	)
	rule(".swatch",
		width("24px"),
		height("24px"),
		borderRadius("var(--radius-md)"),
		cursor("pointer"),
		border("2px solid transparent"),
		transition("border-color var(--motion-fast) var(--ease-standard)"),
	)
	rule(".swatch:hover",
		borderColor("var(--text-faint)"),
	)
	rule(".swatch.sel",
		borderColor("var(--text)"),
	)
	rule(".set-input",
		width("100%"),
		padding("var(--space-2) var(--space-3)"),
		background("var(--bg-elev)"),
		border("var(--border-hairline)"),
		borderRadius("var(--radius-sm)"),
		color("var(--text)"),
		font("inherit"),
	)
	rule(".set-foot",
		padding("var(--space-3) var(--space-4)"),
		borderTop("var(--border-hairline)"),
		display("flex"),
		flexShrink("0"),
		gap("var(--space-2)"),
		justifyContent("flex-end"),
	)
	rule(".set-btn",
		minWidth("96px"),
		padding("var(--btn-py, var(--space-2)) var(--space-4)"),
		minHeight("44px"),
		borderRadius("var(--radius-sm)"),
		cursor("pointer"),
		fontSize("var(--font-size-md)"),
		display("inline-flex"),
		alignItems("center"),
		justifyContent("center"),
	)
	rule(".set-btn.save",
		background("color-mix(in srgb, var(--accent) 72%, #000 28%)"),
		border("1px solid color-mix(in srgb, var(--accent) 72%, #000 28%)"),
		color("#ffffff"),
		fontWeight("var(--font-weight-semibold)"),
	)
	rule(".set-btn.save:hover",
		background("color-mix(in srgb, var(--accent) 62%, #000 38%)"),
		borderColor("color-mix(in srgb, var(--accent) 62%, #000 38%)"),
		color("#ffffff"),
	)
	rule(".set-btn.cancel",
		background("transparent"),
		border("var(--border-hairline)"),
		color("var(--text-dim)"),
		fontWeight("var(--font-weight-medium)"),
	)
	rule(".set-btn.cancel:hover",
		color("var(--text)"),
		borderColor("var(--text-dim)"),
	)
	// Account editor modal (flip modal Back body): a clean single-column form with a
	// pinned, full-width action row. Overrides the multi-column .form-grid so fields
	// stack and align in the narrow modal instead of flowing into misaligned columns.
	rule(".acct-edit-form",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-3)"),
		minHeight("100%"),
	)
	// Edit-budget modal: pair the compact fields into two columns, and give the tracked-
	// category picker a bounded, bordered scroll box so it can't balloon the form.
	rule(".budget-edit-row",
		display("grid"),
		gridTemplateColumns("repeat(auto-fit, minmax(150px, 1fr))"),
		gap("var(--space-3) var(--space-4)"),
	)
	rule(".acct-edit-form.budget-edit .budgetcats-list",
		maxHeight("184px"),
		border("var(--border-hairline)"),
		borderRadius("var(--radius-lg)"),
		background("var(--bg-elev)"),
		padding("var(--space-1) var(--space-2)"),
	)
	rule(".acct-edit-form .labeled-field",
		width("100%"),
	)
	rule(".acct-edit-form .field, .acct-edit-form .cf-suggest, .acct-edit-form select",
		width("100%"),
	)
	rule(".acct-edit-form .cf-adv-toggle",
		alignSelf("flex-start"),
		marginTop("var(--space-1)"),
	)
	// Action row at the bottom of the modal body: margin-top:auto pushes it down when
	// the form is short (no dead space); when the form is taller than the modal it sits
	// at the natural end and scrolls with the content. NOT sticky — a sticky row
	// overlaps the flowing fields (the Notes textarea / disclosure) once the form
	// overflows, which looked broken.
	rule(".acct-edit-actions",
		display("flex"),
		justifyContent("flex-end"),
		gap("var(--space-2)"),
		marginTop("auto"),
		paddingTop("var(--space-4)"),
		borderTop("1px solid #2a2a2c"),
	)
	// Cover editor: amount + full-shortfall button on one line, then a checkbox list of
	// source budgets, each with a ratio input and its computed share.
	rule(".cover-amount-row",
		display("flex"),
		alignItems("center"),
		gap("var(--space-2)"),
	)
	rule(".cover-amount-row .field",
		flex("1 1 auto"),
		minWidth("0"),
	)
	rule(".cover-spread-label",
		display("block"),
		fontSize("var(--font-size-md)"),
		fontWeight("var(--font-weight-semibold)"),
		color("var(--text)"),
	)
	rule(".cover-spread-sub",
		display("block"),
		fontSize("var(--font-size-xs)"),
		color("var(--text-dim)"),
		marginTop("var(--space-1)"),
	)
	// Spread header: the "Spread across" titles on the left, the ƒx (ratio-by-formula)
	// toggle on the right, mirroring the amount block's fixed/formula switch.
	rule(".cover-spread-head",
		display("flex"),
		alignItems("flex-start"),
		justifyContent("space-between"),
		gap("var(--space-2)"),
	)
	rule(".cover-spread-titles",
		display("flex"),
		flexDirection("column"),
		minWidth("0"),
	)
	// The shared ratio formula input + its hint, shown when ƒx weighting is on.
	rule(".cover-weight-fx",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-1)"),
		margin("var(--space-2) 0 var(--space-1)"),
	)
	// A running caption above the source list — "Selected N · splitting $X" — so the
	// split total reads at a glance without scanning the rows.
	rule(".cover-selected-cap",
		display("block"),
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		color("var(--accent)"),
		textTransform("uppercase"),
		letterSpacing("0.03em"),
		margin("var(--space-1) 0 0"),
	)
	rule(".cover-selected-cap.is-empty",
		display("none"),
	)
	// The source list is bounded and scrolls internally, so the recurring toggle and
	// the Cancel/Cover actions below it stay visible without scrolling the whole modal.
	rule(".cover-sources",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-2)"),
		maxHeight("440px"),
		overflowY("auto"),
		paddingRight("var(--space-1)"),
		margin("var(--space-1) 0 var(--space-1)"),
	)
	// "Use full $X" reads as the accent shortcut it is, not a dead dark label (critic #4).
	rule(".cover-amount-row .btn",
		flexShrink("0"),
		borderColor("color-mix(in srgb, var(--accent) 55%, var(--border))"),
		color("var(--accent)"),
		whiteSpace("nowrap"),
	)
	rule(".cover-amount-row .btn:hover",
		background("color-mix(in srgb, var(--accent) 12%, transparent)"),
	)
	// Amount block: the number/formula row, then a live evaluated preview or hint.
	rule(".cover-amount-block",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-1)"),
	)
	rule(".cover-fx-toggle",
		flexShrink("0"),
		fontWeight("var(--font-weight-semibold)"),
		minWidth("42px"),
	)
	rule(".cover-fx-toggle[aria-pressed=\"true\"]",
		borderColor("var(--accent)"),
		color("var(--accent)"),
		background("color-mix(in srgb, var(--accent) 14%, transparent)"),
	)
	rule(".cover-fx-preview",
		fontSize("var(--font-size-md)"),
		fontWeight("var(--font-weight-semibold)"),
		color("var(--accent)"),
		fontVariantNumeric("tabular-nums"),
	)
	rule(".cover-fx-err",
		fontSize("var(--font-size-sm)"),
		color("var(--danger)"),
	)
	rule(".cover-fx-hint",
		fontSize("var(--font-size-xs)"),
		color("var(--text-dim)"),
	)
	// The ratio-formula toggle carries a small "ratios" label before the ƒx glyph, so it
	// reads as a distinct control from the amount ƒx button (not a twin).
	rule(".cover-fx-ratio",
		gap("var(--space-1)"),
	)
	rule(".cover-fx-ratio-label",
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		letterSpacing("0.01em"),
		textTransform("lowercase"),
	)
	// Cover modal fills the panel height and only the SOURCE LIST scrolls — the amount,
	// spread controls, recurring toggle and the Cover/Cancel actions stay put (no
	// full-body scroll). The list flexes to absorb the overflow.
	rule(".acct-edit-form.cover-form",
		height("100%"),
		minHeight("0"),
	)
	rule(".cover-form .cover-sources",
		flex("1 1 auto"),
		minHeight("120px"),
		maxHeight("none"),
	)
	// Variable-name editor: the input, then a live "Generates budget_<slug>" chip so the
	// user can see exactly what handle their budget produces as they type.
	rule(".entity-var-block",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-2)"),
	)
	rule(".entity-var-preview",
		display("flex"),
		alignItems("center"),
		flexWrap("wrap"),
		gap("var(--space-2)"),
		fontSize("var(--font-size-xs)"),
		color("var(--text-dim)"),
	)
	rule(".entity-var-preview-lead",
		color("var(--text-dim)"),
	)
	rule(".entity-var-chip",
		fontFamily("var(--font-mono)"),
		fontSize("var(--font-size-sm)"),
		fontWeight("var(--font-weight-semibold)"),
		color("var(--accent)"),
		background("color-mix(in srgb, var(--accent) 12%, transparent)"),
		border("1px solid color-mix(in srgb, var(--accent) 35%, var(--border))"),
		borderRadius("var(--radius-md)"),
		padding("var(--space-1) var(--space-2)"),
	)
	rule(".entity-var-preview-fields",
		color("var(--text-faint, var(--text-dim))"),
		fontFamily("var(--font-mono)"),
		fontSize("var(--font-size-xs)"),
	)
	rule(".cover-src-row",
		display("flex"),
		alignItems("center"),
		justifyContent("space-between"),
		flexWrap("wrap"),
		gap("var(--space-2)"),
		padding("var(--space-2) var(--space-3)"),
		border("var(--border-hairline)"),
		borderLeft("3px solid transparent"),
		borderRadius("var(--radius-lg)"),
		background("color-mix(in srgb, var(--bg-elev) 40%, transparent)"),
		transition("background var(--motion-fast) var(--ease-standard), border-color var(--motion-fast) var(--ease-standard)"),
	)
	// Checked source: tinted with an accent left-stripe so the selection reads at a
	// glance (critic #5 + highest-leverage change). The checked rows sort to the top, so
	// a stronger tint + a heavier accent border makes them read as one clustered group.
	rule(".cover-src-row.is-checked",
		background("color-mix(in srgb, var(--accent) 12%, transparent)"),
		borderColor("color-mix(in srgb, var(--accent) 35%, var(--border))"),
		borderLeftColor("var(--accent)"),
	)
	// Consecutive checked rows sit flush (tight cluster); trim the doubled gap between
	// them so the picked budgets read as one block rather than separate cards.
	rule(".cover-src-row.is-checked + .cover-src-row.is-checked",
		marginTop("calc(var(--space-1) * -1)"),
	)
	// The first unchecked row after the checked cluster gets extra breathing room,
	// separating "the split" from "add another source".
	rule(".cover-src-row.is-checked + .cover-src-row:not(.is-checked)",
		marginTop("var(--space-3)"),
	)
	rule(".cover-src-main",
		display("flex"),
		alignItems("center"),
		gap("var(--space-2)"),
		minWidth("0"),
		flex("1 1 auto"),
		cursor("pointer"),
	)
	// Branded checkbox (critic #1): no more native OS-blue box.
	rule(".cf-check",
		appearance("none"),
		width("17px"),
		height("17px"),
		flexShrink("0"),
		margin("0"),
		border("1.5px solid color-mix(in srgb, var(--text) 34%, transparent)"),
		borderRadius("var(--radius-sm)"),
		background("transparent"),
		cursor("pointer"),
		position("relative"),
		transition("background var(--motion-fast) var(--ease-standard), border-color var(--motion-fast) var(--ease-standard)"),
	)
	rule(".cf-check:checked",
		background("var(--accent)"),
		borderColor("var(--accent)"),
	)
	rule(".cf-check:checked::after",
		content("\"\""),
		position("absolute"),
		left("5px"),
		top("2px"),
		width("4px"),
		height("8px"),
		border("solid #06210f"),
		borderWidth("0 2px 2px 0"),
		transform("rotate(45deg)"),
	)
	rule(".cf-check:focus-visible",
		outline("2px solid color-mix(in srgb, var(--accent) 60%, transparent)"),
		outlineOffset("2px"),
	)
	// Payment-link flip modal (the transactions row ⋯ → "Mark as bill/subscription").
	// A summary card leading with the payment amount, then the picker, a live "links to"
	// preview, and a right-aligned Cancel / Link footer.
	rule(".txnlink-summary",
		display("flex"),
		alignItems("center"),
		gap("var(--space-3)"),
		padding("var(--space-3) var(--space-3)"),
		border("var(--border-hairline)"),
		borderRadius("var(--radius)"),
		background("var(--bg-elev)"),
	)
	rule(".txnlink-summary-main",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-1)"),
		minWidth("0"),
		flex("1 1 auto"),
	)
	rule(".txnlink-summary-desc",
		fontWeight("var(--font-weight-semibold)"),
		whiteSpace("nowrap"),
		overflow("hidden"),
		textOverflow("ellipsis"),
	)
	rule(".txnlink-summary-meta",
		fontSize("var(--font-size-sm)"),
	)
	rule(".txnlink-summary-amount",
		fontSize("var(--font-size-xl)"),
		fontWeight("var(--font-weight-semibold)"),
		lineHeight("1"),
		whiteSpace("nowrap"),
		flexShrink("0"),
	)
	// "Links to" preview: an accent-tinted strip of chips echoing every pending link, so
	// Save's effect is visible before committing (both links save together).
	rule(".txnlink-preview",
		display("flex"),
		alignItems("center"),
		flexWrap("wrap"),
		gap("var(--space-2)"),
		padding("var(--space-2) var(--space-3)"),
		borderRadius("var(--radius)"),
		border("1px solid color-mix(in srgb, var(--accent) 30%, transparent)"),
		background("color-mix(in srgb, var(--accent) 9%, transparent)"),
	)
	rule(".txnlink-preview-label",
		fontSize("var(--font-size-sm)"),
		marginRight("var(--space-1)"),
	)
	rule(".txnlink-chip",
		display("inline-flex"),
		alignItems("center"),
		padding("var(--space-1) var(--space-2)"),
		borderRadius("var(--radius-pill)"),
		fontSize("var(--font-size-sm)"),
		fontWeight("var(--font-weight-medium)"),
		border("1px solid color-mix(in srgb, var(--accent) 40%, transparent)"),
		background("var(--bg-card)"),
		color("var(--text)"),
	)
	rule(".txnlink-footer",
		display("flex"),
		justifyContent("flex-end"),
		gap("var(--space-2)"),
		marginTop("auto"),
		paddingTop("var(--space-2)"),
	)
	// "Count as a liability" toggle on the account add/edit forms (shown for the Other
	// type): a checkbox + a labelled two-line explanation.
	rule(".acct-liab-toggle",
		margin("var(--space-1) 0 var(--space-2)"),
		gap("var(--space-2)"),
	)
	// Statement-import modal: the choose-file row.
	rule(".statement-drop",
		display("flex"),
		alignItems("center"),
		gap("var(--space-3)"),
		flexWrap("wrap"),
	)
	rule(".statement-file",
		fontSize("var(--font-size-md)"),
		overflow("hidden"),
		textOverflow("ellipsis"),
		whiteSpace("nowrap"),
	)
	// Statement-import modal: the opt-in "keep a copy in this browser" checkbox row.
	rule(".statement-savedoc",
		marginTop("var(--space-2)"),
		padding("var(--space-2) var(--space-3)"),
		border("var(--border-hairline)"),
		borderRadius("var(--radius-lg)"),
		background("var(--bg-card)"),
	)
	// Auto-budget modal: a scrollable list of tunable per-category suggestions, each a
	// checkbox + name/slider + a live monthly figure, then a Cancel/Save footer.
	rule(".autobudget-rows",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-1)"),
		overflowY("auto"),
		maxHeight("46vh"),
		margin("0 calc(var(--space-1) * -1)"),
		padding("0 var(--space-1)"),
	)
	rule(".autobudget-row",
		display("grid"),
		gridTemplateColumns("auto 1fr auto"),
		alignItems("center"),
		gap("var(--space-3)"),
		padding("var(--space-2) var(--space-1)"),
		borderBottom("var(--border-hairline)"),
	)
	rule(".autobudget-row.is-off",
		opacity(".5"),
	)
	rule(".autobudget-pick",
		display("flex"),
		alignItems("center"),
	)
	rule(".autobudget-main",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-1)"),
		minWidth("0"),
	)
	rule(".autobudget-head",
		display("flex"),
		alignItems("center"),
		gap("var(--space-2)"),
	)
	rule(".autobudget-name",
		fontWeight("var(--font-weight-semibold)"),
		whiteSpace("nowrap"),
		overflow("hidden"),
		textOverflow("ellipsis"),
	)
	rule(".autobudget-tag",
		fontSize("var(--font-size-xs)"),
		textTransform("uppercase"),
		letterSpacing(".04em"),
		padding("var(--space-1) var(--space-2)"),
		borderRadius("var(--radius-sm)"),
		border("var(--border-hairline)"),
	)
	rule(".autobudget-controls",
		display("flex"),
		alignItems("center"),
		gap("var(--space-3)"),
	)
	rule(".autobudget-slider",
		flex("1 1 auto"),
		width("auto"),
		minWidth("0"),
	)
	rule(".autobudget-readout",
		fontSize("var(--font-size-xs)"),
		whiteSpace("nowrap"),
		flexShrink("0"),
		color("var(--text-dim)"),
		fontVariantNumeric("tabular-nums"),
		minWidth("8.5rem"),
		textAlign("right"),
	)
	rule(".autobudget-readout.is-tuned",
		color("var(--accent)"),
		fontWeight("var(--font-weight-semibold)"),
	)
	rule(".autobudget-amt",
		fontSize("var(--font-size-lg)"),
		fontWeight("var(--font-weight-semibold)"),
		whiteSpace("nowrap"),
		justifySelf("end"),
	)
	rule(".autobudget-footer",
		display("flex"),
		alignItems("center"),
		justifyContent("flex-end"),
		gap("var(--space-2)"),
		marginTop("auto"),
		paddingTop("var(--space-3)"),
	)
	rule(".autobudget-total",
		marginRight("auto"),
		fontSize("var(--font-size-md)"),
	)
	// Budget category picker (multi-category budgets): a clean, scannable one-line
	// checklist — checkbox + name, with a subtle right-aligned "in <budget>" overlap tag.
	rule(".budgetcats-list",
		display("flex"),
		flexDirection("column"),
		overflowY("auto"),
		maxHeight("42vh"),
		margin("0 calc(var(--space-1) * -1)"),
		padding("0 var(--space-1)"),
	)
	rule(".budgetcat-row",
		display("flex"),
		alignItems("center"),
		gap("var(--space-3)"),
		padding("var(--space-2) var(--space-2)"),
		borderRadius("var(--radius-lg)"),
		cursor("pointer"),
	)
	rule(".budgetcat-row:hover",
		background("var(--hover)"),
	)
	rule(".budgetcat-name",
		flex("1 1 auto"),
		minWidth("0"),
		overflow("hidden"),
		textOverflow("ellipsis"),
		whiteSpace("nowrap"),
	)
	rule(".budgetcat-row.is-on .budgetcat-name",
		fontWeight("var(--font-weight-semibold)"),
	)
	rule(".budgetcat-also",
		flexShrink("0"),
		fontSize("var(--font-size-xs)"),
		color("var(--text-faint)"),
		fontStyle("italic"),
	)
	rule(".cover-src-name",
		fontWeight("var(--font-weight-semibold)"),
	)
	rule(".cover-src-remain",
		fontSize("var(--font-size-xs)"),
		color("var(--text-faint, #666)"),
		fontWeight("var(--font-weight-regular)"),
		whiteSpace("nowrap"),
	)
	rule(".cover-src-ratio",
		display("flex"),
		alignItems("center"),
		flexWrap("wrap"),
		gap("var(--space-2) var(--space-2)"),
		flexShrink("0"),
	)
	rule(".cover-src-ratio-label",
		fontSize("var(--font-size-xs)"),
		color("var(--text-dim)"),
	)
	// Keep the native number spinners on the ratio input so it can be stepped with the
	// browser up/down arrows (each step fires input → the shares recompute live). Fixed
	// width so it doesn't stretch to fill the wrapped flex row.
	rule(".cover-src-ratio .cover-src-weight",
		width("68px"),
		flex("0 0 68px"),
	)
	rule(".cover-src-weight:disabled",
		opacity("var(--disabled-opacity)"),
		cursor("not-allowed"),
	)
	// "Use all remaining" toggle.
	rule(".cover-src-maxlabel",
		display("inline-flex"),
		alignItems("center"),
		gap("var(--space-1)"),
		fontSize("var(--font-size-xs)"),
		color("var(--text-dim)"),
		whiteSpace("nowrap"),
		cursor("pointer"),
	)
	rule(".cover-src-shares",
		display("flex"),
		flexDirection("column"),
		alignItems("flex-end"),
		minWidth("72px"),
	)
	rule(".cover-src-share",
		fontVariantNumeric("tabular-nums"),
		fontWeight("var(--font-weight-semibold)"),
		fontSize("var(--font-size-lg)"),
		color("var(--accent)"),
		whiteSpace("nowrap"),
	)
	// Over-allocated source: amber, not the same green as a valid share (critic UX bug).
	rule(".cover-src-share.is-over",
		color("#f59e0b"),
	)
	rule(".cover-src-avail",
		fontSize("var(--font-size-xs)"),
		color("#f59e0b"),
		whiteSpace("nowrap"),
	)
	// Recurring toggle in the cover editor + the row badge.
	rule(".cover-recurring-toggle",
		display("flex"),
		alignItems("center"),
		gap("var(--space-2)"),
		marginTop("var(--space-1)"),
		fontSize("var(--font-size-md)"),
		cursor("pointer"),
	)
	rule(".budget-recurring",
		color("var(--accent)"),
		fontWeight("var(--font-weight-semibold)"),
	)
	// One-time "Covered" flag — distinct from the accent recurring badge: a calmer
	// up/positive tone so continual vs 1x coverage read differently at a glance.
	rule(".budget-covered",
		color("var(--up, #54b884)"),
		fontWeight("var(--font-weight-semibold)"),
	)
	rule(".acct-edit-actions .btn",
		minWidth("104px"),
		justifyContent("center"),
	)
	rule(".bento [class*=\"rounded-full\"][class*=\"overflow-hidden\"]",
		borderRadius("var(--radius-sm)"),
	)
	rule("aside.rail nav",
		scrollbarWidth("none"),
	)
	rule("aside.rail nav::-webkit-scrollbar",
		width("0"),
		height("0"),
		display("none"),
	)
	rule("aside.rail",
		transition("width var(--motion-layout) var(--var(--ease-standard)-standard)"),
		willChange("width"),
	)
	rule("aside.rail.collapsed",
		width("58px"),
	)
	rule("aside.rail .nv > span, aside.rail .brand-name",
		overflow("hidden"),
		whiteSpace("nowrap"),
		maxWidth("14rem"),
		opacity("1"),
		transform("none"),
		transition("max-width var(--motion-layout) var(--var(--ease-standard)-standard), opacity var(--motion-standard) var(--var(--ease-standard)-standard), transform var(--motion-layout) var(--var(--ease-standard)-standard)"),
	)
	rule("aside.rail .nv",
		transition("gap var(--motion-layout) var(--var(--ease-standard)-standard), padding var(--motion-layout) var(--var(--ease-standard)-standard)"),
	)
	rule("aside.rail.collapsed .nv > span, aside.rail.collapsed .brand-name",
		maxWidth("0"),
		opacity("0"),
		transform("translateX(-10px) scale(.82)"),
		pointerEvents("none"),
	)
	rule("aside.rail.collapsed nav .rail-section,\n      aside.rail.collapsed .hh-text",
		display("none"),
	)
	rule("aside.rail.collapsed .nv",
		justifyContent("center"),
		gap("0"),
		paddingLeft("0"),
		paddingRight("0"),
		position("relative"),
	)
	rule("aside.rail.collapsed .cloud-mention,\n      aside.rail.collapsed .hh-quiet,\n      aside.rail.collapsed .rail-foot > span,\n      aside.rail.collapsed .rail-foot > a",
		display("none"),
	)
	rule(".nav-alt-hint",
		marginLeft("auto"),
		fontSize("var(--font-size-xs)"),
		lineHeight("1"),
		color("var(--muted)"),
		opacity("0.7"),
		border("var(--border-hairline)"),
		borderRadius("var(--radius-sm)"),
		padding("var(--space-1) var(--space-1)"),
	)
	rule("aside.rail.collapsed .nav-alt-hint",
		display("none"),
	)
	rule("aside.rail.collapsed .railhead",
		paddingLeft("0"),
		paddingRight("0"),
		justifyContent("center"),
	)
	rule("aside.rail .railhead",
		height("var(--topbar-h, 3.5rem)"),
	)
	rule("aside.rail.collapsed .hh",
		justifyContent("center"),
		paddingLeft("0"),
		paddingRight("0"),
	)
	rule("aside.rail.collapsed .nv:hover > span,\n      aside.rail.collapsed .nv:focus-visible > span,\n      aside.rail.collapsed .nv:focus-within > span",
		display("block"),
		position("absolute"),
		left("calc(100% + 8px)"),
		top("50%"),
		transform("translateY(-50%)"),
		maxWidth("none"),
		opacity("1"),
		pointerEvents("auto"),
		whiteSpace("nowrap"),
		background("var(--bg-elev)"),
		color("var(--text)"),
		border("var(--border-hairline)"),
		borderRadius("var(--radius-md)"),
		padding("var(--space-1) var(--space-2)"),
		fontSize("var(--font-size-sm)"),
		lineHeight("1"),
		boxShadow("0 6px 18px rgba(0,0,0,.28)"),
		zIndex("var(--z-overlay)"),
		pointerEvents("auto"),
	)
	ruleMedia("(prefers-reduced-motion: no-preference)", "aside.rail.collapsed .nv:hover > span,\n        aside.rail.collapsed .nv:focus-visible > span,\n        aside.rail.collapsed .nv:focus-within > span",
		animation("rail-flyout .12s ease both"),
	)
	keyframes("rail-flyout",
		at("from",
			opacity("0"),
			transform("translate(-4px,-50%)"),
		),
		at("to",
			opacity("1"),
			transform("translateY(-50%)"),
		),
	)
	keyframes("rail-page-settle",
		at("from",
			transform("scale(.985)"),
		),
		at("to",
			transform("none"),
		),
	)
	rule("html.cf-rail-anim:not([data-wonder=\"off\"]) #cf-page-view",
		animation("rail-page-settle var(--motion-layout) var(--ease-standard)"),
		transformOrigin("left center"),
	)
	ruleMedia("(prefers-reduced-motion: reduce)", "html.cf-rail-anim #cf-page-view",
		animation("none !important"),
	)
	ruleMedia("(max-width: 767px)", "html, body, #app",
		overflowX("hidden"),
		maxWidth("100vw"),
	)
	ruleMedia("(max-width: 767px)", "aside.rail",
		width("56px"),
	)
	ruleMedia("(max-width: 767px)", "aside.rail .brand-name,\n        aside.rail .nv span,\n        aside.rail nav .rail-section,\n        aside.rail .hh-text",
		display("none"),
	)
	ruleMedia("(max-width: 767px)", "aside.rail .nv",
		justifyContent("center"),
		gap("0"),
		paddingLeft("0"),
		paddingRight("0"),
	)
	ruleMedia("(max-width: 767px)", "aside.rail .railhead",
		paddingLeft("0"),
		paddingRight("0"),
		justifyContent("center"),
	)
	ruleMedia("(max-width: 767px)", "aside.rail .hh",
		justifyContent("center"),
		paddingLeft("0"),
		paddingRight("0"),
	)
	// Bento column regimes key on CONTENT width (breakpoints.go): 4 columns by
	// default, 2 flow-placed columns below contentGrid4, a single column below
	// contentGrid1 — the same cutovers whether the pane is narrow because the
	// window is or because the expanded rail is eating 240px. Tracks are always
	// minmax(0,1fr): a bare 1fr track keeps its min-content floor, and one wide
	// tile (a table, a long flex row) silently pushed the whole grid past the
	// pane's right edge with no scrollbar (the v1.2.4 responsiveness audit's
	// top defect, /budgets + /todo + /accounts at 1024px).
	// Shrink safety for the tiles themselves: a grid item's min-width:auto
	// floor otherwise lets its content overflow a shrunken track.
	rule(".bento > .w",
		minWidth("0"),
	)
	ruleMedia("(max-width: 1024px)", ".row",
		flexWrap("wrap"),
		rowGap("var(--space-2)"),
	)
	ruleContentMax(contentGrid4, ".bento",
		gridTemplateColumns("repeat(2, minmax(0,1fr)) !important"),
		gridTemplateRows("none !important"),
		gridAutoRows("minmax(var(--cell), auto) !important"),
	)
	ruleContentMax(contentGrid4, ".bento > *",
		gridColumn("auto !important"),
		gridRow("auto !important"),
	)
	ruleContentMax(contentGrid4, ".bento > *:first-child",
		gridColumn("1 / -1 !important"),
	)
	// The single-column regime is emitted AFTER the 2-column one so it wins the
	// shared !important cascade below contentGrid1.
	ruleContentMax(contentGrid1, ".bento",
		gridTemplateColumns("minmax(0,1fr) !important"),
		gridTemplateRows("none !important"),
		gridAutoRows("minmax(var(--cell), auto) !important"),
	)
	ruleContentMax(contentGrid1, ".bento > *",
		gridColumn("1 / -1 !important"),
		gridRow("auto !important"),
	)
	// SURFACE bentos (.bento-todo, .bento-budgets, .bento-accounts, …) are not
	// packed tile mosaics — they're page compositions (hero strip, toolbar,
	// main list beside a side rail) whose tiles place themselves with inline
	// spans over the 4-column template. Flow-packing those tiles two-up at
	// compact widths shreds the composition (a toolbar beside a crushed task
	// list), so below contentTwoCol every surface tile stacks full-width in
	// source order — the drawer/stack behavior the two-column page layouts
	// already adopt at that width. The attribute selector out-specifies the
	// packed-bento rules above, so this wins wherever both apply.
	ruleContentMax(contentTwoCol, ".bento[class*=\"bento-\"]",
		gridTemplateColumns("minmax(0,1fr) !important"),
		gridTemplateRows("none !important"),
		gridAutoRows("auto !important"),
	)
	ruleContentMax(contentTwoCol, ".bento[class*=\"bento-\"] > *",
		gridColumn("1 / -1 !important"),
		gridRow("auto !important"),
	)
	ruleMedia("(max-width: 767px)", ".page .stat-grid",
		gridTemplateColumns("repeat(auto-fit, minmax(120px, 1fr)) !important"),
	)
	rule(".menu-btn",
		background("transparent"),
		border("0"),
		color("#a6a6ac"),
		cursor("pointer"),
		display("grid"),
		placeItems("center"),
	)
	rule(".add-wrap",
		position("relative"),
		display("inline-flex"),
		alignItems("center"),
		gap("var(--space-1)"),
	)
	rule(".add-caret",
		display("inline-flex"),
		alignItems("center"),
		justifyContent("center"),
		width("20px"),
		height("30px"),
		background("transparent"),
		border("none"),
		color("var(--text-dim)"),
		cursor("pointer"),
		borderRadius("var(--radius-md)"),
		transition("background var(--motion-fast) var(--ease-standard), color var(--motion-fast) var(--ease-standard)"),
	)
	rule(".add-caret:hover",
		color("var(--text)"),
		background("var(--bg-elev)"),
	)
	rule("[data-theme=\"light\"] .add-caret",
		border("var(--border-hairline)"),
	)
	rule(".add-menu",
		position("absolute"),
		left("0"),
		right("auto"),
		top("calc(100% + 6px)"),
		zIndex("var(--z-dropdown)"),
		minWidth("210px"),
		background("var(--bg-elev)"),
		border("var(--border-hairline)"),
		borderRadius("var(--radius-lg)"),
		padding("var(--space-1)"),
		boxShadow("var(--shadow-menu)"),
		display("flex"),
		flexDirection("column"),
		gap("var(--space-1)"),
	)
	// The smart explainer reuses the .add-menu overlay (absolute + edge-flip) but holds
	// prose, not a button list — so it's a fixed-width block with comfortable padding.
	rule(".smart-tip-pop.add-menu",
		position("fixed"),
		zIndex("var(--z-popover)"),
		top("auto"),
		left("auto"),
		display("block"),
		width("264px"),
		maxWidth("min(264px, 80vw)"),
		padding("var(--space-3) var(--space-3)"),
		whiteSpace("normal"),
		cursor("default"),
		textTransform("none"),
		letterSpacing("normal"),
		textAlign("left"),
		color("var(--text)"),
	)
	rule(".smart-tip-pop-title",
		fontWeight("var(--font-weight-semibold)"),
		fontSize("var(--font-size-sm)"),
		color("var(--text)"),
	)
	rule(".smart-tip-pop-text",
		margin("var(--space-1) 0 0"),
		fontSize("var(--font-size-xs)"),
		lineHeight("1.4"),
		color("var(--text-dim)"),
	)
	rule(".add-menu.open-left",
		left("auto"),
		right("0"),
	)
	rule(".add-menu.open-up",
		top("auto"),
		bottom("calc(100% + 6px)"),
	)
	rule(".add-item",
		// Flex row so an optional leading icon sits INLINE with the label — without
		// this the icon svg breaks onto its own line and every icon-bearing overflow
		// menu (e.g. the transactions "⋯ More") renders as stacked two-line items.
		display("flex"),
		alignItems("center"),
		gap("var(--space-2)"),
		textAlign("left"),
		padding("var(--space-2) var(--space-3)"),
		borderRadius("var(--radius-sm)"),
		width("100%"),
		boxSizing("border-box"),
		background("transparent"),
		border("1px solid transparent"),
		color("var(--text)"),
		cursor("pointer"),
		font("inherit"),
		fontSize("var(--font-size-sm)"),
	)
	// Hover and keyboard focus take the Filters button's active tints, so the menu highlights in
	// the same colour as the control that opened it.
	rule(".add-item:hover, .add-item:focus-visible",
		background("color-mix(in srgb, var(--accent) 12%, var(--bg-elev))"),
		borderColor("color-mix(in srgb, var(--accent) 55%, var(--border))"),
	)
	// A bento tile whose overflow ("⋯ More") menu is showing must rise above its neighbours,
	// or the dropdown is painted UNDER the next tile and its items cannot be clicked (each
	// tile is its own stacking context). Key on the menu being present, not on aria-expanded:
	// the menu fades out after aria-expanded has turned false, and it keeps its stacking until
	// it is gone. Closed tiles keep their normal stacking.
	rule(".w:has(.add-wrap > .add-menu:not(.hidden-menu))",
		position("relative"),
		zIndex("var(--z-cell)"),
	)
	// The open menu itself sits above sibling content within the raised tile.
	rule(".add-wrap > .add-menu:not(.hidden-menu)",
		zIndex("calc(var(--z-cell) + 1)"),
	)
	// Destructive overflow-menu item (e.g. Delete account): red text, red hover.
	rule(".add-item.danger",
		color("var(--cf-neg,#e5807e)"),
	)
	rule(".add-item.danger:hover, .add-item.danger:focus-visible",
		background("#3b1414"),
		color("#f4a3a1"),
	)
	rule(".add-backdrop",
		position("fixed"),
		inset("0"),
		zIndex("var(--z-cell)"),
	)
	rule(".hidden-menu",
		display("none"),
	)
	rule(".add-wrap:has(> .add-menu:not(.hidden-menu):not(.hidden))",
		zIndex("var(--z-row-menu)"),
	)
	rule(".row:has(.add-menu:not(.hidden-menu):not(.hidden)),\n      .budget:has(.add-menu:not(.hidden-menu):not(.hidden)),\n      li:has(> .add-wrap > .add-menu:not(.hidden-menu):not(.hidden))",
		position("relative"),
		zIndex("var(--z-row-menu)"),
	)
	// Table rows (e.g. the transactions DataTable) render as <tr>/<td>, which the
	// selectors above don't match. When a row ⋯ menu is open the cell holding it must
	// (a) rise above the sibling cells so its popover wins the hit-test, and (b) NOT
	// clip the popover — the actions cell computes `overflow:hidden` (fixed 96px width),
	// which clips the wider open-left menu so its item paints nowhere and the cell
	// underneath (e.g. td-user) swallows the click. Lift + un-clip the open cell.
	rule("td:has(> .add-wrap > .add-menu:not(.hidden-menu):not(.hidden))",
		position("relative"),
		zIndex("var(--z-row-menu)"),
		overflow("visible"),
	)
	rule(".menu-btn:hover",
		color("var(--text)"),
	)
	rule(".member-chip",
		display("inline-flex"),
		alignItems("center"),
		gap("var(--space-2)"),
		padding("var(--space-1) var(--space-3)"),
		background("var(--bg-elev)"),
		border("var(--border-hairline)"),
		borderRadius("var(--radius-sm)"),
		color("var(--text)"),
		fontSize("var(--font-size-sm)"),
	)
	rule(".member-add",
		padding("var(--space-1) var(--space-3)"),
		border("var(--border-dashed)"),
		borderRadius("var(--radius-sm)"),
		color("var(--text-dim)"),
		fontSize("var(--font-size-sm)"),
		cursor("pointer"),
		background("transparent"),
	)
	rule(".member-add:hover",
		color("var(--text)"),
		borderColor("var(--accent)"),
	)
	rule(".rate-row",
		display("flex"),
		alignItems("center"),
		gap("var(--space-3)"),
		padding("var(--space-1) 0"),
		fontSize("var(--font-size-md)"),
	)
	// Both the freshness rows (.rate-row) and the Alerts threshold rows
	// (.toggle-row) put a .rate-in number input on the right; share the 90px
	// width so the two tabs don't drift to different input sizes.
	rule(".rate-row .rate-in, .toggle-row .rate-in",
		width("90px"),
		padding("var(--space-2) var(--space-2)"),
		background("var(--bg-card)"),
		border("var(--border-hairline)"),
		borderRadius("var(--radius-sm)"),
		color("var(--text)"),
		font("inherit"),
		textAlign("right"),
	)
	rule(".data-btn",
		padding("var(--space-2) var(--space-3)"),
		border("var(--border-hairline)"),
		borderRadius("var(--radius-sm)"),
		color("var(--text)"),
		background("var(--bg-elev)"),
		cursor("pointer"),
		fontSize("var(--font-size-sm)"),
	)
	rule(".data-btn:hover",
		borderColor("var(--text-dim)"),
		color("var(--text)"),
	)
	rule(".data-btn-danger",
		color("var(--danger, #d8716f)"),
		borderColor("var(--danger-muted, #5a2a2a)"),
	)
	rule(".data-btn-danger:hover",
		color("var(--danger, #d8716f)"),
		borderColor("var(--danger, #d8716f)"),
	)
	ruleMedia("(max-width: 768px)", ".flip-wrap div[style*=\"grid-template-columns\"]",
		gridTemplateColumns("1fr !important"),
	)
	rule(".wh",
		display("flex"),
		alignItems("center"),
		gap("var(--space-2)"),
		padding("var(--space-3) var(--space-4) var(--space-2)"),
	)
	rule(".wh h2, .wh h3, .wh .wh-title",
		fontFamily("var(--font-serif)"),
		fontSize("var(--font-size-lg)"),
		fontWeight("var(--font-weight-semibold)"),
		letterSpacing("-0.01em"),
		flex("1"),
		textAlign("center"),
	)
	rule(".wh .wh-title",
		background("none"),
		border("0"),
		padding("0"),
		margin("0"),
		color("inherit"),
		cursor("pointer"),
		lineHeight("inherit"),
	)
	rule(".wh .wh-title:hover, .wh .wh-title:focus-visible",
		color("var(--accent)"),
		textDecoration("underline"),
		textUnderlineOffset("3px"),
	)
	rule(".wh .grip",
		width("1.1rem"),
		marginRight("var(--space-1)"),
	)
	rule(".grip",
		cursor("grab"),
		color("#4f4f55"),
		display("inline-flex"),
		alignItems("center"),
		lineHeight("1"),
	)
	// Sample-data chip (audit P0): a top-bar status chip, not a banner row — so
	// it must stay on one line and never add vertical chrome above the content.
	rule(".sample-banner",
		display("inline-flex"),
		flexWrap("nowrap"),
		whiteSpace("nowrap"),
		alignItems("center"),
		gap("var(--space-2)"),
		height("var(--tb-h, auto)"),
		padding("var(--space-1) var(--space-2) var(--space-1) var(--space-3)"),
		maxWidth("100%"),
		// Status, not a control: one notch calmer than the full amber outline so it
		// stops out-shouting the persona/period controls it sits beside, while the
		// "Start fresh" link keeps the warm accent.
		background("rgba(211,146,0,0.07)"),
		border("1px solid color-mix(in srgb, #d39200 45%, var(--border))"),
		borderRadius("var(--radius-pill)"),
		fontSize("var(--font-size-xs)"),
	)
	rule("[data-theme=\"light\"] .sample-banner",
		background("#fff8e1"),
		borderColor("#d39200"),
	)
	rule(".sample-banner-icon",
		width("14px"),
		height("14px"),
		flex("0 0 auto"),
		color("#cfa14e"),
		strokeWidth("2"),
	)
	rule("[data-theme=\"light\"] .sample-banner-icon",
		color("#92400e"),
	)
	rule(".sample-banner-text",
		color("var(--text)"),
		fontWeight("var(--font-weight-medium)"),
	)
	rule("[data-theme=\"light\"] .sample-banner-text",
		color("#92400e"),
	)
	rule(".sample-banner-actions",
		display("flex"),
		alignItems("center"),
		gap("var(--space-3)"),
	)
	rule(".sample-banner-btn",
		background("transparent"),
		border("0"),
		padding("var(--space-1) var(--space-1)"),
		font("inherit"),
		color("#cfa14e"),
		cursor("pointer"),
		textDecoration("underline"),
		textUnderlineOffset("3px"),
		fontWeight("var(--font-weight-medium)"),
	)
	rule(".sample-banner-btn:hover",
		textDecorationThickness("2px"),
		color("var(--text)"),
	)
	rule("[data-theme=\"light\"] .sample-banner-btn",
		color("#92400e"),
	)
	rule("[data-theme=\"light\"] .sample-banner-btn:hover",
		color("#1c1c1e"),
	)
	// At phone widths the top bar has no room for the labeled chip: it squeezed
	// into an unreadable amber sliver between the menu and period controls. The
	// icon+label keep a readable floor and the actions drop; the full banner
	// behavior remains available at desktop widths. (Desktop-first per the
	// standing directive — this is a don't-look-broken guard, not a mobile flow.)
	ruleMedia("(max-width: 640px)", ".sample-banner",
		flexShrink("0"),
	)
	ruleMedia("(max-width: 640px)", ".sample-banner-actions",
		display("none"),
	)
	// The chip's session-dismiss ✕: quiet icon button, same amber family.
	rule(".sample-banner-x",
		display("inline-flex"),
		alignItems("center"),
		justifyContent("center"),
		background("transparent"),
		border("0"),
		padding("var(--space-1)"),
		borderRadius("var(--radius-pill)"),
		color("#cfa14e"),
		cursor("pointer"),
	)
	rule(".sample-banner-x:hover",
		color("var(--text)"),
	)
	rule("[data-theme=\"light\"] .sample-banner-x",
		color("#92400e"),
	)
	rule("[data-theme=\"light\"] .sample-banner-x:hover",
		color("#1c1c1e"),
	)
	rule(".scope-banner",
		display("inline-flex"),
		flexWrap("wrap"),
		alignItems("center"),
		gap("var(--space-2)"),
		padding("var(--space-1) var(--space-2) var(--space-1) var(--space-3)"),
		marginBottom("var(--space-3)"),
		maxWidth("100%"),
		background("var(--accent-dim, rgba(0,122,255,0.12))"),
		border("1px solid var(--accent, #007aff)"),
		borderRadius("var(--radius-pill)"),
		fontSize("var(--font-size-sm)"),
	)
	rule(".scope-banner-text",
		color("var(--text)"),
		fontWeight("var(--font-weight-medium)"),
	)
	rule(".scope-banner-btn",
		background("transparent"),
		border("0"),
		padding("var(--space-1) var(--space-1)"),
		font("inherit"),
		color("var(--accent, #007aff)"),
		cursor("pointer"),
		textDecoration("underline"),
		textUnderlineOffset("3px"),
		fontWeight("var(--font-weight-medium)"),
	)
	rule(".scope-banner-btn:hover",
		textDecorationThickness("2px"),
		color("var(--text)"),
	)
	rule("[data-theme=\"light\"] .scope-banner",
		background("#e8f0fe"),
		borderColor("#1a56db"),
	)
	rule("[data-theme=\"light\"] .scope-banner-text",
		color("#1a3a6c"),
	)
	rule("[data-theme=\"light\"] .scope-banner-btn",
		color("#1a56db"),
	)
	rule("[data-theme=\"light\"] .scope-banner-btn:hover",
		color("#1c1c1e"),
	)
	rule(".wbody",
		padding("0 var(--space-3) var(--space-3)"),
		flex("1"),
		minHeight("0"),
	)
	rule(".kpi",
		padding("var(--space-4) var(--space-4)"),
	)
	rule(".card.smart-strip-bento",
		borderRadius("0 !important"),
		borderColor("#34343a"),
		boxShadow("none"),
		margin("var(--space-3) 0 0"),
	)
	rule("[data-theme=\"light\"] .card.smart-strip-bento",
		borderColor("#e4e2dd"),
	)
	rule(".w.chrome-hover",
		background("transparent !important"),
		borderColor("transparent !important"),
		boxShadow("none !important"),
	)
	rule(".w.chrome-hover > .wbody",
		padding("0"),
	)
	rule(".w.chrome-hover > .wh",
		position("absolute"),
		top(".45rem"),
		right(".55rem"),
		left("auto"),
		width("auto"),
		padding("0"),
		margin("0"),
		zIndex("2"),
		opacity("0"),
		transition("opacity var(--motion-fast) var(--wonder-var(--ease-standard), var(--ease-standard))"),
	)
	rule(".w.chrome-hover > .wh h2",
		display("none"),
	)
	rule(".w.chrome-hover > .wh .grip",
		display("none"),
	)
	rule(".w.chrome-hover .rz",
		opacity("0"),
		transition("opacity var(--motion-fast) var(--wonder-var(--ease-standard), var(--ease-standard))"),
	)
	rule(".w.chrome-hover:hover",
		background("var(--bg-card) !important"),
		borderColor("var(--border) !important"),
	)
	rule(".w.chrome-hover:hover > .wh",
		opacity("1"),
	)
	rule(".w.chrome-hover:hover .rz",
		opacity("1"),
	)
	ruleMedia("(hover:none)", ".w.chrome-hover > .wh",
		opacity("1"),
	)
	rule(".insights-answer",
		fontSize("var(--font-size-md)"),
		lineHeight("1.55"),
		wordWrap("break-word"),
		overflowWrap("anywhere"),
	)
	rule(".insights-answer > :first-child",
		marginTop("0"),
	)
	rule(".insights-answer > :last-child",
		marginBottom("0"),
	)
	rule(".insights-answer p",
		margin("var(--space-2) 0"),
	)
	rule(".insights-answer h1,.insights-answer h2,.insights-answer h3,.insights-answer h4",
		fontFamily("var(--font-serif)"),
		fontWeight("var(--font-weight-semibold)"),
		lineHeight("1.25"),
		margin("var(--space-4) 0 var(--space-2)"),
	)
	rule(".insights-answer h1",
		fontSize("var(--font-size-xl)"),
	)
	rule(".insights-answer h2",
		fontSize("var(--font-size-xl)"),
	)
	rule(".insights-answer h3",
		fontSize("var(--font-size-lg)"),
	)
	rule(".insights-answer h4",
		fontSize("var(--font-size-lg)"),
	)
	rule(".insights-answer ul,.insights-answer ol",
		margin("var(--space-2) 0"),
		paddingLeft("var(--space-5)"),
	)
	rule(".insights-answer ul",
		listStyle("disc"),
	)
	rule(".insights-answer ol",
		listStyle("decimal"),
	)
	rule(".insights-answer li",
		margin("var(--space-1) 0"),
	)
	rule(".insights-answer li > ul,.insights-answer li > ol",
		margin("var(--space-1) 0"),
	)
	rule(".insights-answer strong",
		fontWeight("var(--font-weight-semibold)"),
	)
	rule(".insights-answer em",
		fontStyle("italic"),
	)
	rule(".insights-answer a",
		color("var(--accent,#3b82f6)"),
		textDecoration("underline"),
		textUnderlineOffset("2px"),
	)
	rule(".insights-answer code",
		fontFamily("var(--font-mono)"),
		fontSize("var(--font-size-md)"),
		background("rgba(120,120,130,.16)"),
		padding("var(--space-1) var(--space-2)"),
		borderRadius("var(--radius-sm)"),
	)
	rule(".insights-answer pre",
		background("rgba(120,120,130,.16)"),
		padding("var(--space-3) var(--space-4)"),
		borderRadius("var(--radius-lg)"),
		overflowX("auto"),
		margin("var(--space-3) 0"),
	)
	rule(".insights-answer pre code",
		background("none"),
		padding("0"),
		fontSize("var(--font-size-sm)"),
	)
	rule(".insights-answer blockquote",
		borderLeft("3px solid var(--accent,#3b82f6)"),
		margin("var(--space-3) 0"),
		padding("var(--space-1) var(--space-3)"),
		opacity(".85"),
	)
	rule(".insights-answer hr",
		border("0"),
		borderTop("1px solid rgba(120,120,130,.3)"),
		margin("var(--space-3) 0"),
	)
	rule(".insights-answer table",
		borderCollapse("collapse"),
		margin("var(--space-3) 0"),
		fontSize("var(--font-size-md)"),
	)
	rule(".insights-answer th,.insights-answer td",
		border("1px solid rgba(120,120,130,.3)"),
		padding("var(--space-1) var(--space-2)"),
		textAlign("left"),
	)
	rule(".insights-answer th",
		background("rgba(120,120,130,.12)"),
		fontWeight("var(--font-weight-semibold)"),
	)
	keyframes("cf-jump-flash-kf",
		at("0%",
			background("var(--accent,#3b82f6)"),
		),
		at("100%",
			background("transparent"),
		),
	)
	// Attention cue, not routine motion — but still restrained: 0.9s (was 1.6s)
	// is enough for the eye to land after the jump-scroll.
	rule(".cf-jump-flash",
		animation("cf-jump-flash-kf 0.9s var(--ease-exit)"),
		borderRadius("var(--radius-lg)"),
	)
	ruleMedia("(prefers-reduced-motion: reduce)", ".cf-jump-flash",
		animation("none"),
	)
	rule(".attention-list",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-2)"),
	)
	rule(".attention-chips",
		display("flex"),
		flexWrap("wrap"),
		gap("var(--space-2)"),
		alignItems("stretch"),
	)
	// Let the pills grow to fill each row (two per row on a wide card) so a lone trailing
	// item stretches to fill instead of stranding a half-empty row — on a card whose whole
	// job is to signal urgency, a dead row undercuts it.
	rule(".attention-chips .attention-item",
		flex("1 1 40%"),
		minWidth("280px"),
	)
	rule(".attention-item",
		display("inline-flex"),
		alignItems("center"),
		gap("var(--space-2)"),
		textAlign("left"),
		background("transparent"),
		border("var(--border-hairline)"),
		borderRadius("var(--radius-md)"),
		padding("var(--space-1) var(--space-3)"),
		cursor("pointer"),
		fontSize("var(--font-size-sm)"),
		color("inherit"),
		lineHeight("1.3"),
		transition("background var(--motion-fast) var(--ease-standard), border-color var(--motion-fast) var(--ease-standard)"),
	)
	rule(".attention-list .attention-item",
		width("100%"),
	)
	rule(".attention-item:hover",
		background("color-mix(in srgb, var(--accent,#3b82f6) 8%, transparent)"),
		borderColor("color-mix(in srgb, var(--accent,#3b82f6) 35%, var(--border))"),
	)
	rule(".attention-item:focus-visible",
		outline("2px solid var(--accent,#3b82f6)"),
		outlineOffset("1px"),
	)
	rule(".attention-dot",
		fontSize("var(--font-size-xs)"),
		lineHeight("1"),
		flex("none"),
	)
	rule(".attention-text",
		overflow("hidden"),
		textOverflow("ellipsis"),
		whiteSpace("nowrap"),
	)
	rule(".attention-item.is-critical",
		borderLeft("3px solid var(--danger,#dc2626)"),
	)
	rule(".attention-item.is-critical .attention-dot",
		color("var(--danger,#dc2626)"),
	)
	rule(".attention-item.is-warning",
		borderLeft("3px solid var(--warn,#d97706)"),
	)
	rule(".attention-item.is-warning .attention-dot",
		color("var(--warn,#d97706)"),
	)
	rule(".attention-item.is-info .attention-dot",
		color("var(--text-dim)"),
	)
	rule(".wm .card + .card",
		marginTop("var(--space-4)"),
	)
	rule(".wm-toolbar",
		display("flex"),
		flexWrap("wrap"),
		alignItems("center"),
		gap("var(--space-3)"),
	)
	rule(".wm-sep",
		width("1px"),
		alignSelf("stretch"),
		minHeight("20px"),
		background("var(--border)"),
		margin("0 var(--space-1)"),
	)
	rule(".wm-table-wrap",
		overflowX("auto"),
		webkitOverflowScrolling("touch"),
	)
	rule(".wm-table",
		width("100%"),
		maxWidth("780px"),
	)
	rule(".wm-table th, .wm-table td",
		verticalAlign("middle"),
		paddingTop("var(--space-2)"),
		paddingBottom("var(--space-2)"),
	)
	rule(".wm-table th.wm-col-vis, .wm-table th.wm-col-size, .wm-table th.wm-col-order",
		textAlign("center"),
	)
	rule(".wm-col-vis",
		width("4.5rem"),
		textAlign("center"),
	)
	rule(".wm-col-size",
		width("1%"),
		whiteSpace("nowrap"),
	)
	rule(".wm-col-order",
		width("1%"),
		whiteSpace("nowrap"),
	)
	rule(".wm-name",
		fontWeight("var(--font-weight-semibold)"),
	)
	rule(".wm-row.is-hidden .wm-name",
		color("var(--text-dim)"),
		textDecoration("line-through"),
	)
	rule(".wm-row.is-hidden td:not(.wm-cell-name)",
		opacity(".5"),
	)
	rule(".wm-col-vis .switch",
		margin("0 auto"),
	)
	rule(".wm-size",
		display("inline-flex"),
		alignItems("center"),
		gap("var(--space-2)"),
	)
	rule(".wm-step",
		display("inline-flex"),
		alignItems("stretch"),
		border("var(--border-hairline)"),
		borderRadius("var(--radius-lg)"),
		overflow("hidden"),
	)
	rule(".wm-step-btn",
		width("26px"),
		height("28px"),
		border("0"),
		background("transparent"),
		cursor("pointer"),
		color("inherit"),
		fontSize("var(--font-size-lg)"),
		lineHeight("1"),
		display("inline-flex"),
		alignItems("center"),
		justifyContent("center"),
		transition("background var(--motion-fast) var(--ease-standard)"),
	)
	rule(".wm-step-btn:hover",
		background("color-mix(in srgb, var(--accent,#3b82f6) 10%, transparent)"),
	)
	rule(".wm-step-val",
		minWidth("2.6rem"),
		display("inline-flex"),
		alignItems("center"),
		justifyContent("center"),
		fontSize("var(--font-size-xs)"),
		color("var(--text-dim)"),
		borderLeft("var(--border-hairline)"),
		borderRight("var(--border-hairline)"),
		padding("0 var(--space-1)"),
	)
	rule(".wm-reorder",
		display("inline-flex"),
		gap("var(--space-1)"),
		justifyContent("center"),
	)
	rule(".wm-stack",
		display("grid"),
		alignItems("center"),
		justifyItems("start"),
	)
	rule(".wm-stack > *",
		gridArea("1 / 1"),
	)
	rule(".wm-col-order .wm-stack",
		justifyItems("center"),
	)
	rule(".wm-static",
		opacity("1"),
		color("var(--text-dim)"),
		fontVariantNumeric("tabular-nums"),
		transition("opacity var(--motion-fast, var(--motion-fast)) var(--var(--ease-standard)-standard, var(--ease-standard))"),
	)
	rule(".wm-size, .wm-reorder",
		opacity("0"),
		transition("opacity var(--motion-fast, var(--motion-fast)) var(--var(--ease-standard)-standard, var(--ease-standard))"),
	)
	rule(".wm-row:hover .wm-static, .wm-row:focus-within .wm-static",
		opacity("0"),
	)
	rule(".wm-row:hover .wm-size, .wm-row:hover .wm-reorder,\n      .wm-row:focus-within .wm-size, .wm-row:focus-within .wm-reorder",
		opacity("1"),
	)
	rule(".wm-arrow",
		display("inline-flex"),
		alignItems("center"),
		justifyContent("center"),
		width("28px"),
		height("28px"),
		border("var(--border-hairline)"),
		borderRadius("var(--radius-lg)"),
		background("transparent"),
		cursor("pointer"),
		color("inherit"),
		lineHeight("1"),
		transition("background var(--motion-fast) var(--ease-standard), border-color var(--motion-fast) var(--ease-standard)"),
	)
	rule(".wm-arrow:hover:not(:disabled)",
		background("color-mix(in srgb, var(--accent,#3b82f6) 10%, transparent)"),
		borderColor("color-mix(in srgb, var(--accent,#3b82f6) 35%, var(--border))"),
	)
	rule(".wm-arrow:disabled",
		opacity("var(--disabled-opacity)"),
		cursor("not-allowed"),
	)
	rule(".wm-style",
		display("grid"),
		gridTemplateColumns("minmax(0,1fr) 300px"),
		gap("var(--space-5)"),
		alignItems("start"),
	)
	ruleMedia("(max-width:820px)", ".wm-style",
		gridTemplateColumns("1fr"),
	)
	rule(".wm-style-grid",
		display("grid"),
		gridTemplateColumns("repeat(2,minmax(0,1fr))"),
		gap("var(--space-2) var(--space-5)"),
		marginTop("var(--space-3)"),
	)
	ruleMedia("(max-width:560px)", ".wm-style-grid",
		gridTemplateColumns("1fr"),
	)
	rule(".wm-style-row",
		display("flex"),
		alignItems("center"),
		justifyContent("space-between"),
		gap("var(--space-3)"),
		minHeight("34px"),
	)
	rule(".wm-style-label",
		fontSize("var(--font-size-sm)"),
		color("var(--text-dim)"),
	)
	rule(".wm-style-color",
		display("inline-flex"),
		alignItems("center"),
		gap("var(--space-2)"),
	)
	rule(".wm-color",
		width("2rem"),
		height("1.7rem"),
		padding("0"),
		border("var(--border-hairline)"),
		borderRadius("var(--radius-md)"),
		background("none"),
		cursor("pointer"),
	)
	rule(".wm-clear",
		width("1.4rem"),
		height("1.4rem"),
		border("var(--border-hairline)"),
		borderRadius("var(--radius-sm)"),
		background("transparent"),
		cursor("pointer"),
		color("var(--text-dim)"),
		lineHeight("1"),
		fontSize("var(--font-size-sm)"),
	)
	rule(".wm-clear:hover",
		color("var(--down,#dc2626)"),
		borderColor("var(--down,#dc2626)"),
	)
	rule(".wm-style-select",
		minWidth("8.5rem"),
	)
	rule(".wm-style-preview",
		position("sticky"),
		top("1rem"),
		display("flex"),
		flexDirection("column"),
		gap("var(--space-2)"),
	)
	rule(".wm-preview-label",
		fontSize("var(--font-size-xs)"),
		textTransform("uppercase"),
		letterSpacing(".06em"),
		color("var(--text-faint)"),
	)
	rule(".wm-preview-tile",
		position("static !important"),
		minHeight("120px"),
	)
	rule(".wb",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-4)"),
	)
	rule(".wb-stage",
		display("flex"),
		alignItems("center"),
		justifyContent("center"),
		minHeight("200px"),
		padding("var(--space-5)"),
		borderRadius("var(--radius-lg)"),
		background("var(--bg,#0e0e10)"),
		backgroundImage("radial-gradient(circle, color-mix(in srgb, var(--text-dim) 22%, transparent) 1px, transparent 1px)"),
		backgroundSize("16px 16px"),
		overflow("auto"),
	)
	rule(".wb-tile",
		position("static !important"),
		transition("width var(--motion-fast) var(--ease-standard), height var(--motion-fast) var(--ease-standard)"),
	)
	rule(".wb-size",
		display("flex"),
		flexWrap("wrap"),
		gap("var(--space-3)"),
	)
	rule(".wb-canvas",
		display("flex"),
		alignItems("center"),
		gap("0"),
		minHeight("128px"),
		padding("var(--space-5) var(--space-4)"),
		borderRadius("var(--radius-lg)"),
		border("var(--border-hairline)"),
		background("var(--bg,#0e0e10)"),
		backgroundImage("radial-gradient(circle, color-mix(in srgb, var(--text-dim) 22%, transparent) 1px, transparent 1px)"),
		backgroundSize("16px 16px"),
		overflowX("auto"),
	)
	rule(".wb-node",
		position("relative"),
		display("flex"),
		flexDirection("column"),
		alignItems("flex-start"),
		gap("var(--space-1)"),
		minWidth("8.5rem"),
		padding("var(--space-3) var(--space-4)"),
		borderRadius("var(--radius-lg)"),
		cursor("pointer"),
		textAlign("left"),
		color("inherit"),
		background("var(--bg-elev,#1a1a1d)"),
		border("1.5px solid var(--border)"),
		transition("border-color var(--motion-fast) var(--ease-standard), box-shadow var(--motion-fast) var(--ease-standard), transform var(--motion-fast) var(--ease-standard)"),
	)
	rule(".wb-node:hover",
		borderColor("color-mix(in srgb, var(--accent,#3b82f6) 45%, var(--border))"),
	)
	rule(".wb-node.is-active",
		borderColor("var(--accent,#3b82f6)"),
		boxShadow("0 0 0 3px color-mix(in srgb, var(--accent,#3b82f6) 22%, transparent)"),
	)
	rule(".wb-node-kind",
		fontSize("var(--font-size-xs)"),
		textTransform("uppercase"),
		letterSpacing(".06em"),
		color("var(--text-faint)"),
	)
	rule(".wb-node-val",
		fontSize("var(--font-size-md)"),
		fontWeight("var(--font-weight-semibold)"),
		color("var(--text)"),
	)
	rule(".wb-port",
		position("absolute"),
		top("50%"),
		width("9px"),
		height("9px"),
		borderRadius("var(--radius-pill)"),
		background("var(--bg,#0e0e10)"),
		border("1.5px solid var(--text-dim)"),
		transform("translateY(-50%)"),
	)
	rule(".wb-port-in",
		left("-5px"),
	)
	rule(".wb-port-out",
		right("-5px"),
	)
	rule(".wb-node.is-active .wb-port",
		borderColor("var(--accent,#3b82f6)"),
	)
	rule(".wb-edge",
		position("relative"),
		flex("0 0 2.75rem"),
		height("2px"),
		background("var(--border)"),
	)
	rule(".wb-edge::after",
		content("\"\""),
		position("absolute"),
		right("-1px"),
		top("50%"),
		transform("translateY(-50%)"),
		borderTop("5px solid transparent"),
		borderBottom("5px solid transparent"),
		borderLeft("7px solid var(--border)"),
	)
	rule(".muzak-btn, .notify-btn, .add-btn",
		display("inline-flex"),
		alignItems("center"),
		justifyContent("center"),
		width("30px"),
		height("30px"),
		border("0"),
		borderRadius("var(--radius-lg)"),
		background("var(--bg-elev,#1a1a1d)"),
		cursor("pointer"),
		color("var(--accent,#3b82f6)"),
		fontSize("var(--font-size-lg)"),
		lineHeight("1"),
		transition("background var(--motion-fast) var(--ease-standard), color var(--motion-fast) var(--ease-standard), opacity var(--motion-fast) var(--ease-standard)"),
	)
	rule(".muzak-btn:hover, .notify-btn:hover, .add-btn:hover",
		background("color-mix(in srgb, var(--accent,#3b82f6) 18%, var(--bg-elev,#1a1a1d))"),
	)
	rule(".muzak-btn, .notify-btn, .add-btn",
		transition("background var(--motion-fast) var(--ease-standard), color var(--motion-fast) var(--ease-standard), opacity var(--motion-fast) var(--ease-standard), transform var(--wonder-dur-fast) var(--wonder-var(--ease-standard))"),
	)
	rule(".muzak-btn.is-off",
		color("var(--text-faint)"),
		opacity(".7"),
	)
	rule(".muzak-btn.relative",
		position("relative"),
	)
	// The bell and its preview panel share one wrapper, so the panel anchors under the bell and
	// the dismissal helper treats a press on either as inside.
	rule(".notify-wrap",
		position("relative"),
		display("inline-flex"),
		overflow("visible"),
		zIndex("2"),
	)
	rule(".notify-panel",
		position("absolute"),
		top("calc(100% + 6px)"),
		right("0"),
		zIndex("var(--z-dropdown)"),
		background("var(--bg-elev)"),
		border("var(--border-hairline)"),
		borderRadius("var(--radius-lg)"),
		padding("var(--space-4)"),
		boxShadow("var(--shadow-menu)"),
		display("grid"),
		gap("var(--space-3)"),
	)
	rule(".notify-panel-foot",
		display("flex"),
		justifyContent("flex-end"),
	)
	// The bell's preview panel lists the items that need the user, one title and body per row.
	rule(".notify-preview-list",
		display("grid"),
		gap("var(--space-3)"),
		minWidth("16rem"),
		maxWidth("22rem"),
	)
	rule(".notify-preview-row",
		display("grid"),
		gap("var(--space-1)"),
	)
	rule(".notify-preview-title",
		fontWeight("var(--font-weight-semibold)"),
	)
	// The shared tool button anchors the unread-count badge to its corner.
	// Override .btn's overflow:hidden so the corner badge renders above the
	// button border and neighboring topbar actions without clipping.
	rule(".btn-tool.notify-bell, .notify-btn",
		position("relative"),
		overflow("visible"),
		zIndex("2"),
	)
	rule(".btn-tool.notify-bell::after",
		display("none"),
	)
	rule(".notify-badge",
		position("absolute"),
		top("-5px"),
		right("-5px"),
		zIndex("3"),
		minWidth("18px"),
		height("18px"),
		padding("0 var(--space-1)"),
		display("inline-flex"),
		alignItems("center"),
		justifyContent("center"),
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		lineHeight("1"),
		fontVariantNumeric("tabular-nums"),
		color("#fff"),
		background("var(--action-danger, var(--danger))"),
		border("2px solid var(--bg)"),
		borderRadius("var(--radius-pill)"),
		pointerEvents("none"),
	)
	rule(".set-range",
		width("11rem"),
		accentColor("var(--accent,#3b82f6)"),
		cursor("pointer"),
	)
	rule(".dash-check",
		flex("none"),
		width("18px"),
		height("18px"),
		display("inline-flex"),
		alignItems("center"),
		justifyContent("center"),
		background("transparent"),
		border("0"),
		cursor("pointer"),
		color("var(--text-dim)"),
		fontSize("var(--font-size-lg)"),
		lineHeight("1"),
	)
	rule(".dash-check[aria-checked=\"true\"]",
		color("var(--up,#16a34a)"),
	)
	rule(".dash-check:hover",
		color("var(--accent,#3b82f6)"),
	)
	rule(".cf-dialog",
		position("relative"),
		zIndex("1"),
		width("min(28rem,100%)"),
		background("var(--bg-card,#fff)"),
		border("var(--border-hairline)"),
		borderRadius("var(--radius-lg)"),
		boxShadow("0 12px 40px rgba(0,0,0,.3)"),
		padding("var(--space-5) var(--space-5) var(--space-4)"),
	)
	rule(".cf-dialog-title",
		fontFamily("var(--font-serif)"),
		fontSize("var(--font-size-lg)"),
		fontWeight("var(--font-weight-semibold)"),
		margin("0 0 var(--space-2)"),
	)
	rule(".cf-dialog-msg",
		color("var(--text,inherit)"),
		margin("0 0 var(--space-4)"),
		lineHeight("1.5"),
	)
	rule(".cf-dialog-input",
		width("100%"),
		marginBottom("var(--space-4)"),
	)
	rule(".cf-dialog-actions",
		display("flex"),
		justifyContent("flex-end"),
		gap("var(--space-2)"),
	)
	// "Who's using CashFlux?" profile-switch modal (C274): the panel rides the
	// standard .cf-dialog kit; the member cards are full-width standard-chrome
	// buttons (the .btn language) with the active profile accent-marked.
	rule(".cf-ps-cards",
		display("grid"),
		gap("var(--space-2)"),
		margin("var(--space-2) 0 var(--space-4)"),
	)
	rule(".ps-card",
		display("flex"),
		alignItems("center"),
		gap("var(--space-2)"),
		width("100%"),
		minHeight("44px"),
		padding("var(--space-2) var(--space-3)"),
		border("var(--border-hairline)"),
		borderRadius("var(--radius-lg)"),
		background("var(--bg-elev)"),
		color("var(--text)"),
		font("inherit"),
		fontWeight("var(--font-weight-medium)"),
		textAlign("left"),
		cursor("pointer"),
		transition("background-color var(--motion-fast) var(--var(--ease-standard)-standard), border-color var(--motion-fast) var(--var(--ease-standard)-standard)"),
	)
	rule(".ps-card:hover",
		background("color-mix(in srgb, var(--bg-elev) 94%, var(--text))"),
		borderColor("color-mix(in srgb, var(--border) 88%, var(--text))"),
	)
	rule(".ps-card-active",
		borderColor("var(--accent)"),
		background("color-mix(in srgb, var(--accent) 10%, var(--bg-elev))"),
	)
	rule(".ps-card-name",
		flex("1"),
		minWidth("0"),
		overflow("hidden"),
		textOverflow("ellipsis"),
		whiteSpace("nowrap"),
	)
	rule(".ps-pin-badge",
		flex("none"),
		fontSize("var(--font-size-sm)"),
	)
	rule(".ps-owner-note",
		margin("var(--space-1) 0 0"),
		fontSize("var(--font-size-xs)"),
	)
	rule(".btn-danger",
		background("linear-gradient(180deg, var(--action-danger), color-mix(in srgb, var(--action-danger) 85%, #000 15%))"),
		borderColor("color-mix(in srgb, var(--action-danger) 82%, #000 18%)"),
		color("#fff"),
		boxShadow("0 1px 2px rgba(0,0,0,0.28), inset 0 1px 0 rgba(255,255,255,0.16)"),
	)
	rule(".btn-danger:hover",
		filter("brightness(1.08)"),
	)
	rule(".row.subtask",
		borderLeft("2px solid var(--border)"),
	)
	rule(".rule-grip",
		display("inline-flex"),
		alignItems("center"),
		color("var(--text-faint)"),
		cursor("grab"),
		flex("none"),
		marginRight("var(--space-1)"),
	)
	rule(".row[draggable=\"true\"]:active",
		cursor("grabbing"),
		background("var(--bg-elev)"),
		opacity(".85 !important"),
	)
	ruleMedia("(max-width: 640px), (pointer: coarse)", ".btn",
		minHeight("44px"),
		paddingTop("clamp(var(--space-2), 1.5vw, var(--space-3))"),
		paddingBottom("clamp(var(--space-2), 1.5vw, var(--space-3))"),
		paddingLeft("clamp(var(--space-3), 2vw, var(--space-4))"),
		paddingRight("clamp(var(--space-3), 2vw, var(--space-4))"),
	)
	ruleMedia("(max-width: 640px), (pointer: coarse)", ".field",
		minHeight("44px"),
	)
	ruleMedia("(max-width: 640px), (pointer: coarse)", ".nav-link",
		minHeight("44px"),
		paddingLeft("var(--space-3)"),
		paddingRight("var(--space-3)"),
		display("inline-flex"),
		alignItems("center"),
	)
	ruleMedia("(max-width: 640px), (pointer: coarse)", ".btn-icon, .btn-del, .td-actions .btn",
		minWidth("44px"),
		minHeight("44px"),
	)
	ruleMedia("(max-width: 640px), (pointer: coarse)", ".txn-table .clr-toggle,\n        .txn-table .td-select .check",
		minWidth("44px"),
		minHeight("44px"),
		display("inline-flex"),
		alignItems("center"),
		justifyContent("center"),
	)
	ruleMedia("(max-width: 640px), (pointer: coarse)", ".data-pager .btn",
		minHeight("44px"),
		minWidth("44px"),
	)
	ruleMedia("(max-width: 640px), (pointer: coarse)", ".seg-btn",
		minHeight("44px"),
		paddingLeft("var(--space-4)"),
		paddingRight("var(--space-4)"),
	)
	ruleMedia("(max-width: 640px), (pointer: coarse)", ".rstep",
		minWidth("44px"),
		minHeight("44px"),
	)
	ruleMedia("(max-width: 640px), (pointer: coarse)", ".gear-inline, .gear-abs",
		minWidth("44px"),
		minHeight("44px"),
	)
	ruleMedia("(max-width: 640px), (pointer: coarse)", ".notify-btn, .muzak-btn, .add-btn, .add-caret, .menu-btn,\n        .icon-btn, .rail-collapse-btn",
		minWidth("44px"),
		minHeight("44px"),
	)
	ruleMedia("(max-width: 640px), (pointer: coarse)", ".topbar button, .rail button",
		minHeight("44px"),
		minWidth("44px"),
	)
	ruleMedia("(max-width: 640px), (pointer: coarse)", ".btn",
		minWidth("44px"),
	)
	ruleMedia("(max-width: 640px)", ".seg-btn",
		fontSize("var(--font-size-sm)"),
	)
	ruleMedia("(max-width: 640px)", ".rlabel",
		minWidth("0"),
		maxWidth("8rem"),
		textOverflow("ellipsis"),
		overflow("hidden"),
		whiteSpace("nowrap"),
		fontSize("var(--font-size-xs)"),
	)
	ruleMedia("(max-width: 640px)", ".topbar",
		rowGap("var(--space-2)"),
	)
	ruleMedia("(max-width: 640px)", ".topbar-controls",
		rowGap("var(--space-2)"),
	)
	ruleMedia("(max-width: 640px)", ".reso-control",
		flexWrap("wrap"),
		gap("var(--space-2)"),
		width("100%"),
	)
	ruleMedia("(max-width: 640px)", ".rcap",
		display("none"),
	)
	rule(".mobile-tabbar",
		display("none"),
	)
	ruleMedia("(max-width: 640px)", "main.cf-scroll",
		paddingBottom("calc(56px + env(safe-area-inset-bottom, 0) + 12px) !important"),
	)
	ruleMedia("(max-width: 640px)", ".mobile-tabbar",
		display("flex"),
		position("fixed"),
		bottom("0"),
		left("0"),
		right("0"),
		zIndex("var(--z-sticky)"),
		background("var(--bg-elev, #1a1a1d)"),
		borderTop("1px solid var(--border, #2a2a2c)"),
		paddingBottom("env(safe-area-inset-bottom, 0)"),
		height("calc(56px + env(safe-area-inset-bottom, 0))"),
		alignItems("stretch"),
		justifyContent("space-around"),
	)
	ruleMedia("(max-width: 640px)", ".mobile-tabbar .mobile-tab-item",
		display("flex"),
		flexDirection("column"),
		alignItems("center"),
		justifyContent("center"),
		gap("var(--space-1)"),
		flex("1"),
		minWidth("44px"),
		minHeight("44px"),
		background("transparent"),
		border("0"),
		color("var(--text-dim, #ababb3)"),
		font("inherit"),
		fontSize("var(--font-size-xs)"),
		letterSpacing("0.02em"),
		cursor("pointer"),
		transition("color var(--motion-fast) var(--ease-standard)"),
		padding("0"),
	)
	ruleMedia("(max-width: 640px)", ".mobile-tabbar .mobile-tab-item.active",
		color("var(--accent, #2e8b57)"),
		boxShadow("inset 0 2px 0 var(--accent, #2e8b57)"),
	)
	ruleMedia("(max-width: 640px)", ".mobile-tabbar .mobile-tab-item:hover",
		color("var(--text, #f4f4f5)"),
	)
	ruleMedia("(max-width: 640px)", ".mobile-tabbar .mobile-tab-label",
		fontSize("var(--font-size-xs)"),
		lineHeight("1"),
	)
	ruleMedia("(max-width: 640px)", ".app",
		paddingBottom("calc(56px + env(safe-area-inset-bottom, 0))"),
	)
	ruleMedia("(hover: none), (max-width: 640px)", ".rz",
		display("none !important"),
	)
	ruleMedia("(hover: none), (max-width: 640px)", ".ghandle, .grip",
		display("none !important"),
	)
	ruleMedia("(hover: none), (max-width: 640px)", ".bento-reset-btn",
		display("none !important"),
	)
	rule("#boot.hidden",
		pointerEvents("none !important"),
		zIndex("-1 !important"),
	)
	rule("#boot[style*=\"display: none\"],\n      #boot[style*=\"display:none\"]",
		display("none !important"),
		pointerEvents("none !important"),
		zIndex("-1 !important"),
	)
	rule("#app:not(:empty) ~ #boot,\n      body:has(#app:not(:empty)) #boot:not(.hidden)",
		// Fade the boot skeleton the instant the app mounts content, independent of the
		// JS hideBoot() path — on some heavy routes (Budgets, Accounts) the MutationObserver
		// dismissal lagged and the fully-opaque skeleton ghosted UNDER the fading-in app for
		// ~4s (doubled titles, "Getting your money in order…" showing through; task #2). The
		// #boot transition (motion-overlay, ~280ms) carries the fade; z-index/pointer-events
		// keep it inert behind #app in the meantime.
		opacity("0 !important"),
		pointerEvents("none !important"),
		zIndex("-1 !important"),
	)
	rule(".labeled-field",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-1)"),
		width("100%"),
		minWidth("0"),
	)
	rule(".labeled-field .t-caption",
		whiteSpace("normal"),
		overflowWrap("break-word"),
		fontSize("var(--font-size-xs)"),
		color("var(--text-dim)"),
		lineHeight("1.3"),
	)
	rule(".labeled-field .field",
		width("100%"),
		minWidth("0"),
	)
	rule(".card > .form-grid",
		maxWidth("660px"),
	)
	rule(".card > .form-grid + *",
		maxWidth("none"),
	)
	rule(".page",
		paddingLeft("clamp(var(--space-3), 3vw, var(--space-5))"),
		paddingRight("clamp(var(--space-3), 3vw, var(--space-5))"),
		paddingTop("clamp(var(--space-4), 3dvh, var(--space-5))"),
		paddingBottom("clamp(var(--space-6), 5dvh, var(--space-8))"),
	)
	rule(".page-title",
		fontSize("var(--font-size-2xl)"),
	)
	rule(".card",
		padding("clamp(var(--space-3), 2.5vw, var(--space-5))"),
	)
	rule(".topbar",
		minHeight("clamp(3rem, 6svh, 3.5rem)"),
	)
	rule(".card",
		borderRadius("var(--radius-lg)"),
	)
	rule(".stat",
		borderRadius("var(--radius-lg)"),
	)
	rule("[data-density=\"compact\"] .card",
		borderRadius("var(--radius-lg)"),
	)
	rule(".stat-value.neg",
		color("var(--money-negative) !important"),
	)
	rule(".stat-value.pos",
		color("var(--money-positive) !important"),
	)
	rule(".budget-amount",
		fontVariantNumeric("tabular-nums"),
		fontWeight("var(--font-weight-semibold)"),
	)
	rule(".card .budget-amount",
		color("var(--text)"),
	)
	rule("[data-theme=\"light\"] .card .budget-amount",
		color("#1c1c1e"),
	)
	rule(".section-divider",
		marginTop("var(--space-6)"),
		marginBottom("var(--space-4)"),
	)
	rule(".section-divider:first-child",
		marginTop("0"),
	)
	rule(".card",
		marginBottom("var(--space-5)"),
	)
	rule(".mermaid",
		fontFamily("inherit"),
	)
	rule(".mermaid svg text",
		fontFamily("inherit !important"),
		fontSize("var(--font-size-sm) !important"),
	)
	rule("main .t-caption:first-child",
		fontSize("var(--font-size-sm)"),
		fontWeight("var(--font-weight-medium)"),
		color("var(--text-dim)"),
		marginBottom("var(--space-4)"),
	)
	rule(".card .btn[title*=\"Download\"], .card .btn[title*=\"Tax\"]",
		fontSize("var(--font-size-xs)"),
		padding("var(--space-1) var(--space-2)"),
		opacity("0.65"),
	)
	rule(".card .btn[title*=\"Download\"]:hover, .card .btn[title*=\"Tax\"]:hover",
		opacity("1"),
	)
	rule("[data-theme=\"light\"] .topbar",
		background("rgba(247,246,243,0.92) !important"),
		borderBottomColor("#e4e2dd !important"),
	)
	rule("[data-theme=\"light\"] aside.rail,\n      [data-theme=\"light\"] .rail",
		background("var(--bg-elev) !important"),
	)
	rule("[data-theme=\"light\"] aside.rail .nv.active,\n      [data-theme=\"light\"] aside.rail a[aria-current]",
		backgroundColor("var(--accent-dim, #e4f3ea) !important"),
		color("var(--text, #1c1c1e) !important"),
		fontWeight("var(--font-weight-semibold) !important"),
	)
	rule("[data-theme=\"light\"] aside.rail .nv",
		color("var(--text-dim, #56565c)"),
	)
	rule("[data-theme=\"light\"] aside.rail .nv:hover",
		backgroundColor("var(--hover, #e8e6e1)"),
		color("var(--text, #1c1c1e)"),
	)
	rule("[data-theme=\"light\"] .muzak-btn,\n      [data-theme=\"light\"] .notify-btn,\n      [data-theme=\"light\"] .add-btn",
		backgroundColor("var(--bg-card, #ffffff) !important"),
		border("1px solid var(--border, #e4e2dd) !important"),
		color("var(--accent, #2e8b57) !important"),
	)
	rule("[data-theme=\"light\"] .muzak-btn:hover,\n      [data-theme=\"light\"] .notify-btn:hover,\n      [data-theme=\"light\"] .add-btn:hover",
		backgroundColor("var(--hover, #e8e6e1) !important"),
	)
	rule("[data-theme=\"light\"] .add-menu",
		backgroundColor("var(--bg-card, #ffffff) !important"),
		borderColor("var(--border, #e4e2dd) !important"),
		boxShadow("0 8px 24px rgba(0,0,0,.12) !important"),
	)
	rule("[data-theme=\"light\"] .add-item",
		color("var(--text, #1c1c1e) !important"),
	)
	ruleMedia("(max-width: 1024px)", ".add-menu",
		right("auto"),
		left("0"),
		minWidth("200px"),
	)
	ruleMedia("(max-width: 768px)", ".topbar-controls",
		alignItems("center"),
		justifyContent("space-between"),
	)
	ruleMedia("(max-width: 768px)", ".reso-control",
		flex("1"),
		minWidth("0"),
	)
	ruleMedia("(max-width: 768px)", "html, body, #app",
		overflowX("hidden"),
		maxWidth("100vw"),
	)
	ruleMedia("(max-width: 768px)", "aside.rail",
		width("56px"),
	)
	ruleMedia("(max-width: 768px)", "aside.rail .brand-name,\n        aside.rail .nv span,\n        aside.rail nav .rail-section,\n        aside.rail .hh-text",
		display("none"),
	)
	ruleMedia("(max-width: 768px)", "aside.rail .nv",
		justifyContent("center"),
		gap("0"),
		paddingLeft("0"),
		paddingRight("0"),
	)
	ruleMedia("(max-width: 768px)", "aside.rail .railhead",
		paddingLeft("0"),
		paddingRight("0"),
		justifyContent("center"),
	)
	ruleMedia("(max-width: 768px)", "aside.rail .hh",
		justifyContent("center"),
		paddingLeft("0"),
		paddingRight("0"),
	)
	rule("[data-theme=\"light\"] .hh",
		backgroundColor("var(--bg-card, #ffffff)"),
		borderTopColor("var(--border, #e4e2dd)"),
	)
	rule(".add-backdrop",
		pointerEvents("none"),
	)
	rule(".add-backdrop:not(.hidden-menu)",
		pointerEvents("auto"),
	)
	rule("#cf-applock-input:focus, #cf-applock-setup input:focus",
		outline("2px solid var(--accent, #2e8b57)"),
		outlineOffset("2px"),
	)
	rule("#cf-applock-gate button, #cf-applock-setup button",
		transition("filter var(--motion-fast) var(--ease-standard), transform var(--motion-fast) var(--ease-standard)"),
	)
	rule("#cf-applock-gate button:hover, #cf-applock-setup button:hover",
		filter("brightness(1.08)"),
	)
	rule("#cf-applock-gate button:active, #cf-applock-setup button:active",
		transform("scale(.97)"),
	)
	keyframes("cf-applock-shake",
		at("0%,100%",
			transform("translateX(0)"),
		),
		at("20%,60%",
			transform("translateX(-6px)"),
		),
		at("40%,80%",
			transform("translateX(6px)"),
		),
	)
	ruleMedia("(prefers-reduced-motion: no-preference)", "#cf-applock-input.cf-applock-shake",
		animation("cf-applock-shake .35s ease"),
	)
	ruleMedia("(prefers-reduced-motion: no-preference)", "#cf-applock-setup",
		animation("cf-applock-fade .25s ease both"),
	)
	ruleMedia("(prefers-reduced-motion: no-preference)", "#cf-applock-gate",
		animation("cf-applock-fade .25s ease both"),
	)
	keyframes("cf-applock-fade",
		at("from",
			opacity("0"),
		),
		at("to",
			opacity("1"),
		),
	)
	rule(".sync-chip",
		margin("0 var(--space-3) var(--space-2)"),
		padding("var(--space-1) var(--space-2)"),
		borderRadius("var(--radius-pill)"),
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		border("var(--border-hairline)"),
		background("var(--bg-elev)"),
		color("var(--text-dim)"),
		cursor("pointer"),
		width("calc(100% - 1.5rem)"),
		justifyContent("flex-start"),
	)
	rule(".sync-chip:hover",
		color("var(--text)"),
		borderColor("var(--accent)"),
	)
	rule(".sync-chip .sync-dot",
		width("7px"),
		height("7px"),
		borderRadius("var(--radius-pill)"),
		background("currentColor"),
		flex("none"),
	)
	rule(".sync-chip .sync-pending",
		marginLeft("auto"),
		fontVariantNumeric("tabular-nums"),
		opacity("0.8"),
	)
	rule(".sync-ok",
		color("var(--up, #54b884)"),
	)
	rule(".sync-busy .sync-dot",
		animation("cf-pulse 1s ease-in-out infinite"),
	)
	rule(".sync-off",
		color("var(--text-faint)"),
	)
	rule(".sync-warn",
		color("var(--warn, #f59e0b)"),
	)
	rule(".sync-err",
		color("var(--danger)"),
	)
	rule("aside.rail.collapsed .sync-chip",
		width("34px"),
		margin("0 auto var(--space-2)"),
		padding("var(--space-1) 0"),
		justifyContent("center"),
		gap("0"),
	)
	rule("aside.rail.collapsed .sync-chip span:not(.sync-dot)",
		display("none"),
	)
	rule("aside.rail.collapsed .sync-chip .sync-dot",
		width("10px"),
		height("10px"),
	)
	keyframes("cf-pulse",
		at("0%,100%",
			opacity("1"),
		),
		at("50%",
			opacity("0.35"),
		),
	)
	// Compact one-line Cloud rail row (2026-07-17 audit P0): icon + label + ✕.
	// Deliberately a quiet row, not a promo card, so it never competes with the
	// primary navigation for rail space at short viewport heights.
	rule(".cloud-mention",
		margin("0 var(--space-3) var(--space-2)"),
		padding("var(--space-1) var(--space-1)"),
		borderRadius("var(--radius-md)"),
	)
	rule(".cloud-mention-link",
		padding("var(--space-1) var(--space-2)"),
		borderRadius("var(--radius-md)"),
		color("var(--text-dim)"),
		fontSize("var(--font-size-sm)"),
		textDecoration("none"),
	)
	rule(".cloud-mention-link:hover",
		background("var(--hover)"),
		color("var(--text)"),
	)
	rule(".cloud-mention-x",
		display("flex"),
		alignItems("center"),
		justifyContent("center"),
		width("1.5rem"),
		height("1.5rem"),
		borderRadius("var(--radius-md)"),
		color("var(--text-faint)"),
		flexShrink("0"),
	)
	rule(".cloud-mention-x:hover",
		background("var(--hover)"),
		color("var(--text)"),
	)
	// The narrow (icon-only) mobile rail has no room for a labeled row, and a
	// stripped icon-only promo reads as mystery chrome — hide it outright.
	// Two-class selector: the row's tw.Flex utility (whose sheet loads AFTER the
	// design system and wins ties by order) would otherwise out-cascade a bare
	// .cloud-mention display:none.
	ruleMedia("(max-width: 768px)", "aside.rail .cloud-mention",
		display("none !important"),
	)
	// At very short desktop heights the rail's nav needs every row; the Cloud
	// mention is the first thing to yield.
	ruleMedia("(max-height: 560px)", "aside.rail .cloud-mention",
		display("none !important"),
	)
	rule(".upsheet-backdrop",
		position("fixed"),
		inset("0"),
		zIndex("var(--z-overlay)"),
		display("flex"),
		alignItems("flex-end"),
		justifyContent("center"),
		background("rgba(4,4,6,.45)"),
	)
	rule(".upsheet",
		width("100%"),
		maxWidth("420px"),
		margin("0 var(--space-3) var(--space-3)"),
		padding("var(--space-4) var(--space-4) var(--space-5)"),
		background("var(--bg-card)"),
		border("var(--border-hairline)"),
		borderRadius("var(--radius-lg)"),
		boxShadow("0 20px 50px -16px rgba(0,0,0,.6)"),
	)
	rule(".upsheet-title",
		fontFamily("var(--font-serif)"),
		fontSize("var(--font-size-xl)"),
		fontWeight("var(--font-weight-semibold)"),
		margin("0 0 var(--space-2)"),
	)
	rule(".upsheet-benefits",
		margin("0 0 var(--space-3)"),
		paddingLeft("var(--space-4)"),
		display("flex"),
		flexDirection("column"),
		gap("var(--space-1)"),
	)
	rule(".upsheet-price",
		margin("var(--space-1) 0"),
	)
	rule(".upsheet-trust",
		margin("0 0 var(--space-1)"),
	)
	rule(".sub-banner",
		display("block"),
		padding("var(--space-2) var(--space-4)"),
		fontSize("var(--font-size-sm)"),
		fontWeight("var(--font-weight-medium)"),
		border("0"),
		borderBottom("var(--border-hairline)"),
		cursor("pointer"),
	)
	rule(".sub-trial",
		background("var(--accent-dim, #e4f3ea)"),
		color("var(--accent, #2e8b57)"),
	)
	rule(".sub-pastdue",
		background("#5a3a1a"),
		color("#fcd9a8"),
	)
	rule(".sub-canceled",
		background("var(--bg-elev)"),
		color("var(--text-dim)"),
	)
	rule("[data-theme=\"light\"] .sub-pastdue",
		background("#fff4e5"),
		color("#92510a"),
	)
	ruleMedia("(prefers-reduced-motion: no-preference)", ".upsheet",
		animation("cf-applock-fade .2s ease both"),
	)
}
