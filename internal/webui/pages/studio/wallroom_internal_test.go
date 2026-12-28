// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package studio

import (
	"math"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel/studio"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// The wall keeps the room that a tile takes, so that nothing below it moves when it is drawn: a note
// of 311 letters pushed the tiles below it down by 88 px on a phone. The heights were measured, in lines of 22.5 px.
func TestTheWallKnowsHowHighATileWillBe(t *testing.T) {
	words := func(letters int) studio.Block {
		return studio.Block{Words: []studio.Words{{Text: strings.Repeat("a", letters)}}}
	}
	rows := func(n, more int, about string) studio.Shown {
		return studio.Shown{Kind: studio.Records, Rows: make([]studio.Row, n), More: more, About: about}
	}
	table := func(columns, cells, more int) studio.Shown {
		return studio.Shown{Kind: studio.Table, More: more, File: studio.FileShown{Columns: make([]string, columns), Cells: make([][]string, cells)}}
	}
	for name, c := range map[string]struct {
		shown        studio.Shown
		also         bool
		wide, narrow float64
	}{
		"a figure":                    {studio.Shown{Kind: studio.Figure, Lines: make([]studio.LineShown, 1)}, false, 32, 32},
		"a figure on two boards":      {studio.Shown{Kind: studio.Figure, Lines: make([]studio.LineShown, 1)}, true, 57, 57},
		"a note":                      {studio.Shown{Kind: studio.Note, Text: []studio.Block{words(20), words(311)}}, false, 167, 212},
		"three records and two lines": {rows(3, 4, "Only business"), false, 256, 256},
		"a table":                     {table(3, 3, 0), false, 204, 204},
		"a table with more":           {table(3, 3, 9), false, 226, 226},
		"a table of two rows":         {table(2, 2, 0), false, 136, 136},
	} {
		room := shownRoom(c.shown, c.also)
		if wide, narrow := room.Wide*22.5, room.Narrow*22.5; math.Abs(wide-c.wide) > 6 || math.Abs(narrow-c.narrow) > 6 {
			t.Errorf("%s keeps %.0f and %.0f px, and takes %.0f and %.0f", name, wide, narrow, c.wide, c.narrow)
		}
	}
	for name, shown := range map[string]studio.Shown{"a chart": {Kind: studio.Chart}, "nothing": {Kind: studio.Records, Empty: true}} {
		if room := shownRoom(shown, false); room != (design.TileRoom{}) {
			t.Errorf("%s has the room %v, want that of its kind", name, room)
		}
	}
}
