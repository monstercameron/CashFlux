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
// one: "1,234.5", "$1234.50", "12,50", "−12" or a sum such as "12+8.50". What could mean two amounts is refused
// with a reason, never guessed at.
func readAmount(text, code string) (int64, kit.Text) {
	text, err := typed(text, currency.Decimals(code))
	if err != nil {
		return 0, refused(err, currency.Decimals(code))
	}
	amount, err := currency.Shown().ReadTyped(text, code)
	return amount, refused(err, currency.Decimals(code))
}

// typed writes what a person typed the way it is read. The keypad of a phone can have a comma and no point, also
// with the app in English, so "12,50" and "1.234,56" are read as the one amount that they can mean. The field then
// shows it as the app writes it. Where a number can have more than two decimals, "1,234" can mean two. In English
// that is a thousand, as the app writes one, and commaNote says so. In Spanish it is refused.
func typed(text string, decimals int) (string, error) {
	pointed, err := money.PointDecimals(text, decimals)
	if err != nil && Language() != "es" {
		return text, nil
	}
	return pointed, err
}

// commaNote says how a text is read whose comma somebody could have meant otherwise, before it is saved, or
// nothing. as is that number as the app writes it.
func commaNote(text, as string, decimals int) kit.Text {
	pointed, err := money.PointDecimals(text, decimals)
	if err == nil && pointed == text {
		return kit.Text{}
	}
	text = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(text), "%"))
	if whole, fraction, _ := strings.Cut(text, ","); err == nil || strings.Trim(whole+fraction, "0123456789") != "" {
		return kit.Msg("web.form.reads", i18n.Str("number", as))
	}
	// With a zero before it 1,234 can only be decimals.
	return kit.Msg("web.form.readsThousand", i18n.Str("number", as), Named("other", strings.Replace(text, ",", ".", 1)), i18n.Str("way", "0"+text))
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

// readDecimal reads a number as typed describes.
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

// example is a number written the way readDecimal reads it, for its messages. High-precision fields
// (rates and shares) cap trailing zeros at two so error messages read "1234.50", not "1234.500000".
func example(decimals int) i18n.Arg {
	text := "1234"
	if decimals > 0 {
		if decimals > 2 {
			decimals = 2
		}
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
