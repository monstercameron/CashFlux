// SPDX-License-Identifier: MIT

package activity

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
	"github.com/monstercameron/CashFlux/internal/kernel/activity"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// undoKey is the word of the address for the change that is about to be taken back.
const undoKey = "undo"

// panel says which change is in the drawer, and whether to read it or to take it back.
type panel struct{ verb, id string }

func (p panel) String() string {
	if p.id == "" {
		return ""
	}
	return p.verb + " " + p.id
}

func panelAt(rc *router.Context) rx.Getter[panel] {
	return func(t *rx.Track) panel {
		for _, verb := range []string{undoKey, design.OpenKey} {
			if id := rc.Query(t, verb); id != "" && id != "filters" { // the filters have a drawer of their own
				return panel{verb, id}
			}
		}
		return panel{}
	}
}

// opened is what the drawer shows, with the panel it was loaded for.
type opened struct {
	panel  panel
	change activity.Details
	plan   activity.Plan
	// err says why there is nothing to show. It is part of the data, so that the drawer opens then too.
	err error
}

func (p *history) load(ctx context.Context, at panel) (opened, error) {
	out := opened{panel: at}
	switch at.verb {
	case undoKey:
		out.plan, out.err = p.area.Plan(ctx, at.id)
	case design.OpenKey:
		out.change, out.err = p.area.Change(ctx, at.id)
	}
	return out, nil
}

// close goes back from taking a change back to the change, if it was open before, and from there to
// the list.
func (p *history) close() {
	if p.rc.PeekQuery(undoKey) != "" {
		p.changed.Set(false)
		p.rc.SetQuery(undoKey, "", router.WithScroll(false))
		return
	}
	p.leave()
}

// leave closes the drawer for good.
func (p *history) leave() {
	at := p.rc.Location(rx.Untracked())
	query, _ := url.ParseQuery(at.RawQuery)
	query.Del(undoKey)
	query.Del(design.OpenKey)
	p.changed.Set(false)
	p.rc.Navigate(strings.TrimSuffix(at.Path+"?"+query.Encode(), "?"), router.WithScroll(false))
}

// drawer shows one change. When another follows it, the first stays until the second has loaded.
func (p *history) drawer(ctx context.Context) h.Node {
	asked := panelAt(p.rc)
	return design.Drawer(ctx, design.DrawerOpts{
		Key: func(t *rx.Track) string {
			if asked(t) == (panel{}) {
				return ""
			}
			loaded, _ := p.opened.Get(t)
			return loaded.panel.String()
		},
		Ready: p.data.Ready, Close: p.close,
		Title: func(string) kit.Text {
			return kit.Fn(func(t *rx.Track) string {
				loaded, _ := p.opened.Get(t)
				return title(ctx, loaded)
			})
		},
		Body: func(ctx context.Context, _ string, _ func()) h.Node { return p.follow(ctx, p.opened.Peek()) },
	})
}

func title(ctx context.Context, loaded opened) string {
	switch {
	case loaded.err != nil:
		return i18n.T(ctx, "web.activity.title")
	case loaded.panel.verb != undoKey:
		return subject(ctx, loaded.change.Change)
	case loaded.plan.PutsBack:
		return i18n.T(ctx, "web.activity.back.title", i18n.Str("name", subject(ctx, loaded.plan.Change)))
	}
	return i18n.T(ctx, "web.activity.undo.title", i18n.Str("name", subject(ctx, loaded.plan.Change)))
}

// follow draws a change and keeps up with it. While the drawer closes, or another change loads, it
// still shows the one it was drawn for.
func (p *history) follow(ctx context.Context, first opened) h.Node {
	now := rx.NewEqual(first, func(_, _ opened) bool { return false })
	rx.WatchSync(ctx, func(t *rx.Track) {
		if loaded, _ := p.opened.Get(t); loaded.panel == first.panel {
			now.Set(loaded)
		}
	})
	return h.Key(func(t *rx.Track) string { return kindOfFailure(now.Get(t).err) }, func(ctx context.Context, failure string) h.Node {
		switch {
		case failure == gone:
			return design.Gone(ctx, p.leave)
		case failure == broken:
			return p.failed(ctx, now.Peek().err)
		case first.panel.verb == undoKey:
			return p.undo(ctx, func(t *rx.Track) activity.Plan { return now.Get(t).plan })
		}
		return p.change(ctx, func(t *rx.Track) activity.Details { return now.Get(t).change })
	})
}

const (
	gone   = "gone"
	broken = "broken"
)

func kindOfFailure(err error) string {
	switch {
	case err == nil:
		return ""
	case errors.Is(err, kernel.ErrNotFound):
		return gone
	}
	return broken
}

func (p *history) failed(ctx context.Context, err error) h.Node {
	return widgets.Alert(ctx, widgets.AlertOpts{
		Tone: widgets.ToneDanger, Live: true, Title: kit.Msg("web.load.failed"), Text: kit.Lit(design.Use(ctx).Problem(err)),
		Actions: []widgets.Action{{ID: "retry", Label: kit.Msg("web.load.retry"), Variant: kit.Secondary, OnClick: p.opened.Reload}},
	})
}
