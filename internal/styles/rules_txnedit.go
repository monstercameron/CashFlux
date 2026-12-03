// SPDX-License-Identifier: MIT

package styles

// registerTxnEditSurface emits the styles unique to the Edit-transaction flip modal
// that aren't covered by the generated .txn-edit rules â€” currently the inline
// quick-add category picker: the select + "New category" button on one row, and the
// reveal-on-demand name field + Add/Cancel below it. Theme tokens only.
func registerTxnEditSurface() {
	// The category picker stacks the select row over the (optional) inline add row.
	rule(".txn-cat-picker",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-2)"),
	)
	// Row 1: the category select grows, the "New category" button trails it.
	rule(".txn-cat-row",
		display("flex"),
		alignItems("center"),
		gap("var(--space-2)"),
	)
	rule(".txn-cat-row .field",
		flex("1 1 auto"),
		minWidth("0"),
	)
	// The keyed wrapper that remounts the category select adds no box of its own.
	rule(".txn-cat-row > .txn-cat-select",
		display("contents"),
	)
	rule(".txn-cat-new",
		flexShrink("0"),
		whiteSpace("nowrap"),
	)
	// Row 2 (revealed): name field grows, Add/Cancel stay their natural size.
	rule(".txn-cat-add",
		display("flex"),
		alignItems("center"),
		gap("var(--space-2)"),
	)
	rule(".txn-cat-add .field",
		flex("1 1 auto"),
		minWidth("0"),
	)
	rule(".txn-cat-add .btn",
		flexShrink("0"),
	)

	// The receipt note above the split editor.
	rule(".txn-split-note",
		marginBottom("var(--space-2)"),
	)
	// A hint paragraph that sits flush against the control it explains.
	rule(".muted.txn-hint-flush",
		margin("0"),
	)
	// A checkbox row whose whole label is the click target.
	rule(".txn-check-row",
		cursor("pointer"),
	)
	// The receipt thumbnail in the edit form fills its square and rounds its corners.
	rule("img.txn-receipt-thumb-img",
		prop("object-fit", "cover"),
		borderRadius("var(--radius-sm)"),
	)
}
