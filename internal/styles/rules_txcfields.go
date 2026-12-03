// SPDX-License-Identifier: MIT

package styles

// registerTxcFieldsSurface emits the transaction-level comp-parity affordances:
// the excluded-from-reports row treatment + badge (TXC-1), the row note glyph
// (TXC-2), and the quick-filter preset chips (TXC-3). Theme tokens only.
func registerTxcFieldsSurface() {
	// TXC-1: an excluded row reads as "still real money, but out of the analysis" —
	// muted text with a struck amount, while its badge stays legible.
	rule(".row.txn-excluded .td-amount, .row.txn-excluded td:not(.td-amount)",
		color("var(--text-dim)"),
	)
	rule(".row.txn-excluded .td-amount",
		textDecoration("line-through"),
	)
	rule(".txn-excluded-badge",
		color("#d98c00"),
		borderColor("color-mix(in srgb, #d98c00 45%, transparent)"),
		background("color-mix(in srgb, #d98c00 12%, transparent)"),
	)

	// TXC-1: separate the "exclude from reports" control from the "Cleared
	// (reconciled)" checkbox above it with a hairline, so the two aren't confused.
	rule(".txn-exclude-field",
		marginTop("var(--space-2)"),
		paddingTop("var(--space-3)"),
		borderTop("1px solid color-mix(in srgb, var(--border) 60%, transparent)"),
	)

	// TXC-2: the note glyph sits inline after the description, quiet until noticed.
	rule(".txn-note-glyph",
		display("inline-flex"),
		alignItems("center"),
		marginLeft("var(--space-2)"),
		color("var(--text-dim)"),
		verticalAlign("middle"),
	)

	// Follow-up chip: a small "open/total" pill after the description that links to the
	// filtered To-do list. Accented while any follow-up is open, muted once all are done.
	rule(".txn-followup-chip",
		display("inline-flex"),
		alignItems("center"),
		gap("var(--space-1)"),
		marginRight("var(--space-2)"),
		flexShrink("0"),
		padding("var(--space-1) var(--space-2)"),
		borderRadius("var(--radius-pill)"),
		border("var(--border-hairline)"),
		background("transparent"),
		color("var(--text-dim)"),
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		fontVariantNumeric("tabular-nums"),
		cursor("pointer"),
		verticalAlign("middle"),
		transition("border-color var(--motion-fast) var(--ease-standard), color var(--motion-fast) var(--ease-standard), background var(--motion-fast) var(--ease-standard)"),
	)
	rule(".txn-followup-chip:hover",
		borderColor("var(--text-dim)"),
		color("var(--text)"),
	)
	rule(".txn-followup-chip.has-open",
		color("var(--accent)"),
		borderColor("color-mix(in srgb, var(--accent) 45%, var(--border))"),
		background("color-mix(in srgb, var(--accent) 10%, transparent)"),
	)
	rule(".txn-followup-chip.has-open:hover",
		background("color-mix(in srgb, var(--accent) 16%, transparent)"),
	)
	rule(".txn-followup-chip.all-done",
		opacity("0.65"),
	)
	// The chip's wrapper anchors the hover popover; keep it inline with the description.
	rule(".txn-followup-wrap",
		display("inline-flex"),
		alignItems("center"),
		verticalAlign("middle"),
	)

	// Hover popover: a compact glanceable list of this charge's follow-up to-dos. Sits on
	// the shared .add-menu shell (bg/border/shadow/z-index + AnchorPopover positioning).
	rule(".txnfu-pop",
		minWidth("15rem"),
		maxWidth("22rem"),
		maxHeight("16rem"),
		overflowY("auto"),
		padding("var(--space-2)"),
		display("flex"),
		flexDirection("column"),
		gap("var(--space-1)"),
	)
	rule(".txnfu-pop-head",
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		letterSpacing("0.06em"),
		textTransform("uppercase"),
		color("var(--text-dim)"),
		padding("var(--space-1) var(--space-2) var(--space-1)"),
	)
	rule(".txnfu-item",
		display("flex"),
		alignItems("center"),
		gap("var(--space-2)"),
		padding("var(--space-1) var(--space-2)"),
		borderRadius("var(--radius-md)"),
		fontSize("var(--font-size-md)"),
		color("var(--text)"),
	)
	rule(".txnfu-item:hover",
		background("color-mix(in srgb, var(--text) 5%, transparent)"),
	)
	rule(".txnfu-item.is-done",
		color("var(--text-dim)"),
	)
	rule(".txnfu-item.is-done .txnfu-item-title",
		textDecoration("line-through"),
	)
	// The check-off ring (mirrors the to-do list): a circular toggle that fills accent
	// with a check when the follow-up is done. Marks/un-marks in place, no page change.
	rule(".txnfu-item-check",
		prop("appearance", "none"),
		flex("none"),
		width("17px"),
		height("17px"),
		borderRadius("var(--radius-pill)"),
		border("2px solid var(--border-strong)"),
		background("transparent"),
		cursor("pointer"),
		display("grid"),
		placeItems("center"),
		color("#04140c"),
		transition("border-color var(--motion-fast) var(--ease-standard), background var(--motion-fast) var(--ease-standard)"),
	)
	rule(".txnfu-item-check:hover",
		borderColor("var(--accent)"),
	)
	rule(".txnfu-item-check.is-done",
		background("var(--accent)"),
		borderColor("var(--accent)"),
	)
	// "+N more open" — a quiet closing line under the capped list.
	rule(".txnfu-more",
		padding("var(--space-1) var(--space-2)"),
		fontSize("var(--font-size-xs)"),
		color("var(--text-dim)"),
	)
	rule(".txnfu-item-title",
		flex("1 1 auto"),
		minWidth("0"),
		overflow("hidden"),
		prop("text-overflow", "ellipsis"),
		whiteSpace("nowrap"),
	)
	// When the title is a button (it deep-links to the filtered to-do list), strip the
	// button chrome so it still reads as text; underline on hover to signal it's clickable.
	rule("button.txnfu-item-open",
		background("transparent"),
		border("0"),
		padding("0"),
		margin("0"),
		font("inherit"),
		color("inherit"),
		textAlign("left"),
		cursor("pointer"),
	)
	rule("button.txnfu-item-open:hover, button.txnfu-item-open:focus-visible",
		prop("text-decoration", "underline"),
		prop("text-underline-offset", "2px"),
	)
	rule(".txnfu-item-due",
		flex("none"),
		fontSize("var(--font-size-xs)"),
		color("var(--text-faint)"),
		fontVariantNumeric("tabular-nums"),
	)
	rule(".txnfu-pop-foot",
		prop("appearance", "none"),
		border("0"),
		background("transparent"),
		fontFamily("inherit"),
		width("100%"),
		cursor("pointer"),
		marginTop("var(--space-1)"),
		paddingTop("var(--space-2)"),
		paddingBottom("var(--space-1)"),
		borderTop("1px solid color-mix(in srgb, var(--border) 60%, transparent)"),
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		color("var(--accent)"),
		textAlign("center"),
		transition("background var(--motion-fast) var(--ease-standard)"),
	)
	rule(".txnfu-pop-foot:hover",
		background("color-mix(in srgb, var(--accent) 10%, transparent)"),
	)

	// TXC-3: quick-filter preset chips above the ledger.
	rule(".txn-presets",
		display("flex"),
		flexWrap("wrap"),
		alignItems("center"),
		gap("var(--space-2)"),
	)
	rule(".txn-presets-label",
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		letterSpacing("0.04em"),
		textTransform("uppercase"),
		color("var(--text-dim)"),
		marginRight("var(--space-1)"),
	)
	rule(".txn-preset",
		display("inline-flex"),
		alignItems("center"),
		gap("var(--space-1)"),
		padding("var(--space-1) var(--space-3)"),
		borderRadius("var(--radius-pill)"),
		border("var(--border-hairline)"),
		background("var(--bg-card)"),
		color("var(--text)"),
		fontSize("var(--font-size-sm)"),
		fontWeight("var(--font-weight-medium)"),
		cursor("pointer"),
		whiteSpace("nowrap"),
		transition("background var(--motion-fast) var(--ease-standard), border-color var(--motion-fast) var(--ease-standard), color var(--motion-fast) var(--ease-standard)"),
	)
	rule(".txn-preset:hover",
		borderColor("var(--text-dim)"),
	)
	rule(".txn-preset.on",
		background("var(--accent)"),
		borderColor("var(--accent)"),
		color("#fff"),
	)
	rule(".txn-preset-count",
		fontSize("var(--font-size-xs)"),
		opacity("0.75"),
		fontVariantNumeric("tabular-nums"),
	)
	// Description cell as a flex row so the follow-up pill (and other trailing badges)
	// stay to the RIGHT of the description at natural size: only the description text
	// truncates, everything else keeps its intrinsic width instead of overflowing the cell.
	rule(".txn-table td.row-desc-cell .row-desc-inner",
		display("flex"),
		alignItems("center"),
		gap("var(--space-2)"),
		minWidth("0"),
		flexWrap("nowrap"),
	)
	rule(".txn-table td.row-desc-cell .row-desc-text",
		overflow("hidden"),
		textOverflow("ellipsis"),
		whiteSpace("nowrap"),
		minWidth("0"),
	)
	rule(".txn-table td.row-desc-cell .row-desc-text",
		color("var(--text)"),
		fontWeight("var(--font-weight-medium)"),
		flex("1 1 auto"),
	)
	rule(".txn-table td.row-desc-cell .txn-desc-tags",
		flex("0 1 auto"),
		maxWidth("30%"),
		overflow("hidden"),
	)
	rule(".txn-table .td-acct, .txn-table .td-cat, .txn-table .td-user",
		color("var(--text-dim)"),
		fontSize("var(--font-size-sm)"),
		whiteSpace("nowrap"),
		overflow("hidden"),
		textOverflow("ellipsis"),
		maxWidth("11rem"),
	)
	rule(".txn-table .td-user",
		textAlign("center"),
		fontWeight("var(--font-weight-semibold)"),
	)
	rule(".txn-table td.row-desc-cell .row-desc-inner > :not(.row-desc-text):not(.txn-desc-tags)",
		flex("none"),
	)
	// Tags appended after the description: a shrinkable, clipping group so they add
	// information without ever stretching the column (min-width:0 + overflow:hidden means
	// their min-content contribution is ~0, so an auto-layout column won't widen for them;
	// a tight row clips the trailing tag instead of spilling).
	rule(".txn-table td.row-desc-cell .txn-desc-tags",
		display("inline-flex"),
		alignItems("center"),
		gap("var(--space-1)"),
		minWidth("0"),
		overflow("hidden"),
		flex("0 1 auto"),
		flexWrap("nowrap"),
	)
	rule(".txn-desc-tag",
		flexShrink("0"),
		maxWidth("8rem"),
		overflow("hidden"),
		textOverflow("ellipsis"),
		whiteSpace("nowrap"),
		fontSize("var(--font-size-xs)"),
		fontFamily("inherit"),
		lineHeight("1"),
		padding("var(--space-1) var(--space-2)"),
		borderRadius("var(--radius-pill)"),
		border("1px solid transparent"),
		background("color-mix(in srgb, var(--accent) 12%, transparent)"),
		color("var(--text-dim)"),
	)
	// Clickable tag chips (a real <button>) filter the ledger to that tag — hover/focus
	// lift the tint and text so they read as interactive, not decorative.
	rule(".txn-desc-tag.txn-desc-tag-btn",
		cursor("pointer"),
		transition("background var(--motion-fast) var(--ease-standard), color var(--motion-fast) var(--ease-standard), border-color var(--motion-fast) var(--ease-standard)"),
	)
	rule(".txn-desc-tag.txn-desc-tag-btn:hover, .txn-desc-tag.txn-desc-tag-btn:focus-visible",
		background("color-mix(in srgb, var(--accent) 22%, transparent)"),
		borderColor("color-mix(in srgb, var(--accent) 40%, transparent)"),
		color("var(--text)"),
	)
	rule(".txn-desc-tag.txn-desc-tag-more",
		background("transparent"),
		color("var(--text-faint)"),
		padding("var(--space-1) var(--space-1)"),
	)
	// When a follow-up popover is open, lift the description cell above sibling cells/rows
	// and stop it clipping the popover. The generated `td:has(> .add-wrap > .add-menu)` rule
	// can't reach us — the `.row-desc-inner` wrapper makes `.add-wrap` a grandchild, breaking
	// its direct-child chain — so match the nested structure here. Safe to un-clip the cell
	// because the description truncation lives on `.row-desc-text`, not the `td`.
	rule(".txn-table td.row-desc-cell:has(.add-wrap > .add-menu:not(.hidden-menu):not(.hidden))",
		position("relative"),
		zIndex("var(--z-row-menu)"),
		overflow("visible"),
	)
}
