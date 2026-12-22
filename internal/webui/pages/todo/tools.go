// SPDX-License-Identifier: MIT

package todo

import (
	"context"
	"net/url"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
)

// views switches between the list, the board and the calendar. The rest of the address stays: a
// person looks at the same to-dos in another way.
func (p *todo) views(ctx context.Context) h.Node {
	const list = "list"
	chosen := rx.New(list)
	rx.WatchSync(ctx, func(t *rx.Track) { chosen.Set(string(p.look(t).layout)) })
	return kit.Segmented(ctx, kit.SegmentedOpts{
		Common: kit.Common{ID: "view"}, Label: kit.Msg("web.todo.view"), Value: chosen,
		Options: options("web.todo.view.", list, "board", "calendar"),
		OnChange: func(layout string) {
			if layout == list {
				layout = ""
			}
			p.show(map[string]string{viewKey: layout, monthKey: "", dayKey: ""})
		},
	})
}

// options are choices whose last word of the copy key is their value.
func options(prefix string, values ...string) []kit.Option {
	out := make([]kit.Option, len(values))
	for i, value := range values {
		out[i] = kit.Option{Value: value, Label: kit.Msg(prefix + value)}
	}
	return out
}

// show changes what the page shows: an empty value takes a word out of the address. The new
// address takes the place of the one before, so that Back leaves the page instead of walking
// through every change.
func (p *todo) show(words map[string]string) {
	at := p.rc.Location(rx.Untracked())
	query, _ := url.ParseQuery(at.RawQuery)
	for key, value := range words {
		if value == "" {
			query.Del(key)
		} else {
			query.Set(key, value)
		}
	}
	p.rc.Navigate(strings.TrimSuffix(at.Path+"?"+query.Encode(), "?"), router.WithReplace(), router.WithScroll(false))
}

// subject is a chip that names the one record the page is about, because a link from that record
// led here. It takes the way back to all to-dos along.
func (p *todo) subject(ctx context.Context, s rx.Getter[sheet]) h.Node {
	about := func(t *rx.Track) string {
		switch shown := s(t); {
		case shown.look.linkID == "":
			return ""
		case shown.About == nil || shown.About.Missing:
			return i18n.T(ctx, "web.todo.fact.aboutGone")
		default:
			return i18n.T(ctx, "web.todo.fact.about", i18n.Str("name", shown.About.Name))
		}
	}
	return h.Key(about, func(ctx context.Context, text string) h.Node {
		if text == "" {
			return h.Fragment()
		}
		return h.Div(kit.Chip(ctx, kit.ChipOpts{Label: kit.Lit(text), Removable: true, OnRemove: func() { p.show(without(recordKeys()...)) }}))
	})
}
