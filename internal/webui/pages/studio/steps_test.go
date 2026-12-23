// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package studio_test

import (
	"context"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/studio"
	page "github.com/monstercameron/CashFlux/internal/webui/pages/studio"
)

// keeping remembers the tile that was saved.
type keeping struct {
	studio.API
	saved chan studio.Draft
}

func (k keeping) EditTile(ctx context.Context, edit studio.Edit) (kernel.Receipt, error) {
	k.saved <- edit.Draft
	return k.API.EditTile(ctx, edit)
}

// A list can be taken apart into steps, each of which says what comes out of it.
func TestIntoSteps(t *testing.T) {
	made := keeping{page.Example(), make(chan studio.Draft, 1)}
	s := open(t, made, "/studio?edit=large")
	s.WaitFor("the form", func() bool { return hasButton(s, "Save tile") })
	s.Press("link", "Change it step by step")
	s.WaitFor("the first step", has(s, "Gives 12 rows."))
	for _, want := range []string{"Step 1", "Step 2", "Start with", "They run from top to bottom."} {
		if !has(s, want)() {
			t.Errorf("the form does not say %q", want)
		}
	}
	s.WaitFor("the same tile", has(s, "Hotel Miradouro da Senhora do Monte"))
	s.Press("button", "Add step")
	s.WaitFor("a third step", has(s, "Step 3"))
	s.WaitFor("what it still needs", has(s, "Choose what is missing to see what comes out."))
	s.WaitFor("what the next one waits for", has(s, "Waits for the step it starts from."))
	s.WaitFor("the new step before the one that shows", func() bool {
		return strings.Index(s.Text(), "Keeps the rows that fit") < strings.Index(s.Text(), "Draws the result")
	})
	s.Press("button", "Undo")
	s.WaitFor("two steps", func() bool { return !has(s, "Step 3")() })
	s.Press("button", "Save tile")
	s.WaitFor("the wall", has(s, "You have made 13 tiles."))
	draft := <-made.saved
	if draft.Kind != studio.Steps || len(draft.Steps) != 2 || draft.Steps[0].Of != studio.Transactions || draft.Steps[0].List.Only != studio.Spent || draft.Steps[1].Kind != studio.Show {
		t.Errorf("saved %+v", draft)
	}
}

// A new tile can start with steps, and says so in words where tiles are added.
func TestStartWithSteps(t *testing.T) {
	s := open(t, page.Example(), "/studio?open=new")
	s.WaitFor("the kind", has(s, "Take records, keep some, add them up and show the result"))
	s = open(t, page.Example(), "/studio?edit=new&from=figure&figure=income&as=steps")
	s.WaitFor("what the figure gives", has(s, "Gives $6,240."))
	s.WaitFor("what a figure can have", has(s, "Figure or formula"))
}

// eight has a list of an earlier version, with a number of rows that is not offered.
type eight struct{ studio.API }

func (e eight) Form(ctx context.Context, seed studio.Seed) (studio.Form, error) {
	form, err := e.API.Form(ctx, seed)
	form.Draft.List.Rows = 8
	return form, err
}

// Opening and saving a tile does not change how much it shows.
func TestKeepsItsNumberOfRows(t *testing.T) {
	made := keeping{eight{page.Example()}, make(chan studio.Draft, 1)}
	s := open(t, made, "/studio?edit=large")
	s.WaitFor("the number it has", has(s, "8 rows"))
	s.Press("button", "Save tile")
	s.WaitFor("the wall", has(s, "You have made 13 tiles."))
	if draft := <-made.saved; draft.List.Rows != 8 {
		t.Errorf("saved %d rows", draft.List.Rows)
	}
}
