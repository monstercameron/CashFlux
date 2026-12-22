// SPDX-License-Identifier: MIT

package i18n

// activityUndoKeys is the copy for who made a change, and for taking back exactly the change a row
// stands for.
var activityUndoKeys = Catalog{
	"activity.labelUndone":  "Undone",
	"activity.labelRedone":  "Put back",
	"activity.someone":      "Somebody in the household",
	"activity.wasUndone":    "This change was undone.",
	"activity.undoRefused":  "Nothing was undone. This is no longer the latest change, or what it changed was changed again since.",
	"activity.undoSavedNow": "Change undone",
	"activity.valueChanged": "changed",
	"activity.noneMatch":    "No change of this type is on record.",
	"activity.unreadable":   "The history could not be read. Nothing in it is lost; reload the page to try again.",
	"activity.older":        "%d older changes match and are not shown.",
	"activity.olderOne":     "1 older change matches and is not shown.",
}

func init() {
	for k, v := range activityUndoKeys {
		english[k] = v
	}
	english["activity.eyebrowTail"] = "newest first · the latest change of this visit can be undone"
	english["activity.undoCheckpoint"] = "Can be rolled back to the snapshot from %s. Other changes since then that go with it: %d."
}
