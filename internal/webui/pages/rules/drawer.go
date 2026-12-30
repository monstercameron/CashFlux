// SPDX-License-Identifier: MIT

package rules

import (
	"context"
	"errors"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/h"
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
	// edits says that this person may change the rules.
	edits bool
	// err says why there is nothing to show.
	err error
}

func (p *page) record(ctx context.Context, want asked) (record, error) {
	at := want.panel
	out := record{panel: at}
	switch {
	case !at.open(), at.id == pastID && !at.names:
	case at.names && at.adds():
		if existing, ok, err := p.existingName(ctx, at.seed.Text); err != nil {
			out.err = err
		} else if ok {
			out.name = existing
		} else {
			out.name, out.err = p.area.Name(ctx, "")
			out.name.Draft.Raw = at.seed.Text
		}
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

// existingName loads the saved merchant name matching raw statement text, if any.
func (p *page) existingName(ctx context.Context, raw string) (rules.NameDetails, bool, error) {
	want := strings.ToLower(strings.TrimSpace(raw))
	if want == "" {
		return rules.NameDetails{}, false, nil
	}
	found, err := p.area.Names(ctx, raw)
	if err != nil {
		return rules.NameDetails{}, false, err
	}
	for _, row := range found.Names {
		if strings.ToLower(strings.TrimSpace(row.Raw)) == want {
			details, err := p.area.Name(ctx, row.ID)
			return details, err == nil, err
		}
	}
	return rules.NameDetails{}, false, nil
}

// follow returns what the drawer shows, as it changes. The drawer slides out after its panel has
// left the address, and keeps what it showed until then.
func (p *page) follow(ctx context.Context) rx.Getter[record] {
	at := p.opened.Peek().panel
	return p.opened.Follow(ctx, func(r record) bool { return r.panel == at && r.err == nil })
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
			past := cur.id == pastID && !cur.names // nothing is loaded for it
			opened := p.opened.Follow(ctx, func(r record) bool { return !past && r.panel.key() == key })
			now := func(t *rx.Track) record {
				out := record{panel: cur}
				if !past {
					out = opened(t)
				}
				page, _ := p.data.Get(t)
				out.edits = page.CanEdit
				return out
			}
			return design.Anew(ctx, now, alike, p.shown)
		},
	})
}

// alike reports two answers for which a drawer that is open is not drawn again: what is read keeps up by itself.
func alike(a, b record) bool {
	at := a.panel
	forms := at.names || at.adds() || at.verb == editVerb
	return design.StillThere(a.err, b.err) && a.edits == b.edits && (!forms || design.Same(a, b))
}

func (p *page) shown(ctx context.Context, open record) h.Node {
	at := open.panel
	switch {
	case errors.Is(open.err, kernel.ErrNotFound):
		return design.Gone(ctx, p.close)
	case open.err != nil:
		return design.LoadFailed(ctx, open.err, p.opened.Reload)
	case (at.changes() || at.id == pastID && !at.names) && !open.edits:
		return design.EmptyState(ctx, widgets.EmptyOpts{Compact: true, HeadingLevel: 3, Title: design.WhyViewOnly(ctx)})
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
		return kit.Fn(func(t *rx.Track) string {
			if loaded, ok := p.opened.Get(t); ok && loaded.panel == at && loaded.name.Draft.ID != "" {
				return say(ctx, "names.edit")
			}
			return say(ctx, "names.add")
		})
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
			return say(ctx, "past.title", design.Named("rule", name))
		}
		return name
	})
}
