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
	return design.Panel(ctx, widgets.PanelOpts{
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
	case free == nil || spare(page): // the page says at its top what has no job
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
			return design.Button(ctx, kit.ButtonOpts{
				Common: kit.Common{ID: id, Size: kit.SizeSm}, Label: kit.Msg(key), Variant: kit.Outline, Href: href, OnClick: click,
			})
		}
	}
	return widgets.Stack(ctx, widgets.StackOpts{Row: true, Wrap: true, Gap: widgets.GapXS, Items: []func(context.Context) h.Node{
		button("saving-accounts", "web.budgets.plan.accounts", "", func() { p.open(panel{verb: openVerb, id: savingID}) }),
	}})
}

// around is what the budgets do not say: the money that none of them counts, and how the plan
// compares with the income.
func (p *plan) around(_ context.Context, page rx.Getter[budgets.Page]) h.Node {
	some := func(t *rx.Track) bool { now := page(t); return len(now.Untracked) > 0 || !now.Unbudgeted.Complete() }
	// Without a budget there is no plan to compare with the income, unless money is set aside already.
	planned := func(t *rx.Track) bool { return !p.bare(t) || !page(t).Saved.Amount.IsZero() }
	panel := func(context.Context) h.Node {
		return h.If(planned, func(ctx context.Context) h.Node { return p.panel(ctx, page) })
	}
	return h.IfElse(some, func(ctx context.Context) h.Node {
		return stack(ctx, func(ctx context.Context) h.Node { return p.unbudgeted(ctx, page) }, panel)
	}, panel)
}

// unbudgeted lists where money went that no budget counts.
func (p *plan) unbudgeted(ctx context.Context, page rx.Getter[budgets.Page]) h.Node {
	return design.Rows(ctx, design.RowsOpts{
		Label: kit.Msg("web.budgets.none.title"), Title: kit.Msg("web.budgets.none.title"),
		Total: func(t *rx.Track) *kernel.Total { total := page(t).Unbudgeted; return &total },
		Rows: func(t *rx.Track) []design.Row {
			untracked := page(t).Untracked
			rows := make([]design.Row, len(untracked))
			for i, spending := range untracked {
				rows[i] = p.spendingRow(ctx, spending)
			}
			return rows
		},
	})
}

func (p *plan) spendingRow(ctx context.Context, spending budgets.Untracked) design.Row {
	row := design.Row{ID: spending.CategoryID, Title: spending.Name, Total: &kernel.Total{Amount: spending.Spent}}
	if spending.CategoryID == "" {
		row.ID, row.Title = "none", i18n.T(ctx, "web.budgets.none.category")
		row.Actions = []widgets.Action{{ID: "sort", Label: kit.Msg("web.budgets.none.sort"), Variant: kit.Ghost, Href: "/transactions?category=none"}}
		return row
	}
	if spending.FromGoals.IsPositive() {
		row.Facts = append(row.Facts, design.Fact{Text: i18n.T(ctx, "web.budgets.none.goals", i18n.Str("amount", design.AmountText(spending.FromGoals)))})
	}
	for _, passed := range spending.PassedOver {
		row.Facts = append(row.Facts, design.Fact{Text: i18n.T(ctx, "web.budgets.none."+string(passed.Why), i18n.Str("budget", passed.Name),
			i18n.Str("owner", passed.OwnerName), i18n.Str("day", design.Day(ctx, passed.From, p.kernel.Today())))})
	}
	if p.canEdit() {
		row.Actions = []widgets.Action{p.settles(spending)}
	}
	return row
}

// settles is what makes a budget count the spending: one that counts only its owner's counts
// everyone's from then on, one that starts later is opened, and without either there is a new one.
func (p *plan) settles(spending budgets.Untracked) widgets.Action {
	for _, passed := range spending.PassedOver {
		switch passed.Why {
		case budgets.OwnersOnly:
			return widgets.Action{ID: "everyone", Label: kit.Msg("web.budgets.none.everyone"), Variant: kit.Ghost, Busy: p.do.IsBusy, OnClick: func() { p.countEveryone(passed) }}
		case budgets.StartsLater:
			return widgets.Action{ID: "see", Label: kit.Msg("web.budgets.picture.open"), Variant: kit.Ghost, Href: panel{verb: openVerb, id: passed.BudgetID}.href()}
		}
	}
	add := panel{verb: openVerb, id: design.OpenNew, category: spending.CategoryID}
	return widgets.Action{ID: "give", Label: kit.Msg("web.budgets.none.give"), Variant: kit.Ghost, Href: add.href()}
}

func (p *plan) countEveryone(passed budgets.PassedOver) {
	day := p.view(rx.Untracked()).From
	p.do.Run(design.RunOpts{
		Done: kit.Msg("web.budgets.none.counted", i18n.Str("budget", passed.Name)),
		Do: func(ctx context.Context) (kernel.Receipt, error) {
			form, err := p.area.Form(ctx, passed.BudgetID, day)
			if err != nil {
				return kernel.Receipt{}, err
			}
			form.OwnerID = budgets.Shared
			return p.area.Edit(ctx, budgets.Edit{Draft: form.Draft, Stamp: form.Stamp})
		},
	})
}
