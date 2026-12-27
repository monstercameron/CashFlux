// SPDX-License-Identifier: MIT

package setup

import (
	"context"
	"errors"
	"slices"

	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/validate"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/setup"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// mainCurrency is where the main currency is changed once amounts, limits or exchange rates are saved
// in it: they have to be converted, and that may need a rate. The last word asks to be led back here.
const mainCurrency = "/settings?view=currencies&open=base&back=setup"

// currencyField asks which currency the household counts in, as a part of what is entered first. The one
// of the region is chosen already and is called a guess. The first day of the week comes with it: the
// field says which one it is, and the settings change it.
// alwaysChoiceInput renders radios for up to four options and a dropdown with no empty placeholder
// for five or more.
func alwaysChoiceInput[T any](m *validate.TypedForm[T], field widgets.Field, get func(T) string, set func(*T, string), opts []kit.Option) widgets.FormField[T] {
	if len(opts) <= 4 {
		return design.ChoiceInput(m, field, get, set, opts)
	}
	field.Kind, field.Options = widgets.FieldSelect, opts
	return design.TextInput(m, field, get, set)
}

func currencyField[T any](ctx context.Context, m *validate.TypedForm[T], page setup.Page, of func(*T) *string) widgets.FormField[T] {
	options := make([]kit.Option, len(page.Currencies))
	for i, code := range page.Currencies {
		options[i] = kit.Option{Value: code, Label: kit.Msg("web.setup.currency.option", i18n.Str("name", currencyName(ctx, code)), i18n.Str("code", code))}
	}
	help := "web.setup.currency."
	if page.Currency != "" && !confirmed(page) {
		help += "guess."
	}
	field := widgets.Field{
		Name: "currency", Label: kit.Msg("web.setup.currency"), Help: kit.Msg(help + string(page.WeekStart)), Required: true,
	}
	if page.Currency != "" {
		return alwaysChoiceInput(m, field, func(d T) string { return *of(&d) }, func(d *T, v string) { *of(d) = v }, options)
	}
	return design.ChoiceInput(m, field, func(d T) string { return *of(&d) }, func(d *T, v string) { *of(d) = v }, options)
}

// currencyFixed reports that a save was refused because the currency can only be changed in the
// settings by now. That was not so when the form was opened.
func currencyFixed(err error) bool {
	var invalid *kernel.InvalidError
	return errors.As(err, &invalid) && slices.ContainsFunc(invalid.Problems, func(p kernel.Problem) bool { return p.Code == setup.ProblemCurrencyFixed })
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

func currencyName(ctx context.Context, code string) string {
	key := "web.settings.currency." + code
	if text := i18n.T(ctx, key); text != key {
		return text
	}
	if known, ok := currency.Lookup(code); ok {
		return known.Name
	}
	return code
}
