// SPDX-License-Identifier: MIT

package shell

import (
	"maps"

	"github.com/monstercameron/GoWebFrameWerks/i18n"
)

func withFind(texts i18n.Catalog) i18n.Catalog {
	maps.Copy(texts.Messages, findCopy)
	return texts
}

// findCopy is the wording of the search over everything. The words are other names, which nobody sees.
var findCopy = map[string]string{
	"web.find":           "Search",
	"web.find.hint":      "Find a page or a name",
	"web.find.none":      "Nothing fits these words.",
	"web.find.elsewhere": "Look for these words in all transactions",
	"web.find.page":      "Page",
	"web.find.action":    "Action",
	"web.find.closed":    "{kind}, archived",

	"web.find.kind.account":  "Account",
	"web.find.kind.budget":   "Budget",
	"web.find.kind.goal":     "Goal",
	"web.find.kind.bill":     "Bill or income",
	"web.find.kind.task":     "To-do",
	"web.find.kind.event":    "Event",
	"web.find.kind.category": "Category",

	"web.find.add.transaction": "Add transaction",
	"web.find.add.transfer":    "Move money",
	"web.find.add.bill":        "Add bill",
	"web.find.add.task":        "Add to-do",
	"web.find.add.budget":      "Add budget",
	"web.find.add.goal":        "Add goal",
	"web.find.add.account":     "Add account",
	"web.find.add.event":       "Add event",
	"web.find.add.category":    "Add category",
	"web.find.add.rule":        "Add rule",

	"web.find.setting.currencies": "Currencies",
	"web.find.setting.calendar":   "Calendar and dates",
	"web.find.setting.fields":     "Own fields",
	"web.find.setting.appearance": "Look",
	"web.find.setting.alerts":     "Alerts",
	"web.find.setting.ai":         "AI",
	"web.find.setting.data":       "Backup and files",
	"web.find.setting.cloud":      "Sync",
	"web.find.setting.vault":      "Lock and sign-ins",
	"web.find.setting.workspaces": "Workspaces",
	"web.find.setting.erase":      "Start over or erase",

	"web.find.words.currencies": "exchange rates currency foreign money",
	"web.find.words.calendar":   "week month start format language",
	"web.find.words.fields":     "custom extra",
	"web.find.words.appearance": "theme colors colours dark light mode language size font",
	"web.find.words.alerts":     "warnings reminders notifications",
	"web.find.words.ai":         "openai key model assistant",
	"web.find.words.data":       "export import restore save download backup json csv zip sqlite",
	"web.find.words.cloud":      "devices server account",
	"web.find.words.vault":      "passcode password security encryption",
	"web.find.words.workspaces": "households books switch",
	"web.find.words.erase":      "delete reset sample demo clear",

	"web.find.words.accounts":      "bank balance cards cash wallet",
	"web.find.words.transactions":  "payments spending purchases ledger income refund reimbursement transfer",
	"web.find.words.recurring":     "subscriptions salary due",
	"web.find.words.todo":          "tasks reminders",
	"web.find.words.household":     "family members people partner shared split settle owe owes",
	"web.find.words.budgets":       "envelopes limits zero-based plan leftover",
	"web.find.words.goals":         "savings saving target set aside",
	"web.find.words.allocate":      "spare extra money distribute surplus",
	"web.find.words.duplicates":    "twice double copies same",
	"web.find.words.debt":          "loans credit card payoff mortgage interest score",
	"web.find.words.planning":      "forecast cash flow future afford purchase retirement pension year",
	"web.find.words.events":        "trips holidays vacation",
	"web.find.words.reports":       "charts spending income statistics tax taxes deductions year",
	"web.find.words.networth":      "wealth assets worth",
	"web.find.words.investments":   "stocks shares funds portfolio holdings",
	"web.find.words.health":        "score",
	"web.find.words.plan":          "steps improve help",
	"web.find.words.assistant":     "ai chat ask question",
	"web.find.words.rules":         "automatic sort",
	"web.find.words.documents":     "csv statement file upload bank",
	"web.find.words.artifacts":     "documents receipts attachments",
	"web.find.words.studio":        "pages tiles formulas own custom workflows automations automatic",
	"web.find.words.activity":      "history undo changes log",
	"web.find.words.notifications": "alerts bell",
	"web.find.words.plans":         "price subscription upgrade",
}
