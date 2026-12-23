// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package design_test

import (
	"context"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"

	"github.com/monstercameron/CashFlux/internal/webui/design"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

// A new version of the app may open by itself only while nobody would lose what they typed.
func TestUnsavedKnowsOfEveryDraftOnThePage(t *testing.T) {
	var app *design.Runtime
	open, order := rx.New(true), rx.New(false)
	store := &saver{}
	s := draw(t, webuitest.New(t), func(ctx context.Context) h.Node {
		app = design.Use(ctx)
		design.GuardDirty(ctx, order.Get)
		return h.If(open.Get, func(ctx context.Context) h.Node {
			return design.Editor(ctx, design.EditorOpts[record]{
				Initial: savings(), Fields: recordFields, Save: store.save, SaveLabel: kit.Lit("Save"), Saved: kit.Lit("Saved"), Close: store.close,
			})
		})
	})
	is := func(want bool, when string) {
		t.Helper()
		if app.Unsaved() != want {
			t.Errorf("%s: unsaved is %t", when, !want)
		}
	}
	is(false, "as the form opens")
	s.Fill("Name", "Rainy day")
	is(true, "with a new name")
	s.Fill("Name", "Savings")
	is(false, "with the old name again")
	order.Set(true)
	is(true, "with a draft outside the form")
	order.Set(false)
	s.Fill("Name", "Rainy day")
	open.Set(false)
	s.Flush()
	is(false, "with the form gone")
	open.Set(true)
	s.Flush()
	s.Fill("Name", "Rainy day")
	s.Press("button", "Save")
	s.WaitFor("the form to close", store.done)
	is(false, "after saving")
}
