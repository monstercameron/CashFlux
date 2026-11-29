// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/GoWebComponents/v8/testkit/render"
	"github.com/monstercameron/GoWebComponents/v8/ui"
)

// The trigger sits in the top bar's More menu, which covers the top of the card
// it opens, so every press has to tell the menu to close.
func TestPressingTheSmartPeekTellsItsMenu(t *testing.T) {
	smartResultsCache.Clear()
	app := primarySmartApp(t, "Cafe")
	previous := appstate.Default
	appstate.Default = app
	uistate.SetSmartStripOpen(false)
	f := render.New(t, render.WithQueuedScheduler())
	t.Cleanup(f.Cleanup)
	t.Cleanup(func() { uistate.SetSmartStripOpen(false); appstate.Default = previous })
	t.Cleanup(func() { f.Render(ui.Fragment()); f.Stabilize() })
	presses := 0
	f.Render(SmartPeekForPath("/", func() { presses++ }))
	f.Stabilize()
	for want := 1; want <= 2; want++ {
		peek := byTestID(f, "button", "smart-peek-all")
		if peek == nil {
			t.Fatal("peek missing for active findings")
		}
		peek.Click()
		f.Stabilize()
		if presses != want {
			t.Fatalf("menu heard %d presses, want %d", presses, want)
		}
	}
}
