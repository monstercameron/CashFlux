// SPDX-License-Identifier: MIT

package studio

import (
	"unicode/utf8"

	"github.com/monstercameron/CashFlux/internal/kernel/studio"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// What the parts of a tile on the wall take, in lines of its text, measured at 360 and 1280 px in both languages.
const (
	figureLines                = 1.45   // a figure in the larger text of a sentence
	rowLines                   = 3.05   // a record with its amount and what stands below its name
	wideRow                    = 5.0    // the row of a table with many columns, which has two lines of cells
	quietLines                 = 1.1    // a quiet sentence with the gap above it
	gapLines                   = 0.4    // the gap between two parts
	wideLetters, narrowLetters = 52, 39 // letters on a line of a tile in a wide window, and on a phone
)

// shownRoom is what a tile will take that is already known and is not drawn yet, for the kinds whose content says so.
// The zero room is that of its kind. also says that it names the pages it stands on.
func shownRoom(shown studio.Shown, also bool) design.TileRoom {
	if shown.Trouble != nil || shown.Empty || len(shown.Parts) > 0 || shown.Button != nil || len(shown.Doubts) > 0 || len(shown.Twins) > 0 || len(shown.Missing) > 0 {
		return design.TileRoom{}
	}
	var room design.TileRoom
	switch {
	case shown.Kind == studio.Figure && len(shown.Lines) == 1 && shown.Lines[0].Target == nil && shown.Lines[0].Before == nil:
		room = design.TileRoom{Wide: figureLines, Narrow: figureLines}
	case shown.Kind == studio.Records:
		room.Wide = rowLines * float64(len(shown.Rows))
		room.Narrow = room.Wide
	case shown.Kind == studio.Table:
		each := rowLines
		if len(shown.File.Columns) >= wideTable {
			each = wideRow
		}
		room.Wide = each * float64(len(shown.File.Cells))
		room.Narrow = room.Wide
	case shown.Kind == studio.Note:
		room = design.TileRoom{Wide: noteLines(shown.Text, wideLetters), Narrow: noteLines(shown.Text, narrowLetters)}
	default:
		return design.TileRoom{}
	}
	for _, there := range []bool{shown.About != "", shown.More > 0, also} {
		if there {
			room.Wide += quietLines
			room.Narrow += quietLines
		}
	}
	return room
}

// noteLines is how many lines paragraphs take that have so many letters on a line.
func noteLines(blocks []studio.Block, letters int) float64 {
	lines := gapLines * float64(max(0, len(blocks)-1))
	for _, block := range blocks {
		count := 0
		for _, word := range block.Words {
			count += utf8.RuneCountInString(word.Text)
		}
		lines += float64(max(1, (count+letters-1)/letters))
	}
	return lines
}
