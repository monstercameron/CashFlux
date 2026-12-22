// SPDX-License-Identifier: MIT

package categories

import (
	"context"
	"fmt"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel/categories"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

func nameArg(name string) i18n.Arg { return i18n.Str("name", name) }

// category is one category to read: what is in it, and what uses it.
func (p *page) category(ctx context.Context) h.Node {
	open := p.follow(ctx)
	now := func(t *rx.Track) categories.Details { return open(t).details }
	return widgets.Stack(ctx, widgets.StackOpts{Items: []func(context.Context) h.Node{
		func(context.Context) h.Node {
			return h.Key(func(t *rx.Track) bool { return now(t).CanEdit }, func(ctx context.Context, canEdit bool) h.Node {
				return p.actions(ctx, now(rx.Untracked()), canEdit)
			})
		},
		func(context.Context) h.Node {
			listed := func(t *rx.Track) bool { d := now(t); return len(d.In) > 0 || len(d.Uses) > 0 }
			return h.If(listed, func(ctx context.Context) h.Node {
				return design.Rows(ctx, design.RowsOpts{Plain: true, Label: kit.Msg("web.categories.one.about"), Groups: func(t *rx.Track) []design.Group { return p.about(ctx, now(t)) }})
			})
		},
		func(context.Context) h.Node {
			return h.If(func(t *rx.Track) bool { return now(t).Tax != nil }, func(ctx context.Context) h.Node { return taxes(ctx, now) })
		},
	}})
}

func (p *page) actions(ctx context.Context, d categories.Details, canEdit bool) h.Node {
	transactions := pageOf("/transactions", "category", d.ID, "from", d.Since.Format(dayWord), "to", d.Today.Format(dayWord))
	buttons := []func(context.Context) h.Node{func(ctx context.Context) h.Node {
		return kit.Button(ctx, kit.ButtonOpts{Label: kit.Msg("web.categories.do.transactions"), Variant: kit.Secondary, OnClick: func() { p.rc.Navigate(transactions) }})
	}}
	if canEdit {
		buttons = append([]func(context.Context) h.Node{func(ctx context.Context) h.Node {
			return kit.Button(ctx, kit.ButtonOpts{Label: kit.Msg("web.categories.do.edit"), OnClick: func() { p.open(panel{verb: editVerb, id: d.ID}) }})
		}}, buttons...)
	}
	return widgets.Stack(ctx, widgets.StackOpts{Row: true, Wrap: true, Items: buttons})
}

// about lists what is in a category and what uses it, each only when there is something.
func (p *page) about(ctx context.Context, d categories.Details) []design.Group {
	var out []design.Group
	if len(d.In) > 0 {
		in := design.Group{ID: "in", Title: i18n.T(ctx, "web.categories.one.in")}
		for _, c := range d.In {
			in.Rows = append(in.Rows, p.row(ctx, d.CanEdit, c))
		}
		out = append(out, in)
	}
	if len(d.Uses) > 0 {
		out = append(out, design.Group{ID: "used", Title: i18n.T(ctx, "web.categories.one.used"), Rows: uses(ctx, d)})
	}
	return out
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
			row.Title = i18n.Plural(ctx, "web.categories.use.rules", float64(use.Count), i18n.Int("count", use.Count))
			row.Detail, row.Href = "", pageOf("/rules", "category", d.ID)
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

// lineName is a line of Schedule C in words. Its number is left out, because it differs from year to
// year while what is saved stays the same.
func lineName(line string) kit.Text {
	if line == "" {
		return kit.Msg("web.categories.tax.noLine")
	}
	return kit.Msg("web.categories.line." + line)
}
