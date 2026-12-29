// SPDX-License-Identifier: MIT

package budgets

import (
	"context"
	"time"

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
		now := page(t)
		pool := now.Pool
		if pool == nil {
			return nil // another method was chosen, and its page takes over
		}
		return groups(
			p.everydayGroup(ctx, pool, now.CanEdit),
			design.Group{ID: "bills", Title: i18n.T(ctx, "web.budgets.flex.bills"), Rows: each(ctx, pool.Fixed, billRow)},
			design.Group{ID: "irregular", Title: i18n.T(ctx, "web.budgets.flex.irregular"), Rows: each(ctx, pool.SetAside, irregularRow)},
		)
	}})
}

// everydayGroup is the one amount and where it went.
func (p *plan) everydayGroup(ctx context.Context, pool *budgets.Pool, canEdit bool) design.Group {
	group := design.Group{ID: everydayID, Title: design.BudgetName(ctx, everydayID, "")}
	if canEdit && pool.Target.IsPositive() { // Until there is an amount the answer above asks for it.
		group.Action = &widgets.Action{ID: "change", Label: kit.Msg("web.budgets.flex.change"), Variant: kit.Ghost, Href: panel{verb: openVerb, id: everydayID}.href()}
	}
	// The kernel judges the amount like that of a budget, so it reads like one.
	line := budgets.Line{Standing: pool.Standing, By: pool.By, Limit: pool.Target, Spent: pool.Spent, Left: pool.Left, Percent: pool.Percent,
		Elapsed: pool.Elapsed, Day: pool.Day, Days: pool.Days, DaysLeft: pool.DaysLeft, Period: budgets.Monthly}
	if pool.Standing != budgets.Unknown {
		text, tone := rowReading(ctx, line)
		row := design.Row{ID: "pool", Title: progress(ctx, line), Reading: text, Detail: standingNote(ctx, line.Standing), Tone: tone, Meter: meter(ctx, line, tone)}
		if pool.OnlyNow {
			if row.Detail != "" {
				row.Detail += " · " + p.exception(ctx, *pool)
			} else {
				row.Detail = p.exception(ctx, *pool)
			}
		}
		group.Rows = append(group.Rows, row)
	}
	for _, spending := range pool.Everyday {
		row := design.Row{ID: "at-" + spending.CategoryID, Title: spending.Name, Sign: sign(spending.Icon), Total: &kernel.Total{Amount: spending.Spent, Missing: spending.Missing}}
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
	row := design.Row{ID: bill.CategoryID, Title: bill.Name, Sign: sign(bill.Icon), Total: &kernel.Total{Amount: bill.Paid, Missing: bill.Missing}}
	switch {
	case bill.Done && bill.Paid.IsZero(): // It was paid in another month, or somebody marked it.
		row.Detail = i18n.T(ctx, "web.budgets.flex.settled")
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
	row := design.Row{ID: cost.CategoryID, Title: cost.Name, Sign: sign(cost.Icon), Total: &kernel.Total{Amount: cost.Spent, Missing: cost.Missing}}
	if cost.Monthly.IsZero() {
		row.Detail = i18n.T(ctx, "web.budgets.flex.noAside")
	} else {
		row.Detail = i18n.T(ctx, "web.budgets.flex.aside", i18n.Str("amount", design.AmountText(cost.Monthly)))
	}
	return row
}

// exception says that the amount is for one month, and what is usual.
func (p *plan) exception(ctx context.Context, pool budgets.Pool) string {
	month := i18n.Str("month", design.Month(p.view(rx.Untracked()).From))
	if pool.Usual.IsZero() {
		return i18n.T(ctx, "web.budgets.flex.onlyNow", month)
	}
	return i18n.T(ctx, "web.budgets.flex.usually", month, i18n.Str("amount", design.AmountText(pool.Usual)))
}

// everydayDraft is the form for the one amount, and for how long it counts.
type everydayDraft struct {
	Amount *money.Money
	For    string
}

func (p *plan) everyday(ctx context.Context) h.Node {
	return design.Anew(ctx, design.Field(p.data, func(page budgets.Page) budgets.Page { return page }), func(a, b budgets.Page) bool {
		return a.From.Equal(b.From) && a.Base == b.Base && design.Same(a.Pool, b.Pool)
	}, p.everydayForm)
}

func (p *plan) everydayForm(ctx context.Context, page budgets.Page) h.Node {
	draft := everydayDraft{For: always}
	if pool := page.Pool; pool != nil {
		// Monthly, not Target: that is only the part of the days in view.
		if !pool.Monthly.IsZero() {
			draft.Amount = &pool.Monthly
		}
		if pool.OnlyNow {
			draft.For = once
		}
	}
	length := []kit.Option{{Value: once, Label: during(ctx, "web.budgets.all.once", page.From)}, {Value: always, Label: during(ctx, "web.budgets.all.always", page.From)}}
	return design.Editor(ctx, design.EditorOpts[everydayDraft]{
		Initial: draft, Stored: page.Pool != nil, Close: p.back,
		Fields: func(model *validate.TypedForm[everydayDraft]) []widgets.FormField[everydayDraft] {
			return []widgets.FormField[everydayDraft]{design.AmountInput(model,
				widgets.Field{Name: "amount", Label: kit.Msg("web.budgets.flex.amount"), Help: kit.Msg("web.budgets.flex.help")},
				func(d everydayDraft) *money.Money { return d.Amount }, func(d *everydayDraft, v *money.Money) { d.Amount = v },
				func(everydayDraft) string { return page.Base }),
				design.ChoiceInput(model, widgets.Field{Name: "for", Label: kit.Msg("web.budgets.move.for"), Help: kit.Msg("web.budgets.flex.earlier")},
					func(d everydayDraft) string { return d.For }, func(d *everydayDraft, v string) { d.For = v }, length)}
		},
		SaveLabel: kit.Msg("web.budgets.flex.save"), Saved: kit.Msg("web.budgets.flex.saved"),
		Save: func(ctx context.Context, d everydayDraft) (kernel.Receipt, error) {
			amount := budgets.FlexAmount{Day: page.From, Amount: money.Zero(page.Base), ForGood: d.For == always}
			if d.Amount != nil {
				amount.Amount = *d.Amount
			}
			return p.area.SetFlexAmount(ctx, amount)
		},
	})
}

// during is a text about the month of a day.
func during(ctx context.Context, key string, day time.Time) kit.Text {
	return design.LiveText(ctx, func() string { return i18n.T(ctx, key, i18n.Str("month", design.Month(day))) })
}
