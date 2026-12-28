// SPDX-License-Identifier: MIT

package currency

import (
	"errors"
	"slices"
	"testing"

	"github.com/monstercameron/CashFlux/internal/money"
)

func TestSplitMark(t *testing.T) {
	for text, want := range map[string][2]string{
		"5": {"5", ""}, "$5": {"5", "$"}, "-$5": {"-5", "$"}, "$-5": {"-5", "$"}, "+€5": {"+5", "€"}, "5€": {"5", "€"}, "5 €": {"5", "€"},
		"CA$1,234.50": {"1,234.50", "CA$"}, "20EUR": {"20", "EUR"}, "EUR 20": {"20", "EUR"}, "20kr": {"20", "kr"}, "Fr.5": {"5", "Fr."}, "$.5": {".5", "$"},
		"\u2212\u2060¥500": {"-500", "¥"}, "cafe": {"cafe", ""}, "": {"", ""}, "-": {"-", ""}, "$": {"$", ""}, "1.5k": {"1.5", "k"}, "5-": {"5-", ""},
	} {
		if number, mark := SplitMark(text); number != want[0] || mark != want[1] {
			t.Errorf("SplitMark(%q) = %q, %q; want %q", text, number, mark, want)
		}
	}
}

func TestMeant(t *testing.T) {
	for mark, want := range map[string][]string{
		"€": {"EUR"}, "eur": {"EUR"}, "Euros": {"EUR"}, "¥": {"JPY", "CNY"}, "yen": {"JPY"}, "CA$": {"CAD"}, "US$": {"USD"}, "us dollars": {"USD"},
		"canadian dollars": {"CAD"}, "MX$": {"MXN"}, "₩": {"KRW", "KPW"}, "zł": {"PLN"}, "tree": nil, "": nil, "k": nil, "sol": nil,
	} {
		if got := Meant(mark); !slices.Equal(got, want) {
			t.Errorf("Meant(%q) = %q, want %q", mark, got, want)
		}
	}
	for mark, some := range map[string][]string{"$": {"USD", "CAD", "AUD", "MXN"}, "£": {"GBP", "EGP"}, "kr": {"SEK", "NOK", "DKK", "ISK"}, "dólares": {"USD", "CAD"}, "francs": {"CHF", "XOF"}} {
		for _, code := range some {
			if !Fits(mark, code) {
				t.Errorf("%q does not fit %s", mark, code)
			}
		}
		if Fits(mark, "EUR") {
			t.Errorf("%q fits euros", mark)
		}
	}
	// Every currency can be written with its own symbol, its code and its name.
	for _, c := range List() {
		for _, mark := range []string{c.Code, c.Symbol, c.Name} {
			if !Fits(mark, c.Code) {
				t.Errorf("%q does not fit %s", mark, c.Code)
			}
		}
	}
}

func TestCurrencyOfAText(t *testing.T) {
	for text, want := range map[string]string{
		"Milk 2.50\nTOTAL 2.50": "USD", "Milk €2.50\nTOTAL €2.50": "EUR", "Milk 2,50 €": "EUR", "TOTAL EUR 12.50": "EUR", "£12.50": "GBP", "¥1200": "JPY", "$12.50 card, €11.20": "USD",
		"CA$5": "CAD", "TOP 5 songs, TRY 2": "USD", "SKU ABC 123": "USD", "1.200 CHF": "CHF", "−$3": "USD", "₿3": "USD", "Room 5 EUROPA": "USD",
	} {
		if got := Of(text, "USD"); got != want {
			t.Errorf("%q is in %s, want %s", text, got, want)
		}
	}
	if got := Of("Coffee $4.50", "CAD"); got != "CAD" {
		t.Errorf("a dollar sign in Canada is %s", got)
	}
}

func TestReadTyped(t *testing.T) {
	for _, c := range []struct {
		text, code string
		want       int64
	}{{"20 EUR", "EUR", 2000}, {"20€", "EUR", 2000}, {"5,000 yen", "JPY", 5000}, {"usd 5", "USD", 500}, {"20 dollars", "CAD", 2000}, {"$5", "CAD", 500}, {"XYZ 5", "XYZ", 500}, {"€5 + 5€", "EUR", 1000}} {
		if got, err := (Units(nil)).ReadTyped(c.text, c.code); err != nil || got != c.want {
			t.Errorf("%q in %s: %d, %v; want %d", c.text, c.code, got, err, c.want)
		}
	}
	for _, c := range []struct {
		text, code string
		why        error
	}{
		{"€5", "USD", money.ErrInvalidAmount}, {"5 yen", "USD", money.ErrInvalidAmount}, {"5k", "USD", money.ErrInvalidAmount}, {"$5 + €5", "USD", money.ErrInvalidAmount},
		{"12,50", "USD", money.ErrSeparators}, {"1.5", "JPY", money.ErrTooPrecise}, {"99999999999999999999", "USD", money.ErrOverflow}, {"", "USD", money.ErrInvalidAmount},
	} {
		if got, err := (Units(nil)).ReadTyped(c.text, c.code); !errors.Is(err, c.why) || got != 0 {
			t.Errorf("%q in %s: %d, %v; want %v", c.text, c.code, got, err, c.why)
		}
	}
}
