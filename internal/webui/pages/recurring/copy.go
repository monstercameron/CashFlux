// SPDX-License-Identifier: MIT

package recurring

import (
	"maps"

	"github.com/monstercameron/GoWebFrameWerks/i18n"
)

// Copy is the wording of the page. That of the drawers is in copy_drawers.go.
var Copy = i18n.Catalog{Messages: messages(pageWords, drawerWords), Plurals: map[string]i18n.PluralForms{
	"web.recurring.more.post":         {One: "Book {count} due payment now", Other: "Book {count} due payments now"},
	"web.recurring.link.check":        {One: "{count} thing to check", Other: "{count} things to check"},
	"web.recurring.fact.missed":       {One: "{count} more since then", Other: "{count} more since then"},
	"web.recurring.group.toPay":       {One: "{count} to pay", Other: "{count} to pay"},
	"web.recurring.group.more":        {One: "Show {count} more", Other: "Show {count} more"},
	"web.recurring.did.all":           {One: "{count} bill marked as paid", Other: "{count} bills marked as paid"},
	"web.recurring.answer.late":       {One: "{count} bill is late.", Other: "{count} bills are late."},
	"web.recurring.answer.lateEnough": {One: "You have enough for it and for everything due until {day}.", Other: "You have enough for them and for everything due until {day}."},
	"web.recurring.empty.found":       {One: "CashFlux found {count} payment that repeats. Look whether it belongs here.", Other: "CashFlux found {count} payments that repeat. Look which of them belong here."},
	"web.recurring.filter.matches":    {One: "Show {count} item", Other: "Show {count} items"},
	"web.recurring.month.commitment":  {One: "{count} bill costs you {month} a month, {year} a year.", Other: "{count} bills cost you {month} a month, {year} a year."},
	"web.recurring.month.subscription": {
		One: "{count} subscription costs you {month} a month, {year} a year.", Other: "{count} subscriptions cost you {month} a month, {year} a year."},
	"web.recurring.month.debt": {
		One: "{count} debt payment costs you {month} a month, {year} a year.", Other: "{count} debt payments cost you {month} a month, {year} a year."},
	"web.recurring.month.income": {
		One: "{count} income brings you {month} a month, {year} a year.", Other: "{count} incomes bring you {month} a month, {year} a year."},
	"web.recurring.did.posted":    {One: "{count} payment booked", Other: "{count} payments booked"},
	"web.recurring.check.charged": {One: "{amount} in {count} charge since {day}", Other: "{amount} in {count} charges since {day}"},
	"web.recurring.check.missed":  {One: "No payment since {day}, {count} missed", Other: "No payment since {day}, {count} missed"},
	"web.recurring.price.says":    {One: "{name} cost {new} instead of {old} the last time.", Other: "{name} cost {new} instead of {old}, {count} times in a row."},
	"web.recurring.seen.monthDay": {
		One: "{count} payment, {often} around day {day}, about {amount}. Last on {last}.", Other: "{count} payments, {often} around day {day}, about {amount}. Last on {last}."},
	"web.recurring.seen.weekDay": {
		One: "{count} payment, {often} on {weekday}, about {amount}. Last on {last}.", Other: "{count} payments, {often} on {weekday}, about {amount}. Last on {last}."},
	"web.recurring.seen.changed": {
		One: "{count} payment, {often}. The price has changed and is {amount} now. Last on {last}.", Other: "{count} payments, {often}. The price has changed and is {amount} now. Last on {last}."},
}}

func messages(parts ...map[string]string) map[string]string {
	out := map[string]string{}
	for _, part := range parts {
		maps.Copy(out, part)
	}
	return out
}

