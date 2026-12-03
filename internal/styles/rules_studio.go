// SPDX-License-Identifier: MIT

package styles

// registerStudioSurface emits the Studio formula-tab surface rules: the bento
// host, the FormulaBuilder palette's search toolbar + collapsible group heads,
// and the compound-variable (molecule) editor rows. Token-based throughout so
// everything tracks the active theme.
func registerStudioSurface() {
	rule(".bento.bento-studio",
		prop("grid-template-rows", "auto"),
		prop("grid-auto-rows", "auto"),
	)
	rule(".bento.bento-studio > .w",
		prop("height", "auto"),
		prop("min-height", "0"),
		prop("overflow", "visible"),
	)
	// The Smart surface shares the studio rules file: host grid + auto-height
	// tiles (the section cards render as bare grid children).
	rule(".bento.bento-smart",
		prop("grid-template-rows", "auto"),
		prop("grid-auto-rows", "auto"),
	)
	rule(".bento.bento-smart > .w",
		prop("height", "auto"),
		prop("min-height", "0"),
		prop("overflow", "visible"),
	)
	// Molecule rows: pin content left (the shared .row chrome centers children)
	// and let the formula block + editor stretch the full row width.
	rule(".bento-studio .row",
		prop("align-items", "stretch"),
		prop("text-align", "left"),
	)
	rule(".stu-mol-edit, .stu-mol-formula",
		prop("width", "100%"),
	)
	rule(".stu-mol-edit textarea",
		prop("width", "100%"),
	)

	// The workbench title joins the design system: the serif section-title look
	// with the accent tick (it previously rendered as plain bold sans while its
	// sibling tiles used the editorial chrome).
	rule(".fb-title",
		prop("font-family", "var(--font-serif)"),
		prop("font-size", "var(--font-size-xl)"),
		prop("font-weight", "var(--font-weight-semibold)"),
		prop("border-left", "3px solid var(--accent)"),
		prop("padding-left", "var(--space-3)"),
	)

	// ── FormulaBuilder palette: search + accordion heads. ───────────────────────
	rule(".fb-pal-toolbar",
		prop("display", "flex"),
		prop("align-items", "center"),
		prop("gap", "var(--space-3)"),
		prop("flex-wrap", "wrap"),
		prop("margin-bottom", "var(--space-3)"),
	)
	rule(".fb-pal-search",
		prop("max-width", "24rem"),
		prop("flex", "1"),
	)
	rule(".fb-pal-examples",
		prop("font-size", "var(--font-size-xs)"),
		prop("opacity", "0.55"),
		prop("overflow", "hidden"),
		prop("text-overflow", "ellipsis"),
		prop("white-space", "nowrap"),
		prop("min-width", "0"),
	)
	rule(".fb-pal-head",
		prop("display", "flex"),
		prop("align-items", "center"),
		prop("gap", "var(--space-2)"),
		prop("width", "100%"),
		prop("appearance", "none"),
		prop("background", "transparent"),
		prop("border", "none"),
		prop("border-top", "var(--border-hairline)"),
		prop("padding", "var(--space-2) var(--space-1)"),
		prop("cursor", "pointer"),
		prop("color", "inherit"),
		prop("text-align", "left"),
	)
	rule(".fb-pal-head:hover .fb-pal-title",
		prop("color", "var(--accent)"),
	)
	rule(".fb-pal-caret",
		prop("font-size", "var(--font-size-xs)"),
		prop("opacity", "0.6"),
		prop("width", "1rem"),
	)
	rule(".fb-pal-count",
		prop("margin-left", "auto"),
		prop("font-size", "var(--font-size-xs)"),
		prop("padding", "var(--space-1) var(--space-2)"),
		prop("border", "var(--border-hairline)"),
		prop("border-radius", "var(--radius-pill)"),
		prop("opacity", "0.7"),
	)

	// ── Compound-variable (molecule) editor rows. ───────────────────────────────
	rule(".stu-mol-formula",
		prop("display", "block"),
		prop("font-family", "var(--font-mono)"),
		prop("font-size", "var(--font-size-xs)"),
		prop("line-height", "1.5"),
		prop("color", "var(--accent)"),
		prop("background", "var(--bg-elev)"),
		prop("border", "var(--border-hairline)"),
		prop("border-radius", "var(--radius-md)"),
		prop("padding", "var(--space-2) var(--space-3)"),
		prop("margin-top", "var(--space-2)"),
		prop("overflow-x", "auto"),
		prop("white-space", "pre-wrap"),
		prop("word-break", "break-word"),
	)
	rule(".stu-mol-edit",
		prop("display", "flex"),
		prop("flex-direction", "column"),
		prop("gap", "var(--space-2)"),
		prop("margin-top", "var(--space-2)"),
	)
	rule(".stu-mol-edit textarea",
		prop("font-family", "var(--font-mono)"),
		prop("font-size", "var(--font-size-sm)"),
		prop("min-height", "4.5rem"),
	)
	rule(".stu-mol-tag",
		prop("font-size", "var(--font-size-xs)"),
		prop("padding", "var(--space-1) var(--space-2)"),
		prop("border", "var(--border-hairline)"),
		prop("border-radius", "var(--radius-pill)"),
		prop("opacity", "0.75"),
	)
	rule(".stu-mol-tag.is-custom",
		prop("border-color", "color-mix(in srgb, var(--accent) 45%, var(--border))"),
		prop("color", "var(--accent)"),
		prop("opacity", "1"),
	)
}
