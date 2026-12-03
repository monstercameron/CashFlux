// SPDX-License-Identifier: MIT

package styles

func registerTV8D() {
	rule(".split-row",
		display("grid"),
		gap("var(--space-2)"),
		alignItems("center"),
	)
	rule(".split-editor-modal .modal-scroll > *",
		prop("flex-shrink", "0"),
	)
}
