// SPDX-License-Identifier: MIT

package repay

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/money"
)

func TestPercent(t *testing.T) {
	for _, v := range []float64{0, 0.01, 7.4, 24.99, 29.240000000001, 99.999, 100} {
		rate, err := money.Percent(v)
		if err != nil {
			t.Fatal(err)
		}
		if got, ok := Percent(rate, 100); !ok || got != v {
			t.Errorf("%v reads back as %v, %v", v, got, ok)
		}
	}
	for _, v := range []float64{-0.01, 100.01, 1e9} {
		rate, err := money.Percent(v)
		if err != nil {
			t.Fatal(err)
		}
		if got, ok := Percent(rate, 100); ok {
			t.Errorf("%v is %v", v, got)
		}
	}
}
