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

// dockPart is a long page that keeps what is left and its one button in sight on a phone.
func dockPart(ctx context.Context, _ *router.Context) h.Node {
	values := make([]*rx.Signal[string], 18)
	for i := range values {
		values[i] = rx.New("")
	}
	left := func(t *rx.Track) int {
		n := len(values)
		for _, value := range values {
			if value.Get(t) != "" {
				n--
			}
		}
		return n
	}
	return design.Page(ctx, design.PageOpts{
		Title: kit.Msg("web.specimen.title"),
		Dock: &design.DockOpts{
			Words: func(t *rx.Track) []design.Sentence {
				return []design.Sentence{design.Written(design.Figure("", fmt.Sprintf("$%d", 100*left(t)), design.Plain), design.Word("", " left to share out"))}
			},
			Main: widgets.Action{ID: "share", Label: kit.Lit("Share out $5,000"), OnClick: func() {
				design.Use(ctx).Toasts.Show(widgets.Toast{Tone: widgets.ToneSuccess, Text: kit.Lit("Shared out $5,000."), ActionLabel: kit.Lit("Undo"), Duration: -1})
			}},
		},
		Body: func(ctx context.Context) h.Node {
			var places []func(context.Context) h.Node
			for i, value := range values {
				places = append(places, func(ctx context.Context) h.Node {
					return kit.TextField(ctx, kit.TextFieldOpts{Common: kit.Common{ID: fmt.Sprintf("place-%d", i)}, Label: kit.Lit(fmt.Sprintf("Place %d", i+1)), Value: value})
				})
			}
			return widgets.Stack(ctx, widgets.StackOpts{Items: places})
		},
	})
}
