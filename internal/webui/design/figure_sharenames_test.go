// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package design

import (
	"slices"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/rx"
)

// A small part has its name below the bar as long as that is not wider than the part.
func TestASmallShareWithAShortNameIsNamed(t *testing.T) {
	bar := sharesOf(rx.Const([]SharePart{
		{ID: "coffee", Name: "Coffee", Count: 13}, {ID: "post", Name: "Post office and parcels", Count: 13}, {ID: "rest", Name: "Nothing files these", Count: 74, Rest: true},
	}))
	var named []string
	for _, place := range bar.named(rx.Untracked()) {
		named = append(named, place.ID)
	}
	if !slices.Equal(named, []string{"coffee", "rest"}) {
		t.Errorf("%v have a name", named)
	}
}
