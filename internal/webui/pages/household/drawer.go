// SPDX-License-Identifier: MIT

package household

import (
	"context"
	"errors"
	"net/url"
	"slices"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/household"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// The verbs of the address that open a drawer. One is open at a time.
const (
	openVerb   = design.OpenKey
	editVerb   = "edit"
	payVerb    = "pay"
	pinVerb    = "pin"
	removeVerb = "remove"
)

var verbs = []string{editVerb, payVerb, pinVerb, removeVerb, openVerb}

// Words that fill in a new cost.
const (
	amountKey      = "amount"
	currencyKey    = "currency"
	titleKey       = "title"
	dayKey         = "day"
	payerKey       = "payer"
	transactionKey = "transaction"
)

// panel says which drawer is open and for which record. split tells a new cost from a new person.
type panel struct {
	verb, id string
	split    bool
}

func panelAt(rc *router.Context) rx.Getter[panel] {
	return func(t *rx.Track) panel {
		for _, verb := range verbs {
			if id := rc.Query(t, verb); id != "" {
				adds := verb == openVerb && id == design.OpenNew
				return panel{verb, id, adds && rc.Query(t, viewKey) == splitView}
			}
		}
		return panel{}
	}
}

func (p panel) String() string {
	switch {
	case p.id == "":
		return ""
	case p.split:
		return p.verb + " " + p.id + " " + splitView
	}
	return p.verb + " " + p.id
}

// record is what the open drawer shows, with the panel it was loaded for. A panel fills in only what
// it needs.
type record struct {
	panel panel
	household.Details
	cost    *household.CostForm
	person  *household.PersonForm
	leaving *household.Leaving
	debt    *household.Debt
	// edits and manages say what this person may do.
	edits, manages bool
	// err says why there is nothing to show.
	err error
}

func (p *page) record(ctx context.Context, at panel) (record, error) {
	out := record{panel: at}
	switch {
	case at.id == "":
	case at.split:
		out.err = out.loadCost(ctx, p.area, "")
	case at.verb == openVerb && at.id == design.OpenNew:
		out.err = out.loadPerson(ctx, p.area, "")
	case at.verb == payVerb:
		var now household.Page
		now, out.err = p.area.Page(ctx, household.View{})
		if i := slices.IndexFunc(now.Payments, func(d household.Debt) bool { return d.ID == at.id }); i >= 0 {
			out.debt = &now.Payments[i]
		} else if out.err == nil {
			out.err = kernel.ErrNotFound
		}
	case at.verb == removeVerb:
		var leaving household.Leaving
		leaving, out.err = p.area.Leaving(ctx, at.id)
		out.leaving = &leaving
	default:
		if out.Details, out.err = p.area.Open(ctx, at.id); at.verb != editVerb || out.err != nil {
			break
		}
		switch {
		case out.Cost != nil:
			out.err = out.loadCost(ctx, p.area, at.id)
		case out.Person != nil:
			out.err = out.loadPerson(ctx, p.area, at.id)
		default:
			out.err = kernel.ErrNotFound // a payment is removed and entered again
		}
	}
	return out, nil
}

func (r *record) loadCost(ctx context.Context, area household.API, id string) error {
	form, err := area.CostForm(ctx, id)
	r.cost = &form
	return err
}

func (r *record) loadPerson(ctx context.Context, area household.API, id string) error {
	form, err := area.PersonForm(ctx, id)
	r.person = &form
	return err
}

// open shows a drawer in place of the one that is open, or none.
func (p *page) open(to panel) {
	at := p.rc.Location(rx.Untracked())
	query, _ := url.ParseQuery(at.RawQuery)
	for _, key := range append(slices.Clone(verbs), amountKey, currencyKey, titleKey, dayKey, payerKey, transactionKey) {
		query.Del(key)
	}
	switch {
	case to.split:
		query.Set(viewKey, splitView)
	case to.id == design.OpenNew:
		query.Del(viewKey)
	}
	if to.id != "" {
		query.Set(to.verb, to.id)
	}
	p.rc.Navigate(strings.TrimSuffix(at.Path+"?"+query.Encode(), "?"), router.WithScroll(false))
}

func (p *page) close() {
	design.CloseDrawer(p.rc, append(slices.Clone(verbs), amountKey, currencyKey, titleKey, dayKey, payerKey, transactionKey)...)
}

// drawer shows a record or a form. When one follows another, the first stays until the second has
// loaded.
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
		Title: func(string) kit.Text {
			return kit.Fn(func(t *rx.Track) string { loaded, _ := p.opened.Get(t); return heading(ctx, loaded) })
		},
		Body: func(ctx context.Context, key string, _ func()) h.Node {
			opened := p.opened.Follow(ctx, func(r record) bool { return r.panel.String() == key })
			now := func(t *rx.Track) record {
				out := opened(t)
				page, _ := p.data.Get(t)
				out.edits, out.manages = page.CanEdit, page.CanManage
				return out
			}
			return design.Anew(ctx, now, alike, p.drawn)
		},
	})
}

