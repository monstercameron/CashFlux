// SPDX-License-Identifier: MIT

package design

import (
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"
)

// stopHeldEnter lets Enter do something once for each time it is pressed. A key that is held down repeats itself: it
// opened a form, saved it, and went on with whatever got the focus next. Only a text of several lines takes the
// repeats, for its empty lines.
func stopHeldEnter(e h.Event, near *h.ElRef) bool {
	if e.Key() != "Enter" || !e.Repeat() || writesLines(near) {
		return false
	}
	e.PreventDefault()
	e.StopPropagation()
	return true
}

// EnterShowsButton is for a form whose button says something that nobody typed, such as "Still right". While says is
// true, Enter in a field does not say it. It goes to the button, which is then read out, and the next Enter presses it.
func EnterShowsButton(says rx.Getter[bool]) h.Item {
	return h.Delegate("keydown", "input", func(e h.Event) {
		if e.Key() != "Enter" || e.IsComposing() || !says(rx.Untracked()) {
			return
		}
		if button := e.MatchedEl().Closest("form").Find(`button[type="submit"]`); button.IsConnected() {
			e.PreventDefault()
			button.Focus()
		}
	})
}
