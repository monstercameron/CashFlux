// SPDX-License-Identifier: MIT

package specimen

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// grownTile is a tile among others that grows into one as wide as the page when it is opened, and back.
func grownTile(ctx context.Context) h.Node {
	open := rx.New(false)
	tile := func(ctx context.Context, id, label string, lines ...string) h.Node {
		return h.Div(design.Grown(ctx, "specimen-tile"), design.Panel(ctx, widgets.PanelOpts{Body: func(ctx context.Context) h.Node {
			items := []func(context.Context) h.Node{func(ctx context.Context) h.Node {
				return design.Button(ctx, kit.ButtonOpts{Common: kit.Common{ID: id}, Label: kit.Lit(label), Variant: kit.Secondary, OnClick: func() { open.Set(!open.Peek()) }})
			}}
			for _, line := range lines {
				items = append(items, func(context.Context) h.Node { return h.P(h.T(line)) })
			}
			return widgets.Stack(ctx, widgets.StackOpts{Items: items})
		}}))
	}
	return h.IfElse(open.Get, func(ctx context.Context) h.Node {
		return tile(ctx, "grown-close", "Back to the wall", "Groceries", "You spent $612 in December.", "That is $88 less than in November.", "Most of it went to two shops.")
	}, func(ctx context.Context) h.Node {
		return design.Beside(ctx, func(context.Context) h.Node { return h.P(h.T("The other tiles of the wall")) }, func(ctx context.Context) h.Node {
			return tile(ctx, "grown-open", "Open this tile", "Groceries")
		})
	})
}
