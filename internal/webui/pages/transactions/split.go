// SPDX-License-Identifier: MIT

package transactions

import (
	"context"
	"slices"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/validate"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

const (
	byAmount        = "amount"
	byShare         = "percent"
	householdMember = "group" // matches domain.GroupOwnerID
)

// splitting divides one payment among several categories. The kernel says what is left of it.
func (p *ledger) splitting(ctx context.Context, open transactions.SplitForm) h.Node {
	o := design.EditorOpts[transactions.Split]{
		Initial: open.Split, Close: p.close, Fields: splitFields(ctx, open),
		SaveLabel: kit.Msg("web.transactions.split.save"), Saved: kit.Msg("web.transactions.did.split"),
		Links: []widgets.Action{{ID: "receipt", Label: kit.Msg("web.transactions.split.receipt"), Href: "/documents?open=new&transaction=" + open.ID}},
		Save:  p.area.Split, SaysFirst: true,
		Says: func(ctx context.Context, split transactions.Split) ([]design.Sentence, error) {
			check, err := p.area.CheckSplit(ctx, split)
			return splitSays(ctx, split, check), err
		},
	}
	if open.IsSplit {
		none := transactions.Split{Ref: open.Ref}
		o.RemoveLabel, o.Removed = kit.Msg("web.transactions.split.none"), kit.Msg("web.transactions.did.unsplit")
		o.Remove = func(ctx context.Context) (kernel.Receipt, error) { return p.area.Split(ctx, none) }
	}
	whole := design.Figure("amount", design.AmountText(open.Amount), design.Plain)
	says := []design.Sentence{design.Say("web.transactions.split.whole", whole, design.Word("payee", open.Payee))}
	if open.Payee == "" {
		says = []design.Sentence{design.Say("web.transactions.split.whole.unnamed", whole)}
	}
	if open.AsBefore {
		says = append(says, design.Say("web.transactions.split.before", design.Word("payee", open.Payee)))
	}
	return widgets.Stack(ctx, widgets.StackOpts{Items: []func(context.Context) h.Node{
		func(ctx context.Context) h.Node { return design.Record(ctx, design.RecordOpts{Answer: rx.Const(says)}) },
		func(ctx context.Context) h.Node { return design.Editor(ctx, o) },
	}})
}

// splitSays is what is left for the part without an amount, or what does not add up. In percentage
// mode it also previews the exact minor-unit amount of each part so rounding is visible before saving.
func splitSays(ctx context.Context, split transactions.Split, check transactions.SplitCheck) []design.Sentence {
	var out []design.Sentence
	switch {
	case check.Over.IsPositive():
		out = append(out, design.Say("web.transactions.split.over", design.Figure("amount", design.AmountText(check.Over), design.Watch)))
	case check.Rest.IsPositive():
		out = append(out, design.Say("web.transactions.split.rest", design.Figure("amount", design.AmountText(check.Rest), design.Plain)))
	case check.Balanced:
		out = append(out, design.Say("web.transactions.split.even"))
	}
	if split.ByShare && len(check.Amounts) > 0 {
		parts := make([]string, 0, len(check.Amounts))
		anyPositive := false
		for _, a := range check.Amounts {
			if a.IsPositive() {
				anyPositive = true
			}
			parts = append(parts, design.FullAmount(a))
		}
		if anyPositive {
			out = append(out, design.Say("web.transactions.split.amounts", design.Word("amounts", strings.Join(parts, i18n.T(ctx, "web.transactions.sep")))))
		}
	}
	return out
}

func splitFields(ctx context.Context, open transactions.SplitForm) func(*validate.TypedForm[transactions.Split]) []widgets.FormField[transactions.Split] {
	return func(m *validate.TypedForm[transactions.Split]) []widgets.FormField[transactions.Split] {
		language := design.Tongue(ctx)
		help := kit.Fn(func(t *rx.Track) string {
			language(t)
			if m.Value(t).ByShare {
				return i18n.T(ctx, "web.transactions.split.help.percent")
			}
			return i18n.T(ctx, "web.transactions.split.help")
		})
		shares := func(t *rx.Track, _ func(string) string) bool { return m.Value(t).ByShare }
		amounts := func(t *rx.Track, _ func(string) string) bool { return !m.Value(t).ByShare }
		line := func(m *validate.TypedForm[transactions.SplitLine]) []widgets.FormField[transactions.SplitLine] {
			out := []widgets.FormField[transactions.SplitLine]{
				design.PickInput(m, widgets.Field{Name: "categoryId", Label: kit.Msg("web.transactions.form.category"), Required: true},
					func(l transactions.SplitLine) string { return l.CategoryID }, func(l *transactions.SplitLine, v string) { l.CategoryID = v },
					func(context.Context, transactions.SplitLine) ([]kit.Option, error) {
						return optionsOf(open.Categories), nil
					}),
				design.AmountInput(m, widgets.Field{Name: "amount", Label: kit.Msg("web.transactions.form.amount"), Hidden: shares},
					func(l transactions.SplitLine) *money.Money { return l.Amount }, func(l *transactions.SplitLine, v *money.Money) { l.Amount = v },
					func(transactions.SplitLine) string { return open.Amount.Currency }),
				design.PercentInput(m, widgets.Field{Name: "share", Label: kit.Msg("web.transactions.split.percent"), Hidden: amounts},
					func(l transactions.SplitLine) *int { return l.Share }, func(l *transactions.SplitLine, v *int) { l.Share = v }),
			}
			hasGroup := slices.ContainsFunc(open.Lines, func(l transactions.SplitLine) bool { return l.MemberID == householdMember })
			if len(open.Members) > 1 || hasGroup {
				everyone := []kit.Option{{Label: kit.Msg("web.transactions.member.none")}}
				if hasGroup {
					everyone = append(everyone, kit.Option{Value: householdMember, Label: kit.Msg("web.transactions.member.household")})
				}
				everyone = append(everyone, optionsOf(open.Members)...)
				who := design.ChoiceInput(m, widgets.Field{Name: "memberId", Label: kit.Msg("web.transactions.form.for")},
					func(l transactions.SplitLine) string { return l.MemberID }, func(l *transactions.SplitLine, v string) { l.MemberID = v }, everyone)
				// A list even for a few: every part has this field, and buttons would double its height.
				who.Kind = widgets.FieldSelect
				out = append(out, who)
			}
			return out
		}
		return []widgets.FormField[transactions.Split]{
			design.ChoiceInput(m, widgets.Field{Name: "by", Label: kit.Msg("web.transactions.split.by")}, func(s transactions.Split) string {
				if s.ByShare {
					return byShare
				}
				return byAmount
			}, func(s *transactions.Split, v string) { s.ByShare = v == byShare },
				[]kit.Option{{Value: byAmount, Label: kit.Msg("web.transactions.form.amount")}, {Value: byShare, Label: kit.Msg("web.transactions.split.percent")}}),
			design.EntriesInput(m, widgets.Field{Name: "lines", Label: kit.Msg("web.transactions.split.line"), Help: help},
				func(s transactions.Split) []transactions.SplitLine { return s.Lines }, func(s *transactions.Split, v []transactions.SplitLine) { s.Lines = v },
				func() transactions.SplitLine { return transactions.SplitLine{ID: kernel.NewID()} }, line,
				design.EntriesOpts[transactions.SplitLine]{
					Add: kit.Msg("web.transactions.split.add"), Min: 2,
					RemoveLabel: func(ctx context.Context, n int) string {
						return i18n.T(ctx, "web.transactions.split.remove", i18n.Int("place", n))
					},
				}),
		}
	}
}
