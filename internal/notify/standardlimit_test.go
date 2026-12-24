// SPDX-License-Identifier: MIT

package notify

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestStandardLimit(t *testing.T) {
	for _, test := range []struct {
		rule, currency string
		units          currency.Units
		want           int64
	}{
		{RuleLarge, "USD", nil, 50000}, {RuleLarge, "EUR", nil, 50000}, {RuleLarge, "JPY", nil, 50000},
		{RuleLarge, "KWD", nil, 500000}, {RuleLarge, "KWD", currency.Units{"KWD"}, 50000},
		{RuleLarge, "INR", nil, 5000000}, {RuleLowBalance, "MXN", nil, 200000},
		{RuleLowBalance, "KWD", nil, 100000}, {RulePaycheck, "CNY", nil, 500000},
		{RulePaycheck, "KWD", nil, 500000}, {RuleUnusual, "JPY", nil, 5000},
		{RuleUnusual, "KWD", nil, 50000}, {RuleBillDue, "USD", nil, 0},
	} {
		if got := StandardLimit(test.rule, test.currency, test.units); got != test.want {
			t.Errorf("%s in %s (units %v): %d, want %d", test.rule, test.currency, test.units, got, test.want)
		}
	}
	for _, rule := range DefaultRules() {
		if limit := StandardLimit(rule.ID, "USD", nil); limit != 0 && limit != int64(rule.Threshold) {
			t.Errorf("%s: %d in dollars, and %d by default", rule.ID, limit, rule.Threshold)
		}
	}
}

func TestLegacyLimitDoubt(t *testing.T) {
	for _, tc := range []struct {
		name  string
		cfg   RuleConfig
		base  string
		units currency.Units
		want  *money.Money
	}{
		{
			name: "jpy saved without currency",
			cfg:  RuleConfig{Thresholds: map[string]int64{RuleLarge: 5000000}},
			base: "JPY",
			want: ptr(money.New(50000, "JPY")),
		},
		{
			name: "jpy confirmed with currency",
			cfg:  RuleConfig{Thresholds: map[string]int64{RuleLarge: 5000000}, LimitIn: map[string]string{RuleLarge: "JPY"}},
			base: "JPY",
		},
		{
			name: "jpy confirmed lowercase currency",
			cfg:  RuleConfig{Thresholds: map[string]int64{RuleLarge: 5000000}, LimitIn: map[string]string{RuleLarge: "jpy"}},
			base: "JPY",
		},
		{
			name: "jpy smaller than one yen when scaled",
			cfg:  RuleConfig{Thresholds: map[string]int64{RuleLarge: 50}},
			base: "JPY",
		},
		{
			name: "usd has two decimals",
			cfg:  RuleConfig{Thresholds: map[string]int64{RuleLarge: 50000}},
			base: "USD",
		},
		{
			name: "kwd saved without currency",
			cfg:  RuleConfig{Thresholds: map[string]int64{RuleLarge: 50000}},
			base: "KWD",
			want: ptr(money.New(500000, "KWD")),
		},
		{
			name: "kwd confirmed with currency",
			cfg:  RuleConfig{Thresholds: map[string]int64{RuleLarge: 50000}, LimitIn: map[string]string{RuleLarge: "KWD"}},
			base: "KWD",
		},
		{
			name:  "kwd kept in two decimals before v3",
			cfg:   RuleConfig{Thresholds: map[string]int64{RuleLarge: 50000}},
			base:  "KWD",
			units: currency.Units{"KWD"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := LegacyLimitDoubt(RuleLarge, tc.cfg, tc.base, tc.units)
			if (got == nil) != (tc.want == nil) || (got != nil && *got != *tc.want) {
				t.Errorf("got %v, want %v", got, tc.want)
			}
		})
	}
}

func ptr[T any](v T) *T { return &v }

