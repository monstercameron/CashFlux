// SPDX-License-Identifier: MIT

package credit

import (
	"context"
	"fmt"
	"net/url"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/kernel/credit"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// maxConcerns is how many things the view asks for at once. The rows show the rest.
const maxConcerns = 3

// opening is what the view says first. The note under the answer is always there.
//
// Stands in for the shared part that draws a design.Opening inside a page, which takes over answer,
// link and attention.
func opening(ctx context.Context, page rx.Getter[credit.Page]) h.Node {
	return h.Key(func(t *rx.Track) string { p := page(t); return fmt.Sprint(sentences(p), attention(ctx, p)) },
		func(ctx context.Context, _ string) h.Node {
			p := page(rx.Untracked())
			parts := []func(context.Context) h.Node{
				func(ctx context.Context) h.Node { return answer(ctx, sentences(p)) },
				func(ctx context.Context) h.Node {
					return widgets.Callout(ctx, widgets.CalloutOpts{Text: kit.Msg("web.credit.note"), Variant: widgets.CalloutQuiet, HideIcon: true})
				},
			}
			for _, need := range attention(ctx, p) {
				parts = append(parts, func(ctx context.Context) h.Node {
					tone := widgets.ToneWarning
					if need.Tone == design.Bad {
						tone = widgets.ToneDanger
					}
					return design.Notice(ctx, widgets.AlertOpts{Tone: tone, Text: kit.Lit(need.Text.String(ctx)), Actions: []widgets.Action{need.Action}})
				})
			}
			return widgets.Stack(ctx, widgets.StackOpts{Items: parts})
		})
}

func answer(ctx context.Context, said []design.Sentence) h.Node {
	items := []h.Item{ds.Prose, h.Data("answer", "")}
	for i, sentence := range said {
		if i > 0 {
			items = append(items, h.T(" "))
		}
		items = append(items, sentence.Nodes(ctx))
	}
	return h.P(items...)
}

// sentences are the answer: how much is used, and what brings it down. What the figure leaves out
// takes the place of the second sentence.
func sentences(p credit.Page) []design.Sentence {
	a := p.Answer
	say := func(key string, parts ...design.Part) design.Sentence {
		return design.Say(whose(p, "web.credit.answer."+key), append(parts, design.Word("member", p.Member))...)
	}
	partial := design.Say("web.credit.answer.partial", missing(a.Missing))
	switch a.Case {
	case credit.Unknown:
		return []design.Sentence{design.Say("web.credit.answer.unknown", design.Word("card", a.Card))}
	case credit.NeedsRate:
		return []design.Sentence{say("needsRate", missing(a.Missing))}
	case credit.Nothing:
		return []design.Sentence{say("nothing")}
	case credit.NoLimits:
		owed := say("noLimits", design.Figure("amount", design.AmountText(a.Owed.Amount), design.Plain))
		if len(a.Owed.Missing) > 0 {
			return []design.Sentence{owed, design.Say("web.credit.answer.partial", missing(a.Owed.Missing))}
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

// attention is what needs a payment. Somebody who cannot pay reads the same in the rows.
func attention(ctx context.Context, p credit.Page) []design.Attention {
	if !p.CanPay {
		return nil
	}
	var needs []design.Attention
	for _, c := range p.Concerns[:min(maxConcerns, len(p.Concerns))] {
		need := design.Attention{ID: string(c.Kind) + "-" + c.AccountID}
		card := design.Word("card", c.Name)
		switch c.Kind {
		case credit.OverLimit:
			need.Tone, need.Action = design.Bad, pay(c.AccountID, &c.Pay)
			need.Text = design.Say("web.credit.need.over", card, design.Word("amount", design.AmountText(c.Amount)), design.Word("limit", design.AmountText(c.Limit)))
		case credit.Unpaid:
			need.Tone, need.Action = design.Watch, pay(c.AccountID, nil)
			need.Text = design.Say("web.credit.need.unpaid", card, design.Word("day", design.Day(ctx, c.Day, p.Today)))
		default:
			continue
		}
		needs = append(needs, need)
	}
	return needs
}

// pay opens the form for a transfer to a card. A nil amount leaves the field empty.
func pay(accountID string, amount *money.Money) widgets.Action {
	href := "/accounts?open=transfer&to=" + url.QueryEscape(accountID)
	if amount != nil {
		href += "&amount=" + amount.Format(currency.Decimals(amount.Currency))
	}
	return widgets.Action{ID: "pay", Label: kit.Msg("web.credit.pay"), Variant: kit.Outline, Href: href}
}

// whose returns the key of a message about the cards of one member, or about everybody's.
func whose(p credit.Page, key string) string {
	if p.Member == "" {
		return key
	}
	return key + ".member"
}

func missing(currencies []string) design.Part {
	return design.Word("currencies", strings.Join(currencies, ", "))
}
