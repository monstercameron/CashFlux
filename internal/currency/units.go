// SPDX-License-Identifier: MIT

package currency

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"sync/atomic"
	"unicode"
	"unicode/utf8"

	"github.com/monstercameron/CashFlux/internal/money"
)

// onceTwo are the currencies that the apps before version 3 of the saved household did not know. They
// kept their amounts with two decimals, although they have none or three. The list is history: it stays
// as it is when a currency changes.
var onceTwo = []string{
	"BHD", "BIF", "CLP", "DJF", "GNF", "IQD", "ISK", "JOD", "KMF", "KRW", "KWD", "LYD", "OMR", "PYG", "RWF",
	"TND", "UGX", "VND", "VUV", "XAF", "XOF", "XPF",
}

// OnceTwoDecimals returns the currencies whose amounts the apps before version 3 of the saved household
// kept with two decimals, although they have none or three, sorted.
func OnceTwoDecimals() Units { return slices.Clone(onceTwo) }

// Units are the currencies whose amounts a household keeps with two decimals, although they have none or
// three: those it used before the app knew them. Every other currency has its own decimals. A household
// never changes how it keeps a currency, because that would change what its saved amounts are worth.
type Units []string

// Decimals returns how many decimals the amounts of a currency have in this household. A code that is
// not known has two.
func (u Units) Decimals(code string) int {
	code = normalize(code)
	c, known := registry[code]
	if !known || c.Decimals != defaultDecimals && slices.Contains(u, code) {
		return defaultDecimals
	}
	return c.Decimals
}

// With returns the units of u together with more, sorted. Only a currency that was once kept with two
// decimals can be one of them; the others are left out. u stays as it is.
func (u Units) With(more ...string) Units {
	var out Units
	for _, code := range slices.Concat(u, more) {
		if code = normalize(code); slices.Contains(onceTwo, code) {
			out = append(out, code)
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// Differ returns the currencies of which one of the two households keeps the amounts with two decimals
// and the other does not, sorted.
func (u Units) Differ(other Units) []string {
	var out []string
	for _, code := range u.With(other...) {
		if u.Decimals(code) != other.Decimals(code) {
			out = append(out, code)
		}
	}
	return out
}

// Format writes an amount for a person, with its symbol and with parentheses when it is below zero.
func (u Units) Format(m money.Money) string {
	return money.FormatAccounting(m.Amount, u.Decimals(m.Currency), Symbol(m.Currency))
}

// AmountText writes an amount for a sentence in this household's units, with its currency symbol,
// a minus sign when below zero, and without trailing all-zero decimals (e.g. "$1,234.50", "$600",
// "¥5,000", "CHF\u00a018.50").
func (u Units) AmountText(m money.Money) string {
	digits := u.Decimals(m.Currency)
	sym := Symbol(m.Currency)
	if last, _ := utf8.DecodeLastRuneInString(sym); unicode.IsLetter(last) {
		sym += "\u00a0"
	}
	text := money.FormatAccounting(m.Amount, digits, sym)
	if inside, negative := strings.CutPrefix(text, "("); negative {
		text = "\u2212" + strings.TrimSuffix(inside, ")")
	}
	if digits > 0 {
		text = strings.TrimSuffix(text, "."+strings.Repeat("0", digits))
	}
	return text
}

// Plain writes an amount as a number, without a symbol.
func (u Units) Plain(m money.Money) string {
	return money.FormatMinor(m.Amount, u.Decimals(m.Currency))
}

// Minor converts an amount in whole units (12.34 dollars) to the smallest units that this household
// counts in (1234 cents). It reads major as the decimal number it was written as and rounds half away
// from zero. A value that is not finite or does not fit is an error.
func (u Units) Minor(major float64, code string) (int64, error) {
	rate, err := money.RateOf(major)
	if err != nil {
		return 0, fmt.Errorf("currency: read amount in %s: %w", normalize(code), err)
	}
	return rate.Of(u.Whole(code), money.RoundHalfAwayFromZero)
}

// Major converts an amount in the smallest units to whole ones, for a chart or a formula. Sums stay in
// the smallest units.
func (u Units) Major(minor int64, code string) float64 {
	return float64(minor) / math.Pow10(u.Decimals(code))
}

// Reread returns the number for the amount that somebody typed when a number was stored in the smallest units of
// then, if it was meant in the currency to: 100000 stored as dollars was typed as 1,000.00, which is 1000 of the
// smallest units of the yen and 1000000 of those of the Kuwaiti dinar. What a currency has no units for is rounded
// half away from zero. Proved in formal/lean/CashFlux/MainCurrency.lean.
func (u Units) Reread(minor int64, then, to string) (int64, error) {
	rate, err := money.NewRate(u.Whole(to), u.Whole(then))
	if err != nil {
		return 0, fmt.Errorf("currency: read an amount again: %w", err)
	}
	return rate.Of(minor, money.RoundHalfAwayFromZero)
}

// Whole returns how many of the smallest units make one whole unit of a currency.
func (u Units) Whole(code string) int64 {
	units := int64(1)
	for range u.Decimals(code) {
		units *= 10
	}
	return units
}

// shown are the units of the household that the app has open. The value behind the pointer never changes.
var shown atomic.Pointer[Units]

// Show makes Decimals, and all that the screens write with it, follow the household that the app has
// open. Only the running app calls it, when it opens a household or the settings of that one change. It
// returns a function that brings back what was shown before.
func Show(u Units) (restore func()) {
	own := u.With()
	before := shown.Swap(&own)
	return func() { shown.Store(before) }
}

// Shown returns the units of the household that the app has open, for the screens. A calculation takes
// those of the household that it works on.
func Shown() Units {
	if u := shown.Load(); u != nil {
		return *u
	}
	return nil
}
