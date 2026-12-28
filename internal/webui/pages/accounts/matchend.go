// SPDX-License-Identifier: MIT

package accounts

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// ending finishes a match, or offers the ways out when it does not add up.
func (m *match) ending(ctx context.Context) h.Node {
	return widgets.Stack(ctx, widgets.StackOpts{Items: []func(context.Context) h.Node{
		func(ctx context.Context) h.Node {
			return m.status(ctx, func(ctx context.Context, now accounts.Reconciliation) string {
				if now.Matches {
					return m.matched(ctx, now)
				}
				return m.gap(ctx, now, "end")
			})
		},
		func(context.Context) h.Node {
			return h.If(func(t *rx.Track) bool { return !m.now(t).Matches }, m.waysOut)
		},
		func(ctx context.Context) h.Node {
			return m.buttons(ctx, func(context.Context) h.Node {
				return h.If(func(t *rx.Track) bool { return m.now(t).Matches }, func(ctx context.Context) h.Node {
					return design.Button(ctx, kit.ButtonOpts{
						Common: kit.Common{ID: "finish"}, Busy: m.do.IsBusy, Label: kit.Msg("web.accounts.match.finish"), OnClick: func() { m.finish(nil) },
					})
				})
			})
		},
	}})
}

// waysOut are what can explain a difference: a missing transaction, one that is wrong, a correction, or a
// note that it stays unexplained.
func (m *match) waysOut(ctx context.Context) h.Node {
	left := func(t *rx.Track) i18n.Arg { return i18n.Str("amount", design.AmountText(m.now(t).Difference)) }
	size := func(t *rx.Track) i18n.Arg { return i18n.Str("amount", design.AmountText(m.now(t).Difference.Abs())) }
	way := func(id string, text rx.Getter[string], action kit.ButtonOpts) func(context.Context) h.Node {
		action.Common = kit.Common{ID: id, Disabled: m.do.IsBusy}
		action.Label, action.Variant = kit.Msg("web.accounts.match."+id), kit.Outline
		return func(ctx context.Context) h.Node {
			return widgets.Stack(ctx, widgets.StackOpts{Gap: widgets.GapXS, Items: []func(context.Context) h.Node{
				func(context.Context) h.Node { return quiet(text) },
				func(ctx context.Context) h.Node { return h.Div(design.Button(ctx, action)) },
			}})
		}
	}
	return widgets.Stack(ctx, widgets.StackOpts{Items: []func(context.Context) h.Node{
		way("add", kit.Msg("web.accounts.match.addText").Getter(ctx),
			kit.ButtonOpts{Href: "/transactions?open=new&" + accountKey + "=" + escape(m.id)}),
		way("look", kit.Msg("web.accounts.match.lookText").Getter(ctx),
			kit.ButtonOpts{Href: pageOf("/transactions", accountKey, m.id)}),
		way("correct", func(t *rx.Track) string { return i18n.T(ctx, "web.accounts.match.correctText", left(t)) },
			kit.ButtonOpts{OnClick: func() { m.adjust(ctx) }}),
		way("accept", func(t *rx.Track) string { return i18n.T(ctx, "web.accounts.match.acceptText", size(t)) },
			kit.ButtonOpts{OnClick: func() { difference := m.now(rx.Untracked()).Difference; m.finish(&difference) }}),
	}})
}

// adjust books what is left, after which the account matches.
func (m *match) adjust(ctx context.Context) {
	now := m.now(rx.Untracked())
	adjustment := accounts.Adjustment{
		EntryID: kernel.NewID(), Statement: now.Statement, Difference: now.Difference,
		Description: i18n.T(ctx, "web.accounts.match.entry", i18n.Str("day", statementDay(now.Statement.Day))),
	}
	m.do.Run(design.RunOpts{
		Do: func(ctx context.Context) (kernel.Receipt, error) {
			return m.page.area.AdjustToStatement(ctx, m.id, adjustment)
		},
		Done: kit.Msg("web.accounts.match.corrected"),
	})
}

// finish records the match. accepted is the difference the person leaves unexplained, if any.
func (m *match) finish(accepted *money.Money) {
	now := m.now(rx.Untracked())
	m.do.Run(design.RunOpts{
		Do: func(ctx context.Context) (kernel.Receipt, error) {
			finished, err := m.page.area.FinishReconciliation(ctx, m.id, accounts.Finish{Statement: now.Statement, Accepted: accepted})
			return finished.Receipt, err
		},
		Done: kit.Msg("web.accounts.match.done", design.Named("account", now.Account), i18n.Str("day", statementDay(now.Statement.Day))),
		Then: func(kernel.Receipt) { m.page.close() },
	})
}
