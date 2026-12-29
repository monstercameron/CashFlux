// SPDX-License-Identifier: MIT

package credit

import (
	"context"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel/credit"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// maxConcerns is how many things the view asks for at once. The rows show the rest.
const maxConcerns = 3

// opening is what the view says first. That this is no credit score stands there with every figure.
func opening(ctx context.Context, p credit.Page) *design.Opening {
	return &design.Opening{
		Answer:    append(sentences(ctx, p), design.Say("web.credit.note")),
		Links:     []widgets.Action{{ID: "ask", Label: kit.Msg("web.credit.ask"), Href: "/assistant?about=credit"}},
		Attention: attention(ctx, p),
	}
}

// sentences are the answer: how much is used, and what brings it down. What the figure leaves out
// takes the place of the second sentence.
func sentences(ctx context.Context, p credit.Page) []design.Sentence {
	a := p.Answer
	say := func(key string, parts ...design.Part) design.Sentence {
		return design.Say(whose(p, "web.credit.answer."+key), append(parts, design.Word("member", p.Member))...)
	}
	partial := design.Say("web.credit.answer.partial", missing(ctx, a.Missing))
	switch a.Case {
	case credit.Unknown:
		return []design.Sentence{design.Say("web.credit.answer.unknown", design.Word("card", a.Card))}
	case credit.NeedsRate:
		return []design.Sentence{say("needsRate", missing(ctx, a.Missing))}
	case credit.Nothing:
		return []design.Sentence{say("nothing")}
	case credit.NoLimits:
		owed := say("noLimits", design.Figure("amount", design.AmountText(a.Owed.Amount), design.Plain))
		if len(a.Owed.Missing) > 0 {
			return []design.Sentence{owed, design.Say("web.credit.answer.partial", missing(ctx, a.Owed.Missing))}
		}
		return []design.Sentence{owed, say("addLimits")}
	}
	tone := design.Plain
	if a.Case == credit.Low {
		tone = design.Good
	}
	return []design.Sentence{say("use", design.Figure("percent", percent(a.Percent), tone)), second(a, partial)}
}

func second(a credit.Answer, partial design.Sentence) design.Sentence {
	switch {
	case len(a.Missing) > 0:
		return partial
	case a.NoLimit > 0:
		return design.SayCount("web.credit.answer.noLimit", a.NoLimit, design.Word("card", a.NoLimitCard))
	case a.Case == credit.Low:
		return design.Say("web.credit.answer.low")
	case a.Above == 1:
		return design.Say("web.credit.answer.payOne", design.Figure("amount", design.AmountText(a.PayExact), design.Plain), design.Word("card", a.AboveCard))
	}
	return design.Say("web.credit.answer.payAll", design.Figure("amount", design.AmountText(a.Pay.Amount), design.Plain))
}

// attention is what needs a payment, what is late first. Read-only viewers see the same warnings without a button.
func attention(ctx context.Context, p credit.Page) []design.Attention {
	var needs []design.Attention
	for _, late := range p.Late {
		needs = append(needs, design.LateAttention(ctx, latePayment(late), p.Today, p.CanPay, ""))
	}
	for _, c := range p.Concerns {
		item := design.Attention{ID: string(c.Kind) + "-" + c.AccountID, Tone: design.Bad,
			Text: design.Say("web.credit.need.over", design.Word("card", c.Name), design.Word("amount", design.AmountText(c.Amount)), design.Word("limit", design.AmountText(c.Limit)))}
		if p.CanPay {
			item.Action = pay(c.AccountID, c.Amount) // as on Home: the way to 30% stands with the card
		}
		needs = append(needs, item)
	}
	return needs[:min(maxConcerns, len(needs))]
}

func latePayment(late credit.Late) design.LatePayment {
	return design.LatePayment{BillID: late.BillID, ToDebt: late.ToDebt, Name: late.Name, Day: late.Day, Amount: late.Amount}
}

// pay opens the form for a transfer to a card.
func pay(accountID string, amount money.Money) widgets.Action {
	return widgets.Action{ID: "pay", Label: kit.Msg("web.credit.pay"), Variant: kit.Outline, Href: design.MoveTo(accountID, amount)}
}

// whose returns the key of a message about the cards of one member, or about everybody's.
func whose(p credit.Page, key string) string {
	if p.Member == "" {
		return key
	}
	return key + ".member"
}

func missing(ctx context.Context, currencies []string) design.Part {
	return design.Word("currencies", design.Listed(ctx, currencies))
}
