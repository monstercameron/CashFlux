// SPDX-License-Identifier: MIT

package goals

import (
	"context"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/goals"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// tones are the answers that say more than how things are.
var tones = map[goals.Case]design.Tone{goals.Done: design.Good, goals.Lacking: design.Watch, goals.OverAccount: design.Bad}

func (p *page) opening(ctx context.Context, s sheet) *design.Opening {
	if s.Opening == nil {
		return nil
	}
	out := &design.Opening{Answer: answer(ctx, *s.Opening), Attention: p.attention(ctx, s)}
	if s.CanEdit && s.Opening.Case == goals.Done && s.Opening.Behind > 0 && s.Opening.Spendable.IsPositive() {
		out.Links = []widgets.Action{{ID: "allocate", Label: kit.Msg("web.goals.act.allocate"), Href: "/allocate"}}
	}
	return out
}

func answer(ctx context.Context, o goals.Opening) []design.Sentence {
	key := "web.goals.answer." + string(o.Case)
	tone := tones[o.Case]
	behindDone := o.Case == goals.Done && o.Behind > 0 && !o.Amount.Amount.IsZero()
	if behindDone {
		tone = design.Watch
		key = "web.goals.answer.doneBehind"
		if o.Spendable.IsPositive() {
			key += ".free"
		}
	}
	inAccount := o.Case == goals.InAccount || o.Case == goals.OverAccount // the goals of everybody count there
	if o.Member != "" && o.Case != goals.NoRate && o.Case != goals.OtherKinds && !inAccount {
		key += ".member"
	}
	owes := !o.Debts.Amount.IsZero()
	if o.Case == goals.Done && owes && !behindDone {
		key = strings.Replace(key, ".done", ".doneDebts", 1)
		if o.Amount.Amount.IsZero() {
			key = strings.Replace(key, ".doneDebts", ".onlyDebts", 1)
		}
	}
	missing := design.Word("currencies", strings.Join(o.Amount.Missing, i18n.T(ctx, "web.goals.sep")))
	parts := []design.Part{
		design.Figure("amount", design.AmountText(o.Amount.Amount), tone), design.Word("target", design.AmountText(o.Target.Amount)),
		design.Word("free", design.AmountText(o.Free)), design.Word("balance", design.AmountText(o.Balance)),
		design.Word("spendable", design.AmountText(o.Spendable)), design.Word("member", o.Member), design.Word("account", o.Account), missing, design.Figure("debts", design.AmountText(o.Debts.Amount), design.Plain),
	}
	if o.Case == goals.OtherKinds {
		return []design.Sentence{{Key: key, Count: o.Count, Plural: true, Parts: []design.Part{count("done", o.Done)}}}
	}
	first := design.Say(key, parts...)
	if behindDone {
		first = design.Sentence{Key: key, Count: o.Behind, Plural: true, Parts: parts}
	}
	out := []design.Sentence{first}
	if owes && !strings.Contains(key, ".onlyDebts") {
		out = append(out, debtsBeside(o))
	}
	if len(o.Amount.Missing) > 0 && o.Case != goals.NoRate {
		out = append(out, design.Say("web.goals.answer.partial", missing))
	}
	return out
}

// debtsBeside says what goes to debts, which nobody sets aside. What the goals lack counts it already.
func debtsBeside(o goals.Opening) design.Sentence {
	key := "web.goals.answer.debts"
	if o.Case == goals.Lacking {
		key += ".counted"
	}
	return design.Say(key, design.Word("debts", design.AmountText(o.Debts.Amount)))
}

func (p *page) attention(ctx context.Context, s sheet) []design.Attention {
	var out []design.Attention
	for _, c := range s.Concerns {
		// The picture and the list say already which goal is behind and by how much.
		if c.Kind != goals.ConcernBehind {
			out = append(out, p.concern(ctx, s.Page, c))
		}
	}
	return out
}

// concern words what is wrong and what can be done about it.
func (p *page) concern(ctx context.Context, s goals.Page, c goals.Concern) design.Attention {
	out := design.Attention{ID: "need-" + string(c.Kind) + c.GoalID + c.AccountID, Tone: design.Bad}
	currencies := design.Word("currencies", strings.Join(c.Currencies, i18n.T(ctx, "web.goals.sep")))
	out.Text = design.Say("web.goals.need."+string(c.Kind),
		design.Word("goal", c.Goal), design.Word("account", c.Account), design.Word("amount", design.AmountText(c.Amount)),
		design.Word("free", design.AmountText(c.Free)), design.Word("day", design.Day(ctx, c.Day, s.Today)))
	act := func(key, href string) {
		out.Action = widgets.Action{ID: key, Label: kit.Msg("web.goals.act." + key), Href: href}
	}
	switch c.Kind {
	case goals.ConcernLate:
		act("day", panel{verb: editVerb, id: c.GoalID}.href())
		if !c.NewDay.IsZero() {
			day := with("day", design.Day(ctx, c.NewDay, s.Today))
			out.Action = widgets.Action{ID: "move", Label: kit.Msg("web.goals.act.move", day), OnClick: func() {
				p.run(func(ctx context.Context) (kernel.Receipt, error) { return p.area.SetDay(ctx, c.GoalID, c.NewDay) },
					kit.Msg("web.goals.act.moved", with("goal", c.Goal), day))
			}}
		}
	case goals.ConcernOverbooked:
		act("right", "?"+accountKey+"="+c.AccountID)
	case goals.ConcernBehind:
		out.Tone = design.Watch
		act("change", panel{verb: editVerb, id: c.GoalID}.href())
	case goals.ConcernShared:
		out.Tone = design.Watch
		out.Text.Count, out.Text.Plural = c.Count, true
		act("order", panel{verb: design.OpenKey, id: orderID}.href())
	case goals.ConcernUnrated:
		out.Tone, out.Text = design.Watch, design.Sentence{Key: "web.goals.need.unrated", Count: c.Count, Plural: true, Parts: []design.Part{currencies}}
		act("rate", "/settings?view=currencies")
	}
	if c.BillID != "" {
		act("bill", billHref(c.BillID))
	}
	if !s.CanEdit {
		out.Action = widgets.Action{}
	}
	return out
}

func amountPart(name string, amount *money.Money) design.Part {
	return design.Word(name, textOf(amount))
}

// textOf writes an amount that may not be known.
func textOf(amount *money.Money) string {
	if amount == nil {
		return ""
	}
	return design.AmountText(*amount)
}
