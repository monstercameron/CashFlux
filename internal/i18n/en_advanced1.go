// SPDX-License-Identifier: MIT

package i18n

func init() {
	for key, value := range map[string]string{
		"adv1.title":            "Advanced",
		"adv1.subtitle":         "Device lock, display languages, diagnostics, and version info.",
		"adv1.lockOnTitle":      "Device is protected",
		"adv1.lockPausedTitle":  "Lock screen is paused",
		"adv1.lockOffTitle":     "Passcode lock is off",
		"adv1.lockOnPill":       "Active",
		"adv1.lockPausedPill":   "Paused",
		"adv1.lockOffPill":      "Off",
		"adv1.lockAutoPill":     "Auto-locks after %d min",
		"adv1.lockManualPill":   "Locks on reload",
		"adv1.lockChangeDesc":   "Update your passcode, hint, or auto-lock timer.",
		"adv1.lockPasskeysDesc": "Unlock faster with Face ID, Touch ID, or a security key.",
		"adv1.lockRemoveDesc":   "Turns off passcode protection and stores your local data without a passcode lock on this device.",
		"adv1.languagesCount":   "%d installed",
		"adv1.languageOne":      "1 installed",
		"adv1.languageEnglish":  "English",
		"adv1.langBundleTitle":  "Translation files",
		"adv1.langBundleDesc":   "Export strings to translate CashFlux or import a custom language bundle.",
		"adv1.logEntries":       "%d entries",
		"adv1.logEmpty":         "No entries",
		"adv1.versionLabel":     "Version",
		"adv1.buildLabel":       "Build",
		"adv1.updateStatus":     "Updates",
		"adv1.upToDate":         "Up to date",
		"adv1.updateAvailable":  "Newer build available (%s)",
		"adv1.checkUpdates":     "Check for updates",
		"adv1.reloadToUpdate":   "Reload to update",
		"adv1.changelogLabel":   "Release notes",
		"adv1.aboutTitle":       "About CashFlux",
		"adv1.pipelineLock":     "App lock",
		"adv1.pipelineLang":     "Languages",
		"adv1.pipelineDiag":     "Diagnostics",
		"adv1.pipelineDiagSub":  "Local ring buffer",
	} {
		english[key] = value
	}
}
