// SPDX-License-Identifier: MIT

package design

import (
	"fmt"
	"strconv"

	"github.com/monstercameron/GoWebFrameWerks/css"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"
)

// The columns of a row are: tick, text, meter, figure, buttons, menu. A column nobody uses has no
// width.
//
// The list decides by its own width, not the window's: the same rows stand in a page, a tile and a
// drawer. In a wide one all rows share one grid, so that figures, meters and buttons line up
// however long the names are. In a narrow one each row has its own, so that one large amount does
// not squeeze every name, and the details, the meter and the buttons get lines of their own.
const (
	wideList = "(min-width: 37rem)"
	// At narrow phone widths (such as 320px where the list is 18rem wide), give the title its own line
	// above the figure and menu so long single words like "Transportation" never break mid-word.
	narrowList = "(max-width: 18rem)"
	// In a slim list, such as on a phone with large text, the title has the first line for itself. The
	// figure and the menu go below it and move the lines after them down, so that names break between
	// words and a figure stays whole.
	slimList = "(max-width: 14rem)"
	// betweenLists is a narrow list that is not a slim one.
	betweenLists = "(min-width: 14.001rem) and (max-width: 18rem)"
	// With large text a slim list has no room for a long word or an amount. Both should stay whole, and
	// a browser does not divide a word with a capital. So the text gives way a little: at 200 % it is
	// still half as large again as usual. At its usual size it stays as it is.
	slimTitle  = "font-size: min(%s, 8cqi)"
	slimFact   = "font-size: min(var(--fw-text-md), 9cqi)"
	rowColumns = "grid-template-columns: auto minmax(var(--name-room, 0px), 1fr) auto fit-content(60%) auto minmax(var(--menu-room, 0px), auto)"
	// In a wide list the name keeps room for a few words, whatever stands beside it.
	wideColumns = "grid-template-columns: auto minmax(min(12rem, 26cqi), 1fr) auto fit-content(60%) auto auto"
	// onFirstLine centres something taller than a line of text on the row's first line. It reaches
	// into the space around it instead of pushing the rows apart.
	onFirstLine      = "align-self: start; margin-block: calc((1lh - var(--fw-control-icon-sm)) / 2)"
	onFirstLineTouch = "margin-block: calc((1lh - var(--fw-touch-target)) / 2)"
	// inTheMiddle centres the buttons of a wide row on all its lines.
	inTheMiddle = "grid-row: 1 / 3; align-self: center"
	// besideFigure puts the buttons of a wide row on its first line, where the figure and the title are.
	// They are as high as that line and reach out of it evenly, whatever their own height is.
	besideFigure = "grid-row: 1; align-self: start; align-items: center; flex-wrap: nowrap; height: 1lh; margin-block: 0"
	// wideActions is the place of the buttons in a wide list. Where a list has menus, the column of
	// the menus stands between the buttons and the edge, and no button may reach into it.
	wideActions = "grid-column: 5; display: flex; margin-inline-start: var(--fw-space-md); " + onFirstLine + "; " + inTheMiddle
)

// A list with its facts abreast has a column for each of them. These take what their words need, and
// the titles get the rest. What does not stand in the place of an empty fact, such as the buttons of a
// row that has them all, has a column behind them.
const (
	// abreastList has room for the facts of a row beside its title: RowsOpts.Abreast.
	abreastList = "(min-width: 58rem)"
	firstFact   = 3
	maxFacts    = 5
	afterFacts  = firstFact + maxFacts
)

var abreastColumns = fmt.Sprintf("grid-template-columns: auto minmax(min(12rem, 40cqi), 1fr) repeat(%d, auto) auto fit-content(60%%) auto; --figure-column: %d; --menu-column: %d", maxFacts, afterFacts+1, afterFacts+2)

// wordsAtEdge lets the words of a button without a visible edge end where the figures end. A button
// with an edge ends there itself. A contrast theme gives every button an edge, which a drawer cut off.
var wordsAtEdge = css.AttrSel(`[data-bare="true"]`, css.Decls("margin-inline-end: calc(-1 * var(--fw-space-sm))"), css.Media(forced, css.Decls("margin-inline-end: 0")))

// fingerWide makes a small button with only a picture as wide as a finger needs. Like onFirstLine it
// reaches into the space around it. Stands in for
// monstercameron/GoWebFrameWidgets#265.
var fingerWide = css.Media(ds.Coarse, css.Decls(fingerWidth))

const fingerWidth = "min-width: var(--fw-touch-target); margin-inline: calc((var(--fw-control-icon-sm) - var(--fw-touch-target)) / 2)"

