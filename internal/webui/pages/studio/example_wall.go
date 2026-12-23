// SPDX-License-Identifier: MIT

package studio

import (
	"context"
	"slices"
	"strings"

	"github.com/monstercameron/CashFlux/internal/kernel/studio"
)

// Tiles lists the made-up tiles by their boards, as the kernel does.
func (e *example) Tiles(ctx context.Context, q studio.TilesQuery) (studio.TileList, error) {
	page, err := e.Page(ctx)
	if err != nil {
		return studio.TileList{}, err
	}
	out := studio.TileList{CanEdit: page.CanEdit, Total: len(page.Tiles)}
	for _, kind := range kinds {
		if slices.ContainsFunc(page.Tiles, func(row studio.TileRow) bool { return row.Kind == kind }) {
			out.Kinds = append(out.Kinds, kind)
		}
	}
	for _, place := range append(slices.Clone(examplePlaces), studio.Place{}) {
		board := studio.BoardTiles{Place: place}
		for _, row := range page.Tiles {
			first := append(slices.Clone(row.Places), studio.Place{})[0]
			if first != place || q.Kind != "" && row.Kind != q.Kind || !strings.Contains(strings.ToLower(row.Title), strings.ToLower(strings.TrimSpace(q.Search))) {
				continue
			}
			row.Width, row.Shown = row.Shown.Width, studio.Shown{}
			if !q.Values {
				row.Value, row.Missing, row.Trouble = nil, nil, nil
			}
			board.Tiles = append(board.Tiles, row)
		}
		if out.Count += len(board.Tiles); len(board.Tiles) > 0 {
			out.Boards = append(out.Boards, board)
		}
	}
	return out, nil
}
