// SPDX-License-Identifier: MIT

package events

import "github.com/monstercameron/GoWebFrameWerks/i18n"

// Copy is the wording of the page.
var Copy = i18n.Catalog{
	Messages: map[string]string{
		"web.events.title":           "Events",
		"web.events.add":             "Add event",
		"web.events.empty.title":     "Find out what a trip or a project costs",
		"web.events.empty.text":      "Add an event with its days. Everything you spent on those days is counted, and you can take out what does not belong.",
		"web.events.answer.current":  "{event} has cost {amount} so far.",
		"web.events.answer.past":     "{event} cost {amount}.",
		"web.events.answer.next":     "{event} starts {day}. It has cost {amount} already.",
		"web.events.answer.nextFree": "{event} starts {day}. Nothing is booked on it yet.",
		"web.events.answer.gained":   "{event} brought in {amount}.",
		"web.events.answer.partial":  "That leaves out amounts in {currencies}, which have no exchange rate.",
		"web.events.count.none":      "{days}, no transactions",
		"web.events.range":           "{first} to {last}",
		"web.events.open":            "Since {first}, no end set",
		"web.events.transactions":    "Transactions",
		"web.events.edit":            "Edit",
		"web.events.form.add":        "Add event",
		"web.events.form.edit":       "Edit event",
		"web.events.form.name":       "Name",
		"web.events.form.namePh":     "Portugal trip",
		"web.events.form.first":      "First day",
		"web.events.form.last":       "Last day",
		"web.events.form.lastHelp":   "This day counts too. Leave it empty while there is no end.",
		"web.events.form.note":       "Note",
		"web.events.form.save":       "Save event",
		"web.events.form.remove":     "Remove event",
		"web.events.added.none":      "Event added. No transactions fall on its days yet.",
		"web.events.saved.none":      "Event saved",
		"web.events.removed":         "Event removed. Its transactions are still in the ledger.",
	},
	Plurals: map[string]i18n.PluralForms{
		"web.events.count": {One: "{days}, {count} transaction", Other: "{days}, {count} transactions"},
		"web.events.added": {One: "Event added with {count} transaction", Other: "Event added with {count} transactions"},
		"web.events.saved": {One: "Event saved with {count} more transaction", Other: "Event saved with {count} more transactions"},
	},
}
