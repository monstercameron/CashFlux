// SPDX-License-Identifier: MIT

package design

import (
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/rx"
)

// A browser draws a form, throws that away and draws it again before anybody sees it. What was typed stays then, as
// it does in the tests, which draw everything once. A payment that somebody was typing was empty when another person
// of the household changed the language.
func TestADrawingThatNobodySawForgetsNothing(t *testing.T) {
	ctx, owner := rx.NewRootContext(t.Context())
	defer owner.Dispose()
	k, made := newStaying(), 0
	draw := func(by *rx.Owner) int {
		return *remember(rx.WithOwner(ctx, by), k, "form", func() *int { made++; return new(made) })
	}
	first := owner.NewChild()
	if draw(first) != 1 {
		t.Fatal("a form that is opened does not begin anew")
	}
	k.keep() // the books changed
	var second *rx.Owner
	rx.Batch(ctx, func() {
		first.Dispose()
		trial := owner.NewChild()
		if draw(trial) != 1 {
			t.Error("the form that is drawn again lost what was typed")
		}
		trial.Dispose()
		second = owner.NewChild()
		if draw(second) != 1 {
			t.Error("the form lost what was typed, because it was drawn twice")
		}
	})
	second.Dispose() // somebody gave it up
	if draw(owner.NewChild()) != 2 {
		t.Error("a form that was given up and is opened again still has what was typed")
	}
}
