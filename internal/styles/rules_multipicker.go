// SPDX-License-Identifier: MIT

package styles

// registerMultiPicker styles the shared multi-select. The trigger is a standard field and
// the sheet opens beside it with a check mark on each chosen option. The picker sets only
// the sheet's placement inline, so every colour, radius, size and shadow here comes from
// the shared tokens and every page gets the same control.
func registerMultiPicker() {
	rule(".cf-multi-trigger",
		position("relative"), display("flex"), alignItems("center"), justifyContent("space-between"),
		gap("var(--space-2)"), width("100%"), minWidth("0"), minHeight("calc(var(--control-h) + 8px)"), boxSizing("border-box"),
		padding("var(--space-2) var(--space-6) var(--space-2) var(--space-3)"),
		background("var(--bg-elev)"), border("var(--border-hairline)"),
		borderRadius("var(--radius-md)"), color("var(--text)"), font("inherit"),
		fontSize("var(--font-size-md)"), textAlign("left"), whiteSpace("nowrap"), overflow("hidden"),
		textOverflow("ellipsis"), cursor("pointer"),
		prop("transition", "border-color var(--motion-fast) var(--ease-standard), box-shadow var(--motion-fast) var(--ease-standard)"),
	)
	rule(".cf-multi-trigger:focus-visible, .cf-multi-trigger[aria-expanded=\"true\"]",
		borderColor("color-mix(in srgb, var(--accent) 55%, var(--border))"),
		background("color-mix(in srgb, var(--accent) 12%, var(--bg-elev))"),
	)
	// The chevron is drawn here, not taken from a native select, so the field reads the same
	// wherever it sits. It turns to point up while the sheet is open.
	rule(".cf-multi-trigger::after",
		prop("content", `""`), prop("position", "absolute"), prop("right", "0.9rem"), prop("top", "45%"),
		prop("width", "0.42rem"), prop("height", "0.42rem"),
		prop("border-right", "1.5px solid currentColor"), prop("border-bottom", "1.5px solid currentColor"),
		prop("transform", "translateY(-70%) rotate(45deg)"), prop("pointer-events", "none"),
		prop("transition", "transform var(--motion-fast) var(--ease-standard)"),
	)
	rule(".cf-multi-trigger[aria-expanded=\"true\"]::after",
		prop("transform", "translateY(-30%) rotate(-135deg)"),
	)

	rule(".cf-multi-surface",
		boxSizing("border-box"), padding("var(--space-2)"),
		background("var(--bg-elev)"), border("var(--border-hairline)"),
		borderRadius("var(--radius-lg)"), prop("box-shadow", "var(--shadow-2)"),
		overflowY("auto"), prop("scrollbar-width", "thin"),
	)
	rule(".cf-multi-title",
		padding("var(--space-2) var(--space-3) var(--space-2)"), fontSize("var(--font-size-xs)"), fontWeight("var(--font-weight-semibold)"), color("var(--text-dim)"),
	)
	rule(".cf-multi-list",
		display("flex"), flexDirection("column"), gap("var(--space-1)"),
	)
	rule(".cf-multi-option",
		position("relative"), display("flex"), alignItems("center"), justifyContent("space-between"),
		gap("var(--space-2)"), width("100%"), boxSizing("border-box"), minHeight("var(--control-h)"),
		padding("var(--space-2) var(--space-6) var(--space-2) var(--space-3)"),
		background("transparent"), border("1px solid transparent"), borderRadius("var(--radius-md)"),
		color("var(--text)"), font("inherit"), fontSize("var(--font-size-md)"), textAlign("left"), cursor("pointer"),
		prop("transition", "background-color var(--motion-fast) var(--ease-standard), border-color var(--motion-fast) var(--ease-standard)"),
	)
	rule(".cf-multi-option:hover",
		background("color-mix(in srgb, var(--text) 6%, transparent)"),
	)
	rule(".cf-multi-option[aria-selected=\"true\"]",
		background("color-mix(in srgb, var(--accent) 12%, var(--bg-elev))"),
		borderColor("color-mix(in srgb, var(--accent) 55%, var(--border))"),
	)
	rule(".cf-multi-option[aria-selected=\"true\"]::after",
		prop("content", `""`), prop("position", "absolute"), prop("right", "0.85rem"), prop("top", "45%"),
		prop("width", "0.32rem"), prop("height", "0.62rem"),
		prop("border-right", "2px solid var(--accent)"), prop("border-bottom", "2px solid var(--accent)"),
		prop("transform", "rotate(45deg)"), prop("pointer-events", "none"),
	)
	rule(".cf-multi-option:focus-visible",
		prop("outline", "2px solid var(--accent)"), prop("outline-offset", "-2px"),
	)
	rule(".cf-multi-option[aria-disabled=\"true\"]",
		prop("opacity", "0.5"), cursor("not-allowed"),
	)
	ruleMedia("(prefers-reduced-motion: reduce)", ".cf-multi-trigger, .cf-multi-trigger::after, .cf-multi-option",
		prop("transition", "none"),
	)
}
