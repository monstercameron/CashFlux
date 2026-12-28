// SPDX-License-Identifier: MIT

package design

import (
	"context"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/validate"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/currency"
)

// CurrencyName is a currency as people know it: "Euro (EUR)".
func CurrencyName(ctx context.Context, code string) string {
	key := "web.settings.currency." + code
	if text := i18n.T(ctx, key); text != key {
		return text + " (" + code + ")"
	}
	if known, ok := currency.Lookup(code); ok {
		return known.Name + " (" + code + ")"
	}
	return code
}

// CurrencyWay is an answer to the question in which currency older amounts are, with what they are then.
type CurrencyWay struct {
	// Currency and Then are those of the kernel's Answer.
	Currency, Then string
	// Likely ones are shown at once, and the others behind "Another currency".
	Likely bool
	// Amounts say what comes of it: "cost $1,000.00, value $1,500.00".
	Amounts string
}

func (w CurrencyWay) value() string { return w.Currency + "|" + w.Then }

// CurrencyAnswer is the draft of a form with CurrencyAnswerFields. It starts empty: nobody knows better than the
// person.
type CurrencyAnswer struct{ Way, Other string }

// anotherCurrency is the value of the option that opens the list of all others.
const anotherCurrency = "other"

// Chosen returns the currency and the one of then.
func (a CurrencyAnswer) Chosen() (code, then string) {
	way := a.Way
	if way == anotherCurrency {
		way = a.Other
	}
	code, then, _ = strings.Cut(way, "|")
	return code, then
}

// CurrencyAnswerFields ask in which currency older amounts are. Each answer says what the amounts are with it, so
// that the person can recognise the right one.
func CurrencyAnswerFields(ctx context.Context, m *validate.TypedForm[CurrencyAnswer], label kit.Text, ways []CurrencyWay) []widgets.FormField[CurrencyAnswer] {
	var likely, others []kit.Option
	for _, way := range ways {
		text := i18n.T(ctx, "web.currencyAnswer.way", i18n.Str("currency", CurrencyName(ctx, way.Currency)), i18n.Str("amounts", way.Amounts))
		option := kit.Option{Value: way.value(), Label: kit.Lit(text)}
		if way.Likely {
			likely = append(likely, option)
		} else {
			others = append(others, option)
		}
	}
	if len(others) > 0 {
		likely = append(likely, kit.Option{Value: anotherCurrency, Label: kit.Msg("web.currencyAnswer.other")})
	}
	return []widgets.FormField[CurrencyAnswer]{
		ChoiceInput(m, widgets.Field{Name: "currency", Label: label, Required: true},
			func(a CurrencyAnswer) string { return a.Way }, func(a *CurrencyAnswer, v string) { a.Way = v }, likely),
		PickInput(m, widgets.Field{Name: "other", Label: kit.Msg("web.currencyAnswer.which"), Required: true,
			Hidden: func(_ *rx.Track, values func(string) string) bool { return values("currency") != anotherCurrency }},
			func(a CurrencyAnswer) string { return a.Other }, func(a *CurrencyAnswer, v string) { a.Other = v },
			func(context.Context, CurrencyAnswer) ([]kit.Option, error) { return others, nil }),
	}
}
