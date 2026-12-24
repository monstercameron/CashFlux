// SPDX-License-Identifier: MIT

package dashboard

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/dashboard"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// widths are the sizes as the kernel counts them.
var widths = map[design.TileSize]int{design.TileSmall: dashboard.Small, design.TileHalf: dashboard.Half, design.TileFull: dashboard.Full}

// arrange is the drawer that moves, sizes, adds and takes off tiles. Taking one off never deletes
// anything: it stays on offer in the same list.
func (p *home) arrange(ctx context.Context) h.Node {
	var sets []widgets.MenuEntry
	for _, set := range dashboard.Focuses() {
		sets = append(sets, widgets.MenuEntry{ID: set, Label: kit.Msg("web.dashboard.set." + set)})
	}
	return design.Arranger(ctx, design.ArrangerOpts{
		On: p.choices(ctx, false), Off: p.choices(ctx, true),
		Sets: sets, OnSet: func(set string) {
			p.change("web.board.replaced", func(ctx context.Context) (kernel.Receipt, error) { return p.area.Focus(ctx, set) })
		},
		Move: func(id, neighbourID string) {
			p.change("web.board.moved", func(ctx context.Context) (kernel.Receipt, error) {
				// Several presses can wait in line, so the place is looked up when it is this one's turn.
				board, err := p.area.Arrangement(ctx)
				if err != nil {
					return kernel.Receipt{}, err
				}
				return p.area.Move(ctx, id, board.Place(neighbourID))
			})
		},
		Resize: func(id string, size design.TileSize) {
			p.change("web.board.sized", func(ctx context.Context) (kernel.Receipt, error) { return p.area.Resize(ctx, id, widths[size], 1) })
		},
		Add: p.bringBack, Remove: p.hide, Options: p.edit, More: p.ownActions,
	})
}

// hide takes a tile off the board, and bringBack puts it there again.
func (p *home) hide(id string)      { p.setHidden("web.board.removed", id, true) }
func (p *home) bringBack(id string) { p.setHidden("web.board.added", id, false) }

func (p *home) setHidden(done, id string, hidden bool) {
	p.change(done, func(ctx context.Context) (kernel.Receipt, error) { return p.area.SetHidden(ctx, []string{id}, hidden) })
}

// choices lists the tiles that are on the board, or those that are not.
func (p *home) choices(ctx context.Context, hidden bool) rx.Getter[[]design.BoardChoice] {
	return func(t *rx.Track) []design.BoardChoice {
		s, _ := p.data.Get(t)
		var out []design.BoardChoice
		for _, tile := range s.board.Tiles {
			if p.drawn(s, tile.ID) == nil || s.board.Hidden.IsHidden(tile.ID) != hidden {
				continue
			}
			suits := []design.TileSize{design.TileHalf, design.TileFull}
			if describe(tile.ID) == nil {
				suits = nil
				for _, width := range s.Own[tile.ID].Widths {
					suits = append(suits, sizes[width])
				}
			}
			out = append(out, design.BoardChoice{
				Placed: design.Placed{ID: tile.ID, Size: s.size(tile.ID, tile.ColSpan)}, Title: p.title(ctx, t, tile.ID),
				Sizes: suits, Options: len(tileOptions[tile.ID]) > 0,
			})
		}
		return out
	}
}