var pageWords = map[string]string{
	"web.recurring.title":            "Bills & recurring",
	"web.recurring.add":              "Add bill",
	"web.recurring.view":             "Show",
	"web.recurring.view.ahead":       "Coming up",
	"web.recurring.view.calendar":    "Calendar",
	"web.recurring.view.all":         "All items",
	"web.recurring.more.check":       "Things to check",
	"web.recurring.more.keep":        "What to keep",
	"web.recurring.more.download":    "Download",
	"web.recurring.link.sum":         "How this adds up",
	"web.recurring.link.keep":        "What to keep",
	"web.recurring.link.help":        "What could help",
	"web.recurring.on":               "on {day}",
	"web.recurring.viewer":           "You can look at bills here, but not change them.",
	"web.recurring.link.pay":         "Add your pay",
	"web.recurring.need.charging":    "{name} has charged {amount} since you cancelled it {day}.",
	"web.recurring.act.review":       "Review",
	"web.recurring.act.move":         "Move money",
	"web.recurring.need.short":       "{name} may be short by {amount} {day}.",
	"web.recurring.need.short.after": "{name} may be short by {amount} {day}, after {bill}.",

	"web.recurring.answer.enough":      "You have enough for everything due until {day}. The lowest point is {amount} {on}.",
	"web.recurring.answer.tight":       "You have enough for everything due until {day}, but it gets tight.",
	"web.recurring.answer.left":        "The lowest point is {amount} {on}.",
	"web.recurring.answer.left.after":  "The lowest point is {amount} {on}, after {bill}.",
	"web.recurring.answer.keep":        "You can pay everything due until {day}, but the lowest point is {amount} {on}. You want to keep {keep}.",
	"web.recurring.answer.short":       "You will be {amount} short {on}.",
	"web.recurring.answer.short.after": "You will be {amount} short {on}, after {bill}.",
	"web.recurring.answer.worse":       "It gets down to {amount} below zero {on}.",
	"web.recurring.answer.noCash":      "Add a checking, savings or cash account to see whether there is enough.",
	"web.recurring.answer.none":        "Nothing is due until {day}.",
	"web.recurring.answer.missing":     "That leaves out amounts in {currencies}, which have no exchange rate.",

	"web.recurring.group.late":         "Late",
	"web.recurring.group.until-income": "Until {income}, {to}",
	"web.recurring.group.after-income": "From {from} to {to}",
	"web.recurring.group.plain":        "Until {to}",
	"web.recurring.group.nothing":      "Nothing to pay before then",
	"web.recurring.group.year":         "{amount} a year",
	"web.recurring.kind.commitment":    "Bills",
	"web.recurring.kind.subscription":  "Subscriptions",
	"web.recurring.kind.debt":          "Debt payments",
	"web.recurring.kind.income":        "Income",
	"web.recurring.kind.paused":        "Paused",
	"web.recurring.kind.cancelled":     "Cancelled",

	"web.recurring.fact.day":       "Due {day}",
	"web.recurring.fact.late":      "Was due {day}",
	"web.recurring.fact.entered":   "Entered for {day}",
	"web.recurring.fact.other":     "Charged to {account}",
	"web.recurring.fact.paid":      "Paid",
	"web.recurring.fact.paidOn":    "Paid {day}",
	"web.recurring.fact.over":      "{amount} more than expected",
	"web.recurring.fact.dearer":    "Costs more now",
	"web.recurring.fact.unknown":   "Due {day}, no payment seen",
	"web.recurring.fact.minimum":   "Minimum payment",
	"web.recurring.fact.left":      "{amount} left",
	"web.recurring.fact.failed":    "CashFlux has not booked this yet. Open it to see whether its account is still right.",
	"web.recurring.fact.next":      "Next {day}",
	"web.recurring.fact.often":     "{amount} {often}",
	"web.recurring.fact.rise":      "{percent}% more than before",
	"web.recurring.fact.cancelled": "Cancelled {day}",
	"web.recurring.fact.noRate":    "No exchange rate",

	"web.recurring.every.daily":            "Every day",
	"web.recurring.every.daily.in":         "every day",
	"web.recurring.every.weekly":           "Every week",
	"web.recurring.every.weekly.in":        "every week",
	"web.recurring.every.biweekly":         "Every two weeks",
	"web.recurring.every.biweekly.in":      "every two weeks",
	"web.recurring.every.every-4-weeks.in": "every four weeks",
	"web.recurring.every.semimonthly":      "Twice a month",
	"web.recurring.every.semimonthly.in":   "twice a month",
	"web.recurring.every.monthly":          "Every month",
	"web.recurring.every.monthly.in":       "every month",
	"web.recurring.every.quarterly":        "Every quarter",
	"web.recurring.every.quarterly.in":     "every quarter",
	"web.recurring.every.twice-a-year.in":  "twice a year",
	"web.recurring.every.yearly":           "Every year",
	"web.recurring.every.yearly.in":        "every year",

	"web.recurring.line.low":        "Lowest point: {amount}, {day}",
	"web.recurring.line.below":      "Below zero from {day}",
	"web.recurring.month.title":     "Each month",
	"web.recurring.month.in":        "Comes in",
	"web.recurring.month.out":       "Goes out",
	"web.recurring.month.says":      "{out} goes out and {in} comes in, in an average month.",
	"web.recurring.calendar.says":   "{pay} still to pay and {come} to come in {month}.",
	"web.recurring.calendar.paid":   "Nothing is left to pay in {month}.",
	"web.recurring.calendar.none":   "Nothing is due {day}",
	"web.recurring.calendar.empty":  "Nothing is due in {month}",
	"web.recurring.filter.kind":     "Kind",
	"web.recurring.filter.any":      "Any",
	"web.recurring.filter.account":  "Account",
	"web.recurring.filter.budget":   "Budget",
	"web.recurring.filter.noBudget": "No budget",
	"web.recurring.filter.search":   "Search bills",
	"web.recurring.none.title":      "Nothing here matches",
	"web.recurring.none.clear":      "Clear filters",
	"web.recurring.empty.title":     "See what is due before it leaves your account",
	"web.recurring.empty.text":      "Add your rent, your subscriptions and your pay. CashFlux tells you whether there is enough, day by day.",
	"web.recurring.empty.look":      "Look at them",
}
