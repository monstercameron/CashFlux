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
	amount, err := currency.Shown().ReadTyped(text, code)
	return amount, refused(err, currency.Decimals(code))
}

func writeAmount(amount int64, code string) string {
	return money.Group(money.FormatMinor(amount, currency.Decimals(code)))
}

// readDecimal reads a number with a point before its decimals and commas, if any, between
// thousands. "1,5", "0,125" and "1.234,50" are refused: elsewhere the two signs trade places.
func readDecimal(text string, decimals int) (int64, kit.Text) {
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
