// SPDX-License-Identifier: MIT

package design

import "github.com/monstercameron/GoWebFrameWerks/h"

// showWhole brings a control of a wide table wholly into sight when somebody comes to it with the keyboard. A
// browser leaves one that is in sight by half where it is, and with large text half a name is all one could read.
func showWhole(el *h.ElRef) {
	table := el.Closest(`[role="region"]`)
	if table.IsConnected() && cutOff(el.BoundingRect(), table.BoundingRect()) && el.Closest(":focus-visible").IsConnected() {
		el.ScrollIntoView(h.ScrollOpts{Block: "nearest", Inline: "nearest"})
	}
}

// cutOff reports whether a side of the control is out of the frame though there is room for all of it. Less than a
// pixel is only rounding.
func cutOff(el, frame h.Rect) bool {
	left, right := frame.Left-el.Left, el.Left+el.Width-frame.Left-frame.Width
	return el.Width <= frame.Width && max(left, right) >= 1
}
