// SPDX-License-Identifier: MIT

package setup

import (
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/prefs"
)

func TestRegion(t *testing.T) {
	for _, tt := range []struct {
		languages []string
		want      string
	}{
		{nil, ""},
		{[]string{"en"}, ""},
		{[]string{"de", "en-GB", "en-US"}, "GB"},
		{[]string{"zh-Hant-TW"}, "TW"},
		{[]string{"pt_br"}, "BR"},
		{[]string{"es-419", "es-MX"}, "MX"}, // Latin America is no single region
		{[]string{"en-u-ca-buddhist"}, ""},
		{[]string{"", "-", "x-US", "en-1é"}, ""},
	} {
		if got := Region(tt.languages); got != tt.want {
			t.Errorf("Region(%q) = %q, want %q", tt.languages, got, tt.want)
		}
	}
}

func TestWhatARegionUses(t *testing.T) {
	for _, tt := range []struct {
		region, currency string
		week             prefs.WeekStart
	}{
		{"", "", prefs.WeekSunday},
		{"US", "USD", prefs.WeekSunday},
		{"DE", "EUR", prefs.WeekMonday},
		{"GB", "GBP", prefs.WeekMonday},
		{"CH", "CHF", prefs.WeekMonday},
		{"EG", "EGP", prefs.WeekSaturday},
		{"JP", "JPY", prefs.WeekSunday},
		{"AQ", "", prefs.WeekMonday},
		{"S U", "", prefs.WeekMonday},
	} {
		if got := CurrencyOf(tt.region); got != tt.currency {
			t.Errorf("CurrencyOf(%q) = %q, want %q", tt.region, got, tt.currency)
		}
		if got := WeekStartOf(tt.region); got != tt.week {
			t.Errorf("WeekStartOf(%q) = %q, want %q", tt.region, got, tt.week)
		}
	}
}

// A region in two places would be paid in whichever the map gives first.
func TestEveryRegionStandsOnce(t *testing.T) {
	seen := make(map[string]string)
	for code, regions := range moneyOf {
		if len(code) != 3 || strings.ToUpper(code) != code {
			t.Errorf("%q is no currency code", code)
		}
		for region := range strings.FieldsSeq(regions) {
			if len(region) != 2 || seen[region] != "" {
				t.Errorf("%q of %s stands in %q as well, or is no region", region, code, seen[region])
			}
			seen[region] = code
		}
	}
	for _, days := range []string{sundays, saturdays} {
		for region := range strings.FieldsSeq(days) {
			if seen[region] == "" {
				t.Errorf("%q has a first day of the week and no currency", region)
			}
		}
	}
}
