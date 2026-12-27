// SPDX-License-Identifier: MIT

package currency

import (
	"errors"
	"fmt"
	"strings"
	"unicode"

	"github.com/monstercameron/CashFlux/internal/money"
)

// quoteDigits is how many digits a rate may have before its decimals, and how many decimals. It is far
// beyond every real currency, so what is longer is a slip of the hand.
const quoteDigits = 12

// ErrNotAQuote is returned by ParseQuote for a text that is no rate.
var ErrNotAQuote = errors.New("currency: a rate is a number above zero with at most 12 digits before and 12 after the decimals")

// ParseQuote reads a rate as a person types it, exactly: "1.08" and "1,08" are 108/100. Spaces are
// ignored. Zero, a number below zero, one with two separators, an ambiguous comma before three
// digits such as "1,234" or "1,000", and one that is longer than any real rate are refused.
func ParseQuote(text string) (money.Rate, error) {
	wrong := fmt.Errorf("%w: %.40q", ErrNotAQuote, text)
	if ambiguousQuoteComma(text) {
		return money.Rate{}, wrong
	}
	typed := strings.Map(func(r rune) rune {
		switch {
		case unicode.IsSpace(r):
			return -1
		case r == ',':
			return '.'
		}
		return r
	}, text)
	whole, decimals, _ := strings.Cut(typed, ".")
	if whole+decimals == "" || strings.Trim(whole+decimals, "0123456789") != "" {
		return money.Rate{}, wrong
	}
	if len(strings.TrimLeft(whole, "0")) > quoteDigits || len(strings.TrimRight(decimals, "0")) > quoteDigits {
		return money.Rate{}, wrong
	}
	rate, err := money.ParseRate("0" + whole + "." + decimals + "0")
	if err != nil || rate.Sign() <= 0 {
		return money.Rate{}, wrong
	}
	return rate, nil
}

// ambiguousQuoteComma reports whether text uses a single comma between 1–3 non-zero digits and
// exactly 3 digits (such as "1,234" or "1,000"), where the comma could separate thousands instead
// of decimals. Leading-zero forms like "0,125" and space-grouped forms like "1 234,567" are clear.
func ambiguousQuoteComma(text string) bool {
	whole, decimals, comma := strings.Cut(strings.TrimSpace(text), ",")
	if !comma {
		return false
	}
	whole, decimals = strings.TrimSpace(whole), strings.TrimSpace(decimals)
	return len(whole) >= 1 && len(whole) <= 3 &&
		!strings.ContainsFunc(whole, unicode.IsSpace) &&
		strings.Trim(whole, "0") != "" && len(decimals) == 3
}

// ReadQuote is ParseQuote that also reports whether the comma was unclear. Since ParseQuote now
// refuses ambiguous comma-before-three-digits forms such as "1,234", accepted rates are never unsure.
func ReadQuote(text string) (rate money.Rate, unsure bool, err error) {
	rate, err = ParseQuote(text)
	return rate, err == nil && ambiguousQuoteComma(text), err
}

// Quotes reads a table of rates written as numbers in the source code, such as that of the example
// household. Each number is taken as the decimal it was written as. One that is not finite becomes a
// rate that converts nothing.
func Quotes(rates map[string]float64) map[string]money.Rate {
	out := make(map[string]money.Rate, len(rates))
	for code, value := range rates {
		out[code] = Quote(value)
	}
	return out
}

// Quote is Quotes for one rate.
func Quote(value float64) money.Rate {
	rate, err := money.RateOf(value)
	if err != nil {
		return money.Rate{}
	}
	if rate, err = money.ParseRate(rate.String()); err != nil { // in lowest terms, as it is read back
		return money.Rate{}
	}
	return rate
}

// QuoteText writes a rate for a person: in full when it has at most twelve decimals, and otherwise
// with six decimals, or as many as a very small one needs to show six digits.
func QuoteText(rate money.Rate) string {
	text := rate.String()
	if _, decimals, _ := strings.Cut(text, "."); !strings.Contains(text, "/") && len(decimals) <= quoteDigits {
		return text
	}
	places := 6
	for floor := power(-1); places < 2*quoteDigits && rate.Sign() > 0 && rate.Cmp(floor) < 0; places++ {
		floor = floor.Mul(power(-1))
	}
	return rate.Decimal(places)
}

// QuoteTexts writes a rate and the same rate the other way round, as QuoteText does. Both are empty for
// a rate that converts nothing.
func QuoteTexts(rate money.Rate) (text, inverse string) {
	other, err := Inverse(rate)
	if err != nil {
		return "", ""
	}
	return QuoteText(rate), QuoteText(other)
}

// Inverse returns what one unit of the base currency is worth in the currency that has this rate.
func Inverse(rate money.Rate) (money.Rate, error) {
	if rate.Sign() <= 0 {
		return money.Rate{}, ErrInvalidRate
	}
	return power(0).Div(rate)
}

// plausible reports whether a rate that a service delivered can be one.
func plausible(rate money.Rate) bool {
	return rate.Cmp(power(-quoteDigits)) >= 0 && rate.Cmp(power(quoteDigits)) < 0
}

// power returns ten to the power of n.
func power(n int) money.Rate {
	rate, _ := money.ParseRate(fmt.Sprintf("1e%d", n)) // it fails for powers beyond 400 only
	return rate
}
