// SPDX-License-Identifier: MIT

package rules

import (
	"context"
	"errors"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/rules"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// someTransactions is how many transactions of a rule are listed at first, and how many more each
// time.
const someTransactions = 20

// asked is what a drawer needs to load.
type asked struct {
	panel panel
	limit int
}

// record is what the open drawer shows, with the panel it was loaded for. A panel fills in only what
// it needs.
type record struct {
	panel   panel
	details rules.Details
	form    rules.Form
	name    rules.NameDetails
	// order is every rule, whatever the page is filtered by.
	order []rules.Row
	// err says why there is nothing to show.
	err error
}

func (p *page) record(ctx context.Context, want asked) (record, error) {
	at := want.panel
	out := record{panel: at}
	switch {
	case !at.open(), at.id == pastID && !at.names:
	case at.names && at.adds():
		out.name, out.err = p.area.Name(ctx, "")
		out.name.Draft.Raw = at.seed.Text
	case at.names:
		out.name, out.err = p.area.Name(ctx, at.id)
	case at.adds():
		out.form, out.err = p.area.Form(ctx, at.seed)
	case at.verb == editVerb:
		out.form, out.err = p.area.Form(ctx, rules.Seed{RuleID: at.id})
	case at.id == orderID:
		var all rules.Page
		all, out.err = p.area.Page(ctx, rules.View{})
		out.order = all.Rules
	default:
		out.details, out.err = p.area.Rule(ctx, at.id, want.limit)
	}
	return out, nil
}

// follow returns what the drawer shows, as it changes. The drawer slides out after its panel has
// left the address, and keeps what it showed until then.
func (p *page) follow(ctx context.Context) rx.Getter[record] {
	last := rx.NewEqual(p.opened.Peek(), nil)
	at := last.Peek().panel
	rx.WatchSync(ctx, func(t *rx.Track) {
		if now, _ := p.opened.Get(t); now.panel == at && now.err == nil {
			last.Set(now)
		}
	})
	return last.Get
}

// drawer shows a rule, a form or a list. When one follows another, the first stays until the second
// has loaded.
func (p *page) drawer(ctx context.Context) h.Node {
	at := panelAt(p.rc)
	return design.Drawer(ctx, design.DrawerOpts{
		Key: func(t *rx.Track) string {
			cur := at(t)
			if !cur.open() {
				return ""
			}
			if cur.id == pastID && !cur.names {
				return cur.key()
			}
			loaded, _ := p.opened.Get(t)
			return loaded.panel.key()
		},
		Ready: p.data.Ready,
		Close: p.close,
		Title: func(key string) kit.Text { return p.drawerTitle(ctx, panelOf(key)) },
		Body: func(ctx context.Context, key string, _ func()) h.Node {
			cur := panelOf(key)
			if cur.id == pastID && !cur.names {
				if !p.data.Peek().CanEdit {
					return design.EmptyState(ctx, widgets.EmptyOpts{Compact: true, HeadingLevel: 3, Title: design.WhyViewOnly(ctx)})
				}
				return p.goingBack(ctx, "")
			}
			loaded := p.opened.Peek()
			switch {
			case errors.Is(loaded.err, kernel.ErrNotFound):
				return design.Gone(ctx, p.close)
			case loaded.err != nil:
				return p.failed(ctx, loaded.err, p.opened.Reload)
			case cur.changes() && !p.data.Peek().CanEdit:
				return design.EmptyState(ctx, widgets.EmptyOpts{Compact: true, HeadingLevel: 3, Title: design.WhyViewOnly(ctx)})
			}
			return p.shown(ctx, loaded)
		},
	})
}

func (p *page) shown(ctx context.Context, open record) h.Node {
	at := open.panel
	switch {
	case at.names:
		return p.naming(ctx, open.name)
	case at.adds():
		return p.adding(ctx, open.form)
	case at.verb == editVerb:
		return p.editing(ctx, open.form)
	case at.verb == applyVerb:
		return p.goingBack(ctx, at.id)
	case at.id == pastID:
		return p.goingBack(ctx, "")
	case at.id == orderID:
		return p.ordering(ctx)
	}
	return p.rule(ctx)
}

func (p *page) drawerTitle(ctx context.Context, at panel) kit.Text {
	switch {
	case at.names && at.adds():
		return kit.Msg("web.rules.names.add")
	case at.names:
		return kit.Msg("web.rules.names.edit")
	case at.adds():
		return kit.Msg("web.rules.form.add")
	case at.verb == editVerb:
		return kit.Msg("web.rules.form.edit")
	case at.id == orderID:
		return kit.Msg("web.rules.order.title")
	case at.id == pastID:
		return kit.Msg("web.rules.past.all")
	}
	return kit.Fn(func(t *rx.Track) string {
		loaded, _ := p.opened.Get(t)
		if loaded.panel != at || loaded.details.ID == "" {
			return say(ctx, "title")
		}
		name := title(ctx, loaded.details.Row)
		if at.verb == applyVerb {
			return say(ctx, "past.title", i18n.Str("rule", name))
		}
		return name
	})
}

func (p *page) failed(ctx context.Context, err error, retry func()) h.Node {
	o := widgets.AlertOpts{Tone: widgets.ToneDanger, Live: true, Title: kit.Msg("web.load.failed"), Text: kit.Lit(design.Use(ctx).Problem(err))}
	if retry != nil {
		o.Actions = []widgets.Action{{ID: "retry", Label: kit.Msg("web.load.retry"), Variant: kit.Secondary, OnClick: retry}}
	}
	return design.Notice(ctx, o)
}
