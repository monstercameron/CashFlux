// SPDX-License-Identifier: MIT

package budgets

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// panel compares the plan with the income, as a list like the one beside it.
func (p *plan) panel(ctx context.Context, page rx.Getter[budgets.Page]) h.Node {
	title := kit.Fn(func(t *rx.Track) string { return planTitle(ctx, page(t)) })
	return design.Rows(ctx, design.RowsOpts{Label: title, Title: title, Rows: func(t *rx.Track) []design.Row { return p.planRows(ctx, page(t)) }})
}

// planTitle says how the plan and the income compare, or only names the panel when a missing
// exchange rate leaves that open.
func planTitle(ctx context.Context, page budgets.Page) string {
	free := page.Unassigned
	switch {
	case page.MemberID != "":
		return i18n.T(ctx, "web.budgets.plan.member", i18n.Str("member", page.Member))
	case free == nil && complete(page.Income, page.CarriedIn, page.Planned, page.Saved):
		return i18n.T(ctx, "web.budgets.plan.noIncome")
	case free == nil || page.Spare(): // the page says at its top what has no job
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

// planRows go from what comes in to what is left of it, and end with what has arrived.
func (p *plan) planRows(ctx context.Context, page budgets.Page) []design.Row {
	row := func(id string, total kernel.Total) design.Row {
		return design.Row{ID: "plan-" + id, Title: i18n.T(ctx, "web.budgets.plan."+id), Total: &total}
	}
	var rows []design.Row
	if page.MemberID == "" {
		rows = append(rows, row("income", page.Income))
	}
	if !page.CarriedIn.Amount.IsZero() || !page.CarriedIn.Complete() {
		rows = append(rows, row("carried", page.CarriedIn))
	}
	saving := row("saving", page.Saved)
	if p.canEdit() {
		saving.Actions = []widgets.Action{{ID: "saving-accounts", Label: kit.Msg("web.budgets.plan.accounts"), Variant: kit.Ghost, Href: panel{verb: openVerb, id: savingID}.href()}}
	}
	rows = append(rows, row("budgets", page.Planned), saving)
	if free := page.Unassigned; free != nil {
		rest := row("rest", kernel.Total{Amount: *free})
		if free.IsNegative() {
			rest = row("tooMuch", kernel.Total{Amount: free.Abs()})
			rest.Tone = design.Bad
		}
		rows = append(rows, rest)
	}
	if once := page.Once; !once.Amount.IsZero() || !once.Complete() {
		more := row("once", once)
		more.Detail = i18n.T(ctx, "web.budgets.plan.once.why", i18n.Str("month", design.Month(page.From)))
		rows = append(rows, more)
	}
	if page.Goals.Amount.IsPositive() || !page.Goals.Complete() {
		goalsRow := row("goals", page.Goals)
		goalsRow.Href = "/goals"
		if page.Goals.Amount.IsPositive() {
			goalsRow.Detail = i18n.T(ctx, "web.budgets.plan.goalsMore", i18n.Str("amount", design.AmountText(page.Goals.Amount)))
			if page.Waiting.Amount.IsPositive() {
				goalsRow.Detail = i18n.T(ctx, "web.budgets.plan.goalsWaiting", i18n.Str("amount", design.AmountText(page.Goals.Amount)),
					i18n.Str("waiting", design.AmountText(page.Waiting.Amount)))
			}
			if !page.Waiting.Complete() {
				goalsRow.Detail += " " + i18n.T(ctx, "web.budgets.answer.partial", i18n.Str("currencies", joinWords(ctx, page.Waiting.Missing)))
			}
		}
		rows = append(rows, goalsRow)
	}
	if page.Phase != budgets.Future {
		received := row("received", page.Received)
		if page.MemberID != "" {
			received.Title = i18n.T(ctx, "web.budgets.plan.received.member", i18n.Str("member", page.Member))
		}
		rows = append(rows, received)
	}
	if page.MemberID != "" {
		rows = append(rows, design.Row{
			ID: "plan-whole", Title: i18n.T(ctx, "web.budgets.plan.whole"), Detail: i18n.T(ctx, "web.budgets.plan.whole.why"),
			Href: pageOf("/budgets", "month", page.From.Format("2006-01")),
		})
	}
	return rows
}

// around is what the budgets do not say: the money that none of them counts, and how the plan
// compares with the income. Wide windows place them side by side; phones put the plan first.
func (p *plan) around(_ context.Context, page rx.Getter[budgets.Page]) h.Node {
	some := func(t *rx.Track) bool { now := page(t); return len(now.Untracked) > 0 || !now.Unbudgeted.Complete() }
	// Without a budget there is no plan to compare with the income, unless money is set aside already.
	planned := func(t *rx.Track) bool { return !p.bare(t) || !page(t).Saved.Amount.IsZero() }
	planCard := func(ctx context.Context) h.Node { return p.panel(ctx, page) }
	unbudgeted := func(ctx context.Context) h.Node { return p.unbudgeted(ctx, page) }
	return h.IfElse(some, func(ctx context.Context) h.Node {
		return h.IfElse(planned, func(ctx context.Context) h.Node {
			return design.BesideAsideFirstWith(ctx, p.wide, unbudgeted, planCard)
		}, unbudgeted)
	}, func(ctx context.Context) h.Node {
		return h.If(planned, planCard)
	})
}

// unbudgeted lists where money went that no budget counts.
func (p *plan) unbudgeted(ctx context.Context, page rx.Getter[budgets.Page]) h.Node {
	title := kit.Fn(func(t *rx.Track) string {
		if now := page(t); now.MemberID != "" {
			return i18n.T(ctx, "web.budgets.none.title.member", i18n.Str("member", now.Member))
		}
		return i18n.T(ctx, "web.budgets.none.title")
	})
	return design.Rows(ctx, design.RowsOpts{
		Label: title, Title: title,
		Total: func(t *rx.Track) *kernel.Total { total := page(t).Unbudgeted; return &total },
		Limit: 5,
		MoreText: func(_ string, count int) string {
			return i18n.Plural(ctx, "web.budgets.none.more", float64(count), design.Count("count", count))
		},
		Rows: func(t *rx.Track) []design.Row {
			now := page(t)
			member := p.rc.Query(t, design.MemberKey)
			rows := make([]design.Row, len(now.Untracked))
			for i, spending := range now.Untracked {
				rows[i] = p.spendingRow(ctx, now, member, spending)
			}
			return rows
		},
	})
}

func (p *plan) spendingRow(ctx context.Context, page budgets.Page, member string, spending budgets.Untracked) design.Row {
	row := design.Row{ID: spending.CategoryID, Title: spending.Name, Sign: sign(spending.Icon), Total: &kernel.Total{Amount: spending.Spent}}
	if spending.CategoryID == "" {
		row.ID, row.Title = "none", i18n.T(ctx, "web.budgets.none.category")
		words := []string{"category", "none", "month", page.From.Format("2006-01")}
		if member != "" {
			words = append(words, design.MemberKey, member)
		}
		row.Actions = []widgets.Action{{ID: "sort", Label: kit.Msg("web.budgets.none.sort"), Variant: kit.Ghost, Href: pageOf("/transactions", words...)}}
		return row
	}
	if spending.FromGoals.IsPositive() {
		row.Facts = append(row.Facts, design.Fact{Text: i18n.T(ctx, "web.budgets.none.goals", i18n.Str("amount", design.AmountText(spending.FromGoals)))})
	}
	for _, passed := range spending.PassedOver {
		row.Facts = append(row.Facts, design.Fact{Text: i18n.T(ctx, "web.budgets.none."+string(passed.Why), i18n.Str("budget", passed.Name),
			i18n.Str("owner", passed.OwnerName), i18n.Str("day", design.Day(ctx, passed.From, p.today(rx.Untracked()))))})
	}
	if p.canEdit() {
		action := p.settles(spending)
		row.Actions = []widgets.Action{action}
		row.ActionLabels = []kit.Text{kit.Fn(func(t *rx.Track) string {
			return i18n.T(ctx, "web.budgets.none.for",
				i18n.Str("action", action.Label.Getter(ctx)(t)),
				i18n.Str("category", spending.Name))
		})}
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
