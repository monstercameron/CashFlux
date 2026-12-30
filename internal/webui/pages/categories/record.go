// SPDX-License-Identifier: MIT

package categories

import (
	"context"
	"fmt"
	"slices"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel/categories"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

func nameArg(name string) i18n.Arg { return design.Named("name", name) }

// category is one category to read: what went to it, what is in it, what uses it and its taxes.
func (p *page) category(ctx context.Context) h.Node {
	open := p.follow(ctx)
	now := func(t *rx.Track) categories.Details { return open(t).details }
	// The buttons are drawn again only when others are needed, so that the focus stays on them.
	type offer struct{ canEdit, budget, used bool }
	return h.Key(func(t *rx.Track) offer {
		d := now(t)
		return offer{canEdit: d.CanEdit, budget: d.Kind == categories.Spending && !d.Budgeted, used: d.Used}
	}, func(ctx context.Context, can offer) h.Node {
		d := now(rx.Untracked())
		o := design.RecordOpts{
			Answer: func(t *rx.Track) []design.Sentence { return went(ctx, now(t)) },
			Actions: []widgets.Action{{
				ID: "transactions", Label: kit.Msg("web.categories.do.transactions"),
				Href: pageOf("/transactions", "category", d.ID, "from", d.Since.Format(dayWord), "to", d.Today.Format(dayWord)),
			}},
			Sections: p.sections(ctx, now),
		}
		if can.canEdit {
			o.Main = &widgets.Action{ID: "edit", Label: kit.Msg("web.categories.do.edit"), OnClick: func() { p.open(panel{verb: editVerb, id: d.ID}) }}
			o.More = p.rarer(ctx, func() categories.Category { return now(rx.Untracked()).Category }, can.budget)
		}
		return design.Record(ctx, o)
	})
}

// rarer is the menu of a category in its drawer: that of its row without Edit, which is a button
// there, and what other pages can do with it.
func (p *page) rarer(ctx context.Context, now func() categories.Category, budget bool) []widgets.MenuEntry {
	add := func(id, path string) widgets.MenuEntry {
		return widgets.MenuEntry{ID: id, Label: kit.Msg("web.categories.do." + id), OnSelect: func() {
			p.rc.Navigate(pageOf(path, design.OpenKey, design.OpenNew, categoryKey, now().ID))
		}}
	}
	out := []widgets.MenuEntry{add("rule", "/rules")}
	if budget {
		out = append(out, add("budget", "/budgets"))
	}
	return append(append(out, widgets.MenuEntry{Separator: true}), p.menu(ctx, now)[1:]...)
}

// went says what a category stands for in the last 12 months.
func went(ctx context.Context, d categories.Details) []design.Sentence {
	name, amount := design.Word("name", d.Name), design.Figure("amount", design.AmountText(d.Total.Amount), design.Plain)
	var out []design.Sentence
	switch {
	case d.Activity == categories.Untouched:
		out = append(out, design.Say("web.categories.one.never", name))
	case d.Activity == categories.Dormant:
		out = append(out, design.Say("web.categories.one.last", name, design.Word("month", design.Month(d.LastUsed))))
	case unknown(d.Total): // the last sentence says why there is no amount
	case d.Activity == categories.CameBack && d.Kind == categories.Income:
		out = append(out, design.Say("web.categories.one.gave", amount, name))
	case d.Activity == categories.CameBack:
		out = append(out, design.Say("web.categories.one.back", amount, name))
	case d.Count == 0 && d.AllBack && d.Kind == categories.Income:
		out = append(out, design.Say("web.categories.one.allGave", name))
	case d.Count == 0 && d.AllBack:
		out = append(out, design.Say("web.categories.one.allBack", name))
	case d.Count == 0:
		out = append(out, design.Say("web.categories.one.noneCounted", name))
	case d.Kind == categories.Income:
		out = append(out, design.Say("web.categories.one.earned", amount, name))
	default:
		out = append(out, design.Say("web.categories.one.spent", amount, name))
	}
	if d.Own != nil && !unknown(*d.Own) {
		out = append(out, design.Say("web.categories.one.own", design.Word("amount", design.AmountText(d.Own.Amount)), name))
	}
	if d.Other != nil && !unknown(*d.Other) && !d.Other.Amount.IsZero() {
		key := "web.categories.one.otherIn"
		if d.Kind == categories.Income {
			key = "web.categories.one.otherOut"
		}
		out = append(out, design.Say(key, design.Word("amount", design.AmountText(d.Other.Amount))))
	}
	missing := d.Total.Missing
	if d.Other != nil && !d.Other.Complete() {
		missing = slices.Compact(slices.Sorted(slices.Values(slices.Concat(missing, d.Other.Missing))))
	}
	if len(missing) > 0 {
		out = append(out, design.Say("web.categories.answer.rate", design.Word("currencies", design.Listed(ctx, missing))))
	}
	return out
}

// sections are what is in a category, what uses it and its taxes, each only when there is something.
func (p *page) sections(ctx context.Context, now rx.Getter[categories.Details]) []design.Section {
	list := func(title string, of func(categories.Details) []design.Row) design.Section {
		return design.Section{
			Title: kit.Msg(title), When: func(t *rx.Track) bool { return len(of(now(t))) > 0 },
			Body: func(ctx context.Context) h.Node {
				return design.Rows(ctx, design.RowsOpts{Plain: true, Label: kit.Msg(title), Rows: func(t *rx.Track) []design.Row { return of(now(t)) }})
			},
		}
	}
	return []design.Section{
		list("web.categories.one.in", func(d categories.Details) []design.Row {
			out := make([]design.Row, len(d.In))
			for i, c := range d.In {
				out[i] = p.row(ctx, showing{canEdit: d.CanEdit, all: true}, c)
			}
			return out
		}),
		list("web.categories.one.used", func(d categories.Details) []design.Row { return uses(ctx, d) }),
		{
			Title: kit.Msg("web.categories.one.taxes"), When: func(t *rx.Track) bool { return now(t).Tax != nil },
			Body: func(ctx context.Context) h.Node { return taxes(ctx, now) },
		},
	}
}

// places are the pages that show one of the things that use a category.
var places = map[categories.UseKind]string{
	categories.UsedByBudget: "/budgets", categories.UsedByGoal: "/goals", categories.UsedByBill: "/recurring",
}

func uses(ctx context.Context, d categories.Details) []design.Row {
	out := make([]design.Row, len(d.Uses))
	for i, use := range d.Uses {
		row := design.Row{ID: string(use.Kind) + use.ID, Title: use.Name, Detail: i18n.T(ctx, "web.categories.use."+string(use.Kind))}
		switch {
		case use.Kind == categories.UsedByRules:
			row.Title = design.Plural(ctx, "web.categories.use.rules", use.Count)
			row.Detail, row.Href = "", pageOf("/rules", "category", d.ID)
		case use.Kind == categories.UsedByWorkflow && use.ID != "":
			row.Href = pageOf("/studio", "view", "workflows", design.OpenKey, use.ID)
		case use.Name == "":
			row.Title, row.Detail = row.Detail, ""
		case places[use.Kind] != "":
			row.Href = pageOf(places[use.Kind], design.OpenKey, use.ID)
		}
		out[i] = row
	}
	return out
}

func taxes(ctx context.Context, now rx.Getter[categories.Details]) h.Node {
	return h.Key(func(t *rx.Track) string { tax := now(t).Tax; return fmt.Sprint(tax.Deductible, tax.Line, tax.Sum) }, func(ctx context.Context, _ string) h.Node {
		tax := now(rx.Untracked()).Tax
		fact := func(key string, value kit.Text) widgets.Description {
			return widgets.Description{Term: kit.Msg("web.categories.tax." + key), Value: value}
		}
		if !tax.Deductible {
			return widgets.Descriptions(ctx, widgets.DescriptionsOpts{Inline: true, Items: []widgets.Description{fact("is", kit.Msg("web.categories.tax.no"))}})
		}
		items := []widgets.Description{fact("is", kit.Msg("web.categories.tax.yes")), fact("line", lineName(tax.Line))}
		if tax.Sum != nil {
			sum := fact("sum", kit.Text{})
			sum.Content = func(ctx context.Context) h.Node {
				return design.Total(ctx, *tax.Sum, design.AmountOpts{Value: tax.Sum.Amount})
			}
			items = append(items, sum)
		}
		return widgets.Descriptions(ctx, widgets.DescriptionsOpts{Inline: true, Items: items})
	})
}

// lineName is a line of Schedule C with its number on the form of this year.
func lineName(line categories.TaxLine) kit.Text {
	if line.Key == "" {
		return kit.Msg("web.categories.tax.noLine")
	}
	return kit.Msg("web.categories.line."+line.Key, i18n.Str("line", line.Number))
}
