// SPDX-License-Identifier: MIT

package currency

import (
	"errors"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/monstercameron/CashFlux/internal/money"
)

// quoteDigits is how many digits a rate may have before its decimals, and how many decimals. It is far
// beyond every real currency, so what is longer is a slip of the hand.
const quoteDigits = 12

// ErrNotAQuote is returned by ParseQuote for a text that is no rate.
var ErrNotAQuote = errors.New("currency: a rate is a number above zero with at most 12 digits before and 12 after the decimals")

// ParseQuote reads a rate as a person types it, exactly: "1.08" and "1,08" are 108/100. Leading,
// trailing, and regular thousands-grouping spaces in the whole part (such as "1 234,567") are
// allowed; spaces inside fractional digits or irregular spaces in the whole part (such as "1,2 34"
// or "1 2,345") are refused. Zero, a number below zero, one with two separators, an ambiguous comma
// before three digits such as "1,234" or "1,000", and one that is longer than any real rate are
// refused.
func ParseQuote(text string) (money.Rate, error) {
	wrong := fmt.Errorf("%w: %.40q", ErrNotAQuote, text)
	trimmed := strings.TrimSpace(text)
	if trimmed == "" || !validQuoteSpaces(trimmed) || ambiguousQuoteComma(trimmed) {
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
	}, trimmed)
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

// validQuoteSpaces reports whether any spaces inside trimmed are regular thousands separators in
// the whole part (1–3 non-zero-led digits followed by 3-digit groups separated by single spaces),
// with no spaces adjacent to or inside the fractional part.
func validQuoteSpaces(trimmed string) bool {
	if !strings.ContainsFunc(trimmed, unicode.IsSpace) {
		return true
	}
	whole, decimals, hasSep := trimmed, "", false
	if i := strings.IndexAny(trimmed, ".,"); i >= 0 {
		whole, decimals, hasSep = trimmed[:i], trimmed[i+1:], true
	}
	if hasSep && strings.ContainsFunc(decimals, unicode.IsSpace) {
		return false
	}
	if !strings.ContainsFunc(whole, unicode.IsSpace) {
		return true
	}
	var groups []string
	start := 0
	for i, r := range whole {
		if unicode.IsSpace(r) {
			groups = append(groups, whole[start:i])
			start = i + utf8.RuneLen(r)
		}
	}
	groups = append(groups, whole[start:])
	if len(groups) < 2 {
		return true
	}
	first := groups[0]
	if len(first) < 1 || len(first) > 3 || first[0] == '0' {
		return false
	}
	for _, g := range groups[1:] {
		if len(g) != 3 {
			return false
		}
	}
	return true
}

// ambiguousQuoteComma reports whether trimmed uses a single comma between 1–3 non-zero digits and
// exactly 3 non-space digits (such as "1,234", "1,000", or "1,2 34"), where the comma could
// separate thousands instead of decimals. Leading-zero forms like "0,125" and space-grouped forms
// like "1 234,567" are clear.
func ambiguousQuoteComma(trimmed string) bool {
	whole, decimals, comma := strings.Cut(trimmed, ",")
	if !comma {
		return false
	}
	whole, decimals = strings.TrimSpace(whole), strings.TrimSpace(decimals)
	noSpaceDec := strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return -1
		}
		return r
	}, decimals)
	return len(whole) >= 1 && len(whole) <= 3 &&
		!strings.ContainsFunc(whole, unicode.IsSpace) &&
		strings.Trim(whole, "0") != "" && len(noSpaceDec) == 3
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
