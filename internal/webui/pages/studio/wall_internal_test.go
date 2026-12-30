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
	if narrow != 78 {
		t.Fatalf("narrow = %d, want 78", narrow)
	}
	if wide != 43 {
		t.Fatalf("wide = %d, want 43", wide)
	}
	if wide >= narrow {
		t.Fatalf("two-column wide estimate (%d) must be smaller than single-column narrow (%d)", wide, narrow)
	}
	minW, minN := boardRoomLines(nil)
	if minW < 6 || minN < 6 {
		t.Fatalf("empty board fallback (%d, %d) too small", minW, minN)
	}
}

// A tile keeps about the room it takes, as measured in the sample household in lines of 22.5 px: 200 to
// 257 px for a list or a table and 209 to 262 px for a chart, at 360 and at 1280 px.
func TestRoomForIsWhatTheKindsTake(t *testing.T) {
	for kind, px := range map[studio.Kind][2]int{studio.Records: {195, 257}, studio.Table: {195, 257}, studio.Chart: {209, 262}} {
		if room := roomFor(kind) * 45 / 2; room < px[0] || room > px[1] {
			t.Errorf("%s keeps %d px, and takes %d to %d", kind, room, px[0], px[1])
		}
	}
}
