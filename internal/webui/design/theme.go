// SPDX-License-Identifier: MIT

package design

import (
	"slices"

	"github.com/monstercameron/GoWebFrameWerks/css"

	"github.com/monstercameron/GoWebFrameWidgets/ds"

	"github.com/monstercameron/CashFlux/internal/stopgap"
)

// Theme returns the ledger theme. The person's own choices from Appearance go on top of it.
func Theme() ds.Config {
	return ds.Config{
		Accent:  ds.Pair{Light: "#4A3A94", Dark: "#BCAEF7"},
		Signal:  ds.Pair{Light: "#B3261E", Dark: "#FF8F82"},
		Corners: ds.CornersSoft,
		Fonts: ds.Fonts{
			Display: `"Besley", "Rockwell", "Georgia", serif`,
			Body:    `"Libre Franklin", "Franklin Gothic Book", "Segoe UI", system-ui, sans-serif`,
		},
		Tokens: []ds.Token{
			{Name: "--fw-bg", Light: "#E6EDE4", Dark: "#18231E"},
			{Name: "--fw-surface", Light: "#F6F9F3", Dark: "#202D27"},
			{Name: "--fw-surface-alt", Light: "#DAE4D8", Dark: "#283730"},
			{Name: "--fw-surface-elev", Light: "#FBFCF9", Dark: "#2A3932"},
			{Name: "--fw-surface-hover", Light: "#CDDACB", Dark: "#34463D"},
			{Name: "--fw-fg", Light: "#16261F", Dark: "#E6EEE6"},
			{Name: "--fw-fg-soft", Light: "#33463D", Dark: "#C5D2C9"},
			{Name: "--fw-muted", Light: "#45584E", Dark: "#A5B7AD"},
			{Name: "--fw-border", Light: "#BFCDBD", Dark: "#3B4D43"},
			{Name: "--fw-steel", Light: "#BFCDBD", Dark: "#3B4D43"},
			{Name: "--fw-border-strong", Light: "#5C7166", Dark: "#8DA195"},
			// Buttons are in pencil, like everything else you act on.
			{Name: "--fw-cyan", Light: "var(--fw-blue)", Dark: "var(--fw-blue)", Contrast: "var(--fw-blue)"},
			{Name: "--fw-cyan-ink", Light: "#F6F9F3", Dark: "#18231E"},
			{Name: "--fw-red-ink", Light: "#F6F9F3", Dark: "#18231E"},
			{Name: "--fw-rose", Light: "#B3261E", Dark: "#FF8F82"},
			{Name: "--fw-emerald", Light: "#1C6640", Dark: "#7FCF9F"},
			{Name: "--fw-amber", Light: "#7D4C00", Dark: "#EDB964"},
			// The title of a section is as large as that of a panel.
			{Name: "--fw-text-spec", Light: "var(--fw-text-lg)", Dark: "var(--fw-text-lg)"},
			// The current page is marked in the colour of things you act on, not in red.
			{Name: "--fw-bar-accent", Light: "var(--fw-blue)", Dark: "var(--fw-blue)", Contrast: "var(--fw-blue)"},
			// The inks of charts. Each keeps 3 to 1 against a tint of 30% of any other, so that the edge of a
			// band can be told from its neighbour by those who see few colours.
			{Name: "--fw-chart-1", Light: "#126840", Dark: "#7EDBA6", Contrast: "var(--fw-emerald)"},
			{Name: "--fw-chart-2", Light: "#5A45B8", Dark: "#C6B9FF"},
			{Name: "--fw-chart-3", Light: "#965200", Dark: "#FFBE6B", Contrast: "var(--fw-amber)"},
			{Name: "--fw-chart-4", Light: "#8E2F6B", Dark: "#F6A3CC"},
			{Name: "--fw-chart-5", Light: "#1D5C8F", Dark: "#92CAF7"},
			{Name: "--fw-chart-6", Light: "#0B6665", Dark: "#6BD8D1"},
			{Name: "--fw-chart-7", Light: "#5A650E", Dark: "#D0DA6C"},
			{Name: "--fw-chart-8", Light: "#4F5E63", Dark: "#BDCBCF"},
		},
		Extra: []ds.Token{
			// Unfilled bar tracks stay distinct from white --fw-fg marks in High Contrast, where --fw-border is #FFFFFF.
			{Name: "--cf-track", Light: "var(--fw-border)", Dark: "var(--fw-border)", Contrast: "#333333"},
		},
	}
}

// Latin letters, the rest of the Latin alphabet, and currency/arrow symbols the bundled fonts lack,
// which most pages never load.
const (
	latin           = "U+0000-00FF, U+0131, U+0152-0153, U+02BB-02BC, U+02C6, U+02DA, U+02DC, U+2000-206F, U+20AC, U+2122, U+2212, U+2215, U+FEFF, U+FFFD"
	latinExt        = "U+0100-02BA, U+02BD-02C5, U+02C7-02CC, U+02CE-02D7, U+02DD-02FF, U+0304, U+0308, U+0329, U+1D00-1DBF, U+1E00-1E9F, U+1EF2-1EFF, U+2020, U+20A0-20AB, U+20AD-20C0, U+2113, U+2C60-2C7F, U+A720-A7FF"
	besleySymbols   = "U+0E3F, U+20A6, U+20A9-20AB, U+20B1, U+20B4, U+20B9-20BA, U+2190-2193"
	franklinSymbols = "U+0E3F, U+20AA, U+2190-2193"
)

