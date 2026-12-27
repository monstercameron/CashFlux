// SPDX-License-Identifier: MIT

// Package rules is the page that keeps the rules that file transactions, and the names merchants are
// shown under. page.go holds the page, look.go what its address asks for, answer.go what it says
// first, list.go the rules, words.go how a rule reads, names.go the merchants, drawer.go what opens
// beside them, and the copy files the wording.
package rules

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel/rules"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// page is the page while it is open.
type page struct {
	area  rules.API
	rc    *router.Context
	look  rx.Getter[look]
	data  *design.Data[sheet]
	names *design.Data[rules.Names]
	// limit is how many transactions of the open rule are listed.
	limit  *rx.Signal[int]
	opened *design.Data[record]
	do     *design.Command
	// pointed is the rule that is pointed at, in the picture or in the list.
	pointed *rx.Signal[string]
}

// sheet is what the kernel returned, with what it was asked for. While another view loads, the page
// keeps showing the one before.
type sheet struct {
	look look
	rules.Page
}

// Page returns the page on the rules area.
func Page(area rules.API) router.PageFunc {
	return func(ctx context.Context, rc *router.Context) h.Node {
		p := &page{area: area, rc: rc, look: rx.NewMemo(ctx, lookAt(rc)).Get, do: design.NewCommand(ctx), limit: rx.New(someTransactions), pointed: rx.New("")}
		p.load(ctx)
		return h.Fragment(
			design.Page(ctx, design.PageOpts{
				Keys: map[string]func(){design.KeyAdd: func() {
					if p.data.Peek().CanEdit && !panelAt(rc)(rx.Untracked()).open() {
						p.open(panel{verb: openVerb, id: design.OpenNew})
					}
				}},
				Title:    kit.Msg("web.rules.title"),
				Main:     &widgets.Action{ID: "add", Label: kit.Msg("web.rules.add"), Href: panel{verb: openVerb, id: design.OpenNew}.href()},
				MainWhen: p.canAdd,
				MoreFn:   p.more,
				ViewOnly: func(t *rx.Track) bool { s, ok := p.data.Get(t); return ok && !s.CanEdit },
				Opening:  func(t *rx.Track) *design.Opening { return p.opening(ctx, t) },
				Tabs:     p.views(ctx),
			}),
			p.drawer(ctx),
		)
	}
}

// load reads what the page shows. The names wait until somebody looks at them.
func (p *page) load(ctx context.Context) {
	p.data = design.ReadBy(ctx, func(t *rx.Track) look {
		if asked := p.look(t); !asked.names {
			return asked
		}
		return look{}
	}, func(ctx context.Context, asked look) (sheet, error) {
		out, err := p.area.Page(ctx, asked.View)
		return sheet{asked, out}, err
	})
	p.names = design.ReadBy(ctx, func(t *rx.Track) look {
		if asked := p.look(t); asked.names {
			return asked
		}
		return look{}
	}, func(ctx context.Context, asked look) (rules.Names, error) {
		if !asked.names {
			return rules.Names{}, nil
		}
		return p.area.Names(ctx, asked.Search)
	})
	at := panelAt(p.rc)
	p.opened = design.ReadBy(ctx, func(t *rx.Track) asked {
		cur := at(t)
		if cur.id == pastID && !cur.names {
			return asked{}
		}
		return asked{cur, p.limit.Get(t)}
	}, p.record)
}

// canAdd reports that the head has a button to add a rule. An empty page has it in its middle, and
// the list of names has one of its own.
func (p *page) canAdd(t *rx.Track) bool {
	s, _ := p.data.Get(t)
	return s.CanEdit && s.Count > 0 && !p.look(t).names
}

// more are the things people do here a few times a year.
func (p *page) more(t *rx.Track) []widgets.MenuEntry {
	s, ok := p.data.Get(t)
	if !ok {
		return nil
	}
	var out []widgets.MenuEntry
	entry := func(when bool, id string, do func()) {
		if when {
			out = append(out, widgets.MenuEntry{ID: id, Label: kit.Msg("web.rules.more." + id), OnSelect: do})
		}
	}
	drawer := func(id string) func() { return func() { p.open(panel{verb: openVerb, id: id}) } }
	goTo := func(href string) func() { return func() { p.rc.Navigate(href) } }
	listed := s.CanEdit && !p.look(t).names
	entry(listed && s.Count > 1, orderID, drawer(orderID))
	entry(listed && s.Count > 0, pastID, drawer(pastID))
	entry(s.CanEdit, "assistant", goTo("/assistant?about=rules"))
	entry(true, "studio", goTo("/studio"))
	return out
}

// views are the rules and the names of merchants.
func (p *page) views(ctx context.Context) *widgets.TabsOpts {
	const rulesView = "rules"
	initial := rulesView
	if p.look(rx.Untracked()).names {
		initial = namesView
	}
	chosen := rx.New(initial)
	rx.WatchSync(ctx, func(t *rx.Track) {
		if p.look(t).names {
			chosen.Set(namesView)
			return
		}
		chosen.Set(rulesView)
	})
	return &widgets.TabsOpts{
		Common: kit.Common{ID: "view"}, Label: kit.Msg("web.rules.view"), Value: chosen, PanelInset: widgets.TabPanelInsetNone, Overflow: widgets.TabOverflowWrap,
		OnChange: func(view string) { p.show(view == namesView) },
		Tabs: []widgets.Tab{
			{ID: rulesView, Label: kit.Msg("web.rules.view.rules"), Body: func(ctx context.Context) h.Node {
				return design.Load(ctx, design.LoadOpts[sheet]{Data: p.data, Lines: 8, View: p.evidence})
			}},
			{ID: namesView, Label: kit.Msg("web.rules.view.names"), Body: func(ctx context.Context) h.Node {
				return design.Load(ctx, design.LoadOpts[rules.Names]{Data: p.names, Lines: 8, View: p.merchants})
			}},
		},
	}
}
