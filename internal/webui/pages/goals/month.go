// SPDX-License-Identifier: MIT

package goals

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/validate"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/goals"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// monthDraft is what each goal gets now. An amount that is nil sets nothing aside.
type monthDraft struct {
	Amounts  map[string]*money.Money
	RoundUps bool
}

// key names a draft, so that the kernel is asked again only when it is another one.
func (d monthDraft) key() string {
	out := fmt.Sprint(d.RoundUps)
	for _, id := range slices.Sorted(maps.Keys(d.Amounts)) {
		out += fmt.Sprint(" ", id, value(d.Amounts[id]))
	}
	return out
}

// worked is a proposal with the key of the draft it is for. What is saved is the plan whose total
// stood on the button, so that a change meanwhile is noticed.
type worked struct {
	of string
	goals.Proposal
}

// month sets money aside for all goals at once. It starts with what the kernel proposes. Every amount
// is then the person's: none of them moves because another one changed.
func (p *page) month(ctx context.Context, first goals.Proposal) h.Node {
	why := kept(first.Rows)
	about := len(why)
	if !first.Debts.Amount.IsZero() {
		why = append(why, design.Say("web.goals.month.debts", design.Word("debts", design.AmountText(first.Debts.Amount))))
	}
	if len(first.Rows) == 0 || len(first.Rows) == about && first.RoundUp == nil || first.Case == goals.ProposalNoAccount {
		return p.nowhere(ctx, first, why)
	}
	start := monthDraft{Amounts: map[string]*money.Money{}, RoundUps: first.RoundUp != nil && first.RoundUp.Included}
	for _, row := range first.Rows {
		if !ofDebt(row) {
			start.Amounts[row.GoalID] = row.Amount
		}
	}
	draft := rx.NewEqual(start, func(a, b monthDraft) bool { return a.key() == b.key() })
	ask := func(ctx context.Context, d monthDraft) (goals.Proposal, error) {
		return p.area.Proposal(ctx, goals.ProposalAsk{ID: first.Plan.ID, MemberID: p.look(rx.Untracked()).view.MemberID, Amounts: d.Amounts, WithoutRoundUps: !d.RoundUps})
	}
	now := design.ReadBy(ctx, func(t *rx.Track) string { return draft.Get(t).key() }, func(ctx context.Context, _ string) (worked, error) {
		d := draft.Peek()
		out, err := ask(ctx, d)
		return worked{d.key(), out}, err
	})
	total := func(t *rx.Track) string {
		if latest, ok := now.Get(t); ok {
			return design.AmountText(latest.Total.Amount)
		}
		return design.AmountText(first.Total.Amount)
	}
	savedAmount := rx.New("")
	words := []i18n.Arg{with("amount", design.AmountText(first.Free.Amount)), with("lacking", design.AmountText(first.Lacking.Amount))}
	return stacked(ctx, said(ctx, kit.Msg(monthKey(first), words...)), func(ctx context.Context) h.Node {
		return design.Editor(ctx, design.EditorOpts[monthDraft]{
			Initial: start, Close: p.close,
			SaveLabel: kit.Fn(func(t *rx.Track) string { return i18n.T(ctx, "web.goals.month.save", with("amount", total(t))) }),
			Saved: kit.Fn(func(t *rx.Track) string {
				return i18n.T(ctx, "web.goals.month.done", with("amount", savedAmount.Get(t)))
			}),
			Save: func(ctx context.Context, d monthDraft) (kernel.Receipt, error) {
				ready := now.Peek()
				if ready.of != d.key() { // saved before the kernel had answered
					var err error
					if ready.Proposal, err = ask(ctx, d); err != nil {
						return kernel.Receipt{}, err
					}
				}
				if len(ready.Problems) > 0 {
					return kernel.Receipt{}, &kernel.InvalidError{Problems: ready.Problems}
				}
				receipt, err := p.area.SetAsideAll(ctx, ready.Plan)
				if err == nil {
					savedAmount.Set(design.AmountText(ready.Total.Amount))
				}
				return receipt, err
			},
			Fields: func(m *validate.TypedForm[monthDraft]) []widgets.FormField[monthDraft] {
				return monthFields(ctx, m, first)
			},
			Shown: func(m *validate.TypedForm[monthDraft], _ []widgets.FormField[monthDraft]) {
				rx.WatchSync(ctx, func(t *rx.Track) { draft.Set(m.Value(t)) })
			},
			Says: because(why),
		})
	})
}

