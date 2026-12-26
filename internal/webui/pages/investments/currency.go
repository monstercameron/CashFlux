// SPDX-License-Identifier: MIT

package investments

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/validate"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/investments"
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
			Text: design.Say("web.investments.unclear", design.Word("account", u.Account), design.Word("entered", u.Entered), design.Word("currency", u.Currency)),
			Action: widgets.Action{
				ID: "currency-" + u.AccountID, Label: kit.Msg("web.investments.unclear.answer"),
				Href:  "?" + panel{verb: currencyKey, id: u.AccountID}.key(),
				Attrs: []h.Item{h.Aria("label", i18n.T(ctx, "web.investments.unclear.answerOf", i18n.Str("account", u.Account)))},
			},
		}
	}
	return out
}

// answered is the currency somebody chose. It starts empty: neither is more likely than the other.
type answered struct{ Currency string }

func (p *page) currency(ctx context.Context, u investments.Unclear) h.Node {
	account := i18n.Str("account", u.Account)
	return explained(ctx, design.Say("web.investments.currency.says", design.Word("account", u.Account)), func(ctx context.Context) h.Node {
		return design.Editor(ctx, design.EditorOpts[answered]{
			Close: func() { p.leave(panel{}) }, SaveLabel: kit.Msg("web.investments.currency.save"), Saved: kit.Msg("web.investments.currency.saved", account),
			Save: func(ctx context.Context, a answered) (kernel.Receipt, error) {
				return p.area.SetCurrency(ctx, u.AccountID, a.Currency)
			},
			Fields: func(m *validate.TypedForm[answered]) []widgets.FormField[answered] {
				return []widgets.FormField[answered]{design.ChoiceInput(m, widgets.Field{Name: "currency", Label: kit.Msg("web.investments.currency.field"), Required: true},
					func(a answered) string { return a.Currency }, func(a *answered, v string) { a.Currency = v },
					[]kit.Option{{Value: u.Currency, Label: kit.Lit(u.Currency)}, {Value: u.Entered, Label: kit.Lit(u.Entered)}})}
			},
		})
	})
}

func unclearIn(p investments.Page, accountID string) (investments.Unclear, bool) {
	for _, u := range p.Unclear {
		if u.AccountID == accountID {
			return u, true
		}
	}
	return investments.Unclear{}, false
}
