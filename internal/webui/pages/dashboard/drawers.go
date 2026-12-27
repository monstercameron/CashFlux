// SPDX-License-Identifier: MIT

package dashboard

import (
	"cmp"
	"context"
	"net/url"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// What the address can open: ?open= with one of these words, or ?edit= with the id of a tile.
const (
	openLook  = "look"
	openTiles = "tiles"
	editKey   = "edit"
)

// opened says which drawer is open: one of the words, or "edit" and the id of a tile.
func (p *home) opened(t *rx.Track) string {
	if tile := p.rc.Query(t, editKey); tile != "" {
		return editKey + " " + tile
	}
	return p.rc.Query(t, design.OpenKey)
}

func (p *home) drawer(ctx context.Context) h.Node {
	return design.Drawer(ctx, design.DrawerOpts{
		Key: p.opened, Ready: p.data.Ready, Close: func() { design.CloseDrawer(p.rc, design.OpenKey, editKey) },
		Title: func(key string) kit.Text {
			if tile, edits := strings.CutPrefix(key, editKey+" "); edits {
				return kit.Msg(cmp.Or(tileNames[tile], "web.dashboard.arrange"))
			}
			return kit.Msg(cmp.Or(map[string]string{openLook: "web.dashboard.look.title"}[key], "web.dashboard.arrange"))
		},
		Body: func(ctx context.Context, key string, close func()) h.Node {
			if tile, edits := strings.CutPrefix(key, editKey+" "); edits {
				return p.options(ctx, tile, close)
			}
			switch key {
			case openLook:
				return p.look(ctx)
			case openTiles:
				return p.arrange(ctx)
			}
			return design.Gone(ctx, close)
		},
	})
}

// open shows a drawer in place of the one that is open, and none for an empty word.
func (p *home) open(word string) { p.show(design.OpenKey, word) }

// edit shows the options of a tile.
func (p *home) edit(tileID string) { p.show(editKey, tileID) }

func (p *home) show(key, value string) {
	at := p.rc.Location(rx.Untracked())
	query, _ := url.ParseQuery(at.RawQuery)
	query.Del(editKey)
	query.Del(design.OpenKey)
	if value != "" {
		query.Set(key, value)
	}
	to := at.Path
	if words := query.Encode(); words != "" {
		to += "?" + words
	}
	p.rc.Navigate(to, router.WithScroll(false))
}

func stack(ctx context.Context, items ...func(context.Context) h.Node) h.Node {
	return widgets.Stack(ctx, widgets.StackOpts{Items: items, Gap: widgets.GapMD})
}
