// SPDX-License-Identifier: MIT

package design

import (
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"
)

func TestGrowingStartsWhereTheOtherStood(t *testing.T) {
	tile, canvas := h.Rect{Left: 100, Top: 50, Width: 200, Height: 100}, h.Rect{Left: 400, Top: 200, Width: 800, Height: 400}
	frames := growing(tile, canvas)
	if len(frames) != 2 || frames[0]["translate"] != "-600.0px -300.0px" || frames[0]["scale"] != "0.2500 0.2500" {
		t.Errorf("it starts with %v", frames)
	}
	if growing(tile, tile) != nil || growing(tile, h.Rect{}) != nil {
		t.Error("it moves without a way to go")
	}
}

func TestAPlaceIsTakenOnce(t *testing.T) {
	ctx, owner := rx.NewRootContext(t.Context())
	defer owner.Dispose()
	m := &motions{app: ctx, places: map[string]*keptPlace{}}
	m.keepPlace("tile", h.Rect{Width: 5})
	if from, left := m.takePlace("tile"); !left || from.Width != 5 {
		t.Errorf("the place is %v, %v", from, left)
	}
	if _, left := m.takePlace("tile"); left {
		t.Error("two things grow from one place")
	}
}
