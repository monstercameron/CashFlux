// SPDX-License-Identifier: MIT

package app

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/notify"
)

func TestCountEnabledAlerts(t *testing.T) {
	rules := notify.DefaultRules()
	cfg := notify.DefaultRuleConfig()
	gotOn, gotTotal := countEnabledAlerts(cfg, rules)
	if gotOn != len(rules) || gotTotal != len(rules) {
		t.Fatalf("default config enabled = %d/%d, want %d/%d", gotOn, gotTotal, len(rules), len(rules))
	}
	cfg.Enabled[rules[0].ID] = false
	cfg.Enabled[rules[1].ID] = false
	gotOn, gotTotal = countEnabledAlerts(cfg, rules)
	if gotOn != len(rules)-2 || gotTotal != len(rules) {
		t.Fatalf("after disabling 2: enabled = %d/%d, want %d/%d", gotOn, gotTotal, len(rules)-2, len(rules))
	}
}

func TestAlertsHeroState(t *testing.T) {
	cases := []struct {
		name                             string
		enabled                          int
		browser                          bool
		wantTone, wantTitle, wantPillKey string
	}{
		{"all paused", 0, true, "neutral", "alerts1.heroMutedTitle", "alerts1.heroMutedPill"},
		{"active with browser", 8, true, "positive", "alerts1.heroActiveTitle", "alerts1.heroBrowserPill"},
		{"active in-app only", 5, false, "positive", "alerts1.heroInAppTitle", "alerts1.heroInAppPill"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tone, title, sub, pill := alertsHeroState(tc.enabled, tc.browser)
			if tone != tc.wantTone || title != tc.wantTitle || pill != tc.wantPillKey || sub == "" {
				t.Fatalf("alertsHeroState(%d,%t) = (%q,%q,%q,%q)", tc.enabled, tc.browser, tone, title, sub, pill)
			}
		})
	}
}

func TestFormatQuietWindow(t *testing.T) {
	if got := formatQuietWindow(0, 0); got != "" {
		t.Fatalf("equal start/end = %q, want empty", got)
	}
	if got := formatQuietWindow(22*60, 7*60); got != "10:00 PM – 7:00 AM" {
		t.Fatalf("22:00..07:00 = %q, want %q", got, "10:00 PM – 7:00 AM")
	}
	if got := formatQuietWindow(0, 12*60+30); got != "12:00 AM – 12:30 PM" {
		t.Fatalf("00:00..12:30 = %q, want %q", got, "12:00 AM – 12:30 PM")
	}
}
