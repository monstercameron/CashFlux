// SPDX-License-Identifier: MIT

package i18n

// The texts about putting other data in the place of a household (#651).
func init() {
	for key, value := range map[string]string{
		"replace.beforeImport":  "Before importing a file",
		"replace.beforeSample":  "Before loading the sample data",
		"replace.beforeRestore": "Before restoring a backup",
		"replace.members":       "This file changes who may do what in this household. Ask an owner to open it.",
		"replace.sampleMembers": "The sample replaces everybody in this household. Only an owner can load it.",
		"replace.viewing":       "This household is open in a viewing role, so it cannot be replaced here.",
		"replace.noCopy":        "No copy of your data could be saved, so there would be no way back. Download a backup first, or go on without a copy.",
		"replace.noCopyBtn":     "Go on without a copy",
		"replace.copied":        "A copy of what was here before is in Settings under Data.",
		"replace.sampleConfirm": "Load the sample household? It replaces all accounts, transactions, budgets and goals of this household. A copy of them is saved first, in Settings under Data.",
		"replace.sampleBtn":     "Load the sample",
		"replace.others":        "Your other workspaces are replaced too, and no copy of those is saved. Back up everything first if you may need them.",
		"replace.unfinished":    "This could not be finished. Reload the page to go on with the data that is saved.",
		"replace.restoreTitle":  "Restore a full backup",
		"replace.restoreDesc":   "Brings back every workspace from a file made with “Back up everything”. You see what would change first.",
		"replace.restoreBtn":    "Restore a backup",
	} {
		english[key] = value
	}
}
