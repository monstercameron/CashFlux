// SPDX-License-Identifier: MIT

package budgets

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/validate"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// flex is the evidence for the method with one amount: bills, and costs that come now and then.
func (p *plan) flex(ctx context.Context, page rx.Getter[budgets.Page]) h.Node {
	return design.Rows(ctx, design.RowsOpts{Label: kit.Msg("web.budgets.title"), Groups: func(t *rx.Track) []design.Group {
		pool := page(t).Pool
		if pool == nil {
			return nil // another method was chosen, and its page takes over
		}
		return groups(
			p.everydayGroup(ctx, pool),
			design.Group{ID: "bills", Title: i18n.T(ctx, "web.budgets.flex.bills"), Rows: each(ctx, pool.Fixed, billRow)},
			design.Group{ID: "irregular", Title: i18n.T(ctx, "web.budgets.flex.irregular"), Rows: each(ctx, pool.SetAside, irregularRow)},
		)
	}})
}

// everydayGroup is the one amount and where it went.
func (p *plan) everydayGroup(ctx context.Context, pool *budgets.Pool) design.Group {
	group := design.Group{ID: "everyday", Title: i18n.T(ctx, "web.budgets.flex.everyday")}
	if p.canEdit() {
		group.Action = &widgets.Action{ID: "change", Label: kit.Msg("web.budgets.flex.change"), Variant: kit.Ghost, Href: panel{verb: openVerb, id: everydayID}.href()}
	}
	// The kernel judges the amount like that of a budget, so it reads like one.
	line := budgets.Line{Standing: pool.Standing, By: pool.By, Limit: pool.Target, Spent: pool.Spent, Left: pool.Left, Percent: pool.Percent,
		Elapsed: pool.Elapsed, Day: pool.Day, Days: pool.Days, DaysLeft: pool.DaysLeft, Period: budgets.Monthly}
	if pool.Standing != budgets.Unknown {
		text, tone := reading(ctx, line)
		group.Rows = append(group.Rows, design.Row{ID: "pool", Title: progress(ctx, line), Reading: text, Tone: tone, Meter: meter(ctx, line, tone)})
	}
	for _, spending := range pool.Everyday {
		row := design.Row{ID: "at-" + spending.CategoryID, Title: spending.Name, Total: &kernel.Total{Amount: spending.Spent}}
		if spending.CategoryID == "" {
			row.Title = i18n.T(ctx, "web.budgets.none.category")
		}
		group.Rows = append(group.Rows, row)
	}
	return group
}

// groups leaves out those without rows.
func groups(all ...design.Group) []design.Group {
	var out []design.Group
	for _, group := range all {
		if len(group.Rows) > 0 {
			out = append(out, group)
		}
	}
	return out
}

func each[T any](ctx context.Context, items []T, row func(context.Context, T) design.Row) []design.Row {
	rows := make([]design.Row, len(items))
	for i, item := range items {
		rows[i] = row(ctx, item)
	}
	return rows
}

func billRow(ctx context.Context, bill budgets.FixedCost) design.Row {
	row := design.Row{ID: bill.CategoryID, Title: bill.Name, Total: &kernel.Total{Amount: bill.Paid}}
	switch {
	case bill.Done:
		row.Detail = i18n.T(ctx, "web.budgets.flex.paid")
	case bill.Expected.IsZero():
		row.Detail = i18n.T(ctx, "web.budgets.flex.noBill")
	default:
		row.Detail = i18n.T(ctx, "web.budgets.flex.expected", i18n.Str("amount", design.AmountText(bill.Expected)))
	}
	return row
}

func irregularRow(ctx context.Context, cost budgets.Irregular) design.Row {
	row := design.Row{ID: cost.CategoryID, Title: cost.Name, Total: &kernel.Total{Amount: cost.Spent}}
	if cost.Monthly.IsZero() {
		row.Detail = i18n.T(ctx, "web.budgets.flex.noAside")
	} else {
		row.Detail = i18n.T(ctx, "web.budgets.flex.aside", i18n.Str("amount", design.AmountText(cost.Monthly)))
	}
	return row
}

// everydayDraft is the form for the one amount.
type everydayDraft struct{ Amount *money.Money }

func (p *plan) everyday(ctx context.Context) h.Node {
	page := p.data.Peek()
	draft := everydayDraft{}
	if page.Pool != nil && !page.Pool.Target.IsZero() {
		draft.Amount = &page.Pool.Target
	}
	return design.Editor(ctx, design.EditorOpts[everydayDraft]{
		Initial: draft, Close: p.close,
		Fields: func(model *validate.TypedForm[everydayDraft]) []widgets.FormField[everydayDraft] {
			return []widgets.FormField[everydayDraft]{design.AmountInput(model,
				widgets.Field{Name: "amount", Label: kit.Msg("web.budgets.flex.amount"), Help: kit.Msg("web.budgets.flex.help")},
				func(d everydayDraft) *money.Money { return d.Amount }, func(d *everydayDraft, v *money.Money) { d.Amount = v },
				func(everydayDraft) string { return page.Base })}
		},
		SaveLabel: kit.Msg("web.budgets.flex.save"), Saved: kit.Msg("web.budgets.flex.saved"),
		Save: func(ctx context.Context, d everydayDraft) (kernel.Receipt, error) {
			if d.Amount == nil {
				return p.area.SetFlexAmount(ctx, budgets.FlexAmount{Day: page.From, Amount: money.Zero(page.Base), ForGood: true})
			}
			return p.area.SetFlexAmount(ctx, budgets.FlexAmount{Day: page.From, Amount: *d.Amount, ForGood: true})
		},
	})
}
