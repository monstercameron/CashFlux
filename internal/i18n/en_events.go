// SPDX-License-Identifier: MIT

package i18n

// eventsKeys holds the English strings for Events (TX10): a first-class spending
// event (a trip, a project) that transactions are mapped to. Defined in their own
// file and merged via init so this does not touch the shared en.go.
var eventsKeys = Catalog{
	"nav.events":           "Events",
	"screen.eventsSub":     "Group a trip or project's spending",
	"events.title":         "Events",
	"events.add":           "Add event",
	"events.addTitle":      "Create a new spending event",
	"events.empty":         "No events yet. Create one to group a trip or project's spending.",
	"events.name":          "Name",
	"events.namePh":        "Portugal trip",
	"events.start":         "Start date",
	"events.end":           "Last day",
	"events.endHint":       "The last day counts too. Leave blank for an open-ended event.",
	"events.note":          "Note",
	"events.notePh":        "Optional description",
	"events.save":          "Save event",
	"events.cancel":        "Cancel",
	"events.edit":          "Edit",
	"events.delete":        "Delete",
	"events.deleteConfirm": "Delete \"%s\"? Its transactions stay put — they're just unmapped from the event.",
	"events.view":          "View transactions",
	"events.viewTitle":     "Show this event's date range in the ledger",
	// %d = count. Shown after an event is saved.
	"events.tagged":     "Tagged %d transactions in range.",
	"events.taggedOne":  "Tagged %d transaction in range.",
	"events.taggedNone": "No transactions fell in this event's range yet.",
	// %d = count, %s = formatted total.
	"events.rowMeta":    "%d transactions · %s",
	"events.rowMetaOne": "%d transaction · %s",
	// %s = currency codes left out of the total.
	"events.missingRates": "(without %s: no exchange rate)",
	// Problem codes from internal/kernel/events.
	"events.problem.name":            "Give the event a name.",
	"events.problem.firstDay":        "Choose the first day.",
	"events.problem.lastDay":         "The last day can't be before %s.",
	"events.problem.planned":         "Enter what the event may cost, or leave it blank.",
	"events.problem.plannedCurrency": "Add an exchange rate for this currency first.",
	"events.problem.tooLarge":        "That amount is too large. Enter a smaller amount.",
	"events.problem.unreadable":      "Choose a last day, or leave it blank.",
	"events.openEnded":               "open-ended",
	"events.chipTitle":               "Part of the \"%s\" event",
	"events.saved":                   "Event saved.",
}

func init() {
	for k, v := range eventsKeys {
		english[k] = v
	}
}