func TestAlertLimitDisplayAndParse(t *testing.T) {
	for _, tc := range []struct {
		base, want string
		units      currency.Units
	}{
		{"JPY", "50000", nil},
		{"USD", "500.00", nil},
		{"KWD", "500.000", nil},
		{"KWD", "500.00", currency.Units{"KWD"}},
	} {
		text, saved, doubt := AlertLimitDisplay(RuleLarge, tc.base, tc.units, DefaultRuleConfig())
		if text != tc.want || saved != 0 || doubt != nil {
			t.Errorf("default %s (units %v): got (%q, %d, %v), want (%q, 0, nil)", tc.base, tc.units, text, saved, doubt, tc.want)
		}
	}
	jpyLegacy := RuleConfig{Thresholds: map[string]int64{RuleLarge: 300000}}
	text, saved, doubt := AlertLimitDisplay(RuleLarge, "JPY", nil, jpyLegacy)
	if text != "300000" || saved != 300000 || doubt == nil || *doubt != money.New(3000, "JPY") {
		t.Errorf("legacy JPY: got (%q, %d, %v), want (\"300000\", 300000, JPY 3000)", text, saved, doubt)
	}
	kwdLegacy := RuleConfig{Thresholds: map[string]int64{RuleLarge: 50000}}
	text, saved, doubt = AlertLimitDisplay(RuleLarge, "KWD", nil, kwdLegacy)
	if text != "50.000" || saved != 50000 || doubt == nil || *doubt != money.New(500000, "KWD") {
		t.Errorf("legacy KWD: got (%q, %d, %v), want (\"50.000\", 50000, KWD 500000)", text, saved, doubt)
	}
	jpyConfirmed := RuleConfig{Thresholds: map[string]int64{RuleLarge: 300000}, LimitIn: map[string]string{RuleLarge: "JPY"}}
	if _, _, doubt := AlertLimitDisplay(RuleLarge, "JPY", nil, jpyConfirmed); doubt != nil {
		t.Errorf("confirmed JPY should have no doubt, got %v", doubt)
	}
	for _, tc := range []struct {
		raw, base string
		units     currency.Units
		wantAmt   int64
		wantErr   string
	}{
		{"3000", "JPY", nil, 3000, ""},
		{"3000.5", "JPY", nil, 0, "alerts1.limitInvalid"},
		{"125.50", "USD", nil, 12550, ""},
		{"125.505", "USD", nil, 0, "alerts1.limitInvalid"},
		{"12.345", "KWD", nil, 12345, ""},
		{"12.3456", "KWD", nil, 0, "alerts1.limitInvalid"},
		{"0", "USD", nil, 0, "alerts1.limitZero"},
		{"0", "JPY", nil, 0, "alerts1.limitZero"},
		{"0.000", "KWD", nil, 0, "alerts1.limitZero"},
		{"", "USD", nil, 0, "alerts1.limitInvalid"},
		{"-10", "USD", nil, 0, "alerts1.limitInvalid"},
		{"4 000", "USD", nil, 0, "alerts1.limitInvalid"},
	} {
		gotAmt, gotErr := ParseAlertLimit(tc.raw, tc.base, tc.units)
		if gotAmt != tc.wantAmt || gotErr != tc.wantErr {
			t.Errorf("ParseAlertLimit(%q, %q, %v) = (%d, %q), want (%d, %q)",
				tc.raw, tc.base, tc.units, gotAmt, gotErr, tc.wantAmt, tc.wantErr)
		}
	}
}

func TestQuietHoursSwitchedOff(t *testing.T) {
	night := time.Date(2026, time.March, 18, 23, 0, 0, 0, time.UTC)
	cfg := RuleConfig{QuietStartMin: 1320, QuietEndMin: 420}
	if !cfg.QuietHoursEnabled() || !cfg.InQuietHours(night) {
		t.Error("quiet hours are on")
	}
	cfg.QuietOff = true
	if cfg.QuietHoursEnabled() || cfg.InQuietHours(night) {
		t.Error("quiet hours are switched off")
	}
}
