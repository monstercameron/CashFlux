// SPDX-License-Identifier: MIT

package i18n

// activityUndoKeys is the copy for what a change did, who made it, and taking back exactly the change
// a row stands for.
var activityUndoKeys = Catalog{
	"activity.eyebrowTail":  "newest first",
	"activity.someone":      "Somebody in the household",
	"activity.undoBooks":    "This can't be undone, because the books would no longer add up.",
	"activity.undoNone":     "Only the text of this change was kept, so it can't be undone by itself.",
	"activity.undoAlso":     "These later changes depend on it and will be undone too: %s",
	"activity.undoRefused":  "Nothing was undone. This is no longer the latest change, or what it changed was changed again since.",
	"activity.undoSavedNow": "Change undone",
	"activity.wasUndone":    "This change was undone.",
	"activity.backBtn":      "Put this change back",
	"activity.backAlso":     "These changes were undone together with it and will come back too: %s",
	"activity.backSaved":    "Change put back",
	"activity.andMore":      "and %d more",
	"activity.noneMatch":    "No change of this type is on record.",
	"activity.unreadable":   "The history could not be read. Nothing in it is lost; reload the page to try again.",
	"activity.older":        "%d older changes match and are not shown.",
	"activity.olderOne":     "%d older change matches and is not shown.",

	// By activity.Action.
	"activity.label.added":   "Added",
	"activity.label.changed": "Changed",
	"activity.label.removed": "Removed",
	"activity.label.undid":   "Undone",
	"activity.label.putBack": "Put back",

	// By activity.Kind.
	"activity.kind.transaction": "Transaction",
	"activity.kind.account":     "Account",
	"activity.kind.bill":        "Bill",
	"activity.kind.budget":      "Budget",
	"activity.kind.goal":        "Goal",
	"activity.kind.todo":        "To-do",
	"activity.kind.event":       "Event",
	"activity.kind.category":    "Category",
	"activity.kind.rule":        "Rule",
	"activity.kind.workflow":    "Workflow",
	"activity.kind.file":        "File",
	"activity.kind.member":      "Member",
	"activity.kind.setting":     "Setting",
	"activity.kind.page":        "Page",
	"activity.kind.other":       "Other",

	// By activity.Group, besides those in en.go.
	"activity.filterBill":      "Bills and recurring",
	"activity.filterFile":      "Files",
	"activity.filterHousehold": "Household and settings",
	"activity.filterOther":     "Anything else",
}

func init() {
	for k, v := range activityUndoKeys {
		english[k] = v
	}
}
