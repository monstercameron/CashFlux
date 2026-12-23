// SPDX-License-Identifier: MIT

package currency_test

import (
	"math"
	"slices"
	"sync"
	"testing"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestOnceTwoDecimalsAreTheOnesThatHaveNoneOrThree(t *testing.T) {
	once := currency.OnceTwoDecimals()
	if len(once) != 22 || !slices.IsSorted(once) {
		t.Errorf("%d currencies, sorted: %v; want 22, sorted", len(once), slices.IsSorted(once))
	}
	for _, code := range once {
		if own := currency.Units(nil).Decimals(code); own != 0 && own != 3 {
			t.Errorf("%s has %d decimals of its own, want none or three", code, own)
		}
		if got := once.Decimals(code); got != 2 {
			t.Errorf("%s was kept with %d decimals, want 2", code, got)
		}
	}
	once[0] = "USD"
	if currency.OnceTwoDecimals()[0] == "USD" {
		t.Error("the list can be changed from outside")
	}
}

// Neither a currency that the app always knew nor one that it does not know changes by standing in the list.
func TestUnitsHoldOnlyForWhatWasOnceUnknown(t *testing.T) {
	units := currency.Units{}.With("USD", "JPY", "XYZ", " krw", "KWD", "KRW")
	if !slices.Equal(units, currency.Units{"KRW", "KWD"}) {
		t.Errorf("units %v, want KRW and KWD", units)
	}
	for code, want := range map[string]int{"USD": 2, "JPY": 0, "XYZ": 2, "krw": 2, "KWD": 2, "ISK": 0, "BHD": 3} {
		if got := units.Decimals(code); got != want {
			t.Errorf("Decimals(%s) = %d, want %d", code, got, want)
		}
	}
}

func TestAmountsInTheUnitsOfAHousehold(t *testing.T) {
	for _, tt := range []struct {
		units        currency.Units
		m            money.Money
		plain, shown string
		major        float64
	}{
		{nil, money.New(12345, "KRW"), "12345", "₩12,345", 12345},
		{currency.Units{"KRW"}, money.New(12345, "KRW"), "123.45", "₩123.45", 123.45},
		{nil, money.New(12345, "KWD"), "12.345", "", 12.345},
		{currency.Units{"KWD"}, money.New(-12345, "KWD"), "-123.45", "", -123.45},
		{currency.Units{"KWD"}, money.New(12345, "USD"), "123.45", "$123.45", 123.45},
	} {
		if got := tt.units.Plain(tt.m); got != tt.plain {
			t.Errorf("Plain(%v) with %v = %s, want %s", tt.m, tt.units, got, tt.plain)
		}
		if got := tt.units.Format(tt.m); tt.shown != "" && got != tt.shown {
			t.Errorf("Format(%v) with %v = %s, want %s", tt.m, tt.units, got, tt.shown)
		}
		if got := tt.units.Major(tt.m.Amount, tt.m.Currency); got != tt.major {
			t.Errorf("Major(%v) with %v = %v, want %v", tt.m, tt.units, got, tt.major)
		}
		if got, err := tt.units.Minor(tt.major, tt.m.Currency); err != nil || got != tt.m.Amount {
			t.Errorf("Minor(%v) with %v = %d, %v, want %d", tt.major, tt.units, got, err, tt.m.Amount)
		}
	}
	for _, bad := range []float64{math.NaN(), math.Inf(1), 1e30} {
		if _, err := (currency.Units{}).Minor(bad, "USD"); err == nil {
			t.Errorf("Minor(%v) gave an amount", bad)
		}
	}
}

// The same money is worth the same whichever units it is counted in, for every one of the 22 and in both
// directions: 1,000 won are 0.75 dollars, written as 1000 or as 100000.
func TestExchangeRatesGoByTheUnits(t *testing.T) {
	for _, code := range currency.OnceTwoDecimals() {
		for _, units := range []currency.Units{nil, {code}} {
			rates := currency.Rates{Base: "USD", Rates: currency.Quotes(map[string]float64{code: 0.00075}), TwoDecimals: units}
			held := money.New(1000*units.Whole(code), code)
			if got, err := rates.Convert(held, "USD"); err != nil || got != money.New(75, "USD") {
				t.Errorf("1000 %s with units %v = %v, %v, want 75 cents", code, units, got, err)
			}
			if got, err := rates.Convert(money.New(75, "USD"), code); err != nil || got != held {
				t.Errorf("75 cents in %s with units %v = %v, %v, want %v", code, units, got, err, held)
			}
		}
	}
}

// Screens may read the units while a household opens. The test needs -race to say something.
func TestShow(t *testing.T) {
	t.Cleanup(currency.Show(nil))
	given := currency.Units{"KRW"}
	back := currency.Show(given)
	given[0] = "KWD"
	if got := currency.Decimals("KRW"); got != 2 {
		t.Errorf("KRW is shown with %d decimals, want 2", got)
	}
	if back(); currency.Decimals("KRW") != 0 {
		t.Error("the units before did not come back")
	}
	var all sync.WaitGroup
	for range 4 {
		all.Go(func() {
			for range 200 {
				if got := currency.Decimals("KWD"); got != 2 && got != 3 {
					t.Errorf("KWD is shown with %d decimals", got)
				}
			}
		})
	}
	for range 200 {
		currency.Show(currency.Units{"KWD"})
		currency.Show(nil)
	}
	all.Wait()
}
