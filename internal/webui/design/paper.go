// SPDX-License-Identifier: MIT

package design

import (
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/css"
	"github.com/monstercameron/GoWebFrameWerks/h"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
)

// onScreen marks what is of no use on paper, such as a button.
func onScreen() h.Item { return h.Data("screen", "") }

// onPaper marks plain text that replaces an interactive control when printed.
func onPaper() h.Item { return h.Group(h.Data("print-only", ""), h.Aria("hidden", "true")) }

// keepOnPaper marks a button that carries content rather than an action, such as a bar in a picture.
func keepOnPaper() h.Item { return h.Data("paper-keep", "") }

// paperCSS are the styles for printing: the page without the ways to other pages and without its
// buttons, in the light colours whatever the screen shows, because a browser leaves out dark
// backgrounds. A panel stays in one piece where it fits on a sheet. A picture keeps its colours, or its bars would be
// gone. Whoever prints with a drawer open wants what is in it: it takes the place of the page, without the
// veil behind it, and is shown whole.
func paperCSS(theme ds.Config) []css.GlobalRule {
	var light strings.Builder
	tokens := append(append([]ds.Token{{Name: "--fw-blue", Light: theme.Accent.Light}, {Name: "--fw-signal", Light: theme.Signal.Light}}, theme.Tokens...), theme.Extra...)
	for _, token := range tokens {
		light.WriteString(token.Name + ": " + token.Light + " !important; ")
	}
	const drawer = `[role="dialog"][data-side]`
	return []css.GlobalRule{
		css.Global(css.LayerBase, "[data-print-only]", css.Decls("display: none")),
		css.GlobalMedia(css.LayerBase, "print", "[data-print-only]", css.Decls("display: inline !important")),
		css.GlobalMedia(css.LayerBase, "print", `[data-showpiece], [role="meter"], [role="progressbar"]`, css.RawDecl("-webkit-print-color-adjust", "exact"), css.RawDecl("print-color-adjust", "exact")),
		// What is chosen is light on a dark ground, which paper does not get.
		css.GlobalMedia(css.LayerBase, "print", `[aria-pressed="true"], [aria-pressed="true"] *`, css.Decls("color: inherit !important; text-decoration: underline")),
		css.GlobalMedia(css.LayerBase, "print", ":root:has("+drawer+") #app, :has(> "+drawer+") > :not("+drawer+"), [data-button-row]", css.Decls("display: none !important")),
		css.GlobalMedia(css.LayerBase, "print", ":root:has("+drawer+"), :root:has("+drawer+") body", css.Decls("block-size: auto !important; overflow: visible !important")),
		css.GlobalMedia(css.LayerBase, "print", drawer, css.Decls("position: static !important; inline-size: auto !important; max-inline-size: none !important; block-size: auto !important; max-block-size: none !important; overflow: visible !important; border: 0 !important; box-shadow: none !important")),
		css.GlobalMedia(css.LayerBase, "print", drawer+" > *", css.Decls("overflow: visible !important")),
		css.GlobalMedia(css.LayerBase, "print", drawer+" > :first-child > button", css.Decls("display: none !important")),
		css.GlobalMedia(css.LayerBase, "print", `nav, header[data-sticky], [data-screen], [data-toast-width], [data-over]:has(input[type="file"]), [data-scope], [role="search"], [role="group"]:has(> [aria-pressed]), details:not([open]), [data-text-link], button:not([aria-expanded]):not([data-paper-keep])`, css.Decls("display: none !important")),
		css.GlobalMedia(css.LayerBase, "print", `select, input[type="range"], [role="radiogroup"]`, css.Decls("display: none !important")),
		// Hide the slider label, value readout, and tick marks alongside the range input itself.
		css.GlobalMedia(css.LayerBase, "print", `[data-showpiece] div:has(> div > input[type="range"])`, css.Decls("display: none !important")),
		// In High Contrast, every ghost button keeps a visible edge without reaching outside its drawer.
		css.Global(css.LayerWhen, `[data-theme="contrast"] [data-ghost]`, css.Decls("border-color: var(--fw-border-strong)")),
		css.Global(css.LayerWhen, `[data-theme="contrast"] [data-bare="true"]`, css.Decls("margin-inline-end: 0")),
		css.GlobalMedia(css.LayerBase, "print", `section:not(:has(> :not(h3):not([data-screen])))`, css.Decls("display: none !important")),
		css.GlobalMedia(css.LayerBase, "print", `button[aria-haspopup], thead th button :is(svg, [aria-hidden="true"]), [role="columnheader"] button :is(svg, [aria-hidden="true"]), th:has(input[type="checkbox"]), td:has(input[type="checkbox"]), [data-has-menu="true"] thead th:last-child, [data-has-menu="true"] tbody td:last-child`, css.Decls("display: none !important")),
		css.GlobalMedia(css.LayerBase, "print", `thead th button:not([aria-expanded]), [role="columnheader"] button:not([aria-expanded])`, css.Decls("display: inline-flex !important; color: inherit !important; padding: 0 !important; margin: 0 !important")),
		// On desktop the title is fixed inside the sticky bar, which print hides; put it back in flow above the content.
		css.GlobalMedia(css.LayerWhen, "print", `[data-page] > header > h1`, css.Decls("position: static !important; block-size: auto !important; max-inline-size: none !important; white-space: normal !important; overflow: visible !important; padding-block: 0 !important; margin-block-end: var(--fw-space-sm) !important; flex: 1 0 100% !important")),
		// Finish entrance stroke animations so page title glyphs print unclipped.
		css.GlobalMedia(css.LayerWhen, "print", `[data-page] > header > h1 [data-anim], [data-page] > header > h1 [data-anim] *`, css.Decls("animation: none !important; transition: none !important; stroke-dashoffset: 0 !important; clip-path: none !important; opacity: 1 !important")),
		css.GlobalMedia(css.LayerBase, "print", "*:focus, *:focus-visible", css.Decls("outline: none !important; box-shadow: none !important")),
		css.GlobalMedia(css.LayerBase, "print", "section, li, tr, figure", css.Decls("break-inside: avoid")),
		css.GlobalMedia(css.LayerBase, "print", ":root, [data-theme]", css.Decls(strings.TrimSpace(light.String())+" --fw-bg: transparent !important")),
	}
}
