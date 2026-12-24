// SPDX-License-Identifier: MIT

package recurring

import (
	"context"
	"errors"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/recurring"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// record is what a drawer needs beyond the page, with the drawer it was loaded for.
type record struct {
	panel   panel
	detail  recurring.Detail
	form    recurring.Form
	choices recurring.Choices
	later   []recurring.LaterDay
	// err says why there is nothing to show.
	err error
}

func (p *page) record(ctx context.Context, at panel) (record, error) {
	out := record{panel: at}
	switch {
	case at.id == "" || at == panel{openVerb, checkID} || at == panel{openVerb, sumID} || at == panel{openVerb, keepID} || at == panel{openVerb, dayID}, at.verb == priceVerb, at.verb == foundVerb:
		return out, nil // the page has it already
	case at == panel{openVerb, helpID}:
		out.later, out.err = p.area.Later(ctx)
		return out, nil
	case at.verb == editVerb:
		out.form, out.err = p.area.Form(ctx, at.id)
	case !at.adds():
		out.detail, out.err = p.area.Item(ctx, at.id)
	}
	if out.err == nil && at.verb != openVerb && at.verb != moveVerb || at.adds() {
		out.choices, out.err = p.area.Choices(ctx)
	}
	return out, nil
}

// drawer shows an item, a form or an explanation. When one follows another, the first stays until
// the second has loaded.
func (p *page) drawer(ctx context.Context) h.Node {
	asked := panelAt(p.rc)
	return design.Drawer(ctx, design.DrawerOpts{
		Key: func(t *rx.Track) string {
			if asked(t) == (panel{}) {
				return ""
			}
			loaded, _ := p.opened.Get(t)
			return loaded.panel.String()
		},
		Ready: p.data.Ready,
		Close: p.close,
		Title: func(string) kit.Text { return p.drawerTitle(ctx) },
		Body: func(ctx context.Context, _ string, _ func()) h.Node {
			loaded := p.opened.Peek()
			switch at := loaded.panel; {
			case errors.Is(loaded.err, kernel.ErrNotFound):
				return design.Gone(ctx, p.close)
			case loaded.err != nil:
				return p.failed(ctx, loaded.err)
			case !p.data.Peek().CanEdit && (at.verb != openVerb || at.adds() || at.id == keepID):
				return p.readOnly(ctx, loaded)
			case at.verb == editVerb || at.adds():
				return p.form(ctx, loaded)
			case at.verb == payVerb:
				return p.payment(ctx, loaded)
			case at.verb == moveVerb:
				return p.moving(ctx, loaded.detail)
			case at == panel{openVerb, checkID}:
				return p.check(ctx)
			case at == panel{openVerb, sumID}:
				return p.sum(ctx)
			case at == panel{openVerb, keepID}:
				return p.keep(ctx)
			case at == panel{openVerb, dayID}:
				return p.day(ctx)
			case at == panel{openVerb, helpID}:
				return p.help(ctx, loaded.later)
			case at.verb == priceVerb:
				return p.price(ctx, at.id)
			case at.verb == foundVerb:
				return p.found(ctx, at.id)
			default:
				return p.subject(ctx, at)
			}
		},
	})
}

// readOnly is what somebody who may not change anything sees at the address of a form.
func (p *page) readOnly(ctx context.Context, loaded record) h.Node {
	switch loaded.panel.verb {
	case payVerb, moveVerb:
		return p.subject(ctx, loaded.panel)
	case priceVerb:
		return p.price(ctx, loaded.panel.id)
	case foundVerb:
		return p.found(ctx, loaded.panel.id)
	}
	return says(ctx, rx.Const([]design.Sentence{design.Say("web.recurring.viewer")}))
}

func (p *page) drawerTitle(ctx context.Context) kit.Text {
	return kit.Fn(func(t *rx.Track) string {
		loaded, _ := p.opened.Get(t)
		rev, _ := p.review.Get(t)
		switch at := loaded.panel; {
		case at.adds():
			return i18n.T(ctx, "web.recurring.form.new")
		case at.verb == editVerb:
			return i18n.T(ctx, "web.recurring.form.edit")
		case at == panel{openVerb, checkID}:
			return i18n.T(ctx, "web.recurring.check.title")
		case at == panel{openVerb, sumID}, at == panel{openVerb, keepID}, at == panel{openVerb, helpID}:
			return i18n.T(ctx, "web.recurring.link."+at.id)
		case at == panel{openVerb, dayID}:
			return p.dayTitle(ctx)
		case at.verb == foundVerb:
			if found := foundIn(rev, at.id); found != nil {
				return found.Name
			}
		case at.verb == priceVerb:
			if rise := riseIn(rev, at.id); rise != nil {
				return rise.Name
			}
		case loaded.detail.Name != "":
			return loaded.detail.Name
		}
		return i18n.T(ctx, "web.recurring.title")
	})
}

func (p *page) failed(ctx context.Context, err error) h.Node {
	return design.Notice(ctx, widgets.AlertOpts{
		Tone: widgets.ToneDanger, Live: true, Title: kit.Msg("web.load.failed"), Text: kit.Lit(design.Use(ctx).Problem(err)),
		Actions: []widgets.Action{{ID: "retry", Label: kit.Msg("web.load.retry"), Variant: kit.Secondary, OnClick: p.opened.Reload}},
	})
}

// now follows the data for the part of a drawer.
func (p *page) now(t *rx.Track) sheet {
	s, _ := p.data.Get(t)
	return s
}
