// SPDX-License-Identifier: MIT

package app

import (
	"fmt"

	"github.com/monstercameron/CashFlux/internal/notify"
)

// countEnabledAlerts counts how many of the given notification rules are
// currently enabled under cfg.
func countEnabledAlerts(cfg notify.RuleConfig, rules []notify.Rule) (enabled, total int) {
	total = len(rules)
	for _, r := range rules {
		if cfg.IsEnabled(r.ID) {
			enabled++
		}
	}
	return enabled, total
}

// alertsHeroState derives the StatusHero tone, title key, subtitle key, and
// delivery pill key for Settings → Alerts.
func alertsHeroState(enabledRules int, browserNotify bool) (tone, titleKey, subtitleKey, pillKey string) {
	switch {
	case enabledRules <= 0:
		return "neutral", "alerts1.heroMutedTitle", "alerts1.heroMutedSubtitle", "alerts1.heroMutedPill"
	case browserNotify:
		return "positive", "alerts1.heroActiveTitle", "alerts1.heroActiveSubtitle", "alerts1.heroBrowserPill"
	default:
		return "positive", "alerts1.heroInAppTitle", "alerts1.heroInAppSubtitle", "alerts1.heroInAppPill"
	}
}

// formatQuietClock renders minutes-since-midnight in friendly 12-hour format
// (e.g. 1320 → "10:00 PM", 420 → "7:00 AM") for the StatusHero summary.
func formatQuietClock(mins int) string {
	if mins < 0 || mins >= 24*60 {
		mins = 0
	}
	h := mins / 60
	m := mins % 60
	suffix := "AM"
	if h >= 12 {
		suffix = "PM"
	}
	h12 := h % 12
	if h12 == 0 {
		h12 = 12
	}
	return fmt.Sprintf("%d:%02d %s", h12, m, suffix)
}

// formatQuietWindow summarizes the configured do-not-disturb window, returning
// an empty string when quiet hours are off (start == end).
func formatQuietWindow(startMin, endMin int) string {
	if startMin == endMin {
		return ""
	}
	return formatQuietClock(startMin) + " – " + formatQuietClock(endMin)
}
