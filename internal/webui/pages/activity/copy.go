// SPDX-License-Identifier: MIT

package activity

import (
	"maps"

	"github.com/monstercameron/GoWebFrameWerks/i18n"
)

// Copy is the page's English wording.
var Copy = catalog(copyPage, copyChanges, copyKinds)

// catalog puts the parts of the wording together. No two have a key in common.
func catalog(parts ...i18n.Catalog) i18n.Catalog {
	all := i18n.Catalog{Messages: map[string]string{}, Plurals: map[string]i18n.PluralForms{}}
	for _, part := range parts {
		maps.Copy(all.Messages, part.Messages)
		maps.Copy(all.Plurals, part.Plurals)
	}
	return all
}

// copyPage is the wording of the page and of taking a change back.
var copyPage = i18n.Catalog{
	Messages: map[string]string{
		"web.activity.title":                        "Activity",
		"web.activity.list":                         "Changes",
		"web.activity.strip":                        "Changes in the last four weeks",
		"web.activity.strip.day":                    "Show only this day",
		"web.activity.strip.day.one":                "Show only {day}",
		"web.activity.strip.all":                    "Show all days",
		"web.activity.strip.none":                   "No changes",
		"web.activity.strip.mine":                   "{count} by you",
		"web.activity.restore":                      "Restore points",
		"web.activity.older":                        "Show older changes",
		"web.activity.day.today":                    "Today",
		"web.activity.day.yesterday":                "Yesterday",
		"web.activity.day.none":                     "No date",
		"web.activity.answer.quiet":                 "Nothing has changed since {day}.",
		"web.activity.answer.quietOne":              "{name} has changed nothing since {day}.",
		"web.activity.answer.quietOne.you":          "You have changed nothing since {day}.",
		"web.activity.answer.never":                 "{name} has not changed anything yet.",
		"web.activity.answer.never.you":             "You have not changed anything yet.",
		"web.activity.answer.neverRecord":           "No change to {record} is on record.",
		"web.activity.answer.nothing":               "No change to this is on record.",
		"web.activity.answer.all":                   "Show all changes",
		"web.activity.search":                       "Search by name",
		"web.activity.kind":                         "About",
		"web.activity.kind.all":                     "Everything",
		"web.activity.kind.all.transaction":         "Transactions",
		"web.activity.kind.all.account":             "Accounts",
		"web.activity.kind.all.bill":                "Bills & recurring",
		"web.activity.kind.all.budget":              "Budgets",
		"web.activity.kind.all.goal":                "Goals",
		"web.activity.kind.all.todo":                "To-dos",
		"web.activity.kind.all.category":            "Categories and rules",
		"web.activity.kind.all.file":                "Files",
		"web.activity.kind.all.household":           "Household and settings",
		"web.activity.kind.all.other":               "Anything else",
		"web.activity.source":                       "How",
		"web.activity.source.all":                   "Any way",
		"web.activity.source.all.hand":              "By hand",
		"web.activity.source.all.rule":              "Rules and workflows",
		"web.activity.source.all.assistant":         "Assistant",
		"web.activity.source.all.import":            "Import",
		"web.activity.source.all.app":               "By itself",
		"web.activity.days":                         "When",
		"web.activity.days.all":                     "Any time",
		"web.activity.days.all.1":                   "Today",
		"web.activity.days.all.7":                   "Last 7 days",
		"web.activity.days.all.30":                  "Last 30 days",
		"web.activity.none":                         "No change matches",
		"web.activity.none.clear":                   "Clear filters",
		"web.activity.empty.title":                  "Nothing has changed yet",
		"web.activity.empty.text":                   "When somebody adds, changes or removes something, it appears here and can be undone.",
		"web.activity.preparing":                    "Older entries are still being prepared.",
		"web.activity.undo":                         "Undo",
		"web.activity.back":                         "Put back",
		"web.activity.undo.of":                      "{action}: {name}",
		"web.activity.undo.title":                   "Undo: {name}",
		"web.activity.back.title":                   "Put back: {name}",
		"web.activity.undo.changed":                 "This changed meanwhile. Look at it again.",
		"web.activity.undo.statement":               "The statement of {day} for {account} has to be matched again.",
		"web.activity.undo.typed":                   "The balance of {account} was typed in on {day}, after this. Check it afterwards.",
		"web.activity.undo.fields.changed":          "What goes back",
		"web.activity.undo.fields.removed":          "What is removed",
		"web.activity.undo.fields.added":            "What comes back",
		"web.activity.undo.now":                     "{value}, now {now}",
		"web.activity.undo.with":                    "Also undone",
		"web.activity.back.with":                    "Also put back",
		"web.activity.undo.balances":                "Balances after this",
		"web.activity.undo.balanceNow":              "Now {amount}",
		"web.activity.undo.owe":                     "You owe {amount}",
		"web.activity.undo.oweNow":                  "You owe {amount} now",
		"web.activity.undo.unknown":                 "Its balance cannot be worked out",
		"web.activity.blocked.inUse":                "This cannot be undone, because {name} still uses it.",
		"web.activity.blocked.inUse.unnamed":        "This cannot be undone, because something else still uses it.",
		"web.activity.blocked.changedSince":         "This cannot be undone, because {name} has changed since, and that change can no longer be undone.",
		"web.activity.blocked.changedSince.unnamed": "This cannot be undone, because it has changed since, and that change can no longer be undone.",
		"web.activity.blocked.books":                "This cannot be undone, because {name} would no longer add up.",
		"web.activity.blocked.books.unnamed":        "This cannot be undone, because the books would no longer add up.",
		"web.activity.blocked.rule":                 "This cannot be undone now, because of what was changed since.",
	},
	Plurals: map[string]i18n.PluralForms{
		"web.activity.answer.you":          {One: "You made {number} change today.", Other: "You made {number} changes today."},
		"web.activity.answer.one":          {One: "{name} made {number} change today.", Other: "{name} made {number} changes today."},
		"web.activity.answer.mixed":        {One: "{number} change was made today, {mine} of them by you.", Other: "{number} changes were made today, {mine} of them by you."},
		"web.activity.answer.others":       {One: "{number} change was made today, not by you.", Other: "{number} changes were made today, none of them by you."},
		"web.activity.answer.unsigned":     {One: "{number} change today.", Other: "{number} changes today."},
		"web.activity.answer.record":       {One: "{record} has changed {number} time. That was {day}.", Other: "{record} has changed {number} times. The last time was {day}."},
		"web.activity.strip.count":         {One: "{count} change", Other: "{count} changes"},
		"web.activity.matches":             {One: "Show {count} change", Other: "Show {count} changes"},
		"web.activity.undo.effect.removed": {One: "{name} will be removed.", Other: "{name} will be removed."},
		"web.activity.back.effect.removed": {One: "{name} will be put back.", Other: "{name} will be put back."},
		"web.activity.undo.effect.added":   {One: "{name} will be back.", Other: "{name} will be back."},
		"web.activity.undo.effect.changed": {One: "{name} goes back to how it was.", Other: "{name} go back to how they were."},
		"web.activity.undo.also":           {One: "{count} later change depends on it and will be undone too.", Other: "{count} later changes depend on it and will be undone too."},
		"web.activity.back.also":           {One: "{count} change that was undone with it comes back too.", Other: "{count} changes that were undone with it come back too."},
		"web.activity.undo.do":             {One: "Undo this change", Other: "Undo {count} changes"},
		"web.activity.back.do":             {One: "Put it back", Other: "Put {count} changes back"},
		"web.activity.undo.done":           {One: "Change undone", Other: "{count} changes undone"},
		"web.activity.back.done":           {One: "Change put back", Other: "{count} changes put back"},
	},
}
