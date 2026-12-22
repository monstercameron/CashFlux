// SPDX-License-Identifier: MIT

package recurring

import (
	"context"
	"maps"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/recurring"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// How many rows there are until somebody asks for all.
const (
	firstLate   = 3
	firstRows   = 6
	firstPrices = 3
)

// ahead is what is late and what comes next, with what costs more beside it.
func (p *page) ahead(ctx context.Context, s rx.Getter[sheet]) h.Node {
	nothing := func(t *rx.Track) bool { now := s(t); return now.look.filtered() && len(now.Ahead) == 0 }
	return widgets.Grid(ctx, widgets.GridOpts{Columns: 3, Gap: widgets.GapLG, Items: []widgets.GridItem{
		{Span: 2, Body: func(context.Context) h.Node {
			return h.IfElse(nothing, p.nothingMatches, func(ctx context.Context) h.Node {
				return design.Rows(ctx, design.RowsOpts{
					Label:   kit.Msg("web.recurring.view.ahead"),
					Pointed: p.pointed,
					Groups:  func(t *rx.Track) []design.Group { return p.stretches(ctx, s(t), p.whole.Get(t)) },
				})
			})
		}},
		{Body: func(ctx context.Context) h.Node {
			return widgets.Stack(ctx, widgets.StackOpts{Items: []func(context.Context) h.Node{
				func(ctx context.Context) h.Node {
					return h.If(func(t *rx.Track) bool { return len(s(t).Review.Prices) > 0 }, func(ctx context.Context) h.Node { return p.dearer(ctx, s) })
				},
				func(ctx context.Context) h.Node { return p.eachMonth(ctx, s) },
			}})
		}},
	}})
}

// stretches are the late bills, what comes up to the next income, and what comes from then on.
func (p *page) stretches(ctx context.Context, s sheet, whole map[string]bool) []design.Group {
	out := make([]design.Group, len(s.Ahead))
	for i, stretch := range s.Ahead {
		out[i] = p.stretch(ctx, s, stretch, whole[string(stretch.Kind)])
	}
	return out
}

func (p *page) stretch(ctx context.Context, s sheet, stretch recurring.Stretch, whole bool) design.Group {
	id := string(stretch.Kind)
	out := design.Group{ID: id, Title: i18n.T(ctx, "web.recurring.group."+id, i18n.Str("income", stretch.Income),
		i18n.Str("from", design.Day(ctx, stretch.From, s.Today)), i18n.Str("to", design.Day(ctx, stretch.To, s.Today)))}
	if stretch.Count > 0 || len(stretch.ToPay.Missing) > 0 {
		out.Total = &stretch.ToPay
	}
	dues, first, more := stretch.Dues, firstRows, "web.recurring.group.more"
	switch {
	case stretch.Kind == recurring.StretchLate:
		first, more = firstLate, "web.recurring.group.moreLate"
		out.Count = len(dues)
		out.Action = p.payAll(ctx, s, dues)
	case stretch.Count > 0:
		out.Note = toPay(ctx, stretch)
	case len(dues) == 0:
		out.Note = i18n.T(ctx, "web.recurring.group.nothing")
	}
	// A day stays whole, because its last row says what is left after it.
	for stretch.Kind != recurring.StretchLate && first < len(dues) && dues[first].Day.Equal(dues[first-1].Day) {
		first++
	}
	if n := len(dues) - first; n > 1 && !whole {
		dues = dues[:first]
		out.More = &widgets.Action{ID: "more-" + id, Label: kit.Lit(plural(ctx, more, n)), Variant: kit.Ghost, OnClick: func() { mark(p.whole, id, true) }}
	}
	out.Rows = p.dues(ctx, s, dues)
	return out
}

// toPay says how many payments a stretch has, and how many of them wait for a person: not those that
// are collected or recorded by themselves, nor what is entered already.
func toPay(ctx context.Context, stretch recurring.Stretch) string {
	own := 0
	for _, due := range stretch.Dues {
		if due.Amount.IsNegative() && !due.OutsideCash && due.BillID != "" && !due.PostsItself && !due.PaidByBiller {
			own++
		}
	}
	switch own {
	case stretch.Count:
		return plural(ctx, "web.recurring.group.toPay", own)
	case 0:
		return plural(ctx, "web.recurring.group.none", stretch.Count)
	}
	return plural(ctx, "web.recurring.group.own", stretch.Count, i18n.Int("own", own))
}

// mark notes something about one group.
func mark(groups *rx.Signal[map[string]bool], id string, is bool) {
	now := maps.Clone(groups.Peek())
	now[id] = is
	groups.Set(now)
}

// dearer lists what costs more than the last time. What was cancelled and still charges stands above
// all of it, under the answer.
func (p *page) dearer(ctx context.Context, s rx.Getter[sheet]) h.Node {
	prices := func(t *rx.Track) []recurring.PriceRise { return s(t).Review.Prices }
	return widgets.Panel(ctx, widgets.PanelOpts{Title: kit.Msg("web.recurring.dearer.title"), HeadingLevel: 2, Body: func(ctx context.Context) h.Node {
		return h.Fragment(
			design.Rows(ctx, design.RowsOpts{Plain: true, Label: kit.Msg("web.recurring.dearer.title"), Rows: func(t *rx.Track) []design.Row {
				var out []design.Row
				for _, rise := range prices(t)[:min(len(prices(t)), firstPrices)] {
					out = append(out, priceRow(ctx, rise))
				}
				return out
			}}),
			h.If(func(t *rx.Track) bool { return len(prices(t)) > firstPrices }, func(ctx context.Context) h.Node {
				return kit.Link(ctx, kit.LinkOpts{Label: kit.Fn(func(t *rx.Track) string {
					return plural(ctx, "web.recurring.dearer.more", len(prices(t))-firstPrices)
				}), Href: panel{openVerb, checkID}.href()})
			}))
	}})
}

// eachMonth is what comes in and goes out in an average month.
func (p *page) eachMonth(ctx context.Context, s rx.Getter[sheet]) h.Node {
	return widgets.Panel(ctx, widgets.PanelOpts{
		Title: kit.Msg("web.recurring.month.title"), HeadingLevel: 2,
		HeaderActions: []widgets.Action{{ID: "all", Label: kit.Msg("web.recurring.view.all"), Variant: kit.Ghost, OnClick: func() {
			p.show(map[string]string{viewKey: allView})
		}}},
		Body: func(ctx context.Context) h.Node {
			return figures(ctx, func(t *rx.Track) []figure {
				now := s(t)
				return []figure{{"web.recurring.month.in", now.In.Month}, {"web.recurring.month.out", now.Out.Month}}
			})
		},
	})
}

// figure is a total with its name.
type figure struct {
	name  string
	total kernel.Total
}

func figures(ctx context.Context, all rx.Getter[[]figure]) h.Node {
	return h.Key(func(t *rx.Track) string {
		text := ""
		for _, f := range all(t) {
			text += f.name + design.AmountText(f.total.Amount)
			for _, code := range f.total.Missing {
				text += " " + code
			}
		}
		return text
	}, func(ctx context.Context, _ string) h.Node {
		var items []widgets.Description
		for _, f := range all(rx.Untracked()) {
			items = append(items, widgets.Description{Term: kit.Msg(f.name), Content: func(ctx context.Context) h.Node {
				return design.Total(ctx, f.total, design.AmountOpts{})
			}})
		}
		return widgets.Descriptions(ctx, widgets.DescriptionsOpts{Inline: true, Items: items})
	})
}
