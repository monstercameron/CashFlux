// SPDX-License-Identifier: MIT

package transactions

import (
	"context"
	"strings"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/a11y"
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
		got := p.look(t).view().Time.Kind
		if got == transactions.ThisMonth {
			return transactions.Month
		}
		return got
	}
	return h.Key(kind, func(ctx context.Context, kind transactions.TimeKind) h.Node {
		switch kind {
		case transactions.Month, transactions.Year:
			years := kind == transactions.Year // without a word this page shows a month
			return design.Period(ctx, p.rc, design.PeriodOpts{Today: p.today, Years: years, AlwaysWritten: years})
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
	args := func(write func(ctx context.Context, day, today time.Time) string) []i18n.Arg {
		first, last := ends(ctx, write, asked.From, asked.To, today)
		return []i18n.Arg{i18n.Str("from", first), i18n.Str("to", last)}
	}
	switch {
	case asked.From.Equal(asked.To):
		return design.DayStarts(ctx, asked.From, today)
	case asked.To.IsZero():
		return i18n.T(ctx, "web.transactions.days.since", args(design.Day)...)
	case asked.From.IsZero():
		return i18n.T(ctx, "web.transactions.days.until", args(design.Day)...)
	}
	return i18n.T(ctx, "web.transactions.days", args(design.DayAlone)...)
}

// tools find transactions, put them in another order and start selecting.
func (p *ledger) tools(ctx context.Context, s rx.Getter[sheet]) h.Node {
	return widgets.Stack(ctx, widgets.StackOpts{Row: true, Wrap: true, Gap: widgets.GapSM, AlignItems: widgets.AlignItemsStart, Items: []func(context.Context) h.Node{
		func(ctx context.Context) h.Node {
			return design.Filters(ctx, p.rc, design.FiltersOpts{
				Search: kit.Msg("web.transactions.search"), KeepSearch: true, Filters: p.filters(ctx), Ready: p.choicesReady, Views: p.saved(ctx),
				Matches: design.Field(p.data, func(s sheet) string { return design.Plural(ctx, "web.transactions.matches", s.Count) }),
			})
		},
		p.order,
		func(ctx context.Context) h.Node { return p.useAllButton(ctx, s) },
		func(context.Context) h.Node {
			// It follows the data and not the address, so that a selection comes and goes with its list.
			return h.Key(func(t *rx.Track) layout {
				s := s(t)
				if !s.CanEdit {
					return calendar
				}
				return s.look.layout
			}, func(ctx context.Context, mode layout) h.Node {
				p.chosen, p.reviewChosen = nil, nil
				switch mode {
				case listing:
					p.chosen = design.NewSelection(ctx, func(t *rx.Track) []string { return listed(s(t)) })
					p.chosen.Says = p.sumOf(ctx, p.chosen)
					// On a phone the menu of the page has it, so that the search has room. A table always
					// shows its boxes.
					return h.If(func(t *rx.Track) bool { return !p.phone(t) && !s(t).look.table() }, p.chosen.Button)
				case reviewing:
					p.reviewChosen = design.NewSelection(ctx, func(t *rx.Track) []string { return reviewShopIDs(s(t)) })
					p.reviewChosen.Says = p.reviewSumOf(ctx, p.reviewChosen)
					return h.If(func(t *rx.Track) bool { return !p.phone(t) && !s(t).look.reviewTable() }, p.reviewChosen.Button)
				}
				return h.Fragment()
			})
		},
	}})
}

// flowBar puts the main transaction kinds (all, money out, money in, transfers) one press away so
// people can separate spending, income and transfers at a glance without opening the filter drawer.
func (p *ledger) flowBar(ctx context.Context) h.Node {
	type choice struct {
		flow  transactions.Flow
		label string
	}
	choices := []choice{
		{"", "web.transactions.flow.all"},
		{transactions.Out, "web.transactions.flow.out"},
		{transactions.In, "web.transactions.flow.in"},
		{transactions.Moved, "web.transactions.flow.moved"},
	}
	return h.If(func(t *rx.Track) bool { return p.look(t).layout != reviewing }, func(ctx context.Context) h.Node {
		return h.Key(func(t *rx.Track) transactions.Flow { return p.look(t).view().Flow }, func(ctx context.Context, current transactions.Flow) h.Node {
			items := make([]func(context.Context) h.Node, 0, len(choices))
			for _, c := range choices {
				flow, label := c.flow, c.label
				active := current == flow
				variant := kit.Outline
				if active {
					variant = kit.Secondary
				}
				id := "flow-all"
				if flow != "" {
					id = "flow-" + string(flow)
				}
				pressed := "false"
				if active {
					pressed = "true"
				}
				items = append(items, func(ctx context.Context) h.Node {
					return design.Button(ctx, kit.ButtonOpts{
						Common:  kit.Common{ID: id, Size: kit.SizeSm, Attrs: []h.Item{h.Aria("pressed", pressed)}},
						Label:   kit.Msg(label),
						Variant: variant,
						OnClick: func() {
							next := string(flow)
							if active && flow != "" {
								next = ""
							}
							p.show(map[string]string{flowKey: next, pageKey: ""})
						},
					})
				})
			}
			return h.Div(h.Role("group"), kit.Msg("web.transactions.flow.bar").Attr(ctx, "aria-label"),
				widgets.Stack(ctx, widgets.StackOpts{Row: true, Wrap: true, Gap: widgets.GapXS, Items: items}))
		})
	})
}

// order is the menu of the ways to arrange the page. Its name is the one in use. On a phone its
// entries are in the menu of the page, so that the tools take one line.
func (p *ledger) order(ctx context.Context) h.Node {
	name := func(now look) string {
		if now.layout == calendar {
			return "web.transactions.view.calendar"
		}
		if now.table() {
			return "web.transactions.by.table"
		} else if now.flat() {
			return "web.transactions.sorted." + sortWord(now.sort, now.down)
		}
		return "web.transactions.by." + orderWord(now.by)
	}
	return h.If(func(t *rx.Track) bool { return p.look(t).layout != reviewing && !p.phone(t) }, func(ctx context.Context) h.Node {
		return h.Key(p.wide, func(ctx context.Context, wide bool) h.Node {
			return design.Menu(ctx, widgets.MenuOpts{
				Common: kit.Common{ID: "order"}, Variant: kit.Outline, Items: p.arrangements(wide), Placement: a11y.BottomEnd,
				Label: kit.Fn(func(t *rx.Track) string { design.Tongue(ctx)(t); return i18n.T(ctx, name(p.look(t))) }),
			})
		})
	})
}

// arrangements are the entries of that menu. In a wide window a table takes the place of the days, and
// its headings sort. A list without headings has the ways to sort here.
func (p *ledger) arrangements(wide bool) []widgets.MenuEntry {
	var entries []widgets.MenuEntry
	for _, by := range append([]transactions.By{transactions.ByDay}, orders...) {
		word, table := orderWord(by), wide && by == transactions.ByDay
		if table {
			word = "table"
		} else if by == transactions.ByAmount { // It is one of the ways to sort.
			continue
		}
		entries = append(entries, widgets.MenuEntry{
			ID: word, Label: kit.Msg("web.transactions.by." + word), Radio: true,
			Checked: func(t *rx.Track) bool {
				now := p.look(t)
				return now.layout == listing && (now.by == by && !now.flat() || table && now.table())
			},
			OnSelect: func() {
				p.show(map[string]string{byKey: string(by), sortKey: "", viewKey: "", dayKey: "", pageKey: "", reviewKey: ""})
			},
		})
	}
	if !wide {
		entries = append(entries, p.sortings()...)
	}
	return append(entries, widgets.MenuEntry{
		ID: calendarView, Label: kit.Msg("web.transactions.view.calendar"), Radio: true,
		Checked: func(t *rx.Track) bool { return p.look(t).layout == calendar },
		OnSelect: func() {
			p.show(map[string]string{viewKey: calendarView, byKey: "", sortKey: "", pageKey: "", reviewKey: ""})
		},
	})
}

// sortings are the orders for a list without headings to press.
func (p *ledger) sortings() []widgets.MenuEntry {
	var out []widgets.MenuEntry
	for _, word := range []string{"-day", "day", "payee", "category", "account", "amount", "-amount"} {
		out = append(out, widgets.MenuEntry{
			ID: "sort" + word, Label: kit.Msg("web.transactions.sorted." + word), Radio: true,
			Checked: func(t *rx.Track) bool {
				now := p.look(t)
				return now.flat() && sortWord(now.sort, now.down) == word
			},
			OnSelect: func() {
				p.show(map[string]string{sortKey: word, byKey: "", viewKey: "", dayKey: "", pageKey: "", reviewKey: ""})
			},
		})
	}
	return out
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
			trimmed := strings.TrimSpace(name)
			done := kit.Lit(i18n.T(ctx, "web.filter.saved"))
			for _, other := range p.data.Peek().Views {
				if strings.EqualFold(strings.TrimSpace(other.Name), trimmed) {
					done = kit.Lit(i18n.T(ctx, "web.filter.replaced", design.Named("name", trimmed)))
					break
				}
			}
			p.do.Run(design.RunOpts{Done: done, Do: func(ctx context.Context) (kernel.Receipt, error) { return p.area.SaveView(ctx, id, name, view) }})
		},
		Forget: func(name string) {
			id := named(name).ID
			p.run(ctx, "web.filter.forgotten", func(ctx context.Context) (kernel.Receipt, error) { return p.area.ForgetView(ctx, id) })
		},
		Actions: p.onHome(ctx),
	}
}
