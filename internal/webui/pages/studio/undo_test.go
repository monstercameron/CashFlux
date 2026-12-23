// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package studio_test

import (
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/testkit"

	page "github.com/monstercameron/CashFlux/internal/webui/pages/studio"
)

// What was changed in the maker can be taken back and done again, and the tile beside it follows.
func TestUndoInTheMaker(t *testing.T) {
	s := open(t, page.Example(), "/studio?edit=eating-out")
	title := func(want string) func() bool {
		return func() bool { return s.Field("Title").Value() == want }
	}
	s.WaitFor("the form", func() bool { return hasButton(s, "Undo") })
	before := s.Field("Title").Value()
	s.Fill("Title", "Dinners")
	s.Field("Title").DispatchEventData("focusout", testkit.EventData{})
	s.WaitFor("the tile with its new name", has(s, "Dinners"))
	s.Press("button", "Undo")
	s.WaitFor("the old title", title(before))
	s.WaitFor("the tile with its old name", func() bool { return !has(s, "Dinners")() })
	s.Press("button", "Redo")
	s.WaitFor("the new title", title("Dinners"))
	s.WaitFor("the tile with its new name again", has(s, "Dinners"))
	s.Press("button", "Save tile")
	s.WaitFor("the wall", has(s, "You have made 13 tiles."))
}
