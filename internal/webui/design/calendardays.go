// SPDX-License-Identifier: MIT

package design

import "github.com/monstercameron/GoWebFrameWerks/css"

const (
	// CalendarDaysAttr marks the element around widgets.Calendar so Shift+press does not select text
	// and keyboard/pointer modifiers can be observed.
	CalendarDaysAttr = "calendar-days"
	// CalendarNoHeadAttr marks a calendar wrapper whose page already renders a month switch, so the
	// calendar widget's own month header is hidden by CSS.
	CalendarNoHeadAttr = "calendar-no-head"
	// CalendarHelpAttr marks the quiet help sentence under the calendar, shown on devices with a mouse.
	CalendarHelpAttr = "calendar-help"
	// ChosenDayAttr marks an element inside a calendar cell that belongs to the chosen day selection.
	// widgets.Calendar binds aria-selected to one Value only; the app marks the rest through DayContent.
	ChosenDayAttr = "chosen-day"
)

// calendarDayRules style every chosen calendar day like the widget's single selected day,
// prevent Shift+press from marking text in the calendar grid, and show mouse-only help text. The list
// beside such a calendar gets the room that the calendar does not need.
func calendarDayRules() []css.GlobalRule {
	const (
		grid   = "[data-" + CalendarDaysAttr + "]"
		noHead = "[data-" + CalendarNoHeadAttr + `="true"]`
		help   = grid + " [data-" + CalendarHelpAttr + "]"
		chosen = "td:has([data-" + ChosenDayAttr + "])"
	)
	return []css.GlobalRule{
		css.GlobalMedia(css.LayerWhen, besideRail, "div:has(> [data-column]:first-child > "+grid+")", css.Decls("grid-template-columns: max-content minmax(0, 1fr)")),
		css.Global(css.LayerWhen, "[data-"+ChosenDayAttr+"]", css.Decls("display: none")),
		css.Global(css.LayerWhen, chosen, css.Decls("background: var(--fw-fg); color: var(--fw-bg)")),
		css.GlobalMedia(css.LayerWhen, "(hover: hover)", chosen+":hover", css.Decls("background: var(--fw-fg); color: var(--fw-bg)")),
		css.Global(css.LayerWhen, grid, css.Decls("user-select: none; -webkit-user-select: none")),
		// Hides widgets.Calendar's own month head when the page renders a month switch.
		// Remove once https://github.com/monstercameron/GoWebFrameWidgets/issues/377 adds HideHeader.
		css.Global(css.LayerWhen, noHead+` div:has(> [id$="-month"])`, css.Decls("display: none")),
		css.Global(css.LayerWhen, help, css.Decls("display: none; margin: 0; padding-block-start: var(--fw-space-xs); font-size: var(--fw-text-sm); color: var(--fw-muted)")),
		css.GlobalMedia(css.LayerWhen, "(hover: hover) and (pointer: fine)", help, css.Decls("display: block")),
	}
}
