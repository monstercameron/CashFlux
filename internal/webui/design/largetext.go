// SPDX-License-Identifier: MIT

package design

import (
	"strconv"

	"github.com/monstercameron/GoWebFrameWerks/css"
)

// largeTextWidth is how wide, in letters of the page, a screen may be to count as a phone with large text:
// a phone at about 150% and more. No screen is this narrow with normal letters, not even at a zoom of 400%.
const largeTextWidth = 14

// LargeTextRules gives words and buttons room on a phone with large text. Margins are measured in letters, so
// with letters twice as large they take half of a phone: words broke in the middle and buttons were cut off
// (R7B-6-8). There the margins follow the screen instead.
//
// scale is the size of the text in percent that the household chose, 100 for none. A media query knows only the
// letters of the browser, so a chosen size widens the screens it is about.
func LargeTextRules(scale int) []css.GlobalRule {
	query := "(max-width: " + strconv.FormatFloat(largeTextWidth*float64(scale)/100, 'f', -1, 64) + "rem)"
	rule := func(selector, decls string) css.GlobalRule {
		return css.GlobalMedia(css.LayerWhen, query, selector, css.Decls(decls))
	}
	return []css.GlobalRule{
		rule(":root", "--fw-gutter-site: min(1rem, 4vw); --fw-space-lg: min(1.5rem, 6vw); --fw-space-md: min(1rem, 4vw); --fw-space-sm: min(0.625rem, 2.5vw)"),
		rule(narrowButtons, narrowButtonLook),
		// The answer is the largest text. It stays the largest, and a long word of it fits.
		rule("[data-answer] > p:first-of-type", "font-size: min("+leadFontSize+", 14vw)"),
		// The words of a notice go below its sign and use the edges.
		rule("[data-notice]", "flex-wrap: wrap; gap: var(--fw-space-2xs); padding-inline: var(--fw-space-sm)"),
		rule("[data-notice] > span:not(:first-child)", "flex: 1 1 100%; min-inline-size: 0"),
		rule("[data-notice] > div", "flex: 1 1 100%"),
		rule("[data-name-beside]", "grid-template-columns: minmax(0, 1fr)"),
		// The buttons at the end of a page go below each other.
		rule("[data-dock]", "flex-direction: column; align-items: stretch"),
		rule("[data-dock] > div", "flex: 0 0 auto"),
		// A long word on the first button would push the menu beside it off the screen.
		rule("[data-page] > header > [data-actions]", "flex-wrap: wrap"),
	}
}
