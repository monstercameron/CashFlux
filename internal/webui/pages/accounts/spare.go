// SPDX-License-Identifier: MIT

package accounts

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/validate"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// spareMoney lists what the rules suggest to move today, and below it the rules themselves.
func (p *page) spareMoney(ctx context.Context) h.Node {
	open := p.follow(ctx)
	now := func(t *rx.Track) accounts.Sweeps { return open(t).spare }
	look := "" // who can only look is not asked to move anything; the drawer is drawn anew when that changes
	if !now(rx.Untracked()).CanEdit {
		look = ".look"
	}
	list := func(label string, rows func(*rx.Track, accounts.Sweeps) []design.Row) func(context.Context) h.Node {
		get := func(t *rx.Track) []design.Row { return rows(t, now(t)) }
		return func(context.Context) h.Node {
			return h.If(func(t *rx.Track) bool { return len(get(t)) > 0 }, func(ctx context.Context) h.Node {
				return design.Rows(ctx, design.RowsOpts{Label: kit.Msg(label), Title: kit.Msg(label), Plain: true, Rows: get})
			})
		}
	}
	return widgets.Stack(ctx, widgets.StackOpts{Gap: widgets.GapLG, Items: []func(context.Context) h.Node{
		func(context.Context) h.Node { return quiet(kit.Msg("web.accounts.rule.text" + look).Getter(ctx)) },
		list("web.accounts.spare.first"+look, func(_ *rx.Track, s accounts.Sweeps) []design.Row {
			out := make([]design.Row, len(s.Overdrawn))
			for i, account := range s.Overdrawn {
				out[i] = p.overdraft(ctx, account, s.CanEdit)
			}
			return out
		}),
		list("web.accounts.spare.now"+look, func(_ *rx.Track, s accounts.Sweeps) []design.Row {
			seen := map[string]bool{}
			out := make([]design.Row, len(s.Suggestions))
			for i, suggestion := range s.Suggestions {
				out[i] = p.suggestion(ctx, suggestion, s.CanEdit, seen[suggestion.FromAccountID])
				seen[suggestion.FromAccountID] = true
				if len(out)+len(s.Overdrawn) > 1 && s.CanEdit { // no one of them is the main one
					out[i].Actions[0].Variant = kit.Outline
				}
			}
			return out
		}),
		list("web.accounts.spare.rules", func(_ *rx.Track, s accounts.Sweeps) []design.Row {
			out := make([]design.Row, len(s.Rules))
			for i, rule := range s.Rules {
				out[i] = p.rule(ctx, rule, s.CanEdit)
			}
			return out
		}),
		func(context.Context) h.Node {
			return h.If(func(t *rx.Track) bool { return now(t).CanEdit }, func(ctx context.Context) h.Node {
				return h.Div(design.Button(ctx, kit.ButtonOpts{
					Common: kit.Common{ID: "rule-add"}, Label: kit.Msg("web.accounts.rule.add"), Variant: kit.Outline,
					OnClick: func() { p.open(panel{verb: openVerb, id: spareID, sub: design.OpenNew}) },
				}))
			})
		},
	}})
}

// overdraft is an account to cover before spare money goes elsewhere.
func (p *page) overdraft(ctx context.Context, o accounts.Overdraft, canEdit bool) design.Row {
	name := accountName(ctx, o.Account)
	row := design.Row{ID: o.AccountID, Title: name, Total: &kernel.Total{Amount: o.Amount},
		Detail: i18n.T(ctx, "web.accounts.spare.overdrawn", design.Named("account", name), i18n.Str("amount", design.AmountText(o.Amount)))}
	if !canEdit {
		return row
	}
	at := cover(o.AccountID, o.Amount)
	row.Actions = []widgets.Action{{ID: "cover", Label: kit.Msg("web.accounts.transfer"), Href: at.href(), OnClick: func() { p.open(at) }}}
	row.ActionLabels = []kit.Text{kit.Msg("web.accounts.spare.cover", design.Named("account", name))}
	return row
}

