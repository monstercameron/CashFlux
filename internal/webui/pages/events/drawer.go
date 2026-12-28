// SPDX-License-Identifier: MIT

package events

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
	"github.com/monstercameron/CashFlux/internal/kernel/events"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// chooseKey is the word of the address for the event whose payments are being chosen.
const chooseKey = "choose"

// chosen is what the drawer needs to choose payments, with the event it was loaded for.
type chosen struct {
	id  string
	all events.Choosing
	// err says why there is nothing to choose from. It is part of the data, so that the drawer opens
	// then too.
	err error
}

// drawer holds the form of an event, or its payments to choose from. The address says which.
func drawer(ctx context.Context, rc *router.Context, area events.API, data *design.Data[events.Page]) h.Node {
	open := rx.At(rc.Query, design.OpenKey)
	choosing := func(t *rx.Track) string {
		id := open(t)
		if page, read := data.Get(t); id == "" || id == design.OpenNew || !read || page.CanEdit {
			return rc.Query(t, chooseKey)
		}
		return id // somebody who may only look sees its payments instead of the form
	}
	loaded := design.ReadBy(ctx, choosing, func(ctx context.Context, id string) (chosen, error) {
		if id == "" {
			return chosen{}, nil
		}
		all, err := area.Choosing(ctx, id)
		return chosen{id, all, err}, nil
	})
	close := func() { design.CloseDrawer(rc, design.OpenKey, chooseKey) }
	const choose = chooseKey + " "
	// While the payments load, the drawer stays as it is: after a new event the form gives way to them.
	key := rx.New("")
	rx.WatchSync(ctx, func(t *rx.Track) {
		id := choosing(t)
		if id == "" {
			key.Set(open(t))
		} else if now, _ := loaded.Get(t); now.id == id {
			key.Set(choose + id)
		}
	})
	return design.Drawer(ctx, design.DrawerOpts{
		Key:   key.Get,
		Ready: data.Ready, Close: close,
		Title: func(key string) kit.Text {
			switch {
			case strings.HasPrefix(key, choose):
				return kit.Fn(func(t *rx.Track) string {
					now, _ := loaded.Get(t)
					if now.all.Event.Name == "" {
						return i18n.T(ctx, "web.events.proposed")
					}
					return i18n.T(ctx, "web.events.choose.title", i18n.Str("event", now.all.Event.Name))
				})
			case key == design.OpenNew:
				return kit.Msg("web.events.form.add")
			}
			return kit.Msg("web.events.form.edit")
		},
		Body: func(ctx context.Context, key string, _ func()) h.Node {
			if id, ok := strings.CutPrefix(key, choose); ok {
				return follow(ctx, area, loaded, id, data.Peek(), close)
			}
			now, fresh := data.Follow(ctx, func(events.Page) bool { return rc.PeekQuery(design.OpenKey) == key }), kernel.NewID()
			return design.Anew(ctx, now, nil, func(ctx context.Context, page events.Page) h.Node {
				if !page.CanEdit {
					return onlyLooks(ctx, close)
				}
				return form(ctx, area, page, key, fresh, close, func(id string) { goTo(rc, chooseKey, id) })
			})
		},
	})
}

// onlyLooks stands in for an add/edit form that a viewer has opened directly by address.
func onlyLooks(ctx context.Context, close func()) h.Node {
	return design.EmptyState(ctx, widgets.EmptyOpts{
		Compact: true, HeadingLevel: 3, Title: design.WhyViewOnly(ctx),
		Actions: []widgets.Action{{ID: "close", Label: kit.Msg("web.gone.close"), Variant: kit.Secondary, OnClick: close}},
	})
}

// follow keeps up with the payments of one event. While the drawer closes it still shows them.
func follow(ctx context.Context, area events.API, loaded *design.Data[chosen], id string, page events.Page, close func()) h.Node {
	now := rx.NewEqual(loaded.Peek(), func(_, _ chosen) bool { return false })
	rx.WatchSync(ctx, func(t *rx.Track) {
		if next, _ := loaded.Get(t); next.id == id {
			now.Set(next)
		}
	})
	const gone, broken = "gone", "broken"
	return h.Key(func(t *rx.Track) string {
		switch err := now.Get(t).err; {
		case err == nil:
			return ""
		case errors.Is(err, kernel.ErrNotFound):
			return gone
		}
		return broken
	}, func(ctx context.Context, failure string) h.Node {
		switch failure {
		case gone:
			return design.Gone(ctx, close)
		case broken:
			return design.Notice(ctx, widgets.AlertOpts{
				Tone: widgets.ToneDanger, Live: true, Title: kit.Msg("web.load.failed"), Text: kit.Lit(design.Use(ctx).Problem(now.Peek().err)),
				Actions: []widgets.Action{{ID: "retry", Label: kit.Msg("web.load.retry"), Variant: kit.Secondary, OnClick: loaded.Reload}},
			})
		}
		return choose(ctx, area, id, page.Today, func(t *rx.Track) events.Choosing { return now.Get(t).all }, close)
	})
}

// goTo changes which drawer the address opens. Without a key none is open.
func goTo(rc *router.Context, key, id string) {
	at := rc.Location(rx.Untracked())
	query, _ := url.ParseQuery(at.RawQuery)
	query.Del(design.OpenKey)
	query.Del(chooseKey)
	if key != "" {
		query.Set(key, id)
	}
	rc.Navigate(strings.TrimSuffix(at.Path+"?"+query.Encode(), "?"), router.WithScroll(false))
}

func transactionsOf(id string) string { return "/transactions?event=" + url.QueryEscape(id) }
