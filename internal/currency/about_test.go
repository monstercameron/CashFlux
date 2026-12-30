// SPDX-License-Identifier: MIT

package currency

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/money"
)

func TestAboutFitsTheTwoCurrencies(t *testing.T) {
	for pair, want := range map[[2]string]string{
		{"USD", "JPY"}: "150", {"JPY", "USD"}: "0.0067", {"EUR", "USD"}: "1.1", {"USD", "EUR"}: "0.9", {"usd", " jpy "}: "150", {"JPY", "INR"}: "0.58",
	} {
		rate, ok := About(pair[0], pair[1])
		exact, err := money.ParseRate(want)
		if err != nil {
			t.Fatal(err)
		}
		if !ok || rate.Cmp(exact) != 0 {
			t.Errorf("1 %s is about %v %s, want %s", pair[0], rate, pair[1], want)
		}
	}
	for _, pair := range [][2]string{{"USD", "KWD"}, {"XXX", "USD"}, {"", "USD"}, {"USD", ""}} {
		if rate, ok := About(pair[0], pair[1]); ok {
			t.Errorf("1 %s is about %v %s", pair[0], rate, pair[1])
		}
	}
}

// Every pair of the currencies that are offered first has an example, and it is the right way round: what one is
// worth in the other, times the way back, is about one.
func TestAboutKnowsEveryCommonCurrency(t *testing.T) {
	for _, code := range Common() {
		for _, base := range Common() {
			there, ok := About(code, base)
			back, known := About(base, code)
			if !ok || !known {
				t.Errorf("nothing about %s in %s", code, base)
				continue
			}
			if percent, err := there.Mul(back).Of(100, money.RoundHalfAwayFromZero); err != nil || percent < 90 || percent > 110 {
				t.Errorf("%s in %s: %v there and %v back", code, base, there, back)
			}
		}
	}
}
