// SPDX-License-Identifier: MIT

package currency

import (
	"errors"
	"fmt"
	"strings"

	"github.com/monstercameron/CashFlux/internal/money"
)

// quoteDigits is how many digits a rate may have before its decimals, and how many decimals. It is far
// beyond every real currency, so what is longer is a slip of the hand.
const quoteDigits = 12

// smallest and largest are the ends of what ParseQuote reads. Every real rate is far within them.
var smallest, largest = mustRate("1e-12"), mustRate("1e12")

func mustRate(text string) money.Rate {
	rate, err := money.ParseRate(text)
	if err != nil {
		panic(err)
	}
	return rate
}

// Likely reports whether a stored rate can be one: it is none that nobody could have typed, such as the 1e15 or the
// -1 of a damaged file, with which amounts would not add up any more. Zero is how earlier versions stored that there
// is no rate.
func Likely(rate money.Rate) bool {
	return rate.Sign() == 0 || rate.Cmp(smallest) >= 0 && rate.Cmp(largest) < 0
}

// ErrNotAQuote is returned by ParseQuote for a text that is no rate.
var ErrNotAQuote = errors.New("currency: a rate is a number above zero with at most 12 digits before and 12 after the decimals")

// ParseQuote reads a rate as a person types it, exactly, by the rules of every amount field
// (money.Ungroup): a point before the decimals, and commas between thousands. "1.08" is 108/100, and
// "1,08" is refused as it is for an amount. A single comma before three digits, as in "1,234", is
// refused too: a rate has many decimals, so it could just as well be 1.234, a thousand times less.
// Zero, a number below zero and one that is longer than any real rate are refused.
func ParseQuote(text string) (money.Rate, error) {
	wrong := fmt.Errorf("%w: %.40q", ErrNotAQuote, text)
	typed := strings.TrimSpace(text)
	plain, err := money.Ungroup(typed)
	if err != nil || strings.Count(typed, ",") == 1 && !strings.Contains(typed, ".") {
		return money.Rate{}, wrong
	}
	whole, decimals, _ := strings.Cut(plain, ".")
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
