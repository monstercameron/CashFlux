// SPDX-License-Identifier: MIT

package transactions

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// scope is the month or the year of the page. A link can also ask for days of its own: a chip names
// them and leads back to this month. Spans of several months are a filter.
func (p *ledger) scope(ctx context.Context) h.Node {
	kind := func(t *rx.Track) transactions.TimeKind {
		if s, _ := p.data.Get(t); s.Empty {
			return transactions.AllDays // a household without a transaction has no month to go to
		}
		return p.look(t).view().Time.Kind
	}
	return h.Key(kind, func(ctx context.Context, kind transactions.TimeKind) h.Node {
		switch kind {
		case transactions.ThisMonth, transactions.Month, transactions.Year:
			return design.Period(ctx, p.rc, design.PeriodOpts{Today: p.today, Years: kind == transactions.Year})
		case transactions.Days:
			return h.Key(func(t *rx.Track) string { return p.days(ctx, t) }, func(ctx context.Context, days string) h.Node {
				return kit.Chip(ctx, kit.ChipOpts{Label: kit.Lit(days), Removable: true, OnRemove: func() { p.show(without(fromKey, toKey)) }})
			})
		}
		return h.Fragment()
	})
}

func (p *ledger) days(ctx context.Context, t *rx.Track) string {
	asked, today := p.look(t).view().Time, p.today(t)
	first, last := ends(ctx, asked.From, asked.To, today)
	from, to := i18n.Str("from", first), i18n.Str("to", last)
	switch {
	case asked.From.Equal(asked.To):
		return capital(design.Day(ctx, asked.From, today))
	case asked.To.IsZero():
		return i18n.T(ctx, "web.transactions.days.since", from)
	case asked.From.IsZero():
		return i18n.T(ctx, "web.transactions.days.until", to)
	}
	return i18n.T(ctx, "web.transactions.days", from, to)
}

// tools find transactions, put them in another order and start selecting.
func (p *ledger) tools(ctx context.Context, s rx.Getter[sheet]) h.Node {
	return widgets.Stack(ctx, widgets.StackOpts{Row: true, Wrap: true, Gap: widgets.GapSM, Items: []func(context.Context) h.Node{
		func(ctx context.Context) h.Node {
			return design.Filters(ctx, p.rc, design.FiltersOpts{
				Search: kit.Msg("web.transactions.search"), KeepSearch: true, Filters: p.filters(), Views: p.saved(ctx),
				Matches: design.Field(p.data, func(s sheet) string { return plural(ctx, "web.transactions.matches", s.Count) }),
			})
		},
		p.order,
		func(context.Context) h.Node {
			// It follows the data and not the address, so that a selection comes and goes with its list.
			return h.Key(func(t *rx.Track) bool { s := s(t); return s.look.layout == listing && s.CanEdit }, func(ctx context.Context, selects bool) h.Node {
				p.chosen = nil
				if !selects {
					return h.Fragment()
				}
				p.chosen = design.NewSelection(ctx, func(t *rx.Track) []string { return listed(s(t)) })
				// On a phone the menu of the page has it, so that the search has room.
				return h.If(func(t *rx.Track) bool { return !p.phone(t) }, p.chosen.Button)
			})
		},
	}})
}

// order is the menu of the ways to arrange the page. Its name is the one in use. On a phone its
// entries are in the menu of the page, so that the tools take one line.
func (p *ledger) order(ctx context.Context) h.Node {
	name := func(now look) string {
		if now.layout == calendar {
			return "web.transactions.view.calendar"
		}
		return "web.transactions.by." + orderWord(now.view().By)
	}
	return h.If(func(t *rx.Track) bool { return p.look(t).layout != reviewing && !p.phone(t) }, func(ctx context.Context) h.Node {
		return widgets.Menu(ctx, widgets.MenuOpts{
			Common: kit.Common{ID: "order"}, Variant: kit.Outline, Items: p.arrangements(),
			Label: kit.Fn(func(t *rx.Track) string { return i18n.T(ctx, name(p.look(t))) }),
		})
	})
}

// arrangements are the entries of that menu.
func (p *ledger) arrangements() []widgets.MenuEntry {
	var entries []widgets.MenuEntry
	for _, by := range append([]transactions.By{transactions.ByDay}, orders...) {
		entries = append(entries, widgets.MenuEntry{
			ID: orderWord(by), Label: kit.Msg("web.transactions.by." + orderWord(by)), Radio: true,
			Checked: func(t *rx.Track) bool { now := p.look(t); return now.layout == listing && now.view().By == by },
			OnSelect: func() {
				p.show(map[string]string{byKey: string(by), viewKey: "", dayKey: "", showKey: "", reviewKey: ""})
			},
		})
	}
	return append(entries, widgets.MenuEntry{
		ID: calendarView, Label: kit.Msg("web.transactions.view.calendar"), Radio: true,
		Checked:  func(t *rx.Track) bool { return p.look(t).layout == calendar },
		OnSelect: func() { p.show(map[string]string{viewKey: calendarView, byKey: "", showKey: "", reviewKey: ""}) },
	})
}

func orderWord(by transactions.By) string {
	if by == transactions.ByDay {
		return "day"
	}
	return string(by)
}

// saved are the views the household keeps under a name.
func (p *ledger) saved(ctx context.Context) *design.ViewsOpts {
	named := func(name string) transactions.SavedView {
		for _, view := range p.data.Peek().Views {
			if view.Name == name {
				return view
			}
		}
		return transactions.SavedView{}
	}
	return &design.ViewsOpts{
		Active: design.Field(p.data, func(s sheet) string {
			for _, view := range s.Views {
				if view.ID == s.ActiveViewID {
					return view.Name
				}
			}
			return ""
		}),
		Names: design.Field(p.data, func(s sheet) []string {
			names := make([]string, len(s.Views))
			for i, view := range s.Views {
				names[i] = view.Name
			}
			return names
		}),
		Choose: func(name string) { p.show(words(named(name).View)) },
		Save: func(name string) {
			view, id := p.view(), kernel.NewID()
			p.run(ctx, "web.filter.saved", func(ctx context.Context) (kernel.Receipt, error) { return p.area.SaveView(ctx, id, name, view) })
		},
		Forget: func(name string) {
			id := named(name).ID
			p.run(ctx, "web.filter.forgotten", func(ctx context.Context) (kernel.Receipt, error) { return p.area.ForgetView(ctx, id) })
		},
		Actions: p.onHome(ctx),
	}
}
