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
				Href:  "?" + panel{verb: currencyKey, id: u.AccountID}.key(),
				Attrs: []h.Item{h.Aria("label", i18n.T(ctx, "web.investments.unclear.answerOf", i18n.Str("account", u.Account)))},
			},
		}
	}
	return out
}

func (p *page) currency(ctx context.Context, u investments.Unclear) h.Node {
	account := i18n.Str("account", u.Account)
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
