// SPDX-License-Identifier: MIT

package i18n

// vaultSurfaceKeys holds the wording of the Files screen.
var vaultSurfaceKeys = Catalog{
	"artifacts.title":            "Files",
	"artifacts.add":              "Add a file",
	"artifacts.addHint":          "Keep receipts, contracts, photos and tables here, up to %d MB each.",
	"artifacts.added":            "File added",
	"artifacts.deleted":          "File deleted",
	"artifacts.reading":          "Reading your files…",
	"artifacts.empty":            "No files yet.",
	"artifacts.countOne":         "%d file takes up %s.",
	"artifacts.count":            "%d files take up %s.",
	"artifacts.brokenOne":        "%d of them cannot be opened on this device.",
	"artifacts.broken":           "%d of them cannot be opened on this device.",
	"artifacts.nearlyFull":       "This device is nearly full.",
	"artifacts.mayVanish":        "This browser may delete them when the device gets full. Save a backup now and then.",
	"artifacts.more":             "Show %d more",
	"artifacts.undated":          "Day not known",
	"artifacts.unnamed":          "File without a name",
	"artifacts.kind.picture":     "Picture",
	"artifacts.kind.pdf":         "PDF",
	"artifacts.kind.table":       "Table",
	"artifacts.kind.other":       "Other",
	"artifacts.state.missing":    "Missing from this device",
	"artifacts.state.damaged":    "Damaged",
	"artifacts.use.nothing":      "Not used yet",
	"artifacts.use.transaction":  "For %s",
	"artifacts.use.account":      "For %s",
	"artifacts.use.goal":         "Photo of %s",
	"artifacts.use.page":         "On your page %s",
	"artifacts.use.tile":         "In your tile %s",
	"artifacts.use.import":       "Imported statement",
	"artifacts.use.more":         "and %d more",
	"artifacts.menuAria":         "File actions",
	"artifacts.download":         "Download",
	"artifacts.renameTitle":      "Rename",
	"artifacts.renameLabel":      "New name",
	"artifacts.renameModalTitle": "Rename file",
}

func init() {
	for k, v := range vaultSurfaceKeys {
		english[k] = v
	}
}
