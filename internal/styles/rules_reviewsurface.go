// SPDX-License-Identifier: MIT

package styles

// registerReviewSurface emits the dual-mode review surface (C500–C512): the
// tiered merchant list, the single-charge view with its context band, the
// pinned action bar, and the shared category picker.
//
// Every colour is a token. The surface lives inside a 90vw × 90vh FlipPanel, so
// the body scrolls and the footer pins — nothing here may introduce a second
// scroll container.
func registerReviewSurface() {
	// ---- shell ---------------------------------------------------------------
	rule(".rvs",
		// --rvs-tail is the caret column plus its gap. The member rows reserve the
		// SAME space on their right, so the money column lines up between a
		// merchant and the charges inside it instead of staggering by 35px.
		// The panel is mounted with FlushBody, which strips ITS padding so this
		// body can pin its own footer. The gutter therefore has to live here —
		// without it the rows and the keyboard hint sat flush against the panel
		// edge, which is what read as "crooked".
		customProp("--rvs-gutter", "1.35rem"),
		customProp("--rvs-tail", "2.05rem"),
		// --rvs-indent puts a charge's date under the merchant's name, not 3px off.
		customProp("--rvs-indent", "2.8rem"),
		display("flex"),
		flexDirection("column"),
		height("100%"),
		minHeight("0"),
	)
	rule(".rvs-head .seg button",
		whiteSpace("nowrap"),
	)
	rule(".rvs-head",
		display("flex"),
		alignItems("center"),
		gap("var(--space-4)"),
		flexWrap("wrap"),
		flex("none"),
		padding("0 var(--rvs-gutter) var(--space-4)"),
		borderBottom("var(--border-hairline)"),
	)
	rule(".rvs-kbd",
		marginLeft("auto"),
		color("var(--text-faint)"),
		fontSize("var(--font-size-xs)"),
	)

	// ---- scope strip (C554) --------------------------------------------------
	// Which population Review is working through, above everything else, because
	// every count below it is relative to this one. Quiet — it is context for the
	// work, not part of it — but never absent: the strip renders over the empty
	// state too, where "nothing here" and "nothing anywhere" have to read apart.
	rule(".rvs-scope",
		display("flex"),
		alignItems("center"),
		gap("var(--space-3)"),
		flexWrap("wrap"),
		flex("none"),
		padding("var(--space-3) var(--rvs-gutter) var(--space-3)"),
		borderBottom("var(--border-hairline)"),
		background("var(--bg-elev)"),
	)
	rule(".rvs-scope-note",
		color("var(--text-dim)"),
		fontSize("var(--font-size-xs)"),
		minWidth("0"),
	)
	ruleMedia("(max-width: 560px)", ".rvs-scope",
		alignItems("stretch"),
		flexDirection("column"),
		gap("var(--space-2)"),
	)

	// ---- commit scope + its confirmation (C653) ------------------------------
	rule(".rvs-cscope",
		display("flex"),
		alignItems("center"),
		gap("var(--space-3)"),
		flexWrap("wrap"),
		marginTop("var(--space-4)"),
	)
	rule(".rvs-cscope .seg button",
		whiteSpace("nowrap"),
	)
	// The one-charge card's static answer, sized to sit where the control would.
	rule(".rvs-cscope-label",
		color("var(--text-dim)"),
		fontSize("var(--font-size-xs)"),
	)
	rule(".rvs-cscope-fixed",
		color("var(--text)"),
		fontSize("var(--font-size-md)"),
	)
	// The second step of a merchant-wide write takes the whole action bar, so the
	// question cannot be missed beside the buttons it replaced.
	rule(".rvs-confirm-all",
		display("flex"),
		alignItems("center"),
		gap("var(--space-3)"),
		flexWrap("wrap"),
		marginLeft("auto"),
		padding("var(--space-2) var(--space-3)"),
		border("1px solid var(--severity-warn)"),
		borderRadius("var(--radius-md)"),
		background("var(--bg-elev)"),
	)
	rule(".rvs-confirm-q",
		color("var(--text)"),
		fontSize("var(--font-size-md)"),
	)
	rule(".rvs-confirm-facts",
		color("var(--text-dim)"),
		fontSize("var(--font-size-xs)"),
	)

	// ---- cross-page corrections (C559) ---------------------------------------
	rule(".rvs-links",
		display("flex"),
		alignItems("center"),
		gap("var(--space-3)"),
		flexWrap("wrap"),
		marginTop("var(--space-3)"),
		paddingTop("var(--space-3)"),
		borderTop("var(--border-dashed)"),
		fontSize("var(--font-size-xs)"),
	)
	rule(".rvs-links-lead",
		color("var(--text-faint)"),
	)
	// The "this leaves" mark. Quiet, but present on the links that navigate and
	// absent from the New category button beside them, which does not.
	rule(".rvs-links-out",
		marginLeft("var(--space-1)"),
		color("var(--text-faint)"),
	)
	rule(".rvs-body",
		flex("1"),
		minHeight("0"),
		overflowY("auto"),
		padding("var(--space-4) var(--rvs-gutter) 0"),
	)
	rule(".rvs-foot",
		flex("none"),
		display("flex"),
		alignItems("center"),
		gap("var(--space-4)"),
		flexWrap("wrap"),
		padding("var(--space-3) var(--rvs-gutter)"),
		marginTop("var(--space-2)"),
		borderTop("var(--border-hairline)"),
	)
	rule(".rvs-foot-acts",
		marginLeft("auto"),
		display("flex"),
		gap("var(--space-2)"),
		flexWrap("wrap"),
	)
	rule(".rvs-foot-n", fontWeight("var(--font-weight-semibold)"))
	rule(".rvs-foot-sub",
		color("var(--text-faint)"),
		fontSize("var(--font-size-xs)"),
	)
	rule(".rvs-done",
		alignItems("center"),
		justifyContent("center"),
		textAlign("center"),
		gap("var(--space-2)"),
	)

	// ---- the signature line: charges collapse into decisions -----------------
	rule(".rvs-collapse",
		display("flex"),
		alignItems("baseline"),
		gap("var(--space-3)"),
		flexWrap("wrap"),
		marginBottom("var(--space-2)"),
	)
	rule(".rvs-big",
		fontFamily("var(--font-serif)"),
		fontSize("var(--font-size-hero)"),
		fontWeight("var(--font-weight-semibold)"),
		lineHeight("1"),
		letterSpacing("-0.02em"),
		fontVariantNumeric("tabular-nums"),
	)
	rule(".rvs-big.is-accent", color("var(--accent)"))
	rule(".rvs-unit",
		color("var(--text-dim)"),
		fontSize("var(--font-size-sm)"),
	)
	rule(".rvs-arrow",
		color("var(--text-faint)"),
		padding("0 var(--space-1)"),
	)
	rule(".rvs-note",
		color("var(--text-faint)"),
		fontSize("var(--font-size-xs)"),
		maxWidth("66ch"),
		margin("0 0 var(--space-4)"),
	)
	rule(".rvs-notice",
		color("var(--accent)"),
		fontSize("var(--font-size-sm)"),
		margin("0 0 var(--space-3)"),
	)
	rule(".rvs-warn",
		color("var(--danger)"),
		fontSize("var(--font-size-xs)"),
		margin("var(--space-3) 0 0"),
	)

	// ---- SMART+ scan strip ---------------------------------------------------
	rule(".rvs-smart",
		display("flex"),
		alignItems("center"),
		gap("var(--space-4)"),
		flexWrap("wrap"),
		padding("var(--space-3) var(--space-4)"),
		border("var(--border-hairline)"),
		background("var(--bg-elev)"),
		borderRadius("var(--radius-sm)"),
		marginBottom("var(--space-4)"),
	)
	rule(".rvs-smart-mark",
		width("26px"),
		height("26px"),
		flex("none"),
		display("grid"),
		prop("place-content", "center"),
		border("1px solid var(--accent)"),
		color("var(--accent)"),
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		borderRadius("var(--radius-sm)"),
	)
	rule(".rvs-smart-main", flex("1"), minWidth("240px"))
	rule(".rvs-smart-t", fontSize("var(--font-size-sm)"), fontWeight("var(--font-weight-semibold)"))
	rule(".rvs-smart-sub",
		color("var(--text-faint)"),
		fontSize("var(--font-size-xs)"),
		marginTop("var(--space-1)"),
	)

	// ---- confidence legend ---------------------------------------------------
	rule(".rvs-legend",
		display("flex"),
		gap("var(--space-4)"),
		flexWrap("wrap"),
		color("var(--text-faint)"),
		fontSize("var(--font-size-xs)"),
		marginBottom("var(--space-4)"),
	)
	rule(".rvs-legend > span",
		display("inline-flex"),
		alignItems("center"),
		gap("var(--space-2)"),
	)
	rule(".rvs-dot",
		width("8px"),
		height("8px"),
		flex("none"),
		borderRadius("var(--radius-pill)"),
		display("inline-block"),
		background("var(--border)"),
	)
	rule(".rvs-dot.is-ready", background("var(--accent)"))
	rule(".rvs-dot.is-look", background("var(--brand)"))
	rule(".rvs-dot.is-none", background("var(--border)"))

	// ---- tiers ---------------------------------------------------------------
	rule(".rvs-tier", marginBottom("var(--space-5)"))
	rule(".rvs-tier-head",
		display("flex"),
		alignItems("center"),
		gap("var(--space-3)"),
		flexWrap("wrap"),
		paddingBottom("var(--space-2)"),
		borderBottom("var(--border-hairline)"),
	)
	rule(".rvs-tier-mark",
		width("3px"),
		alignSelf("stretch"),
		minHeight("18px"),
		background("var(--border)"),
	)
	rule(".rvs-tier.is-ready .rvs-tier-mark", background("var(--accent)"))
	rule(".rvs-tier.is-look .rvs-tier-mark", background("var(--brand)"))
	rule(".rvs-tier-name", fontWeight("var(--font-weight-semibold)"), fontSize("var(--font-size-md)"))
	rule(".rvs-tier-count",
		color("var(--text-faint)"),
		fontSize("var(--font-size-xs)"),
	)
	rule(".rvs-tier-act", marginLeft("auto"))

	// ---- merchant group row --------------------------------------------------
	rule(".rvs-grp", borderBottom("var(--border-hairline)"))
	rule(".rvs-grp-row",
		display("grid"),
		gridTemplateColumns("26px 1fr auto"),
		gap("var(--space-3)"),
		alignItems("center"),
		padding("var(--space-3) var(--space-2)"),
		transition("background var(--motion-fast) var(--ease-standard)"),
	)
	rule(".rvs-grp-row:hover", background("var(--bg-elev)"))
	// The keyboard's current row. Distinct from selection: focus is where you
	// are, selection is what you have chosen.
	rule(".rvs-grp.is-focus .rvs-grp-row",
		outline("2px solid var(--brand)"),
		outlineOffset("-2px"),
	)
	rule(".rvs-grp.is-sel .rvs-grp-row",
		background("color-mix(in srgb, var(--accent) 12%, transparent)"),
		boxShadow("var(--rail-accent)"),
	)
	rule(".rvs-grp-main", minWidth("0"))
	rule(".rvs-grp-name",
		display("flex"),
		alignItems("baseline"),
		gap("var(--space-2)"),
		flexWrap("wrap"),
	)
	rule(".rvs-grp-n",
		color("var(--text-faint)"),
		fontSize("var(--font-size-xs)"),
	)
	rule(".rvs-grp-raw",
		marginTop("var(--space-1)"),
		color("var(--text-faint)"),
		fontSize("var(--font-size-xs)"),
		fontFamily("var(--font-mono)"),
		overflow("hidden"),
		textOverflow("ellipsis"),
		whiteSpace("nowrap"),
	)
	rule(".rvs-grp-right",
		display("flex"),
		alignItems("center"),
		gap("var(--space-3)"),
		justifyContent("flex-end"),
	)
	rule(".rvs-grp-total",
		fontWeight("var(--font-weight-medium)"),
		minWidth("92px"),
		textAlign("right"),
		fontVariantNumeric("tabular-nums"),
	)
	// The category is an editable control, not a label: switching one must not
	// cost a trip through a modal (Cam, 2026-08-15).
	rule(".rvs-cat",
		background("var(--bg-elev)"),
		border("var(--border-hairline)"),
		borderRadius("var(--radius-sm)"),
		color("var(--text)"),
		font("inherit"),
		fontSize("var(--font-size-xs)"),
		padding("var(--space-1) var(--space-2)"),
		maxWidth("230px"),
	)
	rule(".rvs-cat:hover", background("var(--hover)"))
	// A category the user set by hand is marked, and auto-fill never overwrites it.
	rule(".rvs-cat[data-manual=\"true\"]", borderColor("var(--accent)"))
	// The escape hatch into the category picker. A BUTTON, not an option inside
	// the select: a sentinel option can be committed as the select's live value
	// and left displayed as though it were a real category.
	rule(".rvs-newcat",
		background("var(--bg-elev)"),
		border("var(--border-hairline)"),
		borderRadius("var(--radius-sm)"),
		color("var(--text-dim)"),
		cursor("pointer"),
		width("1.7rem"),
		height("1.7rem"),
		flex("none"),
		lineHeight("1"),
		fontSize("var(--font-size-md)"),
	)
	rule(".rvs-newcat:hover",
		background("var(--hover)"),
		color("var(--text)"),
		borderColor("var(--accent)"),
	)
	rule(".rvs-assign-row",
		display("flex"),
		flexWrap("wrap"),
		alignItems("center"),
		gap("var(--space-2)"),
	)
	rule(".rvs-assign-row select", flex("1 1 12rem"), minWidth("0"))
	rule(".rvs-assign-row .rvs-newcat",
		width("auto"),
		height("auto"),
		minHeight("2rem"),
		padding("var(--space-2) var(--space-3)"),
		whiteSpace("nowrap"),
		flex("0 0 auto"),
	)
	rule(".rvs-caret",
		background("none"),
		border("0"),
		width("1.35rem"),
		flex("none"),
		textAlign("center"),
		color("var(--text-faint)"),
		padding("var(--space-1) var(--space-2)"),
		lineHeight("1"),
		cursor("pointer"),
		transition("transform var(--motion-fast) var(--ease-standard)"),
	)
	rule(".rvs-caret:hover", color("var(--text)"))
	rule(".rvs-grp.is-open .rvs-caret", transform("rotate(90deg)"))

	rule(".rvs-members",
		padding("var(--space-1) var(--space-2) var(--space-3)"),
		paddingLeft("var(--rvs-indent)"),
		// + 0.4rem for the group row's own right padding, or the money column
		// still lands 6px out.
		paddingRight("calc(var(--rvs-tail) + 0.4rem)"),
		background("var(--bg)"),
	)
	rule(".rvs-mem",
		display("grid"),
		gridTemplateColumns("92px 1fr auto"),
		gap("var(--space-3)"),
		alignItems("center"),
		padding("var(--space-2) 0"),
		borderTop("var(--border-hairline)"),
		fontSize("var(--font-size-sm)"),
	)
	rule(".rvs-mem:first-child", borderTop("0"))
	rule(".rvs-mem-date",
		color("var(--text-faint)"),
		fontSize("var(--font-size-xs)"),
	)
	rule(".rvs-mem-desc",
		color("var(--text-dim)"),
		overflow("hidden"),
		textOverflow("ellipsis"),
		whiteSpace("nowrap"),
	)
	rule(".rvs-mem-amt",
		fontWeight("var(--font-weight-medium)"),
		textAlign("right"),
		minWidth("92px"),
		fontVariantNumeric("tabular-nums"),
	)
	rule(".rvs-more",
		color("var(--brand)"),
		fontSize("var(--font-size-xs)"),
		margin("var(--space-2) 0 0"),
	)

	// ---- single mode: two columns so 90vw is earned, not wasted --------------
	rule(".rvs-single",
		display("grid"),
		gridTemplateColumns("minmax(0, 1fr) minmax(0, 400px)"),
		gap("var(--space-5)"),
		alignItems("start"),
		maxWidth("1180px"),
		margin("0 auto"),
	)
	rule(".rvs-assign",
		border("var(--border-hairline)"),
		borderTop("0"),
		background("var(--bg-elev)"),
		padding("var(--space-4) var(--space-4)"),
	)
	rule(".rvs-why",
		color("var(--text-dim)"),
		fontSize("var(--font-size-xs)"),
		marginTop("var(--space-2)"),
	)

	// ---- context band --------------------------------------------------------
	rule(".rvs-band",
		border("var(--border-hairline)"),
		background("var(--bg)"),
	)
	rule(".rvs-band-head",
		padding("var(--space-3) var(--space-4)"),
		borderBottom("var(--border-hairline)"),
		color("var(--text-dim)"),
		fontSize("var(--font-size-xs)"),
		letterSpacing("0.05em"),
		textTransform("uppercase"),
	)
	rule(".rvs-ctx",
		padding("var(--space-3) var(--space-4)"),
		borderBottom("var(--border-hairline)"),
	)
	rule(".rvs-ctx:last-child", borderBottom("0"))
	rule(".rvs-ctx.is-warn", background("color-mix(in srgb, var(--danger) 8%, transparent)"))
	rule(".rvs-ctx-t", marginBottom("var(--space-2)"))
	rule(".rvs-ctx-why",
		color("var(--text-faint)"),
		fontSize("var(--font-size-xs)"),
		marginLeft("var(--space-2)"),
	)
	rule(".rvs-link-row",
		display("grid"),
		gridTemplateColumns("92px 88px 1fr"),
		gap("var(--space-3)"),
		alignItems("baseline"),
		padding("var(--space-1) 0"),
		fontSize("var(--font-size-xs)"),
		color("var(--text-dim)"),
	)
	rule(".rvs-link-amt",
		color("var(--text)"),
		textAlign("right"),
		fontVariantNumeric("tabular-nums"),
	)
	rule(".rvs-link-desc",
		overflow("hidden"),
		textOverflow("ellipsis"),
		whiteSpace("nowrap"),
	)

	// ---- shared category picker ---------------------------------------------
	rule(".catpick-back",
		position("fixed"),
		inset("0"),
		background("rgba(0,0,0,.5)"),
		zIndex("var(--z-dialog)"),
		display("grid"),
		placeItems("start center"),
		paddingTop("10vh"),
	)
	rule(".catpick",
		width("min(94vw, 430px)"),
		maxHeight("72vh"),
		display("flex"),
		flexDirection("column"),
		background("var(--bg-card)"),
		border("var(--border-hairline)"),
		boxShadow("0 18px 48px rgba(0,0,0,.45)"),
	)
	rule(".catpick-search",
		padding("var(--space-3)"),
		borderBottom("var(--border-hairline)"),
	)
	rule(".catpick-list",
		overflowY("auto"),
		padding("var(--space-1) 0"),
	)
	rule(".catpick-opt",
		display("block"),
		width("100%"),
		background("none"),
		border("0"),
		textAlign("left"),
		padding("var(--space-2) var(--space-3)"),
		fontSize("var(--font-size-sm)"),
		color("var(--text)"),
		cursor("pointer"),
	)
	rule(".catpick-opt:hover", background("var(--hover)"))
	rule(".catpick-opt.is-child", paddingLeft("var(--space-6)"))
	rule(".catpick-opt.is-sel", color("var(--accent)"), fontWeight("var(--font-weight-semibold)"))
	rule(".catpick-empty",
		padding("var(--space-4) var(--space-3)"),
		color("var(--text-faint)"),
		fontSize("var(--font-size-xs)"),
		margin("0"),
	)
	// The name is already typed by this point, so the only decision left is
	// WHERE the category goes.
	rule(".catpick-make",
		borderTop("var(--border-hairline)"),
		background("var(--bg-elev)"),
		padding("var(--space-3) var(--space-3)"),
	)
	rule(".catpick-make-t",
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		marginBottom("var(--space-2)"),
	)
	rule(".catpick-make-row",
		display("flex"),
		alignItems("center"),
		gap("var(--space-2)"),
		flexWrap("wrap"),
	)
	rule(".catpick-make-row select", flex("1"), minWidth("140px"))
	rule(".catpick-foot",
		borderTop("var(--border-hairline)"),
		padding("var(--space-2) var(--space-3)"),
		display("flex"),
		justifyContent("flex-end"),
	)

	// A machine-readable mirror of the queue total for tests and assistive tech.
	rule(".rvs-hidden",
		position("absolute"),
		width("1px"),
		height("1px"),
		overflow("hidden"),
		clip("rect(0 0 0 0)"),
		whiteSpace("nowrap"),
	)

	// ---- responsive ----------------------------------------------------------
	ruleMedia("(max-width: 1100px)", ".rvs-single",
		gridTemplateColumns("minmax(0, 1fr)"),
		maxWidth("680px"),
	)
	ruleMedia("(max-width: 700px)", ".rvs", customProp("--rvs-gutter", "0.85rem"))
	ruleMedia("(max-width: 900px)", ".rvs-grp-row",
		gridTemplateColumns("26px 1fr"),
		rowGap("var(--space-2)"),
	)
	ruleMedia("(max-width: 900px)", ".rvs-grp-right",
		gridColumn("2"),
		justifyContent("flex-start"),
		flexWrap("wrap"),
	)
	ruleMedia("(max-width: 900px)", ".rvs-grp-total",
		minWidth("0"),
		textAlign("left"),
	)
	ruleMedia("(max-width: 900px)", ".rvs-members", paddingLeft("var(--space-4)"), paddingRight("var(--space-2)"))
	ruleMedia("(max-width: 560px)", ".rvs-big", fontSize("var(--font-size-2xl)"))
	ruleMedia("(max-width: 1024px)", ".rvs-kbd", display("none"))
	ruleMedia("(max-width: 560px)", ".rvs-foot-acts",
		marginLeft("0"),
		width("100%"),
	)
	// Every cell placed EXPLICITLY. Auto-placement put the payee in the right-hand
	// column and pushed the amount onto its own line — the row read as two
	// unrelated fragments.
	ruleMedia("(max-width: 560px)", ".rvs-mem",
		gridTemplateColumns("1fr auto"),
		gridTemplateRows("auto auto"),
		rowGap("var(--space-1)"),
		prop("column-gap", "var(--space-3)"),
	)
	ruleMedia("(max-width: 560px)", ".rvs-mem-desc",
		gridColumn("1"),
		gridRow("1"),
		color("var(--text)"),
	)
	ruleMedia("(max-width: 560px)", ".rvs-mem-date",
		gridColumn("1"),
		gridRow("2"),
	)
	ruleMedia("(max-width: 560px)", ".rvs-mem-amt",
		gridColumn("2"),
		gridRow("1 / span 2"),
		alignSelf("center"),
		minWidth("0"),
	)
	// The footer stacked into a right-aligned column, so the summary read as if it
	// belonged to the buttons. Left-align it and let the actions sit on their own row.
	ruleMedia("(max-width: 560px)", ".rvs-foot",
		flexDirection("column"),
		alignItems("stretch"),
		textAlign("left"),
		gap("var(--space-2)"),
	)
	ruleMedia("(max-width: 560px)", ".rvs-link-row",
		gridTemplateColumns("70px 80px 1fr"),
		gap("var(--space-2)"),
	)
}