// wideForFingers gives a button fingerWide with a rule for the whole page. A sheet of its own would be put
// together with the one of the button again for every row of a list, which takes longer than the rest of
// the row. The rule has the layer and the weight that fingerWide has on the button.
// Stands in for monstercameron/GoWebFrameWerks#295.
func wideForFingers() h.Item { return h.Data("finger", "wide") }

func fingerRules() []css.GlobalRule {
	return []css.GlobalRule{css.GlobalMedia(css.LayerBaseState, ds.Coarse, `[data-finger="wide"]`, css.Decls(fingerWidth))}
}

// bare marks what ends with a button that shows no edge.
func bare(last widgets.Action) h.Item {
	return h.Data("bare", strconv.FormatBool(last.Variant == kit.Ghost))
}

var (
	// Without a panel nothing encloses the space below the last row.
	listStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("container-type: inline-size; --row-inset: var(--fw-space-md)"),
			css.AttrSel(`[data-plain="true"]`, css.Decls("--row-inset: 0px; margin-block-end: calc(-1 * var(--fw-space-sm))")),
			// The other controls of a row rest while people select, and keep their room when it is wide.
			css.AttrSel(`[data-selecting="true"]`, css.Decls("--resting: hidden; --resting-line: none; --title-column: 2")),
			css.AttrSel(`[data-menus="true"]`, css.Decls("--words-edge: 0px; --menu-room: calc(var(--fw-control-icon-sm) + var(--fw-space-xs) - min(var(--fw-space-xs), var(--row-inset, 0px)))")),
			css.Media("print", css.Decls("--menu-room: 0px")))
	}}
	gridStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Container(wideList, css.Decls("display: grid; "+wideColumns)),
			// Below the title of the list a group is one step quieter.
			css.AttrSel(`[data-titled="true"]`, css.Decls("--group-size: var(--fw-text-base)")),
			css.AttrSel(`[data-abreast="true"]`,
				css.Container(abreastList, css.Decls(abreastColumns+"; --words-edge: 0px; --row-pad: var(--fw-space-xs); --head-pad: var(--fw-space-sm)")),
				css.Media(ds.Coarse, css.Decls("--row-pad: var(--fw-space-sm)"))))
	}}
	rowsStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("margin: 0; padding: 0; list-style: none"),
			css.Container(wideList, css.Decls("display: grid; grid-column: 1 / -1; grid-template-columns: subgrid")))
	}}
	rowStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("position: relative; display: grid; break-inside: avoid; "+rowColumns+"; align-items: baseline; row-gap: var(--fw-space-2xs); padding: var(--row-pad, var(--fw-space-sm)) var(--row-inset); border-block-start: var(--fw-line-subtle); font-size: var(--fw-text-base); line-height: var(--fw-leading-normal); color: var(--fw-fg)"),
			css.AttrSel(`[data-figure="true"]`, css.Container(narrowList, css.Decls("--moved: 1"))),
			// Words at the edge, such as "Moved $7,616,000.00", take two lines before they break a word of the title.
			css.AttrSel(`[data-words="true"]`, css.Decls("--name-room: min(6.5rem, 36cqi)"), css.Container(narrowList, css.Decls("--name-room: 0px"))),
			// Long words are divided where people divide them. Shorter ones go to the next line as a whole.
			css.Container(narrowList, css.Decls("word-break: normal; overflow-wrap: break-word; hyphens: auto"), css.RawDecl("hyphenate-limit-chars", "12 5 4")),
			css.Container(slimList, css.Decls("--moved: 1; word-break: normal; overflow-wrap: break-word; hyphens: auto; "+fmt.Sprintf(slimTitle, "var(--fw-text-base)")), css.RawDecl("hyphenate-limit-chars", "12 5 4")),
			// The line above a row does not open it, so it does not count.
			css.Media(ds.Coarse, css.Decls("min-height: calc(var(--fw-touch-target) + var(--fw-border-width)); align-content: center")),
			css.AttrSel(`[data-first="true"]`, css.Decls("border-block-start: none")),
			// A card has its own space around it.
			css.AttrSel(`[data-card="true"]`, css.Decls("padding: 0; border: none")),
			css.AttrSel(`[data-pointed="true"]`, css.Decls("background: var(--fw-surface-hover)")),
			css.AttrSel(`[data-chosen="true"]`, css.Decls("background: var(--fw-accent-tint)")),
			css.Container(wideList, css.Decls("grid-column: 1 / -1; grid-template-columns: subgrid"),
				// No list is around a card whose columns it could share.
				css.AttrSel(`[data-card="true"]`, css.Decls(wideColumns)),
				// Brief journal rows carry variable-length who/when facts without decimal-aligned figures, so
				// each row owns its columns and off-screen rows mounted later never widen earlier rows.
				css.AttrSel(`[data-brief="true"]`, css.Decls(wideColumns))))
	}}
	listHeadStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("display: grid; "+rowColumns+"; align-items: baseline; padding: var(--fw-space-sm) var(--row-inset); border-block-end: var(--fw-line-subtle)"),
			css.AttrSel(`[data-plain="true"]`, css.Decls("padding-block-end: 0; border-block-end: none")),
			css.Container(narrowList, css.Decls("--moved: 1")),
			css.Container(slimList, css.Decls("--moved: 1")),
			css.Container(wideList, css.Decls("grid-column: 1 / -1; grid-template-columns: subgrid")))
	}}
	listTitle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("grid-column: 1 / 4; margin: 0; min-width: 0; overflow-wrap: anywhere; font-family: var(--fw-font-display); font-size: var(--fw-text-lg); font-weight: var(--fw-weight-semibold); line-height: var(--fw-leading-tight)"), dividedHeading("var(--fw-text-lg)"),
			css.AttrSel(`[data-plain="true"]`, css.Decls("font-family: inherit; font-size: var(--fw-text-base); line-height: var(--fw-leading-normal); color: var(--fw-fg-soft)"), dividedHeading("var(--fw-text-base)")))
	}}
	headLines = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("display: grid; grid-column: 1 / -1; grid-row: calc(2 + var(--moved, 0))"), css.Container(wideList, css.Decls("grid-row: 2")))
	}}

	rowTitleStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("grid-column: 2; grid-row: 1; min-width: 0; word-break: normal; overflow-wrap: break-word"),
			css.AttrSel(`[data-figure="true"]`, css.Container(narrowList, css.Decls("grid-column: 2 / -1"))),
			// Only a word that is longer than the line is divided.
			css.Container(slimList, css.Decls("grid-column: 2 / -1")),
			css.Container(abreastList, css.Decls("grid-column: 2 / var(--title-end, 3)")))
	}}
	rowDetailsStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("grid-column: 2 / -1; grid-row: calc(2 + var(--moved, 0)); flex: 1 1 auto; display: grid; justify-items: start; gap: var(--fw-space-2xs); min-width: 0; word-break: normal; overflow-wrap: break-word"),
			// The course of the row stands beside them, below the amount.
			css.AttrSel(`[data-beside="true"]`, css.Decls("grid-column: 2 / 4"), css.Container(slimList, css.Decls("grid-column: 2 / -1"))),
			// The bar is only on the first line, so they run on below it.
			css.Container(wideList, css.Decls("grid-column: 2 / 4; grid-row: 2"), css.AttrSel(`[data-beside="true"]`, css.Decls("grid-column: 2"))),
			// They run on below the facts.
			css.Container(abreastList, css.Decls("grid-column: 2 / var(--figure-column, 4)")))
	}}
	// In a narrow list the details of a short row share their line with its buttons, which go below them
	// when the words do not fit beside each other.
	shortLineStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("grid-column: 2 / -1; grid-row: calc(2 + var(--moved, 0)); display: flex; flex-wrap: wrap; align-items: center; justify-content: end; gap: var(--fw-space-2xs) var(--fw-space-sm); min-width: 0"),
			css.Container(wideList, css.Decls("display: contents")),
			// Facts that will stand abreast take this line until then, up to the menu.
			css.AttrSel(`[data-abreast="true"]`, css.Container(wideList, css.Decls("display: flex; grid-column: 2 / 6; grid-row: 2")), css.Container(abreastList, css.Decls("display: contents"))))
	}}
	// Under a finger the whole row opens the record. The other controls lie above that.
	titleLink = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("border-radius: var(--fw-radius-sm); font-weight: var(--fw-weight-semibold); color: inherit; text-decoration: none"),
			css.Media("(hover: hover)", css.Hover(css.Decls("text-decoration: underline; text-underline-offset: var(--fw-size-underline-offset)"))),
			ds.FocusRing, css.Media(ds.Coarse, css.After(css.Decls(`content: ""; position: absolute; inset: 0`))))
	}}
	detailStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("font-size: var(--fw-text-md); color: var(--fw-fg-soft)"), css.Container(slimList, css.Decls(slimFact)))
	}}
	factsStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("display: flex; flex-wrap: wrap; gap: 0 var(--fw-space-md)"))
	}}
	factStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(append(toneRules(), css.Decls("font-size: var(--fw-text-md); color: var(--fw-muted)"), css.AttrSel(`[data-none="true"]`, css.Decls("display: none")), css.Container(slimList, css.Decls(slimFact)))...)
	}}
	briefFactsStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("grid-column: 2 / 5; grid-row: calc(2 + var(--moved, 0)); min-width: 0; word-break: normal; overflow-wrap: break-word"),
			css.Container(wideList, css.Decls("grid-column: 4; grid-row: 1; margin-inline-start: var(--fw-space-lg); text-align: end; font-variant-numeric: tabular-nums")))
	}}
	// abreastLines keeps the facts above the other details, until the list has room for them beside the
	// title. Then each has its own place in the row. Until then they run on below the figure.
	abreastLines = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("grid-column: 2 / -1; grid-row: calc(2 + var(--moved, 0)); flex: 1 1 auto; display: flex; flex-direction: column; gap: var(--fw-space-2xs); min-width: 0"),
			css.Container(wideList, css.Decls("grid-column: 2 / 6; grid-row: 2")),
			css.Container(abreastList, css.Decls("display: contents")),
			css.AttrSel(`[data-none="true"]`, css.Decls("display: none")))
	}}
	abreastStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("display: flex; flex-wrap: wrap; gap: 0 var(--fw-space-md); min-width: 0; overflow-wrap: anywhere"),
			css.Container(abreastList, css.Decls("display: contents")))
	}}
	abreastFact = ds.Lazy{Build: func() css.Sheet {
		return css.Style(append(toneRules(), css.Decls("font-size: var(--fw-text-md); color: var(--fw-muted)"), css.Container(slimList, css.Decls(slimFact)),
			css.AttrSel(`[data-none="true"]`, css.Decls("display: none")),
			css.Container(abreastList, css.Decls("grid-column: var(--place); grid-row: 1; padding-inline-start: var(--fw-space-md); overflow: hidden; text-overflow: ellipsis; white-space: nowrap")))...)
	}}
	toneText = ds.Lazy{Build: func() css.Sheet { return css.Style(toneRules()...) }}

	tickStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("position: relative; z-index: 1; grid-column: 1; grid-row: 1; "+onFirstLine), css.Media(ds.Coarse, css.Decls(onFirstLineTouch)))
	}}
	// Rows below a row are indented by the width of the arrow. The padding of the last one is
	// already there around them. The gaps of the lines above that nobody uses stay, and are room
	// enough; in a wide list there are only two such lines.
	// The rows below a row stand a step to the right of its title, beside a line that comes down from its arrow.
	rowsBelowStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("--row-inset: 0px; grid-column: 1 / -1; grid-row: calc(5 + var(--moved, 0)); margin-block: 0 calc(-1 * var(--fw-space-sm)); margin-inline-start: calc(var(--fw-control-icon-sm) / 2); padding-inline-start: calc(var(--fw-control-icon-sm) / 2 + var(--fw-space-lg)); border-inline-start: var(--fw-line-default)"),
			css.Media(ds.BelowMD, css.Decls("container-type: inline-size; padding-inline-start: calc(var(--fw-control-icon-sm) / 2 + var(--fw-space-sm))")),
			css.Container(wideList, css.Decls("grid-row: 3; margin-block-start: var(--fw-space-2xs)")))
	}}
	rowArrowSpace = ds.Lazy{Build: func() css.Sheet { return css.Style(css.Decls("width: var(--fw-control-icon-sm)")) }}
	rowArrowStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("--turn: 0deg; color: var(--fw-muted)"), css.Transform("rotate(var(--turn))"), css.AttrSel(`[aria-expanded="true"]`, css.Decls("--turn: 90deg")), fingerWide)
	}}
	// fingerTarget is as wide as a finger needs. What stands beside it moves over.
	fingerTarget = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Media(ds.Coarse, css.Decls("min-width: var(--fw-touch-target)")))
	}}
	rowMeterStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("grid-column: 2 / -1; grid-row: calc(3 + var(--moved, 0)); padding-block: var(--fw-space-2xs)"),
			css.Container(wideList, css.Decls("grid-column: 3; grid-row: 1; align-self: start; padding-block: 0; margin-block-start: calc((1lh - var(--fw-space-xs)) / 2); min-width: 8rem; margin-inline-start: var(--fw-space-lg)"),
				// The bar asks for this much and gives way to long buttons. A width of its own could not.
				css.After(css.Decls(`content: ""; display: block; width: clamp(8rem, 36cqi, 24rem)`))))
	}}
	rowEndStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("grid-column: 4; grid-row: 1; margin-inline-start: var(--fw-space-md); text-align: end; font-weight: var(--fw-weight-medium); font-variant-numeric: tabular-nums lining-nums"),
			css.Container(wideList, css.Decls("grid-column: var(--figure-column, 4)")),
			css.Container(narrowList, css.Decls("grid-column: 1 / 5; grid-row: 2; margin-inline-start: 0")),
			css.AttrSel(`[data-moves="false"]`, css.Container(betweenLists, css.Decls("grid-column: 4; grid-row: 1; margin-inline-start: var(--fw-space-md)"))),
			// The arrow and the menu are beside it, so it begins at the edge.
			css.Container(slimList, css.Decls("grid-column: 1 / 5; grid-row: 2; margin-inline-start: 0")))
	}}
	rowActionsStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("position: relative; z-index: 1; grid-column: 2 / -1; grid-row: calc(4 + var(--moved, 0)); justify-self: end; display: var(--resting-line, flex); visibility: var(--resting, visible); flex-wrap: wrap; justify-content: end; gap: var(--fw-space-2xs); margin-block-end: calc(-1 * var(--fw-space-xs))"), wordsAtEdge,
			css.AttrSel(`[data-under-title="true"]`, css.Decls("grid-row: calc(2 + var(--moved, 0))")),
			css.AttrSel(`[data-compact="true"]`, css.Decls("grid-column: 5; grid-row: 1; flex-wrap: nowrap; margin-inline: var(--fw-space-sm) 0; "+onFirstLine), css.Media(ds.Coarse, css.Decls(onFirstLineTouch)), css.AttrSel(`[data-figure="true"]`, css.Container(narrowList, css.Decls("grid-row: 2"))), css.Container(slimList, css.Decls("grid-row: 2"))),
			css.AttrSel(`[data-brief="true"]`, css.Decls("grid-column: 5 / -1; grid-row: calc(2 + var(--moved, 0)); flex-wrap: nowrap; margin-inline-start: var(--fw-space-sm); "+onFirstLine), css.Media(ds.Coarse, css.Decls(onFirstLineTouch))),
			css.Container(wideList, css.Decls(wideActions),
				css.AttrSel(`[data-under-title="true"]`, css.Decls("grid-row: 1 / 3")),
				css.AttrSel(`[data-brief="true"]`, css.Decls(wideActions+"; grid-row: 1")),
				css.AttrSel(`[data-compact="true"]`, css.Decls(wideActions)),
				css.AttrSel(`[data-figure="true"]`, css.Decls(besideFigure)),
				css.AttrSel(`[data-bare="true"]`, css.Decls("margin-inline-end: var(--words-edge, calc(-1 * var(--fw-space-sm)))"), css.Media(forced, css.Decls("margin-inline-end: 0")))),
			css.AttrSel(`[data-abreast="true"]`,
				css.Container(wideList, css.Decls("height: auto")),
				css.Container(abreastList, css.Decls("grid-column: var(--place); justify-self: start; "+besideFigure))))
	}}
	// The button reaches into the margin of the row, but not out of a list without one: a drawer would scroll
	// sideways and cut off the first letters.
	rowMenuStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("position: relative; z-index: 1; display: var(--resting-line, flex); visibility: var(--resting, visible); grid-column: 6; grid-row: 1; margin-inline: var(--fw-space-xs) calc(-1 * min(var(--fw-space-xs), var(--row-inset, 0px))); "+onFirstLine),
			css.AttrSel(`[data-figure="true"]`, css.Container(narrowList, css.Decls("grid-row: 2"))), css.Container(slimList, css.Decls("grid-row: 2")), css.Container(wideList, css.Decls("display: flex; grid-column: var(--menu-column, 6); "+inTheMiddle)), css.Media(ds.Coarse, css.Decls(onFirstLineTouch)),
			css.AttrSel(`[data-figure="true"]`, css.Container(wideList, css.Decls(besideFigure))))
	}}
)

// toneRules colour a text by its data-tone.
func toneRules() []css.Rule {
	return []css.Rule{
		css.AttrSel(`[data-tone="good"]`, css.Decls("color: var(--fw-emerald)")),
		css.AttrSel(`[data-tone="watch"]`, css.Decls("color: var(--fw-amber)")),
		css.AttrSel(`[data-tone="bad"]`, css.Decls("color: var(--fw-signal)")),
	}
}

func toneAttr(tone rx.Getter[Tone]) h.Item {
	return h.BindAttr("data-tone", func(t *rx.Track) string { return string(tone(t)) })
}
