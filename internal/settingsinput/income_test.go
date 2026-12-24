// SPDX-License-Identifier: MIT

package settingsinput

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/currency"
)

func TestParseMonthlyIncome(t *testing.T) {
	cases := []struct {
		raw, base string
		units     currency.Units
		wantAmt   int64
		wantErr   string
	}{
		{"", "USD", nil, 0, ""},
		{"   ", "JPY", nil, 0, ""},
		{"300000", "JPY", nil, 300000, ""},
		{"3000.00", "JPY", nil, 0, "prefs1.incomeInvalid"},
		{"5250.75", "USD", nil, 525075, ""},
		{"1250.500", "KWD", nil, 1250500, ""},
		{"1250.50", "KWD", currency.Units{"KWD"}, 125050, ""},
		{"1250.5001", "KWD", nil, 0, "prefs1.incomeInvalid"},
		{"0", "JPY", nil, 0, "prefs1.incomeZero"},
		{"0.00", "USD", nil, 0, "prefs1.incomeZero"},
		{"0.000", "KWD", nil, 0, "prefs1.incomeZero"},
		{"-", "USD", nil, 0, "prefs1.incomeInvalid"},
		{"4 000", "USD", nil, 0, "prefs1.incomeInvalid"},
		{"-100", "JPY", nil, 0, "prefs1.incomeInvalid"},
	}
	for _, tc := range cases {
		gotAmt, gotErr := ParseMonthlyIncome(tc.raw, tc.base, tc.units)
		if gotAmt != tc.wantAmt || gotErr != tc.wantErr {
			t.Errorf("ParseMonthlyIncome(%q, %q, %v) = (%d, %q), want (%d, %q)",
				tc.raw, tc.base, tc.units, gotAmt, gotErr, tc.wantAmt, tc.wantErr)
		}
	}
}
