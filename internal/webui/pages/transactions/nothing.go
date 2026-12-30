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
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// empty is the page of a household that has not booked anything.
func (p *ledger) empty(ctx context.Context) h.Node {
	type can struct{ add, account bool }
	return h.Key(design.Field(p.data, func(s sheet) can { return can{s.CanEdit, s.noAccount} }), func(ctx context.Context, now can) h.Node {
		o := widgets.EmptyOpts{Title: kit.Msg("web.transactions.empty.look"), HeadingLevel: 2}
		switch {
		case now.account:
			o.Title, o.Text = kit.Msg("web.transactions.account.title"), kit.Msg("web.transactions.account.text")
			o.Actions = []widgets.Action{accountFirst(true)}
		case now.add:
			importAction := widgets.Action{ID: "import", Label: kit.Msg("web.transactions.empty.import"), Variant: kit.Secondary, Href: "/documents?open=new"}
			if p.importer != nil {
				importAction.Href = ""
				importAction.OnClick = func() { p.open(panel{openVerb, importID}) }
			}
			o.Title, o.Text = kit.Msg("web.transactions.empty.title"), kit.Msg("web.transactions.empty.text")
			o.Actions = []widgets.Action{*p.adding(), importAction}
		}
		return design.EmptyState(ctx, o)
	})
}

// accountFirst leads to where an account is made: to Setup in a household that has booked nothing, and
// else to Accounts.
func accountFirst(begins bool) widgets.Action {
	out := widgets.Action{ID: "account", Label: kit.Msg("web.transactions.account.do"), Href: "/accounts?open=new"}
	if begins {
		out.Href = "/setup"
	}
	return out
}

// needsAccount stands in the drawer instead of a form that nobody could save.
func (p *ledger) needsAccount(ctx context.Context) h.Node {
	return design.EmptyState(ctx, widgets.EmptyOpts{
		Title: kit.Msg("web.transactions.account.title"), Text: kit.Msg("web.transactions.account.text"), Compact: true, HeadingLevel: 3,
		Actions: []widgets.Action{accountFirst(p.data.Peek().Empty)},
	})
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
		o.Title = title("web.transactions.none.month")
		o.Actions = []widgets.Action{all}
		if kind := s(rx.Untracked()).look.view().Time.Kind; kind == transactions.ThisMonth || kind == transactions.Month {
			o.Actions = append(o.Actions, widgets.Action{
				ID: "prev-month", Label: kit.Msg("web.transactions.none.previous"), Variant: kit.Outline,
				OnClick: func() { p.turnTo(s(rx.Untracked()).From.AddDate(0, -1, 0).Format(monthLayout)) },
			})
		}
	default:
		return p.noMatch(ctx, s, all)
	}
	return design.EmptyState(ctx, o)
}

// noMatch says what nothing was found for. It offers all dates unless a search has looked there
// already, and to take off what narrows the list.
func (p *ledger) noMatch(ctx context.Context, s rx.Getter[sheet], all widgets.Action) h.Node {
	type miss struct {
		search, month string
		// alone says that no filter is on beside the search.
		alone, everywhere, elsewhere bool
	}
	now := func(t *rx.Track) miss {
		s := s(t)
		view := s.look.view()
		out := miss{search: view.Search, everywhere: view.Time.Kind == transactions.AllDays, elsewhere: s.Elsewhere > 0}
		out.alone = !s.look.filteredBeside(design.SearchKey)
		if view.Time.Kind == transactions.ThisMonth || view.Time.Kind == transactions.Month {
			out.month = monthName(s.From, s.Today)
		}
		return out
	}
	return h.Key(now, func(ctx context.Context, now miss) h.Node {
		key, label := "web.transactions.none.filter", kit.Msg("web.filter.clear")
		switch {
		case now.search != "" && now.alone:
			key, label = "web.transactions.none.search", kit.Msg("web.transactions.none.clear")
		case now.search != "":
			key = "web.transactions.none.both"
		}
		if now.month != "" {
			key += ".month"
		}
		o := widgets.EmptyOpts{HeadingLevel: 2, Compact: true, Title: kit.Lit(i18n.T(ctx, key, design.Named("text", now.search), i18n.Str("month", now.month)))}
		switch {
		case now.elsewhere:
			counted := all
			counted.Label = p.everywhere(ctx, s)
			o.Actions = append(o.Actions, counted)
		case now.search == "" && !now.everywhere:
			o.Actions = append(o.Actions, all)
		}
		o.Actions = append(o.Actions, widgets.Action{ID: "clear", Label: label, Variant: kit.Secondary, OnClick: func() { p.show(without(filterKeys...)) }})
		return design.NothingFound(ctx, o)
	})
}
