// SPDX-License-Identifier: MIT

package design

import (
	"errors"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/i18n"

	"github.com/monstercameron/GoWebFrameWidgets/kit"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/money"
)

// readAmount reads an amount a person typed or pasted into minor units of a currency, as the kernel reads
// one: "1,234.5", "$1234.50", "−12" or a sum such as "12+8.50". What could mean two amounts is refused
// with a reason, never guessed at.
func readAmount(text, code string) (int64, kit.Text) {
	text, err := typed(text, currency.Decimals(code))
	if err != nil {
		return 0, refused(err, currency.Decimals(code))
	}
	amount, err := currency.Shown().ReadTyped(text, code)
	return amount, refused(err, currency.Decimals(code))
}

// typed writes what a person typed the way it is read. In Spanish people type a comma before the decimals,
// and the keypad of a phone may have nothing else: "12,50" and "1.234,56" can mean only one amount there.
// The field then shows it as the app writes it.
func typed(text string, decimals int) (string, error) {
	if Language() != "es" {
		return text, nil
	}
	return money.PointDecimals(text, decimals)
}

// writeDecimal writes a number that can have places decimals as readDecimal reads it: without the zeros at
// its end. "1,234" would be unclear in Spanish when it can have more than two, so it is written as 1234.
func writeDecimal(value int64, places int) string {
	text := money.FormatMinor(value, places)
	if places <= 2 || Language() != "es" {
		text = money.Group(text)
	}
	if places > 0 {
		text = strings.TrimSuffix(strings.TrimRight(text, "0"), ".")
	}
	return text
}

func writeAmount(amount int64, code string) string {
	return money.Group(money.FormatMinor(amount, currency.Decimals(code)))
}

// readDecimal reads a number with a point before its decimals and commas, if any, between
// thousands. "1,5", "0,125" and "1.234,50" are refused, except in Spanish: elsewhere the two signs trade places.
func readDecimal(text string, decimals int) (int64, kit.Text) {
	text, err := typed(text, decimals)
	if err != nil {
		return 0, refused(err, decimals)
	}
	value, err := money.ReadTyped(text, decimals)
	return value, refused(err, decimals)
}

// refused says why a number cannot be used, or nothing without an error.
func refused(err error, decimals int) kit.Text {
	switch {
	case err == nil:
		return kit.Text{}
	case errors.Is(err, money.ErrSeparators):
		return kit.Msg("web.form.commas", example(decimals))
	case errors.Is(err, money.ErrOverflow):
		return kit.Msg("web.form.tooLarge")
	case !errors.Is(err, money.ErrTooPrecise):
		return kit.Msg("web.form.number", example(decimals))
	case decimals == 0:
		return kit.Msg("web.form.whole")
	}
	return kit.Msg("web.form.decimals", i18n.Int("count", decimals))
}

// example is a number written the way readDecimal reads it, for its messages.
func example(decimals int) i18n.Arg {
	text := "1,234"
	if decimals > 0 {
		text += "." + ("5" + strings.Repeat("0", decimals))[:decimals]
	}
	return i18n.Str("example", text)
}

// readPercent reads "4.25" or "4.25%" as 425 hundredths of a percent.
func readPercent(text string) (int64, kit.Text) {
	return readDecimal(strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(text), "%")), 2)
}

func writePercent(hundredths int64) string {
	return strings.TrimSuffix(strings.TrimRight(money.FormatMinor(hundredths, 2), "0"), ".")
}

func readWhole(text string) (int64, kit.Text) { return readDecimal(text, 0) }

func writeWhole(number int64) string { return money.FormatMinor(number, 0) }
