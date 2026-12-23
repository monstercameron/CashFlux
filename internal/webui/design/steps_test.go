// SPDX-License-Identifier: MIT

package design

import (
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/rx"
)

// What is being typed in a field belongs to the browser's own Undo, until somebody leaves the field.
func TestKeysLeaveTypingToTheBrowser(t *testing.T) {
	name := rx.New("Savings")
	s := newSteps(draft{
		changed: func(t *rx.Track) { name.Get(t) }, peek: func() any { return name.Peek() },
		put: func(v any) { name.Set(v.(string)) }, same: func(a, b any) bool { return a == b },
	})
	name.Set("Holiday")
	if s.takes(-1, true) {
		t.Error("a key in the field takes back a step while somebody types there")
	}
	if !s.takes(-1, false) {
		t.Error("a key elsewhere in the form does not take back what was typed")
	}
	s.keep()
	if !s.takes(-1, true) || s.takes(1, true) {
		t.Error("after the field was left the key does not take the step back")
	}
	s.move(-1)
	if name.Peek() != "Savings" || s.takes(-1, true) || !s.takes(1, true) {
		t.Errorf("one step back the name is %q", name.Peek())
	}
}