// alike reports two answers for which a drawer that is open is not drawn again: what is read keeps up by itself.
func alike(a, b record) bool {
	forms := a.panel.id == design.OpenNew || a.panel.verb != openVerb && a.panel.verb != removeVerb
	return design.StillThere(a.err, b.err) && a.edits == b.edits && a.manages == b.manages && (!forms || design.Same(a, b))
}

func (p *page) drawn(ctx context.Context, loaded record) h.Node {
	switch at := loaded.panel; {
	case errors.Is(loaded.err, kernel.ErrNotFound):
		return design.Gone(ctx, p.close)
	case loaded.err != nil:
		return design.Notice(ctx, widgets.AlertOpts{
			Tone: widgets.ToneDanger, Live: true, Title: kit.Msg("web.load.failed"), Text: kit.Lit(design.Use(ctx).Problem(loaded.err)),
			Actions: []widgets.Action{{ID: "retry", Label: kit.Msg("web.load.retry"), Variant: kit.Secondary, OnClick: p.opened.Reload}},
		})
	case (loaded.cost != nil || loaded.debt != nil) && !loaded.edits:
		return design.Notice(ctx, widgets.AlertOpts{Tone: widgets.ToneInfo, Text: kit.Msg("web.household.viewer")})
	case (loaded.person != nil || loaded.leaving != nil) && !loaded.manages:
		return design.Notice(ctx, widgets.AlertOpts{Tone: widgets.ToneInfo, Text: kit.Msg("web.household.viewer")})
	case loaded.cost != nil:
		return p.costForm(ctx, at, *loaded.cost)
	case loaded.person != nil:
		return p.personForm(ctx, at, *loaded.person)
	case loaded.debt != nil:
		return p.payForm(ctx, *loaded.debt)
	case loaded.leaving != nil:
		return p.following(ctx, loaded, p.leaving)
	case at.verb == pinVerb && loaded.Person != nil && !loaded.Person.CanSetPIN:
		return design.Notice(ctx, widgets.AlertOpts{Tone: widgets.ToneInfo, Text: kit.Msg("web.household.viewer")})
	case at.verb == pinVerb && loaded.Person != nil:
		return p.pinForm(ctx, *loaded.Person)
	}
	return p.following(ctx, loaded, p.read)
}

// following shows the open record and keeps up with its changes. While the drawer closes it still shows
// the record.
func (p *page) following(ctx context.Context, first record, show func(context.Context, rx.Getter[record]) h.Node) h.Node {
	return show(ctx, p.opened.Follow(ctx, func(r record) bool { return r.panel == first.panel && r.err == nil }))
}

func heading(ctx context.Context, loaded record) string {
	named := func(key, name string) string { return i18n.T(ctx, "web.household."+key, i18n.Str("name", name)) }
	switch at := loaded.panel; {
	case loaded.err != nil || at.id == "":
		return i18n.T(ctx, "web.household.title")
	case at.split:
		return i18n.T(ctx, "web.household.split")
	case loaded.debt != nil:
		return pays(ctx, *loaded.debt)
	case loaded.leaving != nil:
		return named("leave.title", loaded.leaving.Name)
	case loaded.cost != nil:
		return i18n.T(ctx, "web.household.edit.cost")
	case loaded.Cost != nil:
		return what(ctx, loaded.Cost.Entry)
	case loaded.Payment != nil:
		return what(ctx, *loaded.Payment)
	case loaded.Person == nil:
		return i18n.T(ctx, "web.household.add")
	case at.verb == editVerb:
		return named("person.edit", loaded.Person.Name)
	case at.verb == pinVerb:
		return named("pin.title", loaded.Person.Name)
	}
	return loaded.Person.Name
}
