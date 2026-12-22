// SPDX-License-Identifier: MIT

package budgets

import (
	"context"
	"fmt"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// panel compares the plan with the income. Only people who give every bit of income a job look at
// it daily, so for the others it starts closed.
func (p *plan) panel(ctx context.Context, page rx.Getter[budgets.Page]) h.Node {
	return widgets.Panel(ctx, widgets.PanelOpts{
		Common: kit.Common{ID: "plan"}, HeadingLevel: 2, Collapsible: true, Open: rx.New(page(rx.Untracked()).Method == budgets.ZeroBased),
		Title: kit.Fn(func(t *rx.Track) string { return planTitle(ctx, page(t)) }),
		Body: func(ctx context.Context) h.Node {
			return h.Fragment(
				h.Key(func(t *rx.Track) string { return figures(page(t)) }, func(ctx context.Context, _ string) h.Node {
					return planBody(ctx, page(rx.Untracked()))
				}),
				p.planActions(ctx, page))
		},
	})
}

// planTitle says how the plan and the income compare, or only names the panel when a missing
// exchange rate leaves that open.
func planTitle(ctx context.Context, page budgets.Page) string {
	free := page.Unassigned
	switch {
	case free == nil && complete(page.Income, page.CarriedIn, page.Planned, page.Saved):
		return i18n.T(ctx, "web.budgets.plan.noIncome")
	case free == nil:
		return i18n.T(ctx, "web.budgets.plan.title")
	case free.IsNegative():
		return i18n.T(ctx, "web.budgets.plan.over", i18n.Str("amount", design.AmountText(free.Abs())))
	case free.IsZero():
		return i18n.T(ctx, "web.budgets.plan.full")
	}
	return i18n.T(ctx, "web.budgets.plan.free", i18n.Str("amount", design.AmountText(*free)))
}

func complete(totals ...kernel.Total) bool {
	for _, total := range totals {
		if !total.Complete() {
			return false
		}
	}
	return true
}

// figures tells pages apart whose plans look different.
func figures(page budgets.Page) string {
	free := money.Money{}
	if page.Unassigned != nil {
		free = *page.Unassigned
	}
	return fmt.Sprint(page.Unassigned == nil, free, page.Planned, page.Saved, page.Income, page.CarriedIn, page.Received)
}

func planBody(ctx context.Context, page budgets.Page) h.Node {
	fact := func(key string, total kernel.Total) widgets.Description {
		return widgets.Description{Term: kit.Msg(key), Content: func(ctx context.Context) h.Node { return design.Total(ctx, total, design.AmountOpts{}) }}
	}
	facts := []widgets.Description{fact("web.budgets.plan.budgets", page.Planned), fact("web.budgets.plan.saving", page.Saved)}
	if free := page.Unassigned; free != nil {
		if !free.IsNegative() {
			facts = append(facts, fact("web.budgets.plan.rest", kernel.Total{Amount: *free}))
		} else {
			facts = append(facts, fact("web.budgets.plan.tooMuch", kernel.Total{Amount: free.Abs()}))
		}
	}
	facts = append(facts, fact("web.budgets.plan.income", page.Income))
	if !page.CarriedIn.Amount.IsZero() || !page.CarriedIn.Complete() {
		facts = append(facts, fact("web.budgets.plan.carried", page.CarriedIn))
	}
	if page.Phase != budgets.Future {
		facts = append(facts, fact("web.budgets.plan.received", page.Received))
	}
	return widgets.Descriptions(ctx, widgets.DescriptionsOpts{Inline: true, Items: facts})
}

func (p *plan) planActions(ctx context.Context, page rx.Getter[budgets.Page]) h.Node {
	if !p.canEdit() {
		return h.Fragment()
	}
	button := func(id, key, href string, click func()) func(context.Context) h.Node {
		return func(ctx context.Context) h.Node {
			return kit.Button(ctx, kit.ButtonOpts{
				Common: kit.Common{ID: id, Size: kit.SizeSm}, Label: kit.Msg(key), Variant: kit.Outline, Href: href, OnClick: click,
			})
		}
	}
	free := func(t *rx.Track) bool { amount := page(t).Unassigned; return amount != nil && amount.IsPositive() }
	return widgets.Stack(ctx, widgets.StackOpts{Row: true, Wrap: true, Gap: widgets.GapXS, Items: []func(context.Context) h.Node{
		button("saving-accounts", "web.budgets.plan.accounts", "", func() { p.open(openSaving) }),
		func(context.Context) h.Node {
			return h.If(free, button("allocate", "web.budgets.plan.allocate", "/allocate", nil))
		},
	}})
}

// unbudgeted lists where money went that no budget counts, while there is any.
func unbudgeted(_ context.Context, page rx.Getter[budgets.Page]) h.Node {
	some := func(t *rx.Track) bool { now := page(t); return len(now.Untracked) > 0 || !now.Unbudgeted.Complete() }
	return h.If(some, func(ctx context.Context) h.Node {
		return design.Rows(ctx, design.RowsOpts{
			Label: kit.Msg("web.budgets.none.title"), Title: kit.Msg("web.budgets.none.title"),
			Total: func(t *rx.Track) *kernel.Total { total := page(t).Unbudgeted; return &total },
			Rows: func(t *rx.Track) []design.Row {
				untracked := page(t).Untracked
				rows := make([]design.Row, len(untracked))
				for i, spending := range untracked {
					rows[i] = spendingRow(ctx, spending)
				}
				return rows
			},
		})
	})
}

func spendingRow(ctx context.Context, spending budgets.Untracked) design.Row {
	row := design.Row{ID: spending.CategoryID, Title: spending.Name, Total: &kernel.Total{Amount: spending.Spent}}
	if spending.CategoryID == "" {
		row.ID, row.Title = "none", i18n.T(ctx, "web.budgets.none.category")
		row.Actions = []widgets.Action{{ID: "sort", Label: kit.Msg("web.budgets.none.sort"), Variant: kit.Ghost, Href: "/transactions?category=none"}}
	}
	return row
}
