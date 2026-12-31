// SPDX-License-Identifier: MIT

package recurring

import (
	"context"
	"errors"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/recurring"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// loadReq identifies what a drawer reads: the panel and, for occurrence-scoped views, the due date.
type loadReq struct {
	panel panel
	due   string
}

func loadReqAt(rc *router.Context) rx.Getter[loadReq] {
	asked := panelAt(rc)
	return func(t *rx.Track) loadReq {
		at := asked(t)
		req := loadReq{panel: at}
		if at.verb == payVerb || (at.verb == openVerb && isItemOpen(at)) {
			req.due = rc.Query(t, dueKey)
		}
		return req
	}
}

func isItemOpen(at panel) bool {
	return at.id != "" && !at.adds() && at.id != checkID && at.id != sumID && at.id != keepID && at.id != helpID && at.id != dayID
}

// record is what a drawer needs beyond the page, with the drawer it was loaded for.
type record struct {
	panel   panel
	due     string
	detail  recurring.Detail
	form    recurring.Form
	choices recurring.Choices
	later   []recurring.LaterDay
	// err says why there is nothing to show.
	err error
}

func (p *page) record(ctx context.Context, req loadReq) (record, error) {
	at := req.panel
	out := record{panel: at, due: req.due}
	switch {
	case at.id == "" || at == panel{openVerb, checkID} || at == panel{openVerb, sumID} || at == panel{openVerb, keepID} || at == panel{openVerb, dayID}, at.verb == priceVerb, at.verb == foundVerb:
		return out, nil // the page has it already
	case at == panel{openVerb, helpID}:
		out.later, out.err = p.area.Later(ctx)
		return out, nil
	case at.verb == editVerb:
		out.form, out.err = p.area.Form(ctx, at.id)
	case !at.adds():
		if dueDay, err := time.Parse(time.DateOnly, req.due); err == nil {
			out.detail, out.err = p.area.ItemOn(ctx, at.id, dueDay)
		} else {
			out.detail, out.err = p.area.Item(ctx, at.id)
		}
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
		Body: func(ctx context.Context, key string, _ func()) h.Node {
			opened := p.opened.Follow(ctx, func(r record) bool { return r.panel.String() == key })
			now := func(t *rx.Track) shown {
				out := shown{record: opened(t), sheet: p.now(t)}
				rev, _ := p.review.Get(t)
				switch id := out.panel.id; out.panel.verb {
				case priceVerb:
					out.rise = riseIn(rev, id)
				case foundVerb:
					out.found = foundIn(rev, id)
				}
				return out
			}
			return design.Anew(ctx, now, alike, p.shown)
		},
	})
}

// shown is what the open drawer is about, with what it takes from the page behind it.
type shown struct {
	record
	sheet sheet
	rise  *recurring.PriceRise
	found *recurring.Found
}

// alike reports two answers for which a drawer that is open is not drawn again. The check, the sum and the day
// keep up by themselves, and a form needs little of the page.
func alike(a, b shown) bool {
	if !design.StillThere(a.err, b.err) || a.sheet.CanEdit != b.sheet.CanEdit || !a.sheet.Today.Equal(b.sheet.Today) {
		return false
	}
	switch at := a.panel; {
	case at.verb == openVerb && (at.id == checkID || at.id == sumID || at.id == dayID):
		return true
	case at.verb == openVerb && at.id == keepID:
		return a.sheet.Base == b.sheet.Base && a.sheet.Opening.Keep == b.sheet.Opening.Keep
	case at.adds(), at.verb == editVerb, at.verb == payVerb, at.verb == moveVerb:
		return a.sheet.Base == b.sheet.Base && design.Same(a.record, b.record)
	case at.verb == priceVerb:
		return design.Same(a.rise, b.rise)
	case at.verb == foundVerb:
		return design.Same(a.found, b.found)
	}
	return design.Same(a, b)
}

func (p *page) shown(ctx context.Context, open shown) h.Node {
	loaded := open.record
	switch at := loaded.panel; {
	case errors.Is(loaded.err, kernel.ErrNotFound):
		return design.Gone(ctx, p.close)
	case loaded.err != nil:
		return design.LoadFailed(ctx, loaded.err, p.opened.Reload)
	case !open.sheet.CanEdit && (at.verb != openVerb || at.adds() || at.id == keepID):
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
	}
	return p.subject(ctx, loaded.detail)
}

// readOnly is what somebody who may not change anything sees at the address of a form.
func (p *page) readOnly(ctx context.Context, loaded record) h.Node {
	switch loaded.panel.verb {
	case payVerb, moveVerb:
		return p.subject(ctx, loaded.detail)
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

// now follows the data for the part of a drawer.
func (p *page) now(t *rx.Track) sheet {
	s, _ := p.data.Get(t)
	return s
}
