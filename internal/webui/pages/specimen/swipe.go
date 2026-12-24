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

// swipePart asks one question after the other. A finger answers with a swipe, everybody else with the
// two buttons, which do the same.
func swipePart(ctx context.Context, _ *router.Context) h.Node {
	pairs := []string{"Two payments of $42.10 to the same shop on December 3", "Two payments of $18.00 for parking on December 9", "Two payments of $96.40 for fuel on December 14"}
	at, said := rx.New(0), rx.New("Nothing decided yet.")
	decide := func(word string) func() {
		return func() {
			said.Set(word)
			at.Set((at.Peek() + 1) % len(pairs))
		}
	}
	same, both := decide("The last one was the same payment."), decide("The last ones were two payments.")
	button := func(id, label string, does func()) func(context.Context) h.Node {
		return func(ctx context.Context) h.Node {
			return design.Button(ctx, kit.ButtonOpts{Common: kit.Common{ID: id}, Label: kit.Lit(label), Variant: kit.Secondary, OnClick: does})
		}
	}
	return show(ctx, widgets.Stack(ctx, widgets.StackOpts{Items: []func(context.Context) h.Node{
		func(ctx context.Context) h.Node {
			return design.Swipe(ctx, design.SwipeOpts{
				Left:  &design.SwipeSide{Word: kit.Lit("Two payments"), Do: both},
				Right: &design.SwipeSide{Word: kit.Lit("The same one"), Do: same},
				Hint:  kit.Lit("Swipe right for the same payment, left for two payments."),
				Body: func(ctx context.Context) h.Node {
					return design.Panel(ctx, widgets.PanelOpts{Body: func(context.Context) h.Node {
						return h.P(h.Text(func(t *rx.Track) string { return pairs[at.Get(t)] }))
					}})
				},
			})
		},
		func(ctx context.Context) h.Node {
			return widgets.Stack(ctx, widgets.StackOpts{Row: true, Wrap: true, Items: []func(context.Context) h.Node{button("both", "Two payments", both), button("same", "The same one", same)}})
		},
		func(context.Context) h.Node { return h.P(h.Role("status"), h.Text(said.Get)) },
	}}))
}
