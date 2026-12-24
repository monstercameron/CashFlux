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

// deviceOfflineKeys returns the i18n keys for the one plain sentence describing
// browser lasting storage and offline start readiness in Settings → Data.
func deviceOfflineKeys(lasting, offline string) (lastingKey, offlineKey string) {
	switch lasting {
	case "on":
		lastingKey = "data1.deviceLastingOn"
	case "off":
		lastingKey = "data1.deviceLastingOff"
	case "refused":
		lastingKey = "data1.deviceLastingRefused"
	default:
		lastingKey = "data1.deviceLastingNone"
	}
	switch offline {
	case "yes":
		offlineKey = "data1.deviceOfflineYes"
	case "notYet":
		offlineKey = "data1.deviceOfflineNotYet"
	default:
		offlineKey = "data1.deviceOfflineNever"
	}
	return lastingKey, offlineKey
}
