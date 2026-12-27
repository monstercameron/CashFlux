// SPDX-License-Identifier: MIT

package dashboard

import (
	"maps"

	"github.com/monstercameron/GoWebFrameWerks/i18n"
)

// Copy is the wording of the page. That of the tiles is in copy_tiles.go.
var Copy = i18n.Catalog{Messages: messages(), Plurals: plurals()}

func messages() map[string]string {
	out := maps.Clone(tileMessages)
	maps.Copy(out, pageMessages)
	return out
}

func plurals() map[string]i18n.PluralForms {
	out := maps.Clone(tilePlurals)
	maps.Copy(out, pagePlurals)
	return out
}

var pageMessages = map[string]string{
	"web.dashboard.title":      "Home",
	"web.dashboard.add":        "Add transaction",
	"web.dashboard.arrange":    "Arrange tiles",
	"web.dashboard.board":      "Tiles",
	"web.dashboard.reports":    "Reports",
	"web.dashboard.noCategory": "Without a category",
	"web.dashboard.percent":    "{percent}%",
	"web.dashboard.missing":    "That leaves out amounts in {currencies}, which have no exchange rate.",
	"web.dashboard.sep":        ", ",
	"web.dashboard.endOfToday": "the end of today",
	"web.dashboard.was":        "was due {day}",

	"web.dashboard.options.rows":   "Rows",
	"web.dashboard.options.3":      "3 rows",
	"web.dashboard.options.5":      "5 rows",
	"web.dashboard.options.10":     "10 rows",
	"web.dashboard.options.months": "Time shown",

	"web.dashboard.set.default":  "Standard",
	"web.dashboard.set.payday":   "Payday",
	"web.dashboard.set.monthend": "Month end",
	"web.dashboard.set.debt":     "Paying off debt",
	"web.dashboard.set.goals":    "Goals",

	"web.dashboard.answer.fine":                       "You can spend {amount} until {day}.",
	"web.dashboard.answer.spent":                      "Everything you have is spoken for until {day}.",
	"web.dashboard.answer.goals":                      "Your bills are covered until {day}, but {amount} is missing for goals and planned transfers.",
	"web.dashboard.answer.goals.late":                 "After your bills until {day}, {amount} is missing for goals and planned transfers.",
	"web.dashboard.answer.keep":                       "Your bills and goals are covered until {day}, but {amount} is missing from what you want to keep.",
	"web.dashboard.answer.keep.late":                  "After your bills and goals until {day}, {amount} is missing from what you want to keep.",
	"web.dashboard.answer.aside":                      "Your bills until {day} need {amount} of the money you set aside for goals.",
	"web.dashboard.answer.aside.overdrawn":            "Overdrawn accounts and bills until {day} need {amount} of the money you set aside for goals.",
	"web.dashboard.answer.aside.onlyOverdrawn":        "Covering overdrawn accounts needs {amount} of the money you set aside for goals.",
	"web.dashboard.answer.short":                      "You are {amount} short until {day}. Bills come to {bills} and you have {cash}.",
	"web.dashboard.answer.short.overdrawn":            "You are {amount} short until {day}. Overdrawn accounts are {overdrawn}, bills come to {bills} and you have {cash}.",
	"web.dashboard.answer.short.onlyOverdrawn":        "You are {amount} short until {day}. Overdrawn accounts come to {overdrawn} and you have {cash}.",
	"web.dashboard.answer.archived":                   "Every account is archived.",
	"web.dashboard.answer.unknown":                    "Add a checking, savings or cash account to see what you can spend.",
	"web.dashboard.answer.oldOne":                     "{account} was last confirmed {day}, so this may be off.",
	"web.dashboard.answer.never":                      "{account} was never confirmed, so this may be off.",
	"web.dashboard.answer.after":                      "{name} of {amount} is due {day}.",
	"web.dashboard.answer.unchecked":                  "Not everything that may need you could be checked.",
	"web.dashboard.answer.fine.member":                "{member} can spend up to {amount} until {day}, including shared accounts.",
	"web.dashboard.answer.spent.member":               "Everything {member} has is spoken for until {day}.",
	"web.dashboard.answer.goals.member":               "{member}’s bills are covered until {day}, but {amount} is missing for goals and planned transfers.",
	"web.dashboard.answer.goals.late.member":          "After {member}’s bills until {day}, {amount} is missing for goals and planned transfers.",
	"web.dashboard.answer.aside.member":               "{member}’s bills until {day} need {amount} of the money set aside for goals.",
	"web.dashboard.answer.aside.overdrawn.member":     "Overdrawn accounts and {member}’s bills until {day} need {amount} of the money set aside for goals.",
	"web.dashboard.answer.aside.onlyOverdrawn.member": "Covering overdrawn accounts needs {amount} of the money set aside for goals.",
	"web.dashboard.answer.short.member":               "{member} is {amount} short until {day}. Bills come to {bills} and there is {cash}.",
	"web.dashboard.answer.short.overdrawn.member":     "{member} is {amount} short until {day}. Overdrawn accounts are {overdrawn}, bills come to {bills} and there is {cash}.",
	"web.dashboard.answer.short.onlyOverdrawn.member": "{member} is {amount} short until {day}. Overdrawn accounts come to {overdrawn} and there is {cash}.",

	"web.dashboard.sum":           "How this adds up",
	"web.dashboard.sum.cash":      "In your accounts",
	"web.dashboard.sum.overdrawn": "Overdrawn accounts",
	"web.dashboard.sum.aside":     "Set aside for goals",
	"web.dashboard.sum.goals":     "Still to set aside this month",
	"web.dashboard.sum.growth":    "Some of it counts on growth. Without growth it would be {amount}.",
	"web.dashboard.sum.moves":     "Still to transfer",
	"web.dashboard.sum.loose":     "{amount} for goals has no account yet, so it isn’t taken off.",
	"web.dashboard.sum.cards":     "Not taken off: {amount} owed on cards.",
	"web.dashboard.sum.link":      "{amount} for goals has no account yet, so it isn’t taken off. {choose}.",
	"web.dashboard.sum.choose":    "Choose its account on Goals",
	"web.dashboard.sum.keep":      "Kept back, as you asked",
	"web.dashboard.sum.left":      "Left to spend",

	"web.dashboard.cash.fine":   "With every bill until {day} paid, {amount} is left.",
	"web.dashboard.cash.none":   "No bill takes cash until {day}.",
	"web.dashboard.cash.low":    "The bills leave less than the {amount} you want to keep, from {day} on.",
	"web.dashboard.cash.out":    "The money runs out {day}.",
	"web.dashboard.cash.lowest": "Lowest: {amount}",
	"web.dashboard.cash.ahead":  "Lowest ahead: {amount}",
	"web.dashboard.cash.late":   "{name} (late)",
	"web.dashboard.cash.goals":  "This line takes off bills only. The amount at the top also takes off {amount} for goals and planned transfers.",
	"web.dashboard.cash.keep":   "This line takes off bills only. The amount at the top also takes off {amount} for goals, planned transfers and what you keep back.",
	"web.dashboard.cash.income": "Income counts once it has arrived.",
	"web.dashboard.cash.open":   "Open this day",

	"web.dashboard.look.title":      "Worth a look",
	"web.dashboard.look.money":      "Money",
	"web.dashboard.look.house":      "Around the house",
	"web.dashboard.look.none":       "Nothing right now",
	"web.dashboard.look.choose":     "What shows up here",
	"web.dashboard.look.bills":      "Bills",
	"web.dashboard.look.budgets":    "Budgets nearly used up or over",
	"web.dashboard.look.balances":   "Balances not confirmed for a while",
	"web.dashboard.look.tasks":      "Late and important to-dos",
	"web.dashboard.look.unfinished": "Work you have not finished",
	"web.dashboard.look.within":     "Bills due within",
	"web.dashboard.look.3":          "3 days",
	"web.dashboard.look.7":          "1 week",
	"web.dashboard.look.14":         "2 weeks",
	"web.dashboard.look.saved":      "List changed",

	"web.dashboard.need.overdrawn": "{name} is {amount} overdrawn.",
	"web.dashboard.need.over.last": "{name} is {amount} over. Its last day is today.",
	"web.dashboard.need.billLate":  "{name} of {amount} was due {day}.",
	"web.dashboard.need.bill":      "{name} of {amount} is due {day}.",
	"web.dashboard.need.taskLate":  "“{name}” was due {day}.",
	"web.dashboard.need.taskDue":   "“{name}” is due {day}.",
	"web.dashboard.need.task":      "“{name}” is marked as important.",
	"web.dashboard.need.rate":      "{name} has no exchange rate, so totals leave it out.",
	"web.dashboard.need.statement": "{name} is not fully checked against its statement.",

	"web.dashboard.act.move":             "Move money",
	"web.dashboard.act.pay":              "Record payment",
	"web.dashboard.act.payDebt":          "Pay",
	"web.dashboard.act.done":             "Mark as done",
	"web.dashboard.act.back":             "Bring one back",
	"web.dashboard.act.balances":         "Update balances",
	"web.dashboard.act.later":            "Not now",
	"web.dashboard.act.rate":             "Add rate",
	"web.dashboard.act.continue":         "Continue",
	"web.dashboard.act.compare":          "Compare",
	"web.dashboard.act.review":           "Review",
	"web.dashboard.act.open":             "Open",
	"web.dashboard.act.for":              "{action}: {item}",
	"web.dashboard.act.laterForBalances": "Not now: unconfirmed balances",
	"web.dashboard.done.task":            "To-do done",
	"web.dashboard.done.later":           "Hidden until those balances are old again",
	"web.dashboard.done.caught":          "Changes marked as seen",
	"web.dashboard.done.setup":           "Steps hidden",

	"web.dashboard.empty.title":           "See what you can spend",
	"web.dashboard.empty.text":            "Add the account you pay from. CashFlux takes off your bills and goals and tells you what is left.",
	"web.dashboard.empty.answer":          "See what you can spend, after your bills and goals.",
	"web.dashboard.empty.start":           "Set up in a few minutes",
	"web.dashboard.empty.example":         "Look around in a sample household",
	"web.dashboard.empty.data":            "You need no sign-up, and nothing is uploaded by default. What you enter stays on this device. This version does not save yet: it is gone when you reload or close the page.",
	"web.dashboard.empty.data.kept":       "You need no sign-up, and nothing is uploaded by default. Your data is stored on this device.",
	"web.dashboard.example":               "What Home tells you",
	"web.dashboard.example.mark":          "Example",
	"web.dashboard.example.note":          "Worked out for a made-up household. You can look around in it, and remove it later.",
	"web.dashboard.example.open":          "You are looking at a sample household. Nothing here is yours.",
	"web.dashboard.example.own":           "Start with your own",
	"web.dashboard.done.example":          "The sample household is open",
	"web.dashboard.setup.title":           "Getting started",
	"web.dashboard.setup.taken":           "{taken} of {all} done",
	"web.dashboard.setup.account":         "Add an account",
	"web.dashboard.setup.account.why":     "So that CashFlux knows what you have.",
	"web.dashboard.setup.transaction":     "Add a transaction",
	"web.dashboard.setup.transaction.why": "So that it knows what comes in and goes out.",
	"web.dashboard.setup.budget":          "Set a budget",
	"web.dashboard.setup.budget.why":      "So that you see early when something gets expensive.",
	"web.dashboard.setup.goal":            "Set a goal",
	"web.dashboard.setup.goal.why":        "So that money for it is put aside before you spend it.",
	"web.dashboard.setup.open":            "Open",
	"web.dashboard.setup.done":            "Done",
	"web.dashboard.setup.waits":           "Needs an account first",
	"web.dashboard.setup.hide":            "Hide",
	"web.dashboard.setup.help":            "How CashFlux works",
}

