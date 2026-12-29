// SPDX-License-Identifier: MIT

package investments

import (
	"context"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/validate"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/investments"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// mostNamed is how many holdings with wrong numbers the opening names. The list marks all of them.
const mostNamed = 3

// unclear asks about the accounts with older holdings that do not say which currency they are in.
// Until somebody answers they have no value here, because a guess could be wrong by any amount.
func unclear(ctx context.Context, p investments.Page) []design.Attention {
	if !p.CanEdit {
		return nil
	}
	out := make([]design.Attention, len(p.Unclear))
	for i, u := range p.Unclear {
		out[i] = design.Attention{
			ID: "unclear-" + u.AccountID, Tone: design.Watch,
			Text: design.Say("web.investments.unclear", design.Word("account", u.Account)),
			Action: widgets.Action{
				ID: "currency-" + u.AccountID, Label: kit.Msg("web.investments.unclear.answer"),
				Href: "?" + panel{verb: currencyKey, id: u.AccountID}.key(),
			},
			ActionLabel: kit.Msg("web.investments.unclear.answerOf", design.Named("account", u.Account)),
		}
	}
	return out
}

// wrong names the holdings whose numbers cannot be right, because the totals are without them.
func wrong(p investments.Page) []design.Attention {
	out := make([]design.Attention, min(len(p.Wrong), mostNamed))
	for i := range out {
		held := p.Wrong[i]
		out[i] = design.Attention{ID: "wrong-" + held.ID, Tone: design.Bad, Text: design.Say("web.investments.wrong", design.Word("name", held.Name))}
		if p.CanEdit {
			out[i].Action = widgets.Action{ID: "look-" + held.ID, Label: kit.Msg("web.investments.wrong.look"), Href: openAddress(held.ID)}
			out[i].ActionLabel = kit.Msg("web.investments.wrong.lookAt", design.Named("name", held.Name))
		}
	}
	if more := len(p.Wrong) - len(out); more > 0 {
		out[len(out)-1].Text = design.SayCount("web.investments.wrong.more", more, design.Word("name", p.Wrong[len(out)-1].Name))
	}
	return out
}

func (p *page) currency(ctx context.Context, u investments.Unclear) h.Node {
	account := design.Named("account", u.Account)
	ways := make([]design.CurrencyWay, len(u.Readings))
	for i, r := range u.Readings {
		ways[i] = design.CurrencyWay{Currency: r.Currency, Then: r.Then, Likely: r.Likely, Amounts: amountsOf(ctx, r)}
	}
	return explained(ctx, design.Say("web.investments.currency.says", design.Word("account", u.Account)), func(ctx context.Context) h.Node {
		return design.Editor(ctx, design.EditorOpts[design.CurrencyAnswer]{
			Close: func() { p.leave(panel{}) }, SaveLabel: kit.Msg("web.investments.currency.save"), Saved: kit.Msg("web.investments.currency.saved", account),
			Save: func(ctx context.Context, a design.CurrencyAnswer) (kernel.Receipt, error) {
				code, then := a.Chosen()
				return p.area.SetCurrency(ctx, u.AccountID, investments.Answer{Currency: code, Then: then})
			},
			Fields: func(m *validate.TypedForm[design.CurrencyAnswer]) []widgets.FormField[design.CurrencyAnswer] {
				return design.CurrencyAnswerFields(ctx, m, kit.Msg("web.investments.currency.field"), ways)
			},
		})
	})
}

// amountsOf writes what an answer leads to: "cost $1,000.00, value $1,500.00".
func amountsOf(ctx context.Context, r investments.Reading) string {
	var parts []string
	for _, each := range []struct {
		word   string
		amount *money.Money
	}{{"cost", r.Cost}, {"value", r.Value}, {"received", r.Received}, {"gain", r.Gain}} {
		if each.amount != nil {
			parts = append(parts, i18n.T(ctx, "web.investments.currency."+each.word, i18n.Str("amount", design.FullAmount(*each.amount))))
		}
	}
	return strings.Join(parts, ", ")
}

func unclearIn(p investments.Page, accountID string) (investments.Unclear, bool) {
	for _, u := range p.Unclear {
		if u.AccountID == accountID {
			return u, true
		}
	}
	return investments.Unclear{}, false
}
