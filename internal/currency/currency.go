// SPDX-License-Identifier: MIT

// Package currency provides a currency registry and multi-currency conversion
// for CashFlux. Accounts each hold their own currency; aggregate views convert
// to a user-chosen base currency using a manually maintained rate table.
//
// Pure Go, no platform dependencies; unit-tested on native Go.
package currency

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/monstercameron/CashFlux/internal/money"
)

// ErrUnknownRate is returned when a conversion needs a rate that the table does
// not provide.
var ErrUnknownRate = errors.New("currency: no exchange rate for currency")

// ErrInvalidRate is returned when a required rate is not finite and positive.
var ErrInvalidRate = errors.New("currency: exchange rate must be finite and positive")

// NoRate reports whether an error says that a currency has no exchange rate that can be used. Whoever adds up
// amounts names that currency then, and goes on with the others.
func NoRate(err error) bool { return errors.Is(err, ErrUnknownRate) || errors.Is(err, ErrInvalidRate) }

// Currency describes a currency for display and minor-unit math.
type Currency struct {
	Code     string // ISO-4217 code, uppercase (e.g. "USD")
	Symbol   string // display symbol (e.g. "$")
	Decimals int    // number of minor-unit digits (2 for USD, 0 for JPY)
	Name     string // human-readable name
}

// common are the currencies that are offered first, in every list that cannot show them all.
var common = []Currency{
	{"USD", "$", 2, "US Dollar"},
	{"EUR", "€", 2, "Euro"},
	{"GBP", "£", 2, "British Pound"},
	{"JPY", "¥", 0, "Japanese Yen"},
	{"CAD", "CA$", 2, "Canadian Dollar"},
	{"AUD", "A$", 2, "Australian Dollar"},
	{"CHF", "CHF", 2, "Swiss Franc"},
	{"CNY", "CN¥", 2, "Chinese Yuan"}, // C85: distinct from JPY "¥"
	{"INR", "₹", 2, "Indian Rupee"},
	{"MXN", "MX$", 2, "Mexican Peso"},
}

// registry holds every currency an account can be in. A code from old data that is not here still
// works: it has two decimals and is its own symbol.
var registry = register(common, others)

func register(lists ...[]Currency) map[string]Currency {
	out := make(map[string]Currency)
	for _, list := range lists {
		for _, c := range list {
			out[c.Code] = c
		}
	}
	return out
}

const defaultDecimals = 2

// Codes returns the registered currency codes, sorted — for building base-currency
// and exchange-rate pickers.
func Codes() []string {
	out := make([]string, 0, len(registry))
	for code := range registry {
		out = append(out, code)
	}
	sort.Strings(out)
	return out
}

// Common returns the codes of the few currencies that are offered first, sorted.
func Common() []string {
	out := make([]string, 0, len(common))
	for _, c := range common {
		out = append(out, c.Code)
	}
	sort.Strings(out)
	return out
}

