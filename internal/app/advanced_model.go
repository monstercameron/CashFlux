// SPDX-License-Identifier: MIT

package app

// advancedLockState derives the StatusHero tone, headline i18n key, and status
// badge i18n key for Settings → Advanced from the local app-lock configuration.
func advancedLockState(enabled, suspended bool) (tone, titleKey, pillKey string) {
	if !enabled {
		return "neutral", "adv1.lockOffTitle", "adv1.lockOffPill"
	}
	if suspended {
		return "warn", "adv1.lockPausedTitle", "adv1.lockPausedPill"
	}
	return "positive", "adv1.lockOnTitle", "adv1.lockOnPill"
}
