// SPDX-License-Identifier: MIT

package specimen

import (
	"context"
	"fmt"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// sharesPart has parts without room for a name, a long name, and what is left over.
func sharesPart(ctx context.Context, _ *router.Context) h.Node {
	more := rx.New(false)
	parts := func(t *rx.Track) []design.SharePart {
		of := func(id, name string, count int) design.SharePart {
			return design.SharePart{ID: id, Name: name, Count: count, Value: fmt.Sprintf("%d transactions", count)}
		}
		open := of("open", "Nothing files these", 118)
		if more.Get(t) {
			open = of("open", "Nothing files these", 34)
		}
		open.Rest, open.Tone = true, design.Watch
		return []design.SharePart{of("market", "Groceries from every market around the corner", 212), of("coffee", "Coffee", 64), of("fuel", "Fuel", 41), of("others", "9 other rules", 22), open}
	}
	return onPage(ctx, func(ctx context.Context) h.Node {
		return widgets.Stack(ctx, widgets.StackOpts{Items: []func(context.Context) h.Node{
			func(ctx context.Context) h.Node {
				return design.Showpiece(ctx, design.ShowpieceOpts{
					ID: "shares", Title: kit.Lit("Groceries file most transactions"), Choose: func(string) {}, ChooseLabel: kit.Lit("Open the rule"),
					CanChoose: func(id string) bool { return id != "others" }, Picture: design.SharesPicture(parts),
				})
			},
			func(ctx context.Context) h.Node {
				return design.Button(ctx, kit.ButtonOpts{Common: kit.Common{ID: "change"}, Label: kit.Lit("File more of them, or go back"), Variant: kit.Secondary, OnClick: func() { more.Set(!more.Peek()) }})
			},
		}})
	})
}
