// SPDX-License-Identifier: MIT

package receipttext

import (
	"reflect"
	"testing"
	"time"
)

func TestRead(t *testing.T) {
	june := time.Date(2026, time.June, 14, 0, 0, 0, 0, time.UTC)
	for name, tc := range map[string]struct {
		text     string
		decimals int
		want     Receipt
		ok       bool
	}{
		"a till receipt": {
			"CORNER MARKET\n12 Main St 90210\n06/14/2026 18:03\nBread  3.20 A\nMilk $1.10\nCoupon -0.50\nSubtotal 3.80\nTax 0.30\nTOTAL $4.10\nVISA 4.10\nChange 0.00",
			2, Receipt{"CORNER MARKET", june, 410, []Line{{"Bread", 320}, {"Milk", 110}, {"Coupon", -50}, {"Tax", 30}}}, true,
		},
		"decimals with a comma":      {"Bäckerei\n14.06.2026\nBrot 3,20\nSumme 3,20 €", 2, Receipt{"Bäckerei", june, 320, []Line{{"Brot", 320}}}, true},
		"no total":                   {"Shop\nBread 3.20\nMilk 1.10", 2, Receipt{"Shop", time.Time{}, 430, []Line{{"Bread", 320}, {"Milk", 110}}}, true},
		"a day that could be two":    {"Shop\n03/04/2026\nBread 3.20", 2, Receipt{"Shop", time.Time{}, 320, []Line{{"Bread", 320}}}, true},
		"yen":                        {"Shop\nRamen 980\nTotal: ¥980", 0, Receipt{"Shop", time.Time{}, 980, []Line{{"Ramen", 980}}}, true},
		"a number is no amount":      {"Shop\nTable 12\nThanks", 2, Receipt{Shop: "Shop"}, false},
		"more discount than price":   {"Shop\nCoupon -5.00\nBread 3.20", 2, Receipt{Shop: "Shop", Total: -180, Lines: []Line{{"Coupon", -500}, {"Bread", 320}}}, false},
		"nothing":                    {"", 2, Receipt{}, false},
		"a sum too large to be true": {"Shop\nA 92233720368547758.07\nB 92233720368547758.07", 2, Receipt{}, false},
	} {
		if got, ok := Read(tc.text, tc.decimals); ok != tc.ok || !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: got %+v, %v", name, got, ok)
		}
	}
}
