// SPDX-License-Identifier: MIT

package setup

import (
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/validate"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/kernel/setup"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// currencyField asks which currency the household counts in, as a part of its first account. The one
// of the region is chosen already and is called a guess. The first day of the week comes with it: the
// field says which one it is, and the settings change it.
func currencyField(m *validate.TypedForm[accountDraft], page setup.Page) widgets.FormField[accountDraft] {
	options := make([]kit.Option, len(page.Currencies))
	for i, code := range page.Currencies {
		options[i] = kit.Option{Value: code, Label: kit.Msg("web.setup.currency.option", i18n.Str("name", currencyName(code)), i18n.Str("code", code))}
	}
	help := "web.setup.currency."
	if page.Currency != "" && !confirmed(page) {
		help += "guess."
	}
	return design.ChoiceInput(m, widgets.Field{
		Name: "currency", Label: kit.Msg("web.setup.currency"), Help: kit.Msg(help + string(page.WeekStart)), Required: true,
	}, func(d accountDraft) string { return d.Currency }, func(d *accountDraft, v string) { d.Currency = v }, options)
}

// confirmed reports that somebody has chosen the currency before, here or in the settings.
func confirmed(page setup.Page) bool {
	for _, s := range page.Steps {
		if s.Step == setup.Currency {
			return s.Done
		}
	}
	return true
}

func currencyName(code string) string {
	if known, ok := currency.Lookup(code); ok {
		return known.Name
	}
	return code
}
