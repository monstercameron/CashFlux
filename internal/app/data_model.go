// SPDX-License-Identifier: MIT

package app

// dataHeroState derives the StatusHero tone and title i18n key for Settings → Data
// from backup freshness and local integrity check findings.
func dataHeroState(hasBackup bool, findingCount int) (tone, titleKey string) {
	if findingCount > 0 {
		return "warn", "data1.heroFindings"
	}
	if hasBackup {
		return "positive", "data1.heroBackedUp"
	}
	return "accent", "data1.heroNeedsBackup"
}
