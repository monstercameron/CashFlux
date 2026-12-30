// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package design

import (
	"context"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/web/observers"
)

// TestTheDockAsksForTheWindowOnceItHasAHeight shows that drawing the dock does not ask how large the window is:
// the browser would lay out the page to answer, in the middle of building it.
func TestTheDockAsksForTheWindowOnceItHasAHeight(t *testing.T) {
	browser, asked := windowSize, 0
	defer func() { windowSize = browser }()
	windowSize = func(context.Context) rx.Getter[observers.SizeEntry] {
		asked++
		return rx.Const(observers.SizeEntry{Width: 360, Height: 740})
	}
	base, owner := rx.NewRootContext(context.Background())
	defer owner.Dispose()
	r := &Runtime{Commits: rx.New(uint64(0))}
	ctx := Provide(base, r)
	r.bar.Set(183)
	r.bottom.Set(112)
	words, button := rx.New(0.0), rx.New(0.0)
	crowded := crowdedDock(ctx, rx.Const(true), words.Get, button.Get)
	if crowded(rx.Untracked()) || asked != 0 {
		t.Fatalf("a dock without a height is crowded or asked for the window (%d times)", asked)
	}
	words.Set(98)
	button.Set(98)
	if !crowded(rx.Untracked()) {
		t.Error("large text leaves no room for the words, but the dock keeps them")
	}
	words.Set(55)
	button.Set(55)
	r.bar.Set(60)
	r.bottom.Set(56)
	if crowded(rx.Untracked()) {
		t.Error("the dock is crowded with text of the usual size")
	}
	if asked != 1 {
		t.Errorf("the window was followed %d times, want once", asked)
	}
}
