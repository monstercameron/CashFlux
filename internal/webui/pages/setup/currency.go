// SPDX-License-Identifier: MIT

package setup

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/validate"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/setup"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// currencyForm asks for the currency alone. The first day of the week comes with it: the form says
// which one it is, and the settings change it.
func (g *guide) currencyForm(ctx context.Context) h.Node {
	page := g.data.Peek()
	options := make([]kit.Option, len(page.Currencies))
	for i, code := range page.Currencies {
		options[i] = kit.Option{Value: code, Label: kit.Msg("web.setup.currency.option", i18n.Str("name", currencyName(code)), i18n.Str("code", code))}
	}
	return ask(ctx, g, asked[string]{
		step: setup.Currency, initial: page.Currency, next: after(page, setup.Currency),
		fields: func(m *validate.TypedForm[string]) []widgets.FormField[string] {
			return []widgets.FormField[string]{design.ChoiceInput(m, widgets.Field{
				Name: "currency", Label: kit.Msg("web.setup.currency"), Required: true,
				Help: kit.Msg("web.setup.currency." + string(page.WeekStart)),
			}, func(code string) string { return code }, func(code *string, v string) { *code = v }, options)}
		},
		save: func(ctx context.Context, code string) (kernel.Receipt, error) {
			return g.area.SetCurrency(ctx, code, page.WeekStart)
		},
	})
}

func currencyName(code string) string {
	if known, ok := currency.Lookup(code); ok {
		return known.Name
	}
	return code
}
