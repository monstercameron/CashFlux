// SPDX-License-Identifier: MIT

package specimen

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// heldPart has a part too small to see, a name too long for its place, and a loan that can be paid.
func heldPart(ctx context.Context, _ *router.Context) h.Node {
	paid := rx.New(false)
	of := func(id, name string, dollars float64) design.HeldPart {
		return design.HeldPart{ID: id, Name: name, Amount: dollarsOf(dollars)}
	}
	owned := design.HeldSide{Says: "You own $381,850.80", Parts: []design.HeldPart{
		of("condo", "Condo (2 bed / 1 bath)", 304000), of("savings", "Joint Savings at the bank around the corner", 77850), of("purse", "Purse", 0.8),
	}}
	owed := func(t *rx.Track) design.HeldSide {
		side := design.HeldSide{Says: "You owe $165,737.35", Parts: []design.HeldPart{of("mortgage", "Mortgage", 153720), of("card", "Rewards Credit Card", 12017.35)}}
		if paid.Get(t) {
			side.Says, side.Parts = "You owe $12,017.35", side.Parts[1:]
		}
		return side
	}
	return onPage(ctx, func(ctx context.Context) h.Node {
		return widgets.Stack(ctx, widgets.StackOpts{Items: []func(context.Context) h.Node{
			func(ctx context.Context) h.Node {
				return design.Showpiece(ctx, design.ShowpieceOpts{
					ID: "held", Title: kit.Lit("The condo is most of what you own"), Choose: func(string) {}, ChooseLabel: kit.Lit("Open the account"),
					Picture: design.HeldPicture(design.HeldOpts{Owned: rx.Const(owned), Owed: owed}),
				})
			},
			func(ctx context.Context) h.Node {
				return design.Button(ctx, kit.ButtonOpts{Common: kit.Common{ID: "change"}, Label: kit.Lit("Pay the mortgage, or take it back"), Variant: kit.Secondary, OnClick: func() { paid.Set(!paid.Peek()) }})
			},
		}})
	})
}
