// SPDX-License-Identifier: MIT

package notify

import (
	"testing"
	"time"
)

func TestStandardLimit(t *testing.T) {
	for _, test := range []struct {
		rule, currency string
		want           int64
	}{
		{RuleLarge, "USD", 50000}, {RuleLarge, "EUR", 50000}, {RuleLarge, "JPY", 50000}, {RuleLarge, "INR", 5000000},
		{RuleLowBalance, "MXN", 200000}, {RulePaycheck, "CNY", 500000}, {RuleUnusual, "JPY", 5000}, {RuleBillDue, "USD", 0},
	} {
		if got := StandardLimit(test.rule, test.currency, nil); got != test.want {
			t.Errorf("%s in %s: %d, want %d", test.rule, test.currency, got, test.want)
		}
	}
	for _, rule := range DefaultRules() {
		if limit := StandardLimit(rule.ID, "USD", nil); limit != 0 && limit != int64(rule.Threshold) {
			t.Errorf("%s: %d in dollars, and %d by default", rule.ID, limit, rule.Threshold)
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
