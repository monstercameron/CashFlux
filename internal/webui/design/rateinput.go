// SPDX-License-Identifier: MIT

package design

import (
	"context"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/validate"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/money"
)

// A rate has up to four decimals of a percent, so its smallest step is a millionth.
const (
	rateDecimals = 4
	rateSteps    = 1_000_000
)

// RateInput returns a form field for a yearly rate in percent, such as the 6.875% of a mortgage. An
// empty field is nil. A rate with more decimals than the field shows keeps them until somebody
// types another one.
func RateInput[T any](model *validate.TypedForm[T], field widgets.Field, get func(T) *money.Rate, set func(*T, *money.Rate)) widgets.FormField[T] {
	read := func(record T) *int64 {
		rate := get(record)
		if rate == nil {
			return nil
		}
		steps, err := rate.Of(rateSteps, money.RoundHalfAwayFromZero)
		if err != nil {
			return nil // more than nine trillion percent
		}
		return &steps
	}
	write := func(record *T, steps *int64) {
		if steps == nil {
			set(record, nil)
			return
		}
		if rate, err := money.NewRate(*steps, rateSteps); err == nil {
			set(record, &rate)
		}
	}
	return numberInput(model, field, read, write, decimals(rateDecimals, kit.Lit("%"), true))
}

// DecimalInput returns a form field for a number with up to places decimals, such as a share of
// 0.00012. The value counts the smallest steps, so it stays exact: with 2 places "19.6" is 1960. An
// empty field is nil.
func DecimalInput[T any](model *validate.TypedForm[T], field widgets.Field, get func(T) *int64, set func(*T, *int64), places int) widgets.FormField[T] {
	return numberInput(model, field, get, set, decimals(places, kit.Text{}, false))
}

// PercentDecimalInput is DecimalInput for a percentage with up to places decimals, such as 24.99%
// or 4.125%. A trailing "%" is accepted without adding a suffix when the field label already names it.
func PercentDecimalInput[T any](model *validate.TypedForm[T], field widgets.Field, get func(T) *int64, set func(*T, *int64), places int) widgets.FormField[T] {
	return numberInput(model, field, get, set, decimals(places, kit.Text{}, true))
}

func decimals(places int, suffix kit.Text, percent bool) notation[int64] {
	return notation[int64]{
		read: func(text string) (*int64, kit.Text) {
			text = strings.TrimSpace(text)
			if percent {
				text = strings.TrimSpace(strings.TrimSuffix(text, "%"))
			}
			value, wrong := readDecimal(text, places)
			return &value, wrong
		},
		write:  func(value int64) string { return writeDecimal(value, places) },
		places: func() int { return places }, keypad: "decimal", suffix: suffix,
	}
}

// EvaluateAmount returns how AmountInput reads an amount or a sum such as "12+8.50", for the
// Evaluate of a kit.CurrencyField outside a form.
func EvaluateAmount(currency string) func(string) (int64, bool) {
	return func(text string) (int64, bool) {
		amount, wrong := readAmount(text, currency)
		return amount, wrong.Zero()
	}
}

// PlainAmount reads an amount that is no sum, as AmountInput reads it, for a kit.CurrencyField outside
// a form. The field itself takes "0,125" for 125; this does not.
func PlainAmount(text, code string) (money.Money, bool) {
	amount, wrong := readDecimal(strings.TrimSpace(text), currency.Decimals(code))
	return money.New(amount, code), wrong.Zero()
}

// EvaluatePlain is EvaluateAmount for an amount that is no sum and not below zero.
func EvaluatePlain(currency string) func(string) (int64, bool) {
	return func(text string) (int64, bool) {
		amount, ok := PlainAmount(text, currency)
		return amount.Amount, ok && !amount.IsNegative()
	}
}

// KindOptions names kinds of account for a picker or a filter. They keep their order, which the
// kernel decides, and a page passes them as it got them.
func KindOptions[K ~string](_ context.Context, kinds []K) []kit.Option {
	out := make([]kit.Option, len(kinds))
	for i, kind := range kinds {
		out[i] = kit.Option{Value: string(kind), Label: kit.Msg("web.kind." + string(kind))}
	}
	return out
}