// Offered returns the common codes together with the given ones, each once, sorted: what a list shows
// that has a line for each currency.
func Offered(codes ...string) []string {
	out := Common()
	for _, code := range codes {
		if code = normalize(code); code != "" {
			out = append(out, code)
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// Lookup returns the registered currency for a code and whether it was found.
func Lookup(code string) (Currency, bool) {
	c, ok := registry[normalize(code)]
	return c, ok
}

// Valid reports whether code is a known, registered currency (case-insensitive).
// A validated currency picker uses this to reject typos that would silently break
// conversion.
func Valid(code string) bool {
	_, ok := registry[normalize(code)]
	return ok
}

// List returns every registered currency sorted by code — for building a labelled
// currency picker (code + name).
func List() []Currency {
	out := make([]Currency, 0, len(registry))
	for _, c := range registry {
		out = append(out, c)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Code < out[j].Code })
	return out
}

// Decimals returns how many decimals the amounts of a currency have in the household that the app has
// open. It is for what the screens show and read. A calculation, an import or a file belongs to one
// household and takes the Units of that one, because another may be open.
func Decimals(code string) int { return Shown().Decimals(code) }

// MinorFromMajorChecked is Units.Minor for the household that the app has open.
func MinorFromMajorChecked(major float64, code string) (int64, error) {
	return Shown().Minor(major, code)
}

// MinorFromMajor is MinorFromMajorChecked for callers that validate the amount themselves; it
// returns 0 for a value that cannot be represented.
//
// Deprecated: use MinorFromMajorChecked.
func MinorFromMajor(major float64, code string) int64 {
	minor, err := MinorFromMajorChecked(major, code)
	if err != nil {
		return 0
	}
	return minor
}

// MajorFromMinor is Units.Major for the household that the app has open.
func MajorFromMinor(minor int64, code string) float64 { return Shown().Major(minor, code) }

// Symbol returns the display symbol for a code, defaulting to the code itself.
func Symbol(code string) string {
	if c, ok := registry[normalize(code)]; ok {
		return c.Symbol
	}
	return normalize(code)
}

func normalize(code string) string {
	if len(code) == 3 && code[0] >= 'A' && code[0] <= 'Z' && code[1] >= 'A' && code[1] <= 'Z' && code[2] >= 'A' && code[2] <= 'Z' {
		return code
	}
	return strings.ToUpper(strings.TrimSpace(code))
}

var unitRate, _ = money.NewRate(1, 1)

// Rates is a manually maintained exchange-rate table. Each entry is the value of
// one major unit of that currency expressed in major units of Base (e.g. with
// Base "USD", Rates["EUR"] = 1.08 means 1 EUR = 1.08 USD). The base currency
// itself always converts at 1.0 and need not appear in the map.
type Rates struct {
	Base  string
	Rates map[string]money.Rate
	// TwoDecimals are the units of the household whose amounts are converted.
	TwoDecimals Units
	// Past are the tables that held before, by the day until which they did.
	Past []Past
}

// rateToBase returns how many base units one unit of code is worth.
func (r Rates) rateToBase(code string) (money.Rate, error) {
	code = normalize(code)
	if code == normalize(r.Base) {
		return unitRate, nil
	}
	rate, ok := r.Rates[code]
	if !ok {
		return money.Rate{}, fmt.Errorf("%w: %q (base %q)", ErrUnknownRate, code, r.Base)
	}
	if rate.Sign() <= 0 {
		return money.Rate{}, fmt.Errorf("%w: %q", ErrInvalidRate, code)
	}
	return rate, nil
}

// Has reports whether amounts in a currency can be converted to the base currency.
func (r Rates) Has(code string) bool {
	_, err := r.rateToBase(code)
	return err == nil
}

// ToBase converts a Money value into the base currency of the rate table.
func (r Rates) ToBase(m money.Money) (money.Money, error) {
	return r.Convert(m, r.Base)
}

// LargerFirst orders amounts by what they are worth in the base currency, whatever their sign, the largest first.
// Amounts that cannot be converted come last, because nobody can say how large they are.
func (r Rates) LargerFirst(a, b money.Money) int { return cmp.Compare(r.size(b), r.size(a)) }

// HighestFirst orders balances of accounts by what they are worth in the base currency: what is owned most comes first,
// then what is owed least, and at the end what cannot be converted. Nothing is worth nothing in any currency.
func (r Rates) HighestFirst(a, b money.Money) int {
	worth := func(m money.Money) (minor int64, known bool) {
		if m.IsZero() {
			return 0, true
		}
		converted, err := r.ToBase(m)
		return converted.Amount, err == nil
	}
	worthA, knownA := worth(a)
	worthB, knownB := worth(b)
	switch {
	case knownA && knownB:
		return cmp.Compare(worthB, worthA)
	case knownA:
		return -1
	case knownB:
		return 1
	}
	return 0
}

// size is what an amount is worth in the base currency without its sign, and -1 when that is not known.
func (r Rates) size(m money.Money) int64 {
	worth, err := r.ToBase(m)
	if err == nil {
		worth, err = worth.AbsChecked()
	}
	if err != nil {
		return -1
	}
	return worth.Amount
}

// Worth returns what one minor unit of a currency is worth in minor units of another one, exactly. Whoever adds up
// amounts of several currencies month by month keeps each in its own and multiplies by it.
func (r Rates) Worth(from, to string) (money.Rate, error) {
	from, to = normalize(from), normalize(to)
	if from == to {
		return money.NewRate(1, 1)
	}
	rate, err := r.rateToBase(from)
	if err != nil {
		return money.Rate{}, err
	}
	if to != normalize(r.Base) {
		toRate, err := r.rateToBase(to)
		if err != nil {
			return money.Rate{}, err
		}
		if rate, err = rate.Div(toRate); err != nil {
			return money.Rate{}, err
		}
	}
	if toWhole, fromWhole := r.TwoDecimals.Whole(to), r.TwoDecimals.Whole(from); toWhole != fromWhole {
		units, err := money.NewRate(toWhole, fromWhole)
		if err != nil {
			return money.Rate{}, err
		}
		rate = rate.Mul(units)
	}
	return rate, nil
}

// Convert converts a Money value into the target currency by routing through the
// base currency. The arithmetic is exact, reading each rate as the decimal number that was
// entered, and rounds once at the end to the target currency's minor units (half away from
// zero). Invalid rates return ErrInvalidRate; a rounded result outside the int64 range returns
// an error wrapping money.ErrOverflow.
func (r Rates) Convert(m money.Money, toCurrency string) (money.Money, error) {
	to := normalize(toCurrency)
	if m.Currency == to {
		return m, nil
	}
	rate, err := r.Worth(m.Currency, to)
	if err != nil {
		return money.Money{}, err
	}
	amount, err := rate.Of(m.Amount, money.RoundHalfAwayFromZero)
	if err != nil {
		return money.Money{}, fmt.Errorf("currency: convert %s to %s: %w", m, to, err)
	}
	return money.New(amount, to), nil
}

// ConvertBetween converts amt (in integer minor units of from) to integer minor
// units of to, routing through the base currency of rates. It is a pure-Go
// helper for business logic that works with raw int64 amounts rather than
// money.Money values.
//
// Same-currency conversions are identity and never consult the rate table.
// When a required rate is missing, ConvertBetween returns 0 and a descriptive
// error wrapping ErrUnknownRate.
func ConvertBetween(amt int64, from, to string, rates Rates) (int64, error) {
	result, err := rates.Convert(money.New(amt, from), to)
	if err != nil {
		return 0, err
	}
	return result.Amount, nil
}
