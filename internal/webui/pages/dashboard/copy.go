// SPDX-License-Identifier: MIT

package dashboard

import "github.com/monstercameron/GoWebFrameWerks/i18n"

// Copy is the wording of the page.
var Copy = i18n.Catalog{Messages: map[string]string{
	"web.dashboard.title":        "Home",
	"web.dashboard.add":          "Add transaction",
	"web.dashboard.answer.month": "In {month}, {in} has come in and {out} has gone out.",
	"web.dashboard.answer.worth": "Your net worth is {amount}.",
	"web.dashboard.missing":      "That leaves out amounts in {currencies}, which have no exchange rate.",

	"web.dashboard.empty.title":       "See where your money stands",
	"web.dashboard.empty.text":        "Add the account you pay from. Your bills, budgets and latest transactions come together here.",
	"web.dashboard.empty.add":         "Add your first account",
	"web.dashboard.setup.title":       "Getting started",
	"web.dashboard.setup.account":     "Add an account",
	"web.dashboard.setup.transaction": "Add a transaction",
	"web.dashboard.setup.budget":      "Set a budget",
	"web.dashboard.setup.goal":        "Set a goal",
	"web.dashboard.setup.done":        "Done",
	"web.dashboard.setup.hide":        "Hide",
	"web.dashboard.setup.help":        "How CashFlux works",
	"web.dashboard.done.setup":        "Steps hidden",

	"web.dashboard.bills.title":    "Coming up",
	"web.dashboard.bills.all":      "All bills",
	"web.dashboard.bills.none":     "No bills are coming up.",
	"web.dashboard.budgets.title":  "Budgets",
	"web.dashboard.budgets.all":    "All budgets",
	"web.dashboard.budgets.none":   "Decide what a month may cost, and see here how it goes.",
	"web.dashboard.budgets.used":   "{percent}% used",
	"web.dashboard.recent.title":   "Recent transactions",
	"web.dashboard.recent.all":     "All transactions",
	"web.dashboard.recent.none":    "No transactions yet.",
	"web.dashboard.recent.unnamed": "Without a name",
	"web.dashboard.todo.title":     "To-do",
	"web.dashboard.todo.all":       "All to-dos",
	"web.dashboard.todo.none":      "Nothing to do.",
	"web.dashboard.todo.was":       "was due {day}",
	"web.dashboard.accounts.title": "Accounts",
	"web.dashboard.accounts.all":   "All accounts",
	"web.dashboard.accounts.none":  "Add an account to see it here.",
	"web.dashboard.forecast.title": "Cash ahead",
	"web.dashboard.forecast.all":   "Planning",
	"web.dashboard.forecast.none":  "Add an account to see it here.",
	"web.dashboard.forecast.today": "Today",
	"web.dashboard.forecast.30":    "In 30 days",
	"web.dashboard.forecast.60":    "In 60 days",
	"web.dashboard.forecast.90":    "In 90 days",
	"web.dashboard.worth.title":    "Net worth",
	"web.dashboard.worth.all":      "Net worth in detail",
	"web.dashboard.worth.own":      "You own",
	"web.dashboard.worth.owe":      "You owe",
}}