func (p *page) suggestion(ctx context.Context, s accounts.SweepSuggestion, canEdit, afterEarlier bool) design.Row {
	amount := i18n.Str("amount", design.AmountText(s.Amount))
	from, to := accountName(ctx, s.From), accountName(ctx, s.To)
	key := "web.accounts.spare.textBoth"
	switch {
	case s.Reserved.IsZero() && s.Coming.IsZero():
		key = "web.accounts.spare.textFree"
	case s.Reserved.IsZero():
		key = "web.accounts.spare.textComing"
	case s.Coming.IsZero():
		key = "web.accounts.spare.text"
	}
	if afterEarlier {
		key += ".after"
	}
	row := design.Row{
		ID: s.ID, Title: i18n.T(ctx, "web.accounts.spare.title", design.Named("from", from), design.Named("to", to)), Total: &kernel.Total{Amount: s.Amount},
		Detail: i18n.T(ctx, key, design.Named("from", from), i18n.Str("balance", design.AmountText(s.Balance)),
			i18n.Str("keep", design.AmountText(s.Keep)), i18n.Str("reserved", design.AmountText(s.Reserved)), i18n.Str("coming", design.AmountText(s.Coming))),
	}
	if !canEdit {
		return row
	}
	row.Actions = []widgets.Action{
		{ID: "move", Label: kit.Msg("web.accounts.spare.move", amount), OnClick: func() {
			p.do.Run(design.RunOpts{Done: kit.Msg("web.accounts.spare.moved", amount, design.Named("to", to)), Do: func(ctx context.Context) (kernel.Receipt, error) {
				done, err := p.area.ApproveSweep(ctx, s, i18n.T(ctx, "web.accounts.move.entry"))
				return done.Receipt, err
			}})
		}},
		{ID: "skip", Label: kit.Msg("web.accounts.spare.skip"), Variant: kit.Ghost, OnClick: func() {
			p.do.Run(design.RunOpts{Done: kit.Msg("web.accounts.spare.skipped"), Do: func(ctx context.Context) (kernel.Receipt, error) { return p.area.DismissSweep(ctx, s) }})
		}},
	}
	row.ActionLabels = []kit.Text{
		kit.Msg("web.accounts.spare.moveOf", amount, design.Named("from", from), design.Named("to", to)),
		kit.Msg("web.accounts.spare.skipOf", design.Named("from", from), design.Named("to", to)),
	}
	return row
}

func (p *page) rule(ctx context.Context, r accounts.SweepRule, canEdit bool) design.Row {
	named := func(account string) string {
		if account == "" {
			return i18n.T(ctx, "web.accounts.rule.gone")
		}
		return accountName(ctx, account)
	}
	row := design.Row{ID: r.ID, Title: i18n.T(ctx, "web.accounts.spare."+string(r.Cadence),
		i18n.Str("keep", design.AmountText(r.Keep)), design.Named("from", named(r.From)), design.Named("to", named(r.To)))}
	if r.Paused {
		row.Facts = []design.Fact{{Text: i18n.T(ctx, "web.accounts.rule.paused")}}
	}
	if r.Problem != nil {
		row.Note, row.NoteTone = design.Use(ctx).Problem(&kernel.InvalidError{Problems: []kernel.Problem{*r.Problem}}), design.Watch
	}
	if canEdit {
		row.Actions = []widgets.Action{{ID: "remove", Label: kit.Msg("web.accounts.rule.remove"), Variant: kit.Ghost, OnClick: func() {
			p.do.Run(design.RunOpts{Done: kit.Msg("web.accounts.rule.removed"), Do: func(ctx context.Context) (kernel.Receipt, error) { return p.area.RemoveSweepRule(ctx, r.ID) }})
		}}}
		row.ActionLabels = []kit.Text{kit.Msg("web.accounts.rule.removeOf", design.Named("from", named(r.From)), design.Named("to", named(r.To)))}
	}
	return row
}

