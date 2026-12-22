// SPDX-License-Identifier: MIT

package transactions

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
)

// empty is the page of a household that has not booked anything.
func (p *ledger) empty(ctx context.Context) h.Node {
	o := widgets.EmptyOpts{Title: kit.Msg("web.transactions.empty.look"), HeadingLevel: 2}
	if p.data.Peek().CanEdit {
		o.Title, o.Text = kit.Msg("web.transactions.empty.title"), kit.Msg("web.transactions.empty.text")
		o.Actions = []widgets.Action{*p.adding(), {ID: "import", Label: kit.Msg("web.transactions.empty.import"), Variant: kit.Secondary, Href: "/documents?open=new"}}
	}
	return widgets.EmptyState(ctx, o)
}

// nothing says why the list is empty, and offers the way to where there is something.
func (p *ledger) nothing(ctx context.Context, why found, s rx.Getter[sheet]) h.Node {
	all := widgets.Action{ID: "all-dates", Label: kit.Msg("web.transactions.none.all"), Variant: kit.Secondary, OnClick: p.allDates}
	title := func(key string) kit.Text {
		return kit.Fn(func(t *rx.Track) string {
			s := s(t)
			if kind := s.look.view().Time.Kind; kind != transactions.ThisMonth && kind != transactions.Month {
				return i18n.T(ctx, "web.transactions.none.range")
			}
			return i18n.T(ctx, key, i18n.Str("month", monthName(s.From, s.Today)))
		})
	}
	o := widgets.EmptyOpts{HeadingLevel: 2, Compact: true}
	switch why {
	case notYet:
		o.Title = title("web.transactions.ahead.title")
		o.Actions = []widgets.Action{{ID: "bills", Label: kit.Msg("web.transactions.ahead.do"), Variant: kit.Secondary, Href: "/recurring"}}
	case nothingThen:
		o.Title, o.Actions = title("web.transactions.none.month"), []widgets.Action{all}
	default:
		o.Title, o.Text = kit.Msg("web.transactions.none.title"), kit.Msg("web.transactions.none.text")
		o.Actions = []widgets.Action{{ID: "clear", Label: kit.Msg("web.filter.clear"), Variant: kit.Secondary, OnClick: func() { p.show(without(filterKeys...)) }}}
		if s(rx.Untracked()).Elsewhere > 0 {
			all.Label = p.everywhere(ctx, s)
			o.Actions = append([]widgets.Action{all}, o.Actions...)
		}
	}
	return widgets.EmptyState(ctx, o)
}
