// SPDX-License-Identifier: MIT

package setup

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/validate"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/setup"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// asked is a step's form.
type asked[T any] struct {
	step    setup.Step
	initial T
	fields  func(*validate.TypedForm[T]) []widgets.FormField[T]
	save    func(context.Context, T) (kernel.Receipt, error)
	// next is where a saved form leads. Empty stays on the step, which then shows what was added.
	next string
}

// ask draws the form. Giving it up leads back to what was added, or out of the setup when there is
// nothing yet; "Skip" is the way to the next question.
func ask[T any](ctx context.Context, g *guide, a asked[T]) h.Node {
	copy, saved := "web.setup."+string(a.step), false
	return design.Editor(ctx, design.EditorOpts[T]{
		Initial: a.initial, Fields: a.fields, SaveLabel: kit.Msg(copy + ".save"), Saved: kit.Msg(copy + ".saved"),
		Save: func(ctx context.Context, draft T) (kernel.Receipt, error) {
			receipt, err := a.save(ctx, draft)
			saved = err == nil
			return receipt, err
		},
		Close: func() {
			if saved {
				g.saved.Update(func(n int) int { return n + 1 })
			}
			switch {
			case saved && a.next != "":
				g.rc.Navigate(a.next)
			case g.adding(rx.Untracked()):
				g.rc.SetQuery(design.OpenKey, "")
			case !saved:
				g.rc.Navigate(home)
			}
		},
	})
}

// skip leaves a step for later. Nothing of what stands in its form is saved.
func (g *guide) skip(step setup.Step) func() {
	return func() {
		to := after(g.data.Peek(), step)
		g.change.Run(design.RunOpts{
			Do:   func(ctx context.Context) (kernel.Receipt, error) { return g.area.Skip(ctx, step) },
			Then: func(kernel.Receipt) { g.rc.Navigate(to) },
		})
	}
}
