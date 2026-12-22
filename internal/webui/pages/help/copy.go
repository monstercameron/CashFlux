// SPDX-License-Identifier: MIT

package help

import (
	"maps"

	"github.com/monstercameron/GoWebFrameWerks/i18n"
)

// Copy is the wording of the page.
var Copy = i18n.Catalog{Messages: joined(copyPage, copyAnswers), Plurals: map[string]i18n.PluralForms{
	"web.help.answer.taken": {One: "{count} of {all} steps is done.", Other: "{count} of {all} steps are done."},
	"web.help.found":        {One: "{count} answer for \"{text}\"", Other: "{count} answers for \"{text}\""},
}}

func joined(parts ...map[string]string) map[string]string {
	all := map[string]string{}
	for _, part := range parts {
		maps.Copy(all, part)
	}
	return all
}

var copyPage = map[string]string{
	"web.help.title":  "Help",
	"web.help.search": "Search help",
	"web.help.common": "Common questions",
	"web.help.topics": "Topics",
	"web.help.back":   "All topics",

	"web.help.start":     "Getting started",
	"web.help.money":     "Accounts and transactions",
	"web.help.plan":      "Budgets, bills and goals",
	"web.help.household": "Household and devices",
	"web.help.data":      "Your data",
	"web.help.keys":      "Keyboard",
	"web.help.report":    "Report a problem",
	"web.help.version":   "About this version",

	// What a topic is about, in the words people look for.
	"web.help.start.in":     "The first steps, what you can spend, which page shows what, the sample data",
	"web.help.money.in":     "Import from your bank, fix a balance, move money between accounts, merge duplicates",
	"web.help.plan.in":      "Set a budget, go over a budget, pay a bill, save for a goal",
	"web.help.household.in": "Add a person, share an account, decide who can edit, use your phone too",
	"web.help.data.in":      "Privacy, backup, undo a mistake, a forgotten passcode, the assistant, delete everything",
	"web.help.keys.in":      "Shortcuts to search, to add something and to move through a list",
	"web.help.report.in":    "Something is broken, an idea, a security problem",

	"web.help.answer.ask":              "What do you need help with?",
	"web.help.answer.none":             "Add an account to see what you can spend.",
	"web.help.answer.next.account":     "Next, add an account.",
	"web.help.answer.next.transaction": "Next, add a transaction.",
	"web.help.answer.next.budget":      "Next, set a budget.",
	"web.help.answer.next.goal":        "Next, set a goal.",
	"web.help.steps":                   "First steps",
	"web.help.step.account":            "Add an account",
	"web.help.step.transaction":        "Add a transaction",
	"web.help.step.budget":             "Set a budget",
	"web.help.step.goal":               "Set a goal",
	"web.help.step.done":               "Done",

	"web.help.none":       "Nothing here about \"{text}\"",
	"web.help.none.text":  "Try a single word, such as \"budget\" or \"backup\".",
	"web.help.none.clear": "Clear search",

	"web.help.keys.page":      "On every page",
	"web.help.keys.list":      "In a list",
	"web.help.keys.month":     "On a page with a month",
	"web.help.key.search":     "Search",
	"web.help.key.new":        "Add something, or start the main action",
	"web.help.key.keys":       "Show these keys",
	"web.help.key.close":      "Close, or go back",
	"web.help.key.move":       "Move",
	"web.help.key.open":       "Open",
	"web.help.key.select":     "Select",
	"web.help.key.several":    "Select several",
	"web.help.key.before":     "Month before",
	"web.help.key.after":      "Month after",
	"web.help.name.slash":     "Slash",
	"web.help.name.question":  "Question mark",
	"web.help.name.escape":    "Escape",
	"web.help.name.up":        "Up arrow",
	"web.help.name.down":      "Down arrow",
	"web.help.name.shiftUp":   "Shift and up arrow",
	"web.help.name.shiftDown": "Shift and down arrow",
	"web.help.name.before":    "Opening square bracket",
	"web.help.name.after":     "Closing square bracket",

	"web.help.to.about":       "Privacy and your data",
	"web.help.to.accounts":    "Accounts",
	"web.help.to.activity":    "Activity",
	"web.help.to.addBudget":   "Add budget",
	"web.help.to.addGoal":     "Add goal",
	"web.help.to.addPerson":   "Add person",
	"web.help.to.assistant":   "Assistant",
	"web.help.to.automations": "Automations",
	"web.help.to.backup":      "Back up now",
	"web.help.to.balances":    "Update balances",
	"web.help.to.bills":       "Bills & recurring",
	"web.help.to.budgets":     "Budgets",
	"web.help.to.duplicates":  "Duplicates",
	"web.help.to.erase":       "Start over or erase",
	"web.help.to.files":       "Backup and files",
	"web.help.to.home":        "Home",
	"web.help.to.household":   "Household",
	"web.help.to.import":      "Import a file",
	"web.help.to.keys":        "All keys",
	"web.help.to.move":        "Move money",
	"web.help.to.networth":    "Net worth",
	"web.help.to.planning":    "Planning",
	"web.help.to.plans":       "Plans",
	"web.help.to.private":     "Report it privately",
	"web.help.to.rates":       "Exchange rates",
	"web.help.to.report":      "Report a problem",
	"web.help.to.reported":    "See what others reported",
	"web.help.to.reports":     "Reports",
	"web.help.to.setup":       "Set up CashFlux",
	"web.help.to.sum":         "How this adds up",
	"web.help.to.sync":        "Sync",
}