// monthKey picks the first sentence. Goals whose debts still ask for something do not have what they need.
func monthKey(p goals.Proposal) string {
	key := "web.goals.month." + string(p.Case)
	if p.Case == goals.ProposalNothing && !p.Debts.Amount.IsZero() {
		key += ".debts"
	}
	if p.Case == goals.ProposalLacking && p.Lacking.Amount.IsZero() { // there is enough, but not where it is needed
		return "web.goals.month.elsewhere"
	}
	return key
}

func monthFields(ctx context.Context, m *validate.TypedForm[monthDraft], first goals.Proposal) []widgets.FormField[monthDraft] {
	out := make([]widgets.FormField[monthDraft], 0, len(first.Rows)+1)
	for _, row := range first.Rows {
		if ofDebt(row) {
			continue
		}
		out = append(out, design.AmountInput(m, widgets.Field{Name: row.GoalID, Label: kit.Lit(row.Goal), Help: kit.Lit(about(ctx, row))},
			func(d monthDraft) *money.Money { return d.Amounts[row.GoalID] },
			func(d *monthDraft, v *money.Money) {
				d.Amounts = maps.Clone(d.Amounts) // the form compares drafts, so none is changed in place
				d.Amounts[row.GoalID] = v
			}, func(monthDraft) string { return row.Currency }))
	}
	if up := first.RoundUp; up != nil {
		label := kit.Msg("web.goals.month.roundups", with("amount", design.AmountText(up.Amount)), with("goal", up.Goal))
		var help kit.Text
		if len(up.Missing) > 0 {
			help = kit.Msg("web.goals.answer.partial", with("currencies", strings.Join(up.Missing, i18n.T(ctx, "web.goals.sep"))))
		}
		out = append(out, design.SwitchInput(m, widgets.Field{Name: "roundups", Label: label, Help: help},
			func(d monthDraft) bool { return d.RoundUps }, func(d *monthDraft, v bool) { d.RoundUps = v }))
	}
	return out
}

// about says where the money of a row is and what the goal still lacks.
func about(ctx context.Context, row goals.Proposed) string {
	key := "web.goals.month.in"
	if row.Less {
		key = "web.goals.month.less"
	}
	return i18n.T(ctx, key, with("account", row.Account), with("amount", textOf(row.ToGo)))
}

// nowhere says why nothing can be set aside, with the way on.
func (p *page) nowhere(ctx context.Context, now goals.Proposal, why []design.Sentence) h.Node {
	o := widgets.EmptyOpts{Compact: true, HeadingLevel: 3, Title: kit.Msg("web.goals.month.noGoals")}
	o.Actions = []widgets.Action{{ID: "close", Label: kit.Msg("web.gone.close"), Variant: kit.Secondary, OnClick: p.close}}
	if len(why) > 0 {
		o.Title = kit.Msg("web.goals.month.onlyDebts")
		o.Text = kit.Fn(func(*rx.Track) string {
			said := make([]string, len(why))
			for i, sentence := range why {
				said[i] = sentence.String(ctx)
			}
			return strings.Join(said, " ")
		})
	}
	if now.Case == goals.ProposalNoAccount {
		o.Title = kit.Msg("web.goals.month.noAccount")
		o.Actions = []widgets.Action{{ID: "account", Label: kit.Msg("web.goals.month.addAccount"), Href: "/accounts?open=new"}}
	}
	return design.EmptyState(ctx, o)
}
