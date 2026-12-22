// SPDX-License-Identifier: MIT

package dashboard

import (
	"cmp"
	"context"
	"net/url"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// What the address can open: ?open= with one of these words, or ?edit= with the id of a tile.
const (
	openSum  = "sum"
	openLook = "look"
	editKey  = "edit"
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
		Key: p.opened, Ready: p.data.Ready, Close: func() { p.open("") },
		Title: func(key string) kit.Text {
			return kit.Msg(cmp.Or(map[string]string{openSum: "web.dashboard.sum", openLook: "web.dashboard.look.title"}[key], "web.dashboard.arrange"))
		},
		Body: func(ctx context.Context, key string, close func()) h.Node {
			switch key {
			case openSum:
				return p.sum(ctx)
			case openLook:
				return p.look(ctx)
			}
			return design.Gone(ctx, close)
		},
	})
}

// open shows a drawer in place of the one that is open, and none for an empty word.
func (p *home) open(word string) { p.show(design.OpenKey, word) }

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

// sum shows how the answer adds up.
func (p *home) sum(ctx context.Context) h.Node {
	return stack(ctx,
		func(ctx context.Context) h.Node { return p.rows(ctx, "web.dashboard.sum", sumRows) },
		func(ctx context.Context) h.Node {
			return line(ctx, design.Field(p.data, func(s sheet) *design.Sentence { return leftOut(s.Spendable.Left.Missing) }))
		},
		func(ctx context.Context) h.Node {
			return kit.Button(ctx, kit.ButtonOpts{Label: kit.Msg("web.dashboard.bills.all"), Variant: kit.Outline, Href: p.data.Peek().address("/recurring", "")})
		})
}

func sumRows(ctx context.Context, s sheet) []design.Row {
	money := s.Spendable
	less := func(total kernel.Total) string {
		return i18n.T(ctx, "web.dashboard.sum.minus", i18n.Str("amount", design.AmountText(total.Amount)))
	}
	rows := []design.Row{{ID: "cash", Title: i18n.T(ctx, "web.dashboard.sum.cash"), Reading: design.AmountText(money.Cash.Amount)}}
	if money.LateCount > 0 {
		rows = append(rows, design.Row{ID: "late", Title: plural(ctx, "web.dashboard.sum.late", money.LateCount), Reading: less(money.Late)})
	}
	return append(rows, []design.Row{
		{ID: "bills", Title: plural(ctx, "web.dashboard.sum.bills", money.BillCount), Reading: less(money.Bills)},
		{ID: "goals", Title: i18n.T(ctx, "web.dashboard.sum.goals"), Reading: less(money.Goals)},
		{ID: "left", Title: i18n.T(ctx, "web.dashboard.sum.left"), Reading: design.AmountText(money.Left.Amount)},
	}...)
}
