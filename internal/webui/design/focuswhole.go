// SPDX-License-Identifier: MIT

package design

import "github.com/monstercameron/GoWebFrameWerks/h"

// showWhole brings what somebody comes to with the keyboard into sight. A browser leaves a control that is in sight by
// half where it is, also when the other half is outside of its table or under the bar at the bottom of a phone, and it
// goes to the middle of a panel or a table that is longer than the window, past everything that stands before.
// Only a browser can show this: tools/webpreview/pages/keyboard.mjs checks it on every page.
func showWhole(el *h.ElRef) {
	switch {
	case el.Closest(`:is([role="tabpanel"], [role="region"]):focus-visible`).IsConnected():
		header := el.Closest("body").Find(`header[data-sticky="true"]`).BoundingRect()
		if el.BoundingRect().Top < header.Top+header.Height {
			el.ScrollIntoView(h.ScrollOpts{Block: "start"})
		}
	case el.Closest(":is(a, button, summary, input, select, textarea):focus-visible").IsConnected():
		el.ScrollIntoView(h.ScrollOpts{Block: "nearest", Inline: "nearest"})
	}
}