func (p *page) ruleForm(ctx context.Context, form accounts.SweepForm) h.Node {
	if len(form.From) == 0 {
		return design.EmptyState(ctx, widgets.EmptyOpts{
			Compact: true, HeadingLevel: 3, Title: kit.Msg("web.accounts.rule.alone"), Text: kit.Msg("web.accounts.rule.alone.text"),
			Actions: []widgets.Action{{ID: "add", Label: kit.Msg("web.accounts.add"), Variant: kit.Primary, OnClick: func() { p.open(panel{verb: openVerb, id: design.OpenNew}) }}},
		})
	}
	return design.Editor(ctx, design.EditorOpts[accounts.SweepDraft]{
		Initial: accounts.SweepDraft{ID: kernel.NewID(), Cadence: accounts.EveryMonth}, Close: p.back,
		SaveLabel: kit.Msg("web.accounts.rule.add"), Saved: kit.Msg("web.accounts.rule.added"),
		Save: p.area.AddSweepRule,
		Fields: func(m *validate.TypedForm[accounts.SweepDraft]) []widgets.FormField[accounts.SweepDraft] {
			return ruleFields(ctx, m, form)
		},
	})
}

func ruleFields(ctx context.Context, m *validate.TypedForm[accounts.SweepDraft], form accounts.SweepForm) []widgets.FormField[accounts.SweepDraft] {
	return []widgets.FormField[accounts.SweepDraft]{
		design.ChoiceInput(m, widgets.Field{Name: "from", Label: kit.Msg("web.accounts.rule.from"), Required: true},
			func(d accounts.SweepDraft) string { return d.FromAccountID }, func(d *accounts.SweepDraft, v string) { d.FromAccountID = v }, accountOptions(ctx, form.From)),
		design.AccountAmountInput(m, widgets.Field{Name: "keep", Label: kit.Msg("web.accounts.rule.keep"), Required: true},
			func(d accounts.SweepDraft) *money.Money {
				if d.Keep == (money.Money{}) {
					return nil
				}
				return &d.Keep
			}, func(d *accounts.SweepDraft, v *money.Money) {
				if d.Keep = (money.Money{}); v != nil {
					d.Keep = *v
				}
			}, func(d accounts.SweepDraft) string { return currencyIn(form.From, d.FromAccountID) }),
		design.ChoiceInput(m, widgets.Field{Name: "to", Label: kit.Msg("web.accounts.rule.to"), Required: true},
			func(d accounts.SweepDraft) string { return d.ToAccountID }, func(d *accounts.SweepDraft, v string) { d.ToAccountID = v }, accountOptions(ctx, form.To)),
		design.ChoiceInput(m, widgets.Field{Name: "cadence", Label: kit.Msg("web.accounts.rule.often")},
			func(d accounts.SweepDraft) string { return string(d.Cadence) }, func(d *accounts.SweepDraft, v string) { setText(&d.Cadence, v) },
			design.WordOptions("web.accounts.rule.", form.Cadences...)),
	}
}

// currencyIn is the currency of an account among the choices, or "" while none is chosen.
func currencyIn(choices []accounts.TransferChoice, accountID string) string {
	for _, choice := range choices {
		if choice.AccountID == accountID {
			return choice.Currency
		}
	}
	return ""
}

// accountOptions are the accounts by kind, each with what it holds.
func accountOptions(ctx context.Context, choices []accounts.TransferChoice) []kit.Option {
	out := make([]kit.Option, len(choices))
	for i, choice := range choices {
		name := accountName(ctx, choice.Name)
		label := name
		if choice.Balance != nil {
			label = i18n.T(ctx, "web.accounts.move.option", design.Named("account", name), i18n.Str("amount", debtBalance(ctx, choice.Debt, *choice.Balance, false, false)))
		}
		out[i] = kit.Option{Value: choice.AccountID, Label: kit.Lit(label), Group: kit.Msg("web.accounts.kind." + string(choice.Kind))}
	}
	return out
}
