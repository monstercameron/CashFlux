// SPDX-License-Identifier: MIT

package dashboard

import (
	"cmp"
	"context"
	"slices"
	"strings"

	"github.com/monstercameron/CashFlux/internal/dashlayout"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread/made"
	"github.com/monstercameron/CashFlux/internal/tiles"
)

// OwnTile is a tile that the household put on the dashboard itself: one from Studio, or a saved view of
// transactions.
type OwnTile struct {
	Title string
	// Widths are those that suit it, narrowest first: Small, Half and Full. Width is the one to show it
	// in. It differs from the Arrangement when the tile was changed in Studio since it was placed.
	Widths []int
	Width  int
	// Pinned is the saved view it shows. It is nil for a tile from Studio, which Studio draws.
	Pinned *PinnedView
	// Broken is set when it cannot be shown: its record is damaged, or it is of a kind that nothing shows
	// any more. It keeps its place and has no Widths. Title says which one it is, "—" when it has none.
	// RemoveTile takes it off the dashboard; a tile that was saved in Studio stays there as it is.
	Broken bool
	// Unsaved is set for a figure of the old dashboard with a formula of its own, until the first Visit or
	// change stores it as a tile. Until then Studio does not know it and cannot draw it. All else is right.
	Unsaved bool
}

// PinnedView is a saved view of transactions on the dashboard. What it comes to is for the area of
// transactions to say, where the tile leads. The view may have been deleted since.
type PinnedView struct{ ViewID string }

// anyWidth are the widths of a tile with a single figure, as a pinned view is.
var anyWidth = []int{Small, Half, Full}

// How a pinned view is stored, which is also how the old dashboard finds it.
const (
	pinnedID = "savedview"
	pinnedAt = "viewId"
)

// pinned returns the view a stored tile shows, or nil when it is no pinned view.
func pinned(spec domain.WidgetSpec) *PinnedView {
	if spec.Kind != domain.KindNative || spec.NativeID != pinnedID || spec.Settings[pinnedAt] == "" {
		return nil
	}
	return &PinnedView{ViewID: spec.Settings[pinnedAt]}
}

// unsaved returns a tile of the board that is not stored yet, and false for any other. Its content is only
// in the arrangement, where translate put it.
func unsaved(r kernel.Reader, spec domain.WidgetSpec, columns int) (tiles.Tile, bool, error) {
	_, stored, err := kernel.Get(r, kernel.Placements, surface+"/"+spec.ID)
	if err != nil || stored || spec.ID == "" {
		return tiles.Tile{}, false, err
	}
	// A figure needs no names of categories or files.
	tile, ok := tiles.FromSpec(spec.ID, spec.Title, spec, columns, tiles.Names{})
	return tile, ok, nil
}

// own returns the household's own tiles on the board, hidden ones included, by tile. One that cannot be
// shown is named like the others. When nothing that was made in Studio can be read, the pinned views are
// there all the same, and the error is for the others.
func (f *facts) own(b Arrangement) (map[string]OwnTile, error) {
	out := map[string]OwnTile{}
	var others []dashlayout.Item
	for _, tile := range b.Tiles {
		if !dashlayout.IsCustomID(tile.ID) {
			continue
		}
		if view := pinned(b.Specs[tile.ID]); view != nil {
			out[tile.ID] = OwnTile{Title: b.Specs[tile.ID].Title, Widths: slices.Clone(anyWidth), Width: tile.ColSpan, Pinned: view}
			continue
		}
		others = append(others, tile)
	}
	if len(others) == 0 {
		return out, nil
	}
	household, err := made.Read(f.r)
	if err != nil {
		return out, err
	}
	for _, item := range others {
		tile, ok := household.Tile(item.ID)
		if ok {
			out[item.ID] = OwnTile{Title: tile.Title, Widths: slices.Clone(tile.Widths()), Width: tile.Nearest(item.ColSpan)}
			continue
		}
		tile, ok, err := unsaved(f.r, b.Specs[item.ID], item.ColSpan)
		if err != nil {
			return out, err
		}
		if ok {
			out[item.ID] = OwnTile{Title: tile.Title, Widths: slices.Clone(tile.Widths()), Width: tile.Nearest(item.ColSpan), Unsaved: true}
			continue
		}
		title := strings.TrimSpace(b.Specs[item.ID].Title)
		if damaged, ok := household.UnreadTile(item.ID); ok {
			title = damaged.Title
		}
		out[item.ID] = OwnTile{Title: cmp.Or(title, "—"), Width: item.ColSpan, Broken: true}
	}
	return out, nil
}

