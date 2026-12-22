// SPDX-License-Identifier: MIT

package health

import (
	"context"
	"strconv"

	"github.com/monstercameron/GoWebFrameWerks/i18n"

	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel/health"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// part words one thing the score is made of. Each function gets the page, because the evidence of every
// kind has a type of its own.
type part struct {
	// gap says it as the biggest gap, is in a few words for its row, and says in a sentence for its
	// drawer.
	gap, says func(context.Context, health.Page) design.Sentence
	is        func(context.Context, health.Page) string
	// worked is how the figure is worked out, and notes what one has to know about that.
	worked func(context.Context, health.Page) []line
	notes  func(context.Context, health.Page) []string
	// short is what is missing to a good figure.
	short func(health.Page) *money.Money
	lists []list
	// actions open the records behind it.
	actions func(health.Page) []widgets.Action
}

// list is a list of records in a drawer, there while it has rows.
type list struct {
	title string
	rows  func(context.Context, health.Page) []design.Row
}

var parts = map[health.FactorKind]part{
	health.KeptFactor: {
		gap: sentence(keptKey("web.health.gap.kept."), keptWords), says: sentence(keptKey("web.health.kept.says."), keptWords),
		is:     text(keptKey("web.health.kept.is."), keptWords),
		worked: keptWorked, notes: keptNotes,
		short:   func(p health.Page) *money.Money { return have(p.Kept).Short },
		lists:   []list{{"web.health.kept.months", monthRows}, {"web.health.kept.higher", habitRows}},
		actions: keptActions,
	},
	health.ReserveFactor: {
		gap: sentence(reserveKey("web.health.gap.reserve."), reserveWords), says: sentence(reserveKey("web.health.reserve.says."), reserveWords),
		is: text(reserveKey("web.health.reserve.is."), reserveWords),
		worked: func(ctx context.Context, p health.Page) []line {
			r := have(p.Reserve)
			return []line{amountLine(ctx, "web.health.reserve.cash", r.Cash), amountLine(ctx, "web.health.reserve.month", r.Month),
				{i18n.T(ctx, "web.health.reserve.lasts"), design.Months(ctx, r.Tenths)}}
		},
		notes: func(ctx context.Context, p health.Page) []string {
			return []string{average(ctx, p), i18n.T(ctx, "web.health.reserve.loans")}
		},
		short: func(p health.Page) *money.Money { return have(p.Reserve).Short },
		lists: []list{{"web.health.accounts", func(_ context.Context, p health.Page) []design.Row {
			return itemRows(have(p.Reserve).Accounts, func(id string) string { return at("/accounts", design.OpenKey, id) })
		}}},
		actions: opens("accounts", "/accounts"),
	},
	health.PaymentsFactor: {
		gap: sentence(paymentsKey("web.health.gap.payments."), paymentsWords), says: sentence(paymentsKey("web.health.payments.says."), paymentsWords),
		is: text(paymentsKey("web.health.payments.is."), paymentsWords),
		worked: func(ctx context.Context, p health.Page) []line {
			d := have(p.Payments)
			out := []line{amountLine(ctx, "web.health.payments.month", d.Month), amountLine(ctx, "web.health.payments.income", d.Income)}
			if d.Case == health.Pays {
				out = append(out, line{i18n.T(ctx, "web.health.payments.share"), design.Percent(d.Percent)})
			}
			return out
		},
		notes:   func(ctx context.Context, p health.Page) []string { return []string{average(ctx, p)} },
		short:   func(p health.Page) *money.Money { return have(p.Payments).Short },
		lists:   []list{{"web.health.payments.list", debtRows}},
		actions: opens("debts", "/debt"),
	},
	health.BudgetsFactor: {
		gap: countBudgets("web.health.gap.budgets"), says: countBudgets("web.health.budgets.says"),
		is: budgetsOver,
		worked: func(ctx context.Context, p health.Page) []line {
			b := have(p.Budgets)
			return []line{{i18n.T(ctx, "web.health.budgets.kept"), strconv.Itoa(b.Kept)}, {i18n.T(ctx, "web.health.budgets.count"), strconv.Itoa(b.Count)}}
		},
		notes: func(ctx context.Context, p health.Page) []string {
			if have(p.Budgets).Last {
				return []string{i18n.T(ctx, "web.health.budgets.last")}
			}
			return []string{i18n.T(ctx, "web.health.budgets.now")}
		},
		short:   func(health.Page) *money.Money { return nil },
		lists:   []list{{"web.health.budgets.list", overRows}},
		actions: func(p health.Page) []widgets.Action { return []widgets.Action{link("budgets", budgetsOf(p, ""))} },
	},
	health.CardsFactor: {
		gap: sentence(always("web.health.gap.cards"), cardWords), says: sentence(always("web.health.cards.says"), cardWords),
		is: text(always("web.health.cards.is"), cardWords),
		worked: func(ctx context.Context, p health.Page) []line {
			c := have(p.Cards)
			return []line{amountLine(ctx, "web.health.cards.owed", c.Owed), amountLine(ctx, "web.health.cards.limits", c.Limits),
				{i18n.T(ctx, "web.health.cards.share"), design.Percent(c.Percent)}}
		},
		notes:   func(context.Context, health.Page) []string { return nil },
		short:   func(p health.Page) *money.Money { return have(p.Cards).Short },
		lists:   []list{{"web.health.cards.list", cardRows}},
		actions: opens("credit", "/debt?view=credit"),
	},
	health.WorthFactor: {
		gap: sentence(worthKey("web.health.gap.worth."), worthWords), says: sentence(worthKey("web.health.worth.says."), worthWords),
		is: text(worthKey("web.health.worth.is."), worthWords),
		worked: func(ctx context.Context, p health.Page) []line {
			w := have(p.Worth)
			return []line{{i18n.T(ctx, "web.health.worth.start", i18n.Str("day", design.Day(ctx, w.Day, p.Today))), design.AmountText(w.Before)},
				amountLine(ctx, "web.health.worth.today", w.Now)}
		},
		notes:   func(context.Context, health.Page) []string { return nil },
		short:   func(p health.Page) *money.Money { return have(p.Worth).Short },
		actions: opens("worth", "/networth?months=6"),
	},
}

// have reads evidence that is gone for a moment while a drawer closes.
func have[T any](evidence *T) T {
	if evidence == nil {
		var none T
		return none
	}
	return *evidence
}

type (
	keyed func(health.Page) string
	words func(context.Context, health.Page) []design.Part
)

// sentence words the evidence with the message that key picks for its case.
func sentence(key keyed, values words) func(context.Context, health.Page) design.Sentence {
	return func(ctx context.Context, p health.Page) design.Sentence { return design.Say(key(p), values(ctx, p)...) }
}

func text(key keyed, values words) func(context.Context, health.Page) string {
	return func(ctx context.Context, p health.Page) string { return sentence(key, values)(ctx, p).String(ctx) }
}

func always(key string) keyed { return func(health.Page) string { return key } }
