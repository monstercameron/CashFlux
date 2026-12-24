// SPDX-License-Identifier: MIT

package setup

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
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
	form int  // which form it is, counted in guide.saved
	own  bool // whether something of the person's own goes with the sample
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
		return shape{kind: sample, own: loses(page.Own)}
	case !asking(page):
		return shape{kind: viewer}
	case step == "":
		return shape{kind: overview}
	case g.adding(t) && step != setup.Categories || !stateOf(page, step).Done:
		return shape{step: step, kind: question, form: g.saved.Get(t)}
	}
	return shape{step: step, kind: answered}
}

// adding reports that somebody asked for the form of one more.
func (g *guide) adding(t *rx.Track) bool {
	return g.rc.Query(t, design.OpenKey) == design.OpenNew
}

func (g *guide) body(ctx context.Context, _ rx.Getter[setup.Page]) h.Node {
	return column(ctx, func(context.Context) h.Node {
		return h.Key(g.shape, func(ctx context.Context, s shape) h.Node {
			switch s.kind {
			case sample:
				return g.sample(ctx, s.own)
			case viewer:
				return design.EmptyState(ctx, widgets.EmptyOpts{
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
	case setup.Accounts:
		return g.accountForm(ctx)
	case setup.Categories:
		return g.categoryForm(ctx)
	case setup.People:
		return g.personForm(ctx)
	}
	return g.regularForm(ctx, step)
}

// added shows what a step has brought so far, and the way on, which says what is asked next.
func (g *guide) added(ctx context.Context, step setup.Step) h.Node {
	to, label := home, "web.setup.home"
	if next := following(g.data.Peek(), step); next != "" {
		to, label = address(next), "web.setup.next."+string(next)
	}
	ways := func(ctx context.Context) h.Node {
		return buttons(ctx, widgets.Action{ID: "next", Label: kit.Msg(label), OnClick: func() { g.rc.Navigate(to) }},
			widgets.Action{ID: "more", Label: kit.Msg("web.setup." + string(step) + ".more"), Variant: kit.Outline, OnClick: func() { g.more(step) }})
	}
	if step == setup.Categories { // they have a page of their own, and there can be a hundred
		return ways(ctx)
	}
	return widgets.Stack(ctx, widgets.StackOpts{Items: []func(context.Context) h.Node{
		func(ctx context.Context) h.Node { return g.list(ctx, step) }, ways,
	}})
}

// moreHere does what the button for another one does, where there is one.
func (g *guide) moreHere() {
	if s := g.shape(rx.Untracked()); s.kind == answered {
		g.more(s.step)
	}
}

// more opens the form for another one. That for a category is on the page of the categories.
func (g *guide) more(step setup.Step) {
	if step == setup.Categories {
		g.rc.Navigate(categoriesPage + "?" + design.OpenKey + "=" + design.OpenNew)
		return
	}
	g.rc.Navigate(address(step) + "&" + design.OpenKey + "=" + design.OpenNew)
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
			return design.Button(ctx, kit.ButtonOpts{Common: kit.Common{ID: a.ID, Disabled: a.Disabled}, Label: a.Label, Variant: a.Variant, Href: a.Href, OnClick: a.OnClick})
		})
	}
	return widgets.Stack(ctx, widgets.StackOpts{Row: true, FillNarrow: true, Gap: widgets.GapSM, Items: items})
}

// sample asks to leave the sample household first. An account added to it would go away with it.
// Whoever has something of their own in there can save it before.
func (g *guide) sample(ctx context.Context, own bool) h.Node {
	onlyNow := false
	actions := []widgets.Action{{ID: "own", Label: kit.Msg("web.setup.sample.own"), Disabled: g.change.IsBusy, OnClick: func() {
		// What the person has read, and not what is there when the command runs.
		mark := g.data.Peek().Own.Mark
		g.change.Run(design.RunOpts{
			Do: func(ctx context.Context) (kernel.Receipt, error) { return g.area.StartOwn(ctx, mark) },
			Done: kit.Fn(func(*rx.Track) string {
				if onlyNow {
					return i18n.T(ctx, "web.setup.sample.gone.onlyNow")
				}
				return i18n.T(ctx, "web.setup.sample.gone")
			}),
			Then: func(receipt kernel.Receipt) {
				onlyNow = receipt.OnlyNow
				g.rc.Navigate(address(setup.Accounts))
			},
		})
	}}}
	if own {
		actions = append(actions, widgets.Action{ID: "backup", Label: kit.Msg("web.setup.sample.backup"), Variant: kit.Outline, Href: backup})
	}
	return buttons(ctx, append(actions, widgets.Action{ID: "stay", Label: kit.Msg("web.setup.sample.stay"), Variant: kit.Outline, Href: home})...)
}

// loses reports that something of the person's own goes with the sample, or may go.
func loses(own setup.Own) bool { return own.Unknown || own.Added > 0 || own.Changed > 0 }

// whatGoes says what goes away with the sample, with a number only when that is all there is.
func whatGoes(own setup.Own) []design.Sentence {
	if !loses(own) {
		return []design.Sentence{design.Say("web.setup.sample.text"), design.Say("web.setup.sample.undo")}
	}
	said := say("web.setup.sample.text.own")
	if !own.Unknown && own.Added > 0 {
		said = append(said, design.SayCount("web.setup.sample.added", own.Added))
	}
	if !own.Unknown && own.Changed > 0 {
		said = append(said, design.SayCount("web.setup.sample.changed", own.Changed))
	}
	return append(said, design.Say("web.setup.sample.undo"))
}
