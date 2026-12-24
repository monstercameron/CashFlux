// SPDX-License-Identifier: MIT

package design

import (
	"github.com/monstercameron/GoWebFrameWerks/css"
	"github.com/monstercameron/GoWebFrameWerks/h"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
)

// slimRow is where the buttons of a drawer do not fit beside each other any more.
const slimRow = "(max-width: 24rem)"

// buttonRoomStyle is around a row of buttons, which looks at the room it has and not at the window.
var buttonRoomStyle = ds.Lazy{Build: func() css.Sheet { return css.Style(css.Decls("container-type: inline-size; min-width: 0")) }}

// buttonRow holds the buttons for one record. Where they need more than one line each line is filled, so that
// the buttons end where everything else does.
func buttonRow(buttons ...h.Item) h.Node {
	return h.Div(buttonRoomStyle.Sheet(), h.Div(append([]h.Item{filterRowStyle.Sheet(), h.Data("button-row", "")}, buttons...)...))
}

// buttonRowRules are for the rows that a widget draws: the buttons of a form and of a notice.
func buttonRowRules() []css.GlobalRule {
	const formRow = "[data-form-room] form > div:has(> button[type=\"submit\"])"
	return []css.GlobalRule{
		css.Global(css.LayerWhen, "[data-button-row] > *", css.Container(slimRow, css.Decls("flex: 1 1 auto"))),
		css.Global(css.LayerWhen, "[data-button-row] > * > button", css.Container(slimRow, css.Decls("inline-size: 100%"))),
		css.Global(css.LayerWhen, formRow+" > button", css.Container(slimRow, css.Decls("flex: 1 1 auto"))),
		// What is not about saving stands at the other end.
		css.Global(css.LayerWhen, formRow+" > button[data-aside]:has(+ :not([data-aside]))", css.Decls("margin-inline-end: auto")),
		// The button of a notice begins where its words do.
		css.Global(css.LayerWhen, "[data-notice] > [aria-hidden] ~ [data-placement]:not([data-placement=\"trailing\"])", css.Decls("box-sizing: border-box; padding-inline-start: min(calc(var(--fw-text-xl) + var(--fw-space-sm)), 10vw)")),
	}
}
