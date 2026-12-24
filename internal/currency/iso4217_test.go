// SPDX-License-Identifier: MIT

package currency

import (
	"slices"
	"testing"

	"github.com/monstercameron/CashFlux/internal/money"
)

func TestEveryCurrencyIsListedOnceWithItsOwnDecimals(t *testing.T) {
	seen, symbols := map[string]bool{}, map[string]string{}
	for _, c := range append(slices.Clone(common), others...) {
		if len(c.Code) != 3 || c.Code != normalize(c.Code) || c.Name == "" || c.Symbol == "" || c.Decimals < 0 || c.Decimals > 3 {
			t.Errorf("wrong entry: %+v", c)
		}
		if seen[c.Code] {
			t.Errorf("%s is listed twice", c.Code)
		}
		if other, taken := symbols[c.Symbol]; taken {
			t.Errorf("%s and %s share the symbol %s", c.Code, other, c.Symbol)
		}
		seen[c.Code], symbols[c.Symbol] = true, c.Code
	}
	if len(seen) != 155 {
		t.Errorf("got %d currencies", len(seen))
	}
	none := []string{"BIF", "CLP", "DJF", "GNF", "ISK", "JPY", "KMF", "KRW", "PYG", "RWF", "UGX", "VND", "VUV", "XAF", "XOF", "XPF"}
	three := []string{"BHD", "IQD", "JOD", "KWD", "LYD", "OMR", "TND"}
	for code := range seen {
		want := 2
		switch {
		case slices.Contains(none, code):
			want = 0
		case slices.Contains(three, code):
			want = 3
		}
		if got := Decimals(code); got != want {
			t.Errorf("%s has %d decimals, want %d", code, got, want)
		}
	}
	for _, code := range []string{"XAU", "XXX", "XTS", "BOV"} {
		if Valid(code) {
			t.Errorf("%s is nothing to keep an account in", code)
		}
	}
	if got := Common(); len(got) != 10 || !slices.IsSorted(got) {
		t.Errorf("got %q", got)
	}
	if got := Offered("krw", "USD", " ", "KRW"); len(got) != 11 || !slices.IsSorted(got) || !slices.Contains(got, "KRW") {
		t.Errorf("got %q", got)
	}
}

func TestConvertBetweenThreeAndNoDecimals(t *testing.T) {
	rates := Rates{Base: "USD", Rates: Quotes(map[string]float64{"KWD": 3.25, "KRW": 0.0007})}
	// 1.500 dinars are 4.875 dollars, which are 6964.28… won.
	got, err := rates.Convert(money.New(1500, "KWD"), "KRW")
	if err != nil || got != money.New(6964, "KRW") {
		t.Errorf("got %v, %v", got, err)
	}
}
