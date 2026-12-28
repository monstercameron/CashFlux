// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package design

import "testing"

// How many lines a sentence takes in a narrow column is only known once it is there. In Studio a figure of two
// lines pushed the tile below it down by 22 px, because its body waited until it came near.
func TestALightTileDoesNotWaitToComeNear(t *testing.T) {
	board := BoardOpts{Near: true}
	if board.waits(Tile{Light: true}) || !board.waits(Tile{}) || (BoardOpts{}).waits(Tile{}) {
		t.Error("the wrong tiles wait until they come near")
	}
}
