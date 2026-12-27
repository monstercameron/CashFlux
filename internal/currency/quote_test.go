// SPDX-License-Identifier: MIT

package currency

import (
	"encoding/json"
	"errors"
	"math"
	"reflect"
	"testing"

	"github.com/monstercameron/CashFlux/internal/money"
)

func TestParseQuote(t *testing.T) {
	for text, want := range map[string]string{
		"1.08": "1.08", "1,08": "1.08", "0,125": "0.125", "0,925": "0.925", " 1 234.5 ": "1234.5", "1 234,567": "1234.567",
		"1234,567": "1234.567", "0.0066": "0.0066", ".5": "0.5", "3.": "3", "007": "7",
		"1.0800000000000000": "1.08", "0.000000000001": "0.000000000001", "999999999999.999999999999": "999999999999.999999999999",
	} {
		rate, err := ParseQuote(text)
		if err != nil || rate.String() != want {
			t.Errorf("ParseQuote(%q) = %s, %v; want %s", text, rate, err, want)
		}
	}
	for _, text := range []string{
		"", " ", ".", ",", "0", "0.000", "-1", "-0", "+1", "one", "NaN", "Inf", "1e5", "0x10", "1_000", "127/108",
		"1.234,50", "1.2.3", "1000000000000", "0.0000000000001", "1.08 EUR", "١",
		"1,234", " 12,345 ", "123,456", "1,000", "01,234",
	} {
		if rate, err := ParseQuote(text); !errors.Is(err, ErrNotAQuote) || rate.Sign() != 0 {
			t.Errorf("ParseQuote(%q) = %s, %v; want ErrNotAQuote", text, rate, err)
		}
	}
}

// A rate that was saved is the same rate when it is read again, in every form that it was ever saved in.
func TestASavedRateReadsBackExactly(t *testing.T) {
	table := Quotes(map[string]float64{"EUR": 1.08, "JPY": 0.0066, "IRR": 6.6e-05, "BTC": 98000, "XXX": 0})
	table["GBP"] = rate(t, "127/108")
	table["CAD"] = rate(t, "0.123456789012345678901234567890")
	saved, err := json.Marshal(table)
	if err != nil {
		t.Fatal(err)
	}
	var read map[string]money.Rate
	if err := json.Unmarshal(saved, &read); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(read, table) {
		t.Fatalf("read %v, saved %v", read, table)
	}
	for form, want := range map[string]string{
		`1.08`: "1.08", `"1.08"`: "1.08", `6.6e-05`: "0.000066", `"127/108"`: "127/108", `1.0800`: "1.08", `-2`: "-2", `0`: "0",
	} {
		var got money.Rate
		if err := json.Unmarshal([]byte(form), &got); err != nil || got.String() != want || !reflect.DeepEqual(got, rate(t, want)) {
			t.Errorf("%s is read as %s, %v; want %s", form, got, err, want)
		}
	}
	for _, form := range []string{`"one"`, `"1/0"`, `"1e99999999"`, `true`, `"NaN"`, `""`} {
		var got money.Rate
		if err := json.Unmarshal([]byte(form), &got); err == nil {
			t.Errorf("%s is read as %s", form, got)
		}
	}
}

func TestQuotesThatAreNoNumbersConvertNothing(t *testing.T) {
	table := Rates{Base: "USD", Rates: Quotes(map[string]float64{
		"EUR": math.NaN(), "GBP": math.Inf(1), "CAD": 0, "JPY": -1, "CHF": 1.1,
	})}
	for _, code := range []string{"EUR", "GBP", "CAD", "JPY"} {
		if _, err := table.ToBase(money.New(100, code)); !errors.Is(err, ErrInvalidRate) {
			t.Errorf("%s: %v, want ErrInvalidRate", code, err)
		}
	}
	if got, err := table.ToBase(money.New(100, "CHF")); err != nil || got != money.New(110, "USD") {
		t.Errorf("CHF: %v, %v", got, err)
	}
}

// A rate with no end as a decimal is not rounded before the amount is.
func TestAFractionConvertsExactly(t *testing.T) {
	table := Rates{Base: "EUR", Rates: map[string]money.Rate{"USD": rate(t, "100/108")}}
	if got, err := table.ToBase(money.New(108_000_000_000_000, "USD")); err != nil || got.Amount != 100_000_000_000_000 {
		t.Errorf("got %v, %v", got, err)
	}
}

func TestQuoteText(t *testing.T) {
	for text, want := range map[string]string{
		"1.08": "1.08", "0.000066": "0.000066", "100/108": "0.925926", "1/42000": "0.0000238095", "50000/3": "16666.666667",
		"0.12345678901234": "0.123457", "0": "0",
	} {
		if got := QuoteText(rate(t, text)); got != want {
			t.Errorf("QuoteText(%s) = %s, want %s", text, got, want)
		}
	}
}

func TestQuoteTexts(t *testing.T) {
	if text, inverse := QuoteTexts(rate(t, "1.08")); text != "1.08" || inverse != "0.925926" {
		t.Errorf("got %q and %q", text, inverse)
	}
	if text, inverse := QuoteTexts(money.Rate{}); text != "" || inverse != "" {
		t.Errorf("no rate is shown as %q and %q", text, inverse)
	}
}

func TestInverse(t *testing.T) {
	if got, err := Inverse(rate(t, "1.08")); err != nil || got.Cmp(rate(t, "100/108")) != 0 {
		t.Errorf("got %s, %v", got, err)
	}
	if _, err := Inverse(money.Rate{}); !errors.Is(err, ErrInvalidRate) {
		t.Errorf("zero: %v", err)
	}
}

func rate(t *testing.T, text string) money.Rate {
	t.Helper()
	rate, err := money.ParseRate(text)
	if err != nil {
		t.Fatal(err)
	}
	return rate
}

func TestReadQuoteSaysWhenACommaIsUnclear(t *testing.T) {
	// Ambiguous comma-before-three-digits texts ("1,234", "12,345") are refused by ParseQuote
	// instead of silently reading a rate 1,000× too small.
	for _, text := range []string{"1,234", " 12,345 ", "1,000", "one,two"} {
		if _, unsure, err := ReadQuote(text); err == nil || unsure {
			t.Errorf("%q: unsure=%v, err=%v; want error", text, unsure, err)
		}
	}
	for _, text := range []string{"1.234", "0,125", "0,925", ",925", "1,08", "1,2345", "1234", "1 234,567"} {
		rate, unsure, err := ReadQuote(text)
		if plain, _ := ParseQuote(text); err != nil || unsure || rate.Cmp(plain) != 0 {
			t.Errorf("%q: %s, %v, %v; want %s, false", text, rate, unsure, err, plain)
		}
	}
}
