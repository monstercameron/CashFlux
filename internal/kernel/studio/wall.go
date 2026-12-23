// SPDX-License-Identifier: MIT

package studio

import (
	"context"
	"slices"
	"strings"

	"github.com/monstercameron/CashFlux/internal/catname"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread/made"
	"github.com/monstercameron/CashFlux/internal/tiles"
)

// TilesQuery says which tiles to list. Without anything it finds all of them.
type TilesQuery struct {
	// Search finds tiles whose title holds each of its words, without regard to capitals and accents.
	Search string
	// Kind limits the list to one kind.
	Kind Kind
	// Values fills in TileRow.Value, Missing and Trouble, for which every tile is worked out. A page
	// that shows each tile whole asks Tile instead, and gets them from there.
	Values bool
}

// TileList is the household's tiles by the boards they stand on.
type TileList struct {
	// CanEdit is false for a member who may only look.
	CanEdit bool
	// Boards are Home, the pages in their order, and last the tiles that stand nowhere. One without a
	// tile that was asked for is left out.
	Boards []BoardTiles
	// Count is how many tiles were found and Total how many there are.
	Count, Total int
	// Kinds are those of all the household's tiles, in the order the form has.
	Kinds []Kind
}

// BoardTiles is a board and its tiles in the order they have there, by title when the id of Place is
// empty because they stand nowhere. A tile on several boards comes once, on the first of them, as wide
// as it is there. Its Places name them all.
type BoardTiles struct {
	Place Place
	Tiles []TileRow
}

// everyKind is in the order of the form.
var everyKind = []Kind{Figure, Records, Chart, Note, Picture, Table, Steps}

func (s service) Tiles(ctx context.Context, q TilesQuery) (TileList, error) {
	list, err := ask(ctx, s, "", func(m *moment) (TileList, error) { return m.wall(q) })
	list.CanEdit = s.k.Allows(kernel.EditRecords)
	return list, err
}

func (m *moment) wall(q TilesQuery) (TileList, error) {
	out := TileList{Total: len(m.made.Tiles)}
	has, listed := map[Kind]bool{}, map[string]bool{}
	for _, tile := range m.made.Tiles {
		has[Kind(tile.Kind)] = true
	}
	out.Kinds = slices.DeleteFunc(slices.Clone(everyKind), func(kind Kind) bool { return !has[kind] })
	words := strings.Fields(catname.Plain(q.Search))
	asked := func(tile tiles.Tile) bool {
		title := catname.Plain(tile.Title)
		return (q.Kind == "" || Kind(tile.Kind) == q.Kind) &&
			!slices.ContainsFunc(words, func(word string) bool { return !strings.Contains(title, word) })
	}
	add := func(place Place, stands []made.Stand) error {
		board := BoardTiles{Place: place}
		for _, stand := range stands {
			tile, ok := m.made.Tile(stand.TileID)
			if !ok || listed[tile.ID] || !asked(tile) {
				continue
			}
			listed[tile.ID] = true
			row := m.rowOf(tile)
			row.Width = Width(stand.Width)
			if q.Values {
				shown, err := m.listed(tile)
				if err != nil {
					return err
				}
				row.works(shown)
			}
			board.Tiles = append(board.Tiles, row)
		}
		if out.Count += len(board.Tiles); len(board.Tiles) > 0 {
			out.Boards = append(out.Boards, board)
		}
		return nil
	}
	if err := add(Place{ID: HomeID}, m.made.Home); err != nil {
		return TileList{}, err
	}
	for _, page := range m.made.Pages {
		if err := add(m.place(page.ID), page.Tiles); err != nil {
			return TileList{}, err
		}
	}
	rest := make([]made.Stand, len(m.made.Tiles))
	for i, tile := range m.made.Tiles {
		rest[i] = made.Stand{TileID: tile.ID, Width: tile.Width}
	}
	return out, add(Place{}, rest)
}
