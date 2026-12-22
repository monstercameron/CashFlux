// SPDX-License-Identifier: MIT

package dashboard

import (
	"cmp"
	"context"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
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
	hide := func(done string, hidden bool) func(string) {
		return func(id string) {
			p.change(done, func(ctx context.Context) (kernel.Receipt, error) { return p.area.SetHidden(ctx, []string{id}, hidden) })
		}
	}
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
		Add: hide("web.board.added", false), Remove: hide("web.board.removed", true), Options: p.edit,
	})
}

// choices lists the tiles that are on the board, or those that are not.
func (p *home) choices(ctx context.Context, hidden bool) rx.Getter[[]design.BoardChoice] {
	return design.Field(p.data, func(s sheet) []design.BoardChoice {
		var out []design.BoardChoice
		for _, tile := range s.board.Tiles {
			if describe(tile.ID) == nil || s.board.Hidden.IsHidden(tile.ID) != hidden {
				continue
			}
			out = append(out, design.BoardChoice{
				Placed: design.Placed{ID: tile.ID, Size: cmp.Or(sizes[tile.ColSpan], design.TileHalf)}, Title: i18n.T(ctx, tileNames[tile.ID]),
				Sizes: []design.TileSize{design.TileHalf, design.TileFull}, Options: len(tileOptions[tile.ID]) > 0,
			})
		}
		return out
	})
}
