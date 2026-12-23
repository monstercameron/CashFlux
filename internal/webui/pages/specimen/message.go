// SPDX-License-Identifier: MIT

package specimen

import (
	"context"
	"fmt"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// messagePart shows a message with Undo, and what may open while it is there: a drawer whose last lines
// are buttons, and a question over the drawer.
func messagePart(ctx context.Context, _ *router.Context) h.Node {
	drawer, asks := rx.New(""), rx.New(false)
	says := func(stays time.Duration) func() {
		return func() {
			design.Use(ctx).Toasts.Show(widgets.Toast{
				ID: "saved", Tone: widgets.ToneSuccess, Text: kit.Lit("Saved the electricity bill for December."),
				ActionLabel: kit.Lit("Undo"), Duration: stays,
			})
		}
	}
	button := func(id, label string, variant kit.Variant, does func()) func(context.Context) h.Node {
		return func(ctx context.Context) h.Node {
			return design.Button(ctx, kit.ButtonOpts{Common: kit.Common{ID: id}, Label: kit.Lit(label), Variant: variant, OnClick: does})
		}
	}
	record := func(ctx context.Context, _ string, close func()) h.Node {
		var lines []func(context.Context) h.Node
		for i := range 9 {
			lines = append(lines, func(ctx context.Context) h.Node {
				return kit.TextField(ctx, kit.TextFieldOpts{Common: kit.Common{ID: fmt.Sprintf("line-%d", i)}, Label: kit.Lit(fmt.Sprintf("Line %d", i+1)), Value: rx.New("")})
			})
		}
		return widgets.Stack(ctx, widgets.StackOpts{Items: append(lines,
			button("record-save", "Save", kit.Primary, says(-1)),
			button("record-delete", "Delete", kit.Danger, func() { asks.Set(true) }),
			button("record-close", "Close", kit.Secondary, close))})
	}
	return show(ctx,
		widgets.Stack(ctx, widgets.StackOpts{Items: []func(context.Context) h.Node{
			button("say", "Say something that stays", kit.Primary, says(-1)),
			button("say-short", "Say something for 8 seconds", kit.Secondary, says(8*time.Second)),
			button("open", "Open a drawer", kit.Secondary, func() { drawer.Set("bill") }),
		}}),
		design.Drawer(ctx, design.DrawerOpts{
			Key: drawer.Get, Close: func() { drawer.Set("") },
			Title: func(string) kit.Text { return kit.Lit("Electricity bill") }, Body: record,
		}),
		design.ConfirmName(ctx, design.ConfirmNameOpts{
			Open: asks, Title: kit.Lit("Delete the electricity bill?"), Text: kit.Lit("Its payments stay in your transactions."),
			Name: rx.Const("Electricity"), Button: kit.Lit("Delete"), Do: func() { asks.Set(false) },
		}))
}
