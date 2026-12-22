// SPDX-License-Identifier: MIT

package reports

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/reports"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// choosable says which filters there is something to choose in.
type choosable struct{ members, banks, kinds, accounts bool }

// filters choose whose money the page is about and what it is compared with.
func (r *report) filters(ctx context.Context, page rx.Getter[reports.Page]) h.Node {
	return h.Key(func(t *rx.Track) choosable {
		c := page(t).Choices
		return choosable{members: len(c.Members) > 0, banks: len(c.Banks) > 0, kinds: len(c.Kinds) > 0, accounts: len(c.Accounts) > 0}
	}, func(ctx context.Context, there choosable) h.Node {
		var filters []design.Filter
		add := func(there bool, id string, all string, options func(reports.Choices) []kit.Option) {
			if there {
				filters = append(filters, design.Filter{ID: id, Label: kit.Msg("web.reports.filter." + id), Options: func(t *rx.Track) []kit.Option {
					return append([]kit.Option{{Label: kit.Msg(all)}}, options(page(t).Choices)...)
				}})
			}
		}
		const all = "web.reports.filter.all"
		add(there.members, design.MemberKey, all, func(c reports.Choices) []kit.Option {
			return append(records(c.Members), kit.Option{Value: reports.None, Label: kit.Msg("web.reports.filter.shared")})
		})
		add(there.banks, bankKey, all, func(c reports.Choices) []kit.Option { return records(c.Banks) })
		add(there.kinds, kindKey, all, func(c reports.Choices) []kit.Option {
			options := make([]kit.Option, len(c.Kinds))
			for i, kind := range c.Kinds {
				options[i] = kit.Option{Value: string(kind), Label: kit.Msg("web.reports.kind." + string(kind))}
			}
			return options
		})
		add(there.accounts, accountKey, all, func(c reports.Choices) []kit.Option { return records(c.Accounts) })
		add(true, againstKey, "web.reports.against.usual", func(reports.Choices) []kit.Option {
			var options []kit.Option
			for _, against := range []reports.Against{reports.TimeBefore, reports.YearBefore, reports.Nothing} {
				options = append(options, kit.Option{Value: string(against), Label: kit.Msg("web.reports.against." + string(against))})
			}
			return options
		})
		return design.Filters(ctx, r.rc, design.FiltersOpts{
			Filters: filters, Views: r.views(page),
			Matches: func(t *rx.Track) string { return plural(ctx, "web.reports.filter.matches", page(t).Basis.Transactions) },
		})
	})
}

func records(choices []reports.Choice) []kit.Option {
	options := make([]kit.Option, len(choices))
	for i, choice := range choices {
		options[i] = kit.Option{Value: choice.ID, Label: kit.Lit(choice.Name)}
	}
	return options
}

// views are the saved reports. Names tell them apart, so a view is found by its name.
func (r *report) views(page rx.Getter[reports.Page]) *design.ViewsOpts {
	named := func(name string) reports.SavedView {
		for _, view := range page(rx.Untracked()).Views {
			if view.Name == name {
				return view
			}
		}
		return reports.SavedView{}
	}
	return &design.ViewsOpts{
		Names: func(t *rx.Track) []string {
			var names []string
			for _, view := range page(t).Views {
				names = append(names, view.Name)
			}
			return names
		},
		Active: func(t *rx.Track) string {
			p := page(t)
			for _, view := range p.Views {
				if view.ID == p.ActiveViewID {
					return view.Name
				}
			}
			return ""
		},
		Choose: func(name string) { r.show(lookKeys, viewWords(named(name).View)) },
		Save: func(name string) {
			view := r.asked(rx.Untracked()).view()
			view.Time = page(rx.Untracked()).Span.Time
			r.change.Run(design.RunOpts{Done: kit.Msg("web.reports.saved"), Do: func(ctx context.Context) (kernel.Receipt, error) {
				return r.area.SaveView(ctx, kernel.NewID(), name, view)
			}})
		},
		Forget: func(name string) {
			id := named(name).ID
			r.change.Run(design.RunOpts{Done: kit.Msg("web.reports.forgotten"), Do: func(ctx context.Context) (kernel.Receipt, error) {
				return r.area.ForgetView(ctx, id)
			}})
		},
	}
}

func plural(ctx context.Context, key string, count int, args ...i18n.Arg) string {
	return i18n.Plural(ctx, key, float64(count), append(args, i18n.Int("count", count))...)
}
