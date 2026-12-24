// SPDX-License-Identifier: MIT

package studio

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/monstercameron/CashFlux/internal/catname"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread/made"
	"github.com/monstercameron/CashFlux/internal/tiles"
)

// TilesQuery says which tiles to list. Without anything it finds all of them.
type TilesQuery struct {
	// Search finds tiles whose title holds each of its words, without regard to capitals and accents.
	Search string
	// Kind limits the list to one kind. That of a tile that cannot be read is not known.
	Kind Kind
	// Values fills in TileRow.Value, Missing and Trouble, for which every tile is worked out. A page
	// that shows each tile whole asks Tile instead, and gets them from there. A tile that cannot be read
	// always has its Trouble.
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
	var list TileList
	var err error
	if !q.Values {
		now := s.k.Now()
		list, err = kernel.Query(ctx, s.k, func(r kernel.Reader) (TileList, error) {
			all, err := made.Read(r)
			if err != nil {
				return TileList{}, err
			}
			m := &moment{r: r, now: now, today: dateutil.CalendarDayUTC(now), made: all}
			return m.wall(q)
		})
	} else {
		list, err = ask(ctx, s, "", func(m *moment) (TileList, error) { return m.wall(q) })
	}
	list.CanEdit = s.k.Allows(kernel.EditRecords)
	return list, err
}

// ShowTiles evaluates multiple saved tiles inside one kernel query moment so the studio wall
// loads records and figures once instead of once per tile.
func (s service) ShowTiles(ctx context.Context, ids []string, view View) (map[string]Shown, error) {
	return ask(ctx, s, view.MemberID, func(m *moment) (map[string]Shown, error) {
		out := make(map[string]Shown, len(ids))
		for _, id := range ids {
			if unread, ok := m.made.UnreadTile(id); ok {
				out[id] = Shown{ID: unread.ID, Title: unread.Title, Width: Half, Today: m.today, Trouble: damaged(unread)}
				continue
			}
			tile, ok := m.made.Tile(id)
			if !ok {
				continue
			}
			shown, err := m.tile(tile, view)
			if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
				return nil, err
			}
			if err != nil {
				shown = Shown{ID: tile.ID, Title: tile.Title, Kind: Kind(tile.Kind), Width: Width(tile.Width), Today: m.today,
					Trouble: &Trouble{Kind: BadFormula, ID: tile.ID, Title: tile.Title, Problem: &kernel.Problem{Code: ProblemFailed}}}
			}
			shown.Steps = nil
			out[id] = shown
		}
		return out, nil
	})
}

func (m *moment) wall(q TilesQuery) (TileList, error) {
	out := TileList{Total: len(m.made.Tiles) + len(m.made.Unread)}
	has, listed := map[Kind]bool{}, map[string]bool{}
	for _, tile := range m.made.Tiles {
		has[Kind(tile.Kind)] = true
	}
	out.Kinds = slices.DeleteFunc(slices.Clone(everyKind), func(kind Kind) bool { return !has[kind] })
	words := strings.Fields(catname.Plain(q.Search))
	asked := func(title string, kind Kind) bool {
		title = catname.Plain(title)
		return (q.Kind == "" || kind == q.Kind) &&
			!slices.ContainsFunc(words, func(word string) bool { return !strings.Contains(title, word) })
	}
	add := func(place Place, stands []made.Stand) error {
		board := BoardTiles{Place: place}
		for _, stand := range stands {
			tile, ok := m.made.Tile(stand.TileID)
			row := m.rowOf(tile)
			if !ok {
				unread, _ := m.made.UnreadTile(stand.TileID)
				row = m.unreadRow(unread)
			}
			if listed[row.ID] || !asked(row.Title, row.Kind) {
				continue
			}
			listed[row.ID] = true
			row.Width = Width(stand.Width)
			if ok && q.Values {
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
	rest := make([]made.Stand, 0, out.Total)
	for _, tile := range m.made.Tiles {
		rest = append(rest, made.Stand{TileID: tile.ID, Width: tile.Width})
	}
	for _, unread := range m.made.Unread {
		rest = append(rest, made.Stand{TileID: unread.ID, Width: tiles.Half})
	}
	return out, add(Place{}, rest)
}
