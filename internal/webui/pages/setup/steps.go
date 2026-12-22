// SPDX-License-Identifier: MIT

package setup

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/setup"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// shape is what the body is made of. The body is drawn anew only when it changes, so that a form
// keeps what was typed while something else in the household changes.
type shape struct {
	step setup.Step
	kind shapeKind
	form int // which form it is, counted in guide.saved
}

type shapeKind string

const (
	sample   shapeKind = "sample"
	viewer   shapeKind = "viewer"
	question shapeKind = "question" // the form of a step
	answered shapeKind = "answered" // what was added in a step
	overview shapeKind = "overview"
)

func (g *guide) shape(t *rx.Track) shape {
	page, _ := g.data.Get(t)
	step := g.step(t)
	switch {
	case page.Sample && page.CanEdit:
		return shape{kind: sample}
	case !asking(page):
		return shape{kind: viewer}
	case step == "":
		return shape{kind: overview}
	case g.adding(t) || unanswered(page, step):
		return shape{step, question, g.saved.Get(t)}
	}
	return shape{step: step, kind: answered}
}

// adding reports that somebody asked for the form of one more.
func (g *guide) adding(t *rx.Track) bool {
	return g.step(t) != setup.Currency && g.rc.Query(t, design.OpenKey) == design.OpenNew
}

// unanswered reports that a step shows its form by itself. The currency can be chosen again for as
// long as nothing is counted in it.
func unanswered(page setup.Page, step setup.Step) bool {
	if step == setup.Currency {
		return !page.CurrencyFixed
	}
	return !stateOf(page, step).Done
}

func (g *guide) body(ctx context.Context, _ rx.Getter[setup.Page]) h.Node {
	return column(ctx, func(context.Context) h.Node {
		return h.Key(g.shape, func(ctx context.Context, s shape) h.Node {
			switch s.kind {
			case sample:
				return g.sample(ctx)
			case viewer:
				return widgets.EmptyState(ctx, widgets.EmptyOpts{
					Title: kit.Msg("web.setup.viewer.title"), Text: kit.Msg("web.setup.viewer.text"), HeadingLevel: 2,
					Actions: []widgets.Action{{ID: "home", Label: kit.Msg("web.setup.home"), Href: home}},
				})
			case overview:
				return g.overview(ctx)
			case question:
				return g.form(ctx, s.step)
			}
			return g.added(ctx, s.step)
		})
	})
}

// column keeps the page as wide as a form: there is one question, however wide the window is.
func column(ctx context.Context, body func(context.Context) h.Node) h.Node {
	return widgets.Container(ctx, widgets.ContainerOpts{
		Fit: widgets.FitReading, Gutter: widgets.GutterNone, ColumnAlign: new(widgets.AlignStart), Body: body,
	})
}

func (g *guide) form(ctx context.Context, step setup.Step) h.Node {
	switch step {
	case setup.Currency:
		return g.currencyForm(ctx)
	case setup.Accounts:
		return g.accountForm(ctx)
	case setup.People:
		return g.personForm(ctx)
	}
	return g.regularForm(ctx, step)
}

// added shows what a step has brought so far, and the way on.
func (g *guide) added(ctx context.Context, step setup.Step) h.Node {
	to := after(g.data.Peek(), step)
	next := widgets.Action{ID: "next", Label: kit.Msg("web.setup.next"), OnClick: func() { g.rc.Navigate(to) }}
	if to == home {
		next.Label = kit.Msg("web.setup.home")
	}
	if step == setup.Currency {
		return buttons(ctx, next, widgets.Action{
			ID: "change", Label: kit.Msg("web.setup.currency.change"), Variant: kit.Outline,
			OnClick: func() { g.rc.Navigate("/settings?view=currencies") },
		})
	}
	more := widgets.Action{
		ID: "more", Label: kit.Msg("web.setup." + string(step) + ".more"), Variant: kit.Outline,
		OnClick: func() { g.rc.Navigate(address(step) + "&" + design.OpenKey + "=" + design.OpenNew) },
	}
	return widgets.Stack(ctx, widgets.StackOpts{Items: []func(context.Context) h.Node{
		func(ctx context.Context) h.Node { return g.list(ctx, step) },
		func(ctx context.Context) h.Node { return buttons(ctx, next, more) },
	}})
}

func (g *guide) list(ctx context.Context, step setup.Step) h.Node {
	switch step {
	case setup.Accounts:
		return g.accountList(ctx)
	case setup.People:
		return g.peopleList(ctx)
	}
	return g.regularList(ctx, step)
}

// buttons puts actions side by side, and one under another on a phone.
func buttons(ctx context.Context, actions ...widgets.Action) h.Node {
	var items []func(context.Context) h.Node
	for _, a := range actions {
		items = append(items, func(ctx context.Context) h.Node {
			return kit.Button(ctx, kit.ButtonOpts{Common: kit.Common{ID: a.ID}, Label: a.Label, Variant: a.Variant, OnClick: a.OnClick})
		})
	}
	return widgets.Stack(ctx, widgets.StackOpts{Row: true, FillNarrow: true, Gap: widgets.GapSM, Items: items})
}

// sample asks to leave the sample household first. An account added to it would go away with it.
func (g *guide) sample(ctx context.Context) h.Node {
	start := widgets.Action{ID: "own", Label: kit.Msg("web.setup.sample.own"), Disabled: g.change.IsBusy, OnClick: func() {
		g.change.Run(design.RunOpts{
			Do: g.area.StartOwn, Done: kit.Msg("web.setup.sample.gone"),
			Then: func(kernel.Receipt) { g.rc.Navigate(address(setup.Currency)) },
		})
	}}
	return widgets.EmptyState(ctx, widgets.EmptyOpts{
		Title: kit.Msg("web.setup.sample.title"), Text: kit.Msg("web.setup.sample.text"), HeadingLevel: 2,
		Actions: []widgets.Action{start, {ID: "stay", Label: kit.Msg("web.setup.sample.stay"), Variant: kit.Outline, Href: home}},
	})
}