// GlobalCSS returns the document's styles: the fonts, the reset and the tokens.
func GlobalCSS(theme ds.Config) []css.GlobalRule {
	face := func(family, file, weights, letters string) css.GlobalRule {
		return css.FontFace(css.FontFaceDef{
			Family: family, Src: `url("` + stopgap.BasePrefix() + `/fonts/ledger/` + file + `.woff2") format("woff2")`,
			Weight: weights, Style: "normal", Display: "swap", UnicodeRange: letters,
		})
	}
	toastNarrow := "(max-width: " + ds.Value("--fw-size-toast-narrow") + ")"
	return append(append(append([]css.GlobalRule{
		face("Besley", "besley-latin", "400 900", latin),
		face("Besley", "besley-latin-ext", "400 900", latinExt),
		face("Besley", "besley-symbols", "400 900", besleySymbols),
		face("Libre Franklin", "libre-franklin-latin", "100 900", latin),
		face("Libre Franklin", "libre-franklin-latin-ext", "100 900", latinExt),
		face("Libre Franklin", "libre-franklin-symbols", "100 900", franklinSymbols),
		css.Global(css.LayerBase, "body", css.Decls("margin: 0; background: var(--fw-bg); color-scheme: var(--fw-color-scheme)")),
		// The mark, the first line of words, the action and the close button of a message share one centre
		// line. The widget aligns them at the top edge, up to 6 px apart: monstercameron/GoWebFrameWidgets#365.
		// In a narrow stack at large text sizes, put the words on the first row and keep the mark, action
		// and close button on a single row below so no empty strip sits above the words.
		css.Global(css.LayerWhen, "[data-toast-width] [data-tone]", css.Decls("--toast-row: var(--fw-control-icon-sm)"),
			css.Container(toastNarrow, css.Decls("flex-wrap: wrap; align-items: center; gap: var(--fw-space-2xs); padding: var(--fw-space-xs)"))),
		css.GlobalMedia(css.LayerWhen, ds.Coarse, "[data-toast-width] [data-tone]", css.Decls("--toast-row: var(--fw-touch-target)")),
		css.Global(css.LayerWhen, "[data-toast-width] [data-tone] > span:first-child", css.Decls("margin-block-start: calc((var(--toast-row) - var(--fw-text-xl)) / 2)"),
			css.Container(toastNarrow, css.Decls("order: 1; margin-block-start: 0"))),
		css.Global(css.LayerWhen, "[data-toast-width] [data-tone] > span + div", css.Decls("flex-flow: row wrap; align-items: center; column-gap: var(--fw-space-sm)"),
			css.Container(toastNarrow, css.Decls("display: contents"))),
		css.Global(css.LayerWhen, "[data-toast-width] [data-tone] > span + div > :first-child", css.Decls("--toast-line: var(--fw-text-md); flex: 1 1 8rem; line-height: var(--fw-leading-normal); padding-block: max(0px, calc((var(--toast-row) - var(--toast-line) * var(--fw-leading-normal)) / 2))"),
			css.Container(toastNarrow, css.Decls("order: 0; flex-basis: 100%; padding-block: 0"))),
		css.Global(css.LayerWhen, "[data-toast-width] [data-tone] > span + div > :first-child:has(> strong)", css.Decls("--toast-line: var(--fw-text-base)")),
		css.Global(css.LayerWhen, "[data-toast-width] [data-tone] > span + div > span", css.Container(toastNarrow, css.Decls("order: 2"))),
		css.Global(css.LayerWhen, "[data-toast-width] [data-tone] > span + div + span", css.Container(toastNarrow, css.Decls("order: 3; margin-inline-start: auto"))),
		// With large letters on a phone the words of a message and of a choice need the room more than the
		// edges do.
		css.Global(css.LayerWhen, "[data-toast-width] > [data-tone], [data-columns] > label[data-checked]", css.Decls("padding-inline: min(var(--fw-space-md), 4.5vw)")),
		// The columns of the bottom bar follow their words, so that "Transactions" fits on a small
		// phone. The widget makes them equal: monstercameron/GoWebFrameWidgets#254.
		css.Global(css.LayerWhen, "nav[data-fits] > ul", css.Decls("grid-auto-columns: auto")),
		// With large text its words grow as far as all of them fit, instead of being cut off.
		css.Global(css.LayerWhen, "nav[data-fits] :is(a, button)", css.Decls("font-size: min(var(--fw-text-xs), 3.6vw); min-inline-size: min(var(--fw-touch-target), 18vw); padding-inline: 0")),
		css.Global(css.LayerWhen, "nav[data-fits] :is(a, button) > span:last-child", css.Decls("line-height: 1.25")),
		// What opens below a line of text is as tall as a finger needs. The widget forgets that for its
		// quiet form: monstercameron/GoWebFrameWidgets#263.
		css.GlobalMedia(css.LayerWhen, ds.Coarse, "summary[data-quiet]", css.Decls("min-block-size: var(--fw-touch-target)")),
		// The buttons in the head of a panel go below its title before the title breaks inside a word. The
		// widget lets the title shrink to nothing: monstercameron/GoWebFrameWidgets#267.
		css.Global(css.LayerWhen, "[data-open] > :is(h2, h3, h4, h5, h6):first-child", css.Decls("flex-basis: min-content")),
		// The title of a panel is one step below that of the page. With large letters on a phone its longest
		// word fits on one line.
		css.Global(css.LayerWhen, `[data-open] > :is(h2, h3, h4, h5, h6):first-child [id$="-title"]`, css.Decls("font-size: min(var(--fw-text-lg), 9vw)")),
		// The title of a panel that folds has less room, for the mark beside it.
		css.Global(css.LayerWhen, `[data-open] > :is(h2, h3, h4, h5, h6):first-child button [id$="-title"]`, css.Decls("font-size: min(var(--fw-text-lg), 7.5vw)")),
		// Widgets leaves these narrower than a finger needs: the button that closes a drawer, the one that
		// takes a chip off, the one that opens a list, and the links in the bar of the app
		// (monstercameron/GoWebFrameWidgets#265 and #270).
		css.GlobalMedia(css.LayerWhen, ds.Coarse, `[role="dialog"] h2 + button`, css.Decls("min-inline-size: var(--fw-touch-target)")),
		css.GlobalMedia(css.LayerWhen, ds.Coarse, `button[id$="-remove"]`, css.Decls("min-inline-size: var(--fw-touch-target); min-block-size: var(--fw-touch-target)")),
		css.GlobalMedia(css.LayerWhen, ds.Coarse, "input ~ button[aria-controls]::after", css.Decls(`content: ""; position: absolute; inset-block: -0.375rem; inset-inline: -0.75rem -0.375rem`)),
		css.GlobalMedia(css.LayerWhen, ds.Coarse, `[role="tab"]`, css.Decls("min-block-size: var(--fw-touch-target); min-inline-size: var(--fw-touch-target)")),
		// Four tabs fit on a phone; scrollable horizontal tablists scroll the selected tab into view without moving the page.
		css.GlobalMedia(css.LayerWhen, ds.BelowMD, `[role="tablist"][data-variant="line"] > [role="tab"]`, css.Decls("padding-inline: min(var(--fw-space-sm), 2vw)")),
		css.Global(css.LayerWhen, `[role="tablist"]:not([data-overflow="wrap"], [aria-orientation="vertical"]) > [role="tab"][aria-selected="true"]`, css.RawDecl("scroll-initial-target", "nearest")),
		// An empty field keeps no room for the button that clears it, and shortens a hint that does not fit
		// instead of cutting a letter in half.
		css.Global(css.LayerWhen, `input[data-trail="clear"]:placeholder-shown`, css.Decls("padding-inline-end: var(--fw-space-sm)")),
		css.Global(css.LayerWhen, "input:placeholder-shown", css.Decls("text-overflow: ellipsis")),
		css.GlobalMedia(css.LayerWhen, ds.Coarse, "header[data-sticky] a[href]", css.Decls("min-block-size: var(--fw-touch-target)")),
		// A value goes below its name when both do not fit on one line. The widget lets it run out of the
		// window: monstercameron/GoWebFrameWidgets#278.
		css.Global(css.LayerWhen, `dl > [data-inline="true"]`, css.Decls("flex-wrap: wrap; row-gap: 0")),
		// With large text on a phone the title of a drawer breaks between words, not inside them.
		css.Global(css.LayerWhen, `:is([role="dialog"], [role="alertdialog"]) h2:first-child`, css.Decls("font-size: min(var(--fw-text-xl), 7.5vw)")),
		// The longest name that somebody can give would fill the drawer. The heading keeps all of it for a screen
		// reader, and a record or its form says it again below. A question is shown whole.
		// Lower lines would cut off the tails of letters such as "g", and room below them would show a fourth line.
		css.Global(css.LayerWhen, `[role="dialog"] h2:first-child`, css.Decls("display: -webkit-box; -webkit-box-orient: vertical; -webkit-line-clamp: 3; overflow: hidden; line-height: 1.3")),
		// A title has a line of its own, and without one there is nothing to keep the first setting apart from.
		css.Global(css.LayerWhen, "[data-setting]:first-child", css.Decls("border-block-start: 0; padding-block-start: 0")),
	}, slices.Concat(oneLook(), contrast(), areaRules(), signRules(), choiceRules(), menuSignRules(), chartRoomRules(), turnRules(), formSigns(), tickRules(), buttonRowRules(), recordTableRules(), calendarDayRules(), galleryRules(), menuRules(), fingerRules(), dockRules(), messageRules(), safeAreaRules(), fillRules(), matrixRules(), chartTileRules())...), theme.Globals()...), paperCSS(theme)...)
}
