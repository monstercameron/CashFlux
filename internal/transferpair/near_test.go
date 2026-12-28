// SPDX-License-Identifier: MIT

package transferpair

import (
	"math"
	"testing"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestNear(t *testing.T) {
	rates := currency.Rates{Base: "USD", Rates: currency.Quotes(map[string]float64{"EUR": 1.1})} // float: the household's own rate
	usd, eur := func(minor int64) money.Money { return money.New(minor, "USD") }, func(minor int64) money.Money { return money.New(minor, "EUR") }
	for name, c := range map[string]struct {
		x, y       money.Money
		same, near bool
	}{
		"the same":           {usd(-110_00), usd(110_00), true, true},
		"a cent off":         {usd(-110_00), usd(110_01), false, false},
		"at the rate":        {usd(-110_00), eur(100_00), false, true},
		"three in a hundred": {usd(-113_30), eur(100_00), false, true},
		"more than that":     {usd(-113_40), eur(100_00), false, false},
		"no rate":            {usd(-110_00), money.New(100_00, "GBP"), false, false},
	} {
		if same, near, err := Near(c.x, c.y, rates); same != c.same || near != c.near || err != nil {
			t.Errorf("%s: %v, %v, %v", name, same, near, err)
		}
	}
	for _, pair := range [][2]money.Money{{usd(math.MinInt64), usd(1)}, {usd(1), usd(math.MinInt64)}} {
		if _, near, err := Near(pair[0], pair[1], rates); near || err == nil {
			t.Errorf("%v: %v, %v", pair, near, err)
		}
	}
}
