// SPDX-License-Identifier: MIT

package currency

import (
	"fmt"
	"math"
	"math/rand/v2"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/money"
)

func refConvert(r Rates, m money.Money, toCurrency string) (money.Money, error) {
	norm := func(s string) string { return strings.ToUpper(strings.TrimSpace(s)) }
	to := norm(toCurrency)
	if m.Currency == to {
		return m, nil
	}
	rateToBase := func(code string) (money.Rate, error) {
		code = norm(code)
		if code == norm(r.Base) {
			return money.NewRate(1, 1)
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
	rate, err := rateToBase(m.Currency)
	if err != nil {
		return money.Money{}, err
	}
	toRate, err := rateToBase(to)
	if err != nil {
		return money.Money{}, err
	}
	if rate, err = rate.Div(toRate); err != nil {
		return money.Money{}, err
	}
	units, err := money.NewRate(r.TwoDecimals.Whole(to), r.TwoDecimals.Whole(m.Currency))
	if err != nil {
		return money.Money{}, err
	}
	amount, err := rate.Mul(units).Of(m.Amount, money.RoundHalfAwayFromZero)
	if err != nil {
		return money.Money{}, fmt.Errorf("currency: convert %s to %s: %w", m, to, err)
	}
	return money.New(amount, to), nil
}

func TestConvertFastPathParity(t *testing.T) {
	zero, _ := money.NewRate(0, 1)
	neg, _ := money.NewRate(-1, 2)
	tables := []Rates{
		{Base: "USD", Rates: Quotes(map[string]float64{"EUR": 1.085, "JPY": 0.0067, "KWD": 3.25, "GBP": 1.27, "CAD": 0.73})},
		{Base: "USD", Rates: map[string]money.Rate{"EUR": Quotes(map[string]float64{"EUR": 1.085})["EUR"], "BAD": zero, "NEG": neg}, TwoDecimals: OnceTwoDecimals()},
		{Base: " usd ", Rates: Quotes(map[string]float64{"EUR": 1.005, "JPY": 0.0065})},
		{Base: "", Rates: Quotes(map[string]float64{"EUR": 1.1})},
	}
	codes := []string{"USD", "usd", " EUR ", "EUR", "JPY", "KWD", "GBP", "CAD", "CHF", "BAD", "NEG", ""}
	amounts := []int64{0, 1, -1, 50, -50, 100, -100, 12345, -12345, math.MaxInt64, math.MinInt64}
	for _, r := range tables {
		for _, from := range codes {
			for _, to := range codes {
				for _, amt := range amounts {
					m := money.New(amt, from)
					got, gotErr := r.Convert(m, to)
					want, wantErr := refConvert(r, m, to)
					if (gotErr == nil) != (wantErr == nil) || got != want {
						t.Fatalf("Convert(%v, %q) base=%q = (%v, %v); want (%v, %v)", m, to, r.Base, got, gotErr, want, wantErr)
					}
					if gotErr != nil && gotErr.Error() != wantErr.Error() {
						t.Fatalf("Convert(%v, %q) err = %q; want %q", m, to, gotErr.Error(), wantErr.Error())
					}
				}
			}
		}
	}
	rng := rand.New(rand.NewPCG(2026_12_27, 42))
	r := tables[0]
	validCodes := []string{"USD", "EUR", "JPY", "KWD", "GBP", "CAD"}
	for range 50_000 {
		from := validCodes[rng.IntN(len(validCodes))]
		to := validCodes[rng.IntN(len(validCodes))]
		amt := rng.Int64N(20_000_000) - 10_000_000
		m := money.New(amt, from)
		got, gotErr := r.Convert(m, to)
		want, wantErr := refConvert(r, m, to)
		if (gotErr == nil) != (wantErr == nil) || got != want {
			t.Fatalf("rand Convert(%v, %q) = (%v, %v); want (%v, %v)", m, to, got, gotErr, want, wantErr)
		}
	}
}

func BenchmarkRatesConvert3000(b *testing.B) {
	r := Rates{Base: "USD", Rates: Quotes(map[string]float64{"EUR": 1.085, "JPY": 0.0067})}
	items := make([]money.Money, 3000)
	for i := range items {
		switch i % 10 {
		case 0:
			items[i] = money.New(int64(-1000-i*13), "EUR")
		case 5:
			items[i] = money.New(int64(-5000-i*7), "JPY")
		default:
			items[i] = money.New(int64(-1000-i*11), "USD")
		}
	}
	b.Run("old", func(b *testing.B) {
		b.ReportAllocs()
		var sink money.Money
		for b.Loop() {
			for _, m := range items {
				var err error
				sink, err = refConvert(r, m, r.Base)
				if err != nil {
					b.Fatal(err)
				}
			}
		}
		_ = sink
	})
	b.Run("new", func(b *testing.B) {
		b.ReportAllocs()
		var sink money.Money
		for b.Loop() {
			for _, m := range items {
				var err error
				sink, err = r.Convert(m, r.Base)
				if err != nil {
					b.Fatal(err)
				}
			}
		}
		_ = sink
	})
}
