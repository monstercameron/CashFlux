// SPDX-License-Identifier: MIT

package i18n

func init() {
	for key, value := range map[string]string{
		"data1.title":                 "Data & backups",
		"data1.subtitle":              "Back up, export, check, and manage your local household data on this device.",
		"data1.heroBackedUp":          "Your local data is backed up",
		"data1.heroNeedsBackup":       "Keep a local backup",
		"data1.heroFindings":          "Data health needs a look",
		"data1.exportImportTitle":     "Export & import",
		"data1.jsonTitle":             "Workspace snapshot (JSON)",
		"data1.jsonDesc":              "Saves or replaces accounts, transactions, budgets, goals, and files for this workspace.",
		"data1.sqliteTitle":           "SQLite database (.sqlite)",
		"data1.sqliteDesc":            "Portable database file for this workspace that also opens in external SQLite tools.",
		"data1.csvTitle":              "Transactions spreadsheet (CSV)",
		"data1.csvDesc":               "Exports all transactions in this workspace for spreadsheets or tax prep.",
		"data1.backupsAndEstateTitle": "Reminders & emergency pack",
		"data1.checkpointsSaved":      "%d saved",
		"data1.healthAllClearPill":    "All clear",
		"data1.healthFindingsPill":    "%d to review",
		"data1.missingFilesChecking":  "Checking files…",
		"data1.missingFilesOne":       "1 missing file",
		"data1.missingFilesMany":      "%d missing files",
		"data1.missingFilesTitle":     "Some attachments are missing their local file",
		"data1.missingFilesDesc":      "Unavailable locally: %s. A full SQLite backup requires these files; a recovery backup keeps only their records. Re-upload them in Documents & files or retry sync without deleting their records.",
		"data1.workspacesCount":       "%d workspaces",
		"data1.workspaceOne":          "1 workspace",
		"data1.dangerTitle":           "Sample data & device reset",
		"data1.dangerHint":            "These actions replace or permanently erase data stored on this device.",
		"data1.loadSampleDesc":        "Loads the built-in sample household into this workspace so you can explore CashFlux.",
		"data1.resetSampleDesc":       "Replaces all local data on this device with a fresh copy of the sample household.",
		"data1.wipeDesc":              "Permanently erases all workspaces, files, and settings from this device.",
	} {
		english[key] = value
	}
}
