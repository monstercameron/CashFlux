// SPDX-License-Identifier: MIT

package currency

import "github.com/monstercameron/CashFlux/internal/money"

// perDollar is roughly how much of each common currency 100 US dollars buy (2026). It is only for About:
// no amount is ever converted with it.
var perDollar = map[string]int64{
	"USD": 100, "EUR": 90, "GBP": 77, "JPY": 15_000, "CAD": 138, "AUD": 150, "CHF": 82, "CNY": 710, "INR": 8_700, "MXN": 1_850,
}

// aboutDigits is the smallest number of two digits: an example needs no more.
const aboutDigits = 10

// About is roughly what one unit of a common currency is worth in another, in two or three digits: a yen is about
// 0.0067 dollars and a dollar about 150 yen. It is the example in a form that asks for a rate, so that somebody sees
// which way round the rate goes, and never a rate to calculate with. ok is false for a currency it does not know.
func About(code, base string) (rate money.Rate, ok bool) {
	one, other := perDollar[normalize(code)], perDollar[normalize(base)]
	if one == 0 || other == 0 {
		return money.Rate{}, false
	}
	exact, err := money.NewRate(other, one)
	if err != nil {
		return money.Rate{}, false
	}
	for scale := int64(1); ; scale *= 10 {
		digits, err := exact.Of(scale, money.RoundHalfAwayFromZero)
		if err != nil {
			return money.Rate{}, false
		}
		if digits >= aboutDigits {
			rate, err = money.NewRate(digits, scale)
			return rate, err == nil
		}
	}
}
