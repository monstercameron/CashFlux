// SPDX-License-Identifier: MIT

package budgets

import (
	"context"
	"reflect"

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

// savings is the drawer that says what each saving account gets a month. Every amount saves when
// its field is left.
func (p *plan) savings(ctx context.Context) h.Node {
	accounts := design.Field(p.data, func(page budgets.Page) []budgets.SavingsAccount { return page.Savings })
	none := func(t *rx.Track) bool { return len(accounts(t)) == 0 }
	return h.IfElse(none, func(ctx context.Context) h.Node {
		return design.EmptyState(ctx, widgets.EmptyOpts{
			Compact: true, HeadingLevel: 3, Title: kit.Msg("web.budgets.save.empty"),
			Actions: []widgets.Action{{ID: "accounts", Label: kit.Msg("web.budgets.save.accounts"), Variant: kit.Secondary, Href: "/accounts"}},
		})
	}, func(ctx context.Context) h.Node {
		list := func(ctx context.Context) h.Node {
			return h.Div(
				design.AmountHead(ctx, kit.Msg("web.budgets.save.colAccount"), kit.Msg("web.budgets.save.colAmount")),
				h.Ul(design.AmountListStyle(), h.Role("list"), kit.Msg("web.budgets.save.title").Attr(ctx, "aria-label"),
					h.ForSlice(accounts, func(a budgets.SavingsAccount) string { return a.ID },
						func(a, b budgets.SavingsAccount) bool { return reflect.DeepEqual(a, b) }, p.savingsAccount)),
			)
		}
		lead := func(ctx context.Context) h.Node {
			return widgets.Stack(ctx, widgets.StackOpts{Gap: widgets.GapSM, Items: []func(context.Context) h.Node{
				func(ctx context.Context) h.Node {
					return design.RecordAnswer(ctx, func(t *rx.Track) []design.Sentence {
						page, _ := p.data.Get(t)
						return savingsSummary(ctx, page)
					})
				},
				p.share,
			}})
		}
		return stack(ctx, lead, list, savingLinks)
	})
}

func savingsSummary(ctx context.Context, page budgets.Page) []design.Sentence {
	out := []design.Sentence{
		design.Say("web.budgets.save.summary", design.Figure("amount", design.AmountText(page.Saved.Amount), design.Plain)),
	}
	switch free := page.Unassigned; {
	case free == nil:
	case free.IsNegative():
		out = append(out, design.Say("web.budgets.save.overIncome", design.Figure("amount", design.AmountText(free.Abs()), design.Bad)))
	case free.IsZero():
		out = append(out, allPlanned(page))
	default:
		out = append(out, design.Say("web.budgets.answer.toPlan", design.Figure("amount", design.AmountText(*free), design.Plain)))
	}
	if len(page.Saved.Missing) > 0 {
		out = append(out, design.Say("web.budgets.answer.partial", design.Word("currencies", design.Listed(ctx, page.Saved.Missing))))
	}
	return out
}

// share offers to divide what is not planned yet over the accounts.
func (p *plan) share(context.Context) h.Node {
	free := func(t *rx.Track) bool {
		page, _ := p.data.Get(t)
		return page.Unassigned != nil && page.Unassigned.IsPositive()
	}
	return h.If(free, func(ctx context.Context) h.Node {
		amount := func(t *rx.Track) string {
			page, _ := p.data.Get(t)
			if page.Unassigned == nil {
				return ""
			}
			return design.AmountText(*page.Unassigned)
		}
		return design.Button(ctx, kit.ButtonOpts{
			Common: kit.Common{ID: "share", Disabled: p.do.IsBusy}, Variant: kit.Secondary, OnClick: func() { p.shareEqually(ctx) },
			Label: kit.Fn(func(t *rx.Track) string {
				return i18n.T(ctx, "web.budgets.save.share", i18n.Str("amount", amount(t)))
			}),
		})
	})
}

func (p *plan) shareEqually(ctx context.Context) {
	page := p.data.Peek()
	if page.Unassigned == nil {
		return
	}
	spread := budgets.Spread{Amount: *page.Unassigned}
	for _, account := range page.Savings {
		spread.Accounts = append(spread.Accounts, budgets.MonthlySavings{AccountID: account.ID, Amount: account.Monthly})
	}
	p.do.Run(design.RunOpts{
		Do:   func(ctx context.Context) (kernel.Receipt, error) { return p.area.SpreadSavings(ctx, spread) },
		Done: kit.Lit(i18n.T(ctx, "web.budgets.save.shared", i18n.Str("amount", design.AmountText(spread.Amount)))),
	})
}

// savingsAccount is one account. Its field follows the data, so that Undo shows in it, and keeps
// what was typed when the kernel refuses it. An empty field says so and saves nothing: no saving
// at all is 0.
func (p *plan) savingsAccount(ctx context.Context, item rx.Read[budgets.SavingsAccount], _ rx.Read[int]) h.Node {
	first := item.Peek()
	code := first.Monthly.Currency
	refused, typed := rx.New(""), rx.New(false)
	save := design.NewCommand(ctx) // its own, because a person is at the next field before this one is saved
	unmatched := func(t *rx.Track) bool { account := item.Get(t); return account.Match != nil && !account.Matched }
	goalText := func(t *rx.Track) string { return forGoal(ctx, item.Get(t)) }
	return h.Li(design.AmountLineStyle(),
		design.RowMeta(ctx,
			h.Strong(h.Text(func(t *rx.Track) string { return item.Get(t).Name })),
			h.If(func(t *rx.Track) bool { return goalText(t) != "" }, func(ctx context.Context) h.Node {
				return design.QuietNote(ctx, kit.Fn(goalText))
			}),
			h.If(unmatched, func(ctx context.Context) h.Node { return h.Div(p.match(ctx, item)) })),
		design.MoneyField(ctx, design.MoneyFieldOpts{
			ID:       "save-" + first.ID,
			Currency: code,
			Label: kit.Fn(func(t *rx.Track) string {
				return i18n.T(ctx, "web.budgets.save.account", design.Named("account", item.Get(t).Name), i18n.Str("currency", code))
			}),
			Value:      func(t *rx.Track) money.Money { return item.Get(t).Monthly },
			ReadOnly:   save.IsBusy,
			Refused:    refused.Get,
			EmptyError: kit.Msg("web.budgets.save.unread"),
			Editing:    typed,
			OnEdit:     func() { refused.Set("") },
			OnCommit: func(amount money.Money) {
				p.saveMonthly(ctx, save, item.Peek(), amount, refused, func() { typed.Set(false) })
			},
		}))
}

func forGoal(ctx context.Context, account budgets.SavingsAccount) string {
	switch {
	case account.GoalName == "":
		return ""
	case account.GoalReached:
		return i18n.T(ctx, "web.budgets.save.reached", design.Named("goal", account.GoalName))
	}
	return i18n.T(ctx, "web.budgets.save.goal", design.Named("goal", account.GoalName))
}

// saveMonthly saves what an account gets, and keeps the reason when the kernel refuses it. Until
// done is called the field belongs to the person.
func (p *plan) saveMonthly(ctx context.Context, save *design.Command, account budgets.SavingsAccount, amount money.Money, refused *rx.Signal[string], done func()) {
	if amount == account.Monthly {
		done()
		return
	}
	problem := design.Use(ctx).Problem
	save.Run(design.RunOpts{
		Do: func(ctx context.Context) (kernel.Receipt, error) {
			return p.area.SetMonthlySavings(ctx, account.ID, amount)
		},
		Done:    kit.Lit(i18n.T(ctx, "web.budgets.save.saved", design.Named("account", account.Name), i18n.Str("amount", design.AmountText(amount)))),
		Then:    func(kernel.Receipt) { done() },
		Invalid: func(problems []kernel.Problem) { refused.Set(problem(&kernel.InvalidError{Problems: problems})) },
	})
}

// match gives the goal behind an account the same monthly amount.
func (p *plan) match(ctx context.Context, item rx.Read[budgets.SavingsAccount]) h.Node {
	return design.Button(ctx, kit.ButtonOpts{
		Common: kit.Common{
			Size:     kit.SizeSm,
			Disabled: p.do.IsBusy,
			Attrs:    []h.Item{design.FlushStart()},
			AriaLabel: kit.Fn(func(t *rx.Track) string {
				a := item.Get(t)
				amount := ""
				if a.Match != nil {
					amount = design.AmountText(*a.Match)
				}
				return i18n.T(ctx, "web.budgets.save.matchAria",
					i18n.Str("amount", amount),
					design.Named("goal", a.GoalName),
					design.Named("account", a.Name))
			}),
		}, Variant: kit.Ghost,
		Label: kit.Fn(func(t *rx.Track) string {
			amount := ""
			if match := item.Get(t).Match; match != nil {
				amount = design.AmountText(*match)
			}
			return i18n.T(ctx, "web.budgets.save.match", i18n.Str("amount", amount))
		}),
		OnClick: func() {
			account := item.Peek()
			if account.Match == nil {
				return
			}
			p.do.Run(design.RunOpts{
				Do: func(ctx context.Context) (kernel.Receipt, error) {
					return p.area.MatchGoal(ctx, account.GoalID, *account.Match)
				},
				Done: kit.Msg("web.budgets.save.matched"),
			})
		},
	})
}

func savingLinks(ctx context.Context) h.Node {
	return design.InlineLinks(ctx,
		design.TextLink(ctx, widgets.Action{ID: "to-accounts", Label: kit.Msg("web.budgets.save.accounts"), Href: "/accounts"}),
		design.TextLink(ctx, widgets.Action{ID: "to-goals", Label: kit.Msg("web.budgets.save.goals"), Href: "/goals"}),
	)
}
