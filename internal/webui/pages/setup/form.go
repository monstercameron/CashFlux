// SPDX-License-Identifier: MIT

package setup

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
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
	// saveLabel and saved replace the words of the step on the button and in the message.
	saveLabel, saved kit.Text
}

// ask draws the form. Beside the button that saves is the way on without it: "Skip" while the step
// has nothing yet, and "Cancel" for one more, which leads back to what was added.
func ask[T any](ctx context.Context, g *guide, a asked[T]) h.Node {
	copy := "web.setup." + string(a.step)
	if a.saveLabel.Zero() {
		a.saveLabel, a.saved = kit.Msg(copy+".save"), kit.Msg(copy+".saved")
	}
	return design.Editor(ctx, design.EditorOpts[T]{
		Initial: a.initial, Fields: a.fields, SaveLabel: a.saveLabel, Saved: a.saved,
		Save: a.save,
		Close: func() {
			g.saved.Update(func(n int) int { return n + 1 })
			if g.adding(rx.Untracked()) {
				g.rc.SetQuery(design.OpenKey, "")
			}
		},
		GiveUp: func() {
			if g.oneMore(rx.Untracked(), a.step) {
				g.rc.SetQuery(design.OpenKey, "")
				return
			}
			g.skip(a.step)
		},
		GiveUpLabel: kit.Fn(func(t *rx.Track) string {
			page, _ := g.data.Get(t)
			switch {
			case g.oneMore(t, a.step):
				return i18n.T(ctx, "web.setup.cancel")
			case a.step == setup.People && len(page.People) > 0:
				return i18n.T(ctx, "web.setup.people.alone")
			}
			return i18n.T(ctx, "web.setup.skip")
		}),
	})
}

// oneMore reports that the form is for another one, with something to go back to.
func (g *guide) oneMore(t *rx.Track, step setup.Step) bool {
	page, _ := g.data.Get(t)
	return g.adding(t) && stateOf(page, step).Done
}

// skip leaves a step for later. Nothing of what stands in its form is saved.
func (g *guide) skip(step setup.Step) {
	to := after(g.data.Peek(), step)
	g.change.Run(design.RunOpts{
		Do:   func(ctx context.Context) (kernel.Receipt, error) { return g.area.Skip(ctx, step) },
		Then: func(kernel.Receipt) { g.rc.Navigate(to) },
	})
}
