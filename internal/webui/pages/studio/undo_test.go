// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package studio_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/testkit"

	"github.com/monstercameron/CashFlux/internal/kernel/studio"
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

// A change to the width of a tile can be undone and redone in the maker (#635).
func TestUndoWidthInTheMaker(t *testing.T) {
	made := keeping{page.Example(), make(chan studio.Draft, 2)}
	s := open(t, made, "/studio?edit=eating-out")
	s.WaitFor("the form", func() bool { return hasButton(s, "Undo") })
	s.Press("button", "More settings")
	radio := func(label string) *testkit.TestEl { return s.Find("radio", label) }
	// kit.RadioGroup binds selection with h.CheckedIf (DynamicBoolAttr "checked").
	// In testkit, clicking a radio sets both node.checked and node.bools["checked"],
	// while DynamicBoolAttr updates only node.bools["checked"]; check the attribute.
	selected := func(label string) bool {
		_, on := radio(label).Attr("checked")
		return on
	}
	s.WaitFor("the width choices", func() bool { return len(s.QueryAll(`[role="radio"], input[type="radio"]`)) >= 3 })
	if selected("Full") {
		t.Fatal("eating-out starts at Full width")
	}
	var before studio.Width
	var beforeLabel string
	switch {
	case selected("A quarter"):
		before, beforeLabel = studio.Small, "A quarter"
	case selected("Half"):
		before, beforeLabel = studio.Half, "Half"
	default:
		t.Fatalf("unexpected initial width on eating-out")
	}
	s.User.Click(radio("Full"))
	s.WaitFor("Full selected", func() bool { return selected("Full") && !selected(beforeLabel) })
	s.Press("button", "Undo")
	s.WaitFor("original width after undo", func() bool { return !selected("Full") && selected(beforeLabel) })
	s.Press("button", "Redo")
	s.WaitFor("Full selected after redo", func() bool { return selected("Full") && !selected(beforeLabel) })
	s.Press("button", "Undo")
	s.WaitFor("original width before save", func() bool { return !selected("Full") && selected(beforeLabel) })
	s.Press("button", "Save tile")
	s.WaitFor("the wall", has(s, "You have made 13 tiles."))
	if got := (<-made.saved).Width; got != before {
		t.Errorf("saved width %d, want undone width %d", got, before)
	}
}

// Changing the order of steps in the maker can be undone and redone (#635).
func TestUndoStepOrderInTheMaker(t *testing.T) {
	made := keeping{page.Example(), make(chan studio.Draft, 2)}
	s := open(t, made, "/studio?edit=large")
	s.WaitFor("the form", func() bool { return hasButton(s, "Save tile") })
	s.Press("link", "Change it step by step")
	s.WaitFor("the first step", has(s, "Gives 12 rows."))
	stepButton := func(label string) *testkit.TestEl {
		if all := s.QueryAll(`button[aria-label="` + label + `"]`); len(all) == 1 {
			return all[0]
		}
		return nil
	}
	s.WaitFor("move button", func() bool { return stepButton("Move line 1 down") != nil })
	beforeTake := strings.Index(s.Text(), "Step 1")
	beforeShow := strings.Index(s.Text(), "Draws the result")
	if beforeTake < 0 || beforeShow < 0 {
		t.Fatalf("missing expected step text:\n%s", s.Text())
	}
	s.User.Click(stepButton("Move line 1 down"))
	s.WaitFor("steps swapped", func() bool {
		return strings.Index(s.Text(), "Draws the result") < strings.Index(s.Text(), "Gets records, a figure or a chart.")
	})
	s.Press("button", "Undo")
	s.WaitFor("steps restored after undo", func() bool {
		return strings.Index(s.Text(), "Gets records, a figure or a chart.") < strings.Index(s.Text(), "Draws the result")
	})
	s.Press("button", "Redo")
	s.WaitFor("steps swapped again after redo", func() bool {
		return strings.Index(s.Text(), "Draws the result") < strings.Index(s.Text(), "Gets records, a figure or a chart.")
	})
	s.Press("button", "Undo")
	s.WaitFor("steps restored before save", func() bool {
		return strings.Index(s.Text(), "Gets records, a figure or a chart.") < strings.Index(s.Text(), "Draws the result")
	})
	s.Press("button", "Save tile")
	s.WaitFor("the wall", has(s, "You have made 13 tiles."))
	draft := <-made.saved
	kinds := make([]studio.StepKind, len(draft.Steps))
	for i, step := range draft.Steps {
		kinds[i] = step.Kind
	}
	if want := []studio.StepKind{studio.Take, studio.Show}; !slices.Equal(kinds, want) {
		t.Errorf("saved step order %v, want %v", kinds, want)
	}
}
