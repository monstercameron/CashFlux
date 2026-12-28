// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package design

import (
	"context"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/web/observers"
)

// TestAListAsksForTheWindowOnlyWhenItNeedsIt shows that building a list does not ask how large the window is:
// the browser would lay out the whole page to answer, once for every list.
func TestAListAsksForTheWindowOnlyWhenItNeedsIt(t *testing.T) {
	browser, asked := windowSize, 0
	defer func() { windowSize = browser }()
	windowSize = func(context.Context) rx.Getter[observers.SizeEntry] {
		asked++
		return rx.Const(observers.SizeEntry{Width: 400, Height: 800})
	}
	base, owner := rx.NewRootContext(context.Background())
	defer owner.Dispose()
	k := newFocusKeeper(base, nil, nil)
	if asked != 0 {
		t.Fatal("the window was asked for before anything moved")
	}
	for range 3 {
		if got := k.window()(rx.Untracked()).Height; got != 800 {
			t.Fatalf("the window is %v high, want 800", got)
		}
	}
	if asked != 1 {
		t.Errorf("the window was followed %d times, want once", asked)
	}
}
