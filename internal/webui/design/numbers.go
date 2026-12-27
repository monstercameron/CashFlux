// SPDX-License-Identifier: MIT

package design

import (
	"errors"
	"math"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/i18n"

	"github.com/monstercameron/GoWebFrameWidgets/kit"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/money"
)

// writtenMinus undoes what the pages do to a minus sign, so that a copied amount can be pasted: a real
// minus sign, and the joiner that keeps it on the line of its number.
var writtenMinus = strings.NewReplacer("\u2212", "-", "\u2060", "")

// readAmount reads an amount a person typed or pasted into minor units of a currency: "1,234.5",
// "$1234.50", "−12" or a sum such as "12+8.50" or "20 - 3.50". What could mean two amounts is
// refused with a reason, never guessed at. A minus sign without spaces is no sum, because a pasted
// date has those too.
func readAmount(text, code string) (int64, kit.Text) {
	text = writtenMinus.Replace(text)
	text = strings.ReplaceAll(text, " - ", "+-")
	terms := strings.Split(strings.TrimPrefix(strings.TrimSpace(text), "+"), "+")
	var total int64
	for _, term := range terms {
		amount, wrong := readTerm(term, code)
		if !wrong.Zero() {
			return 0, wrong
		}
		if amount > 0 && total > math.MaxInt64-amount || amount < 0 && total < math.MinInt64-amount {
			return 0, kit.Msg("web.form.tooLarge")
		}
		total += amount
	}
	return total, kit.Text{}
}

func readTerm(text, code string) (int64, kit.Text) {
	text, negative := strings.CutPrefix(strings.TrimSpace(text), "-")
	text = strings.TrimSpace(text)
	symbol := currency.Symbol(code)
	// People type "$" for Canadian dollars too, although they are written "CA$".
	mark := strings.TrimLeft(symbol, "ABCDEFGHIJKLMNOPQRSTUVWXYZ")
	for _, sign := range []string{symbol, code, mark} {
		if rest, found := strings.CutPrefix(text, sign); found && sign != "" {
			text = strings.TrimSpace(rest)
			break
		}
	}
	if negative {
		text = "-" + text
	}
	return readDecimal(text, currency.Decimals(code))
}

func writeAmount(amount int64, code string) string {
	return money.Group(money.FormatMinor(amount, currency.Decimals(code)))
}

// readDecimal reads a number with a point before its decimals and commas, if any, between
// thousands. "1,5", "0,125" and "1.234,50" are refused: elsewhere the two signs trade places.
func readDecimal(text string, decimals int) (int64, kit.Text) {
	whole, fraction, _ := strings.Cut(text, ".")
	groups := strings.Split(whole, ",")
	first := strings.TrimLeft(groups[0], "+-")
	misplaced := strings.Contains(fraction, ",") || len(groups) > 1 && (first == "" || len(first) > 3 || first[0] == '0')
	for _, group := range groups[1:] {
		misplaced = misplaced || len(group) != 3
	}
	if misplaced {
		return 0, kit.Msg("web.form.commas", example(decimals))
	}
	plain := strings.Join(groups, "")
	if fraction != "" {
		plain += "." + fraction
	}
	value, err := money.ParseMinor(plain, decimals)
	switch {
	case err == nil:
		return value, kit.Text{}
	case errors.Is(err, money.ErrOverflow):
		return 0, kit.Msg("web.form.tooLarge")
	case strings.Trim(whole+fraction, "+-,0123456789") != "" || len(fraction) <= decimals:
		return 0, kit.Msg("web.form.number", example(decimals))
	case decimals == 0:
		return 0, kit.Msg("web.form.whole")
	}
	return 0, kit.Msg("web.form.decimals", i18n.Int("count", decimals))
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