var pagePlurals = map[string]i18n.PluralForms{
	"web.dashboard.answer.afterMany": {One: "{name} and {count} more, {amount} in all, start {day}.", Other: "{name} and {count} more, {amount} in all, start {day}."},
	"web.dashboard.answer.old":       {One: "{count} balance has not been confirmed for a while, so this may be off.", Other: "{count} balances have not been confirmed for a while, so this may be off."},
	"web.dashboard.sum.late":         {One: "{count} late bill", Other: "{count} late bills"},
	"web.dashboard.sum.bills":        {One: "{count} bill still to come", Other: "{count} bills still to come"},
	"web.dashboard.late":             {One: "{count} payment is late", Other: "{count} payments are late"},
	"web.dashboard.late.more":        {One: "{count} more late payment", Other: "{count} more late payments"},
	"web.dashboard.missed":           {One: "{count} later one is late too", Other: "{count} later ones are late too"},
	"web.dashboard.look.more":        {One: "{count} more thing to look at", Other: "{count} more things to look at"},
	"web.dashboard.look.only":        {One: "{count} thing to look at", Other: "{count} things to look at"},
	"web.dashboard.need.over":        {One: "{name} is {amount} over, with {count} day left.", Other: "{name} is {amount} over, with {count} days left."},
	"web.dashboard.need.lateMany":    {One: "{count} payment is late, {amount}.", Other: "{count} payments are late, {amount}."},
	"web.dashboard.need.lateCount":   {One: "{count} payment is late.", Other: "{count} payments are late."},
	"web.dashboard.need.near":        {One: "{name} has {amount} left for {count} day.", Other: "{name} has {amount} left for {count} days."},
	"web.dashboard.need.balances":    {One: "{count} balance has not been confirmed for a while.", Other: "{count} balances have not been confirmed for a while."},
	"web.dashboard.need.import":      {One: "{count} imported transaction is waiting to be checked.", Other: "{count} imported transactions are waiting to be checked."},
	"web.dashboard.need.copies":      {One: "{count} payment is probably entered twice.", Other: "{count} payments are probably entered twice."},
	"web.dashboard.need.review":      {One: "{count} transaction is waiting for a review.", Other: "{count} transactions are waiting for a review."},
}
