// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package studio

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel/studio"
)

func TestBoardRoomLinesScalesWithBoardTiles(t *testing.T) {
	tiles := []studio.TileRow{
		{ID: "a", Kind: studio.Figure},
		{ID: "b", Kind: studio.Chart},
		{ID: "c", Kind: studio.Records},
		{ID: "d", Kind: studio.Table},
		{ID: "e", Kind: studio.Chart},
		{ID: "f", Kind: studio.Records},
	}
	wide, narrow := boardRoomLines(tiles)
	if narrow != 79 {
		t.Fatalf("narrow = %d, want 79", narrow)
	}
	if wide != 42 {
		t.Fatalf("wide = %d, want 42", wide)
	}
	if wide >= narrow {
		t.Fatalf("two-column wide estimate (%d) must be smaller than single-column narrow (%d)", wide, narrow)
	}
	minW, minN := boardRoomLines(nil)
	if minW < 6 || minN < 6 {
		t.Fatalf("empty board fallback (%d, %d) too small", minW, minN)
	}
}
