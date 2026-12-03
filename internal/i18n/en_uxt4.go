// SPDX-License-Identifier: MIT

package i18n

func init() {
	for key, value := range map[string]string{
		"uxt4.review":            "Review",
		"uxt4.keyboardShortcuts": "Keyboard shortcuts",
		"uxt4.deleteOne":               "Delete %d transaction?",
		"uxt4.deleteMany":              "Delete %d transactions?",
		"uxt4.deleteWithTransfers":     "Delete %d selected transactions plus %d linked transfer legs (%d entries total)? Both sides of each linked transfer will be removed.",
		"uxt4.deleteWithTransfersOne":  "Delete %d selected transaction plus 1 linked transfer leg (%d entries total)? Both sides of the linked transfer will be removed.",
		"uxt4.delete":                  "Delete",
		"review.snoozedUntilOne":       "Snoozed until %s.",
		"review.snoozedUntilMany":      "Snoozed %d items until %s.",
		"dialog.discardConfirm":        "Discard your unsaved changes?",
		"dialog.discardBtn":            "Discard",
		"duplicates.chooseKeep":        "Keep this one",
		"duplicates.inspectEntry":      "Open",
		"duplicates.mergeConflicts":    "Differs on: %s — merging keeps the chosen entry's values.",
	} {
		english[key] = value
	}
}
