// SPDX-License-Identifier: MIT

package todo

import (
	"context"
	"errors"
	"net/url"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/tasks"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// The verbs of the address that open a drawer. One is open at a time.
const (
	openVerb = design.OpenKey
	editVerb = "edit"
	stepVerb = "step"
)

// Words that fill in a new to-do.
const (
	titleKey = "title"
	noteKey  = "note"
)

// panel says which drawer is open and for which to-do.
type panel struct{ verb, id string }

func (p panel) String() string {
	if p.id == "" {
		return ""
	}
	return p.verb + " " + p.id
}

// adds reports that the drawer is the form for something new.
func (p panel) adds() bool { return p.verb == stepVerb || p.verb == openVerb && p.id == design.OpenNew }

func panelAt(rc *router.Context) rx.Getter[panel] {
	return func(t *rx.Track) panel {
		for _, verb := range []string{editVerb, stepVerb, openVerb} {
			if id := rc.Query(t, verb); id != "" && id != "filters" {
				return panel{verb, id}
			}
		}
		return panel{}
	}
}

// record is the to-do in the drawer, with the drawer it was loaded for.
type record struct {
	panel panel
	tasks.Details
	// err says why there is nothing to show.
	err error
}

func (p *todo) record(ctx context.Context, at panel) (record, error) {
	out := record{panel: at}
	if at.id != "" && at != (panel{openVerb, design.OpenNew}) {
		out.Details, out.err = p.area.Open(ctx, at.id)
	}
	return out, nil
}

// open shows a drawer in place of the one that is open.
func (p *todo) open(at panel, more ...string) {
	p.rc.Navigate(p.addressWith(at, more...), router.WithScroll(false))
}

func (p *todo) close() { p.open(panel{}) }

// addressWith is the address of the page with another drawer, or with none. more are words for
// that drawer, each followed by its value.
func (p *todo) addressWith(open panel, more ...string) string {
	at := p.rc.Location(rx.Untracked())
	query, _ := url.ParseQuery(at.RawQuery)
	for _, key := range []string{openVerb, editVerb, stepVerb, titleKey, noteKey} {
		query.Del(key)
	}
	if open.id != "" {
		query.Set(open.verb, open.id)
	}
	for i := 0; i+1 < len(more); i += 2 {
		query.Set(more[i], more[i+1])
	}
	return strings.TrimSuffix(at.Path+"?"+query.Encode(), "?")
}

// drawer shows a to-do or a form. When one follows another, the first stays until the second has
// loaded.
func (p *todo) drawer(ctx context.Context) h.Node {
	asked := panelAt(p.rc)
	return design.Drawer(ctx, design.DrawerOpts{
		Key: func(t *rx.Track) string {
			if s, _ := p.data.Get(t); asked(t) == (panel{}) || !s.CanEdit {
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
			switch {
			case errors.Is(loaded.err, kernel.ErrNotFound):
				return design.Gone(ctx, p.close)
			case loaded.err != nil:
				return p.failed(ctx, loaded.err)
			}
			return p.form(ctx, loaded)
		},
	})
}

func (p *todo) drawerTitle(ctx context.Context) kit.Text {
	return kit.Fn(func(t *rx.Track) string {
		loaded, _ := p.opened.Get(t)
		key := "web.todo.form.add"
		switch at := loaded.panel; {
		case at.verb == stepVerb:
			key = "web.todo.form.step"
		case loaded.ID != "":
			key = "web.todo.form.edit"
		}
		return i18n.T(ctx, key)
	})
}

func (p *todo) failed(ctx context.Context, err error) h.Node {
	return widgets.Alert(ctx, widgets.AlertOpts{
		Tone: widgets.ToneDanger, Live: true, Title: kit.Msg("web.load.failed"), Text: kit.Lit(design.Use(ctx).Problem(err)),
		Actions: []widgets.Action{{ID: "retry", Label: kit.Msg("web.load.retry"), Variant: kit.Secondary, OnClick: p.opened.Reload}},
	})
}