// widths returns the widths that suit a tile of the board: none for one whose record is damaged, and those
// of a list for one of a kind that only the old dashboard shows.
func widths(r kernel.Reader, tileID string, own []domain.Placement) ([]int, error) {
	list := []int{Half, Full}
	if !dashlayout.IsCustomID(tileID) {
		return list, nil
	}
	at := slices.IndexFunc(own, func(p domain.Placement) bool { return p.ID == tileID })
	if at >= 0 && pinned(own[at].Spec) != nil {
		return anyWidth, nil
	}
	household, err := made.Read(r)
	if err != nil {
		return nil, err
	}
	if tile, ok := household.Tile(tileID); ok {
		return tile.Widths(), nil
	}
	if _, damaged := household.UnreadTile(tileID); damaged {
		return nil, nil
	}
	if at >= 0 {
		if tile, ok, err := unsaved(r, own[at].Spec, own[at].Layout.ColSpan); err != nil || ok {
			return tile.Widths(), err
		}
	}
	return list, nil
}

// tilesOf returns the ids of the tiles that show a saved view. The old dashboard could pin one twice.
func tilesOf(viewID string, own []domain.Placement) []string {
	var out []string
	for _, placement := range own {
		if view := pinned(placement.Spec); view != nil && view.ViewID == viewID {
			out = append(out, placement.ID)
		}
	}
	return out
}

func (s service) PinnedViews(ctx context.Context) ([]string, error) {
	return kernel.Query(ctx, s.k, func(r kernel.Reader) ([]string, error) {
		board, err := arrangement(r)
		if err != nil {
			return nil, err
		}
		var out []string
		for _, tile := range board.Tiles {
			view := pinned(board.Specs[tile.ID])
			if view != nil && !board.Hidden.IsHidden(tile.ID) && !slices.Contains(out, view.ViewID) {
				out = append(out, view.ViewID)
			}
		}
		return out, nil
	})
}

func (s service) PinView(ctx context.Context, tileID, viewID, title string) (kernel.Receipt, error) {
	return s.changeOwn(ctx, "dashboard.pinView", kernel.EditRecords, func(tx *kernel.Tx, b *board, own []domain.Placement) error {
		if there := tilesOf(viewID, own); len(there) > 0 {
			shown := slices.ContainsFunc(there, func(id string) bool { return !b.Tiles[b.place(id)].Hidden })
			if !shown {
				b.Tiles[b.place(there[0])].Hidden = false
			}
			return nil
		}
		tile := NewTile{ID: tileID, Width: Half, Height: 1, Spec: &domain.WidgetSpec{
			SchemaVersion: domain.WidgetSpecVersion, ID: tileID, Kind: domain.KindNative, Title: title,
			NativeID: pinnedID, Settings: map[string]string{pinnedAt: viewID},
		}}
		if err := tile.valid(); err != nil {
			return err
		}
		if viewID == "" || b.place(tileID) >= 0 {
			return invalid("tile", ProblemTile)
		}
		b.Tiles = append(b.Tiles, boardTile{ID: tileID, Width: tile.Width})
		return tile.save(tx)
	})
}

func (s service) UnpinView(ctx context.Context, viewID string) (kernel.Receipt, error) {
	return s.changeOwn(ctx, "dashboard.unpinView", kernel.EditRecords, func(tx *kernel.Tx, b *board, own []domain.Placement) error {
		gone := tilesOf(viewID, own)
		for _, id := range gone {
			if _, err := kernel.Delete(tx, kernel.Placements, surface+"/"+id); err != nil {
				return err
			}
		}
		b.Tiles = slices.DeleteFunc(b.Tiles, func(tile boardTile) bool { return slices.Contains(gone, tile.ID) })
		return nil
	})
}
