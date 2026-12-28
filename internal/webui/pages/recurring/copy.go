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
	"web.recurring.fact.leftDay":      {One: "{amount} left", Other: "{amount} left after these {count}"},
	"web.recurring.group.toPay":       {One: "{count} to pay", Other: "{count} to pay"},
	"web.recurring.group.own":         {One: "{count} payment, {own} of them you make yourself", Other: "{count} payments, {own} of them you make yourself"},
	"web.recurring.group.none":        {One: "{count} payment, made without you", Other: "{count} payments, all made without you"},
	"web.recurring.group.more":        {One: "Show {count} more", Other: "Show {count} more"},
	"web.recurring.do.all":            {One: "All {count} are paid", Other: "All {count} are paid"},
	"web.recurring.did.all":           {One: "{count} bill marked as paid", Other: "{count} bills marked as paid"},
	"web.recurring.group.moreLate":    {One: "Show {count} more late payment", Other: "Show {count} more late payments"},
	"web.recurring.dearer.more":       {One: "{count} more costs more", Other: "{count} more cost more"},
	"web.recurring.answer.lateSum":    {One: "{count} bill is late: {amount}.", Other: "{count} bills are late, {amount} together."},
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
	"web.recurring.did.posted":       {One: "{count} payment booked", Other: "{count} payments booked"},
	"web.recurring.check.charged":    {One: "{amount} in {count} charge since {day}", Other: "{amount} in {count} charges since {day}"},
	"web.recurring.check.cardDetail": {One: "{count} payment, made with {card}. Without it, this bill is taken off your cash.", Other: "{count} payments, all made with {card}. Without it, this bill is taken off your cash."},
	"web.recurring.check.missed":     {One: "No payment since {day}, {count} missed", Other: "No payment since {day}, {count} missed"},
	"web.recurring.price.says":       {One: "{name} cost {new} instead of {old} the last time.", Other: "{name} cost {new} instead of {old}, {count} times in a row."},
	"web.recurring.seen.monthDay": {
		One: "{count} payment, {often} around day {day}, about {amount}. Last on {last}.", Other: "{count} payments, {often} around day {day}, about {amount}. Last on {last}."},
	"web.recurring.seen.twoDays": {
		One: "{count} payment, {often} around day {first} and day {second}, about {amount}. Last on {last}.", Other: "{count} payments, {often} around day {first} and day {second}, about {amount}. Last on {last}."},
	"web.recurring.seen.twoDays.in": {
		One: "Came in {count} time, {often} around day {first} and day {second}, about {amount}. Last on {last}.", Other: "Came in {count} times, {often} around day {first} and day {second}, about {amount}. Last on {last}."},
	"web.recurring.seen.dayAndLast": {
		One: "{count} payment, {often} around day {first} and the last day of the month, about {amount}. Last on {last}.", Other: "{count} payments, {often} around day {first} and the last day of the month, about {amount}. Last on {last}."},
	"web.recurring.seen.dayAndLast.in": {
		One: "Came in {count} time, {often} around day {first} and the last day of the month, about {amount}. Last on {last}.", Other: "Came in {count} times, {often} around day {first} and the last day of the month, about {amount}. Last on {last}."},
	"web.recurring.seen.weekDay": {
		One: "{count} payment, {often} on {weekday}, about {amount}. Last on {last}.", Other: "{count} payments, {often} on {weekday}, about {amount}. Last on {last}."},
	"web.recurring.seen.times": {
		One: "{count} payment, {often}, about {amount}. Last on {last}.", Other: "{count} payments, {often}, about {amount}. Last on {last}."},
	"web.recurring.seen.monthDay.in": {
		One: "Came in {count} time, {often} around day {day}, about {amount}. Last on {last}.", Other: "Came in {count} times, {often} around day {day}, about {amount}. Last on {last}."},
	"web.recurring.seen.weekDay.in": {
		One: "Came in {count} time, {often} on {weekday}, about {amount}. Last on {last}.", Other: "Came in {count} times, {often} on {weekday}, about {amount}. Last on {last}."},
	"web.recurring.seen.times.in": {
		One: "Came in {count} time, {often}, about {amount}. Last on {last}.", Other: "Came in {count} times, {often}, about {amount}. Last on {last}."},
	"web.recurring.seen.changed.in": {
		One: "Came in {count} time, {often}. The amount has changed and is {amount} now. Last on {last}.", Other: "Came in {count} times, {often}. The amount has changed and is {amount} now. Last on {last}."},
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
	"web.recurring.sep":              ", ",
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
	"web.recurring.need.late":        "{name} of {amount} was due {day}.",
	"web.recurring.need.charging":    "{name} has charged {amount} since you cancelled it {day}.",
	"web.recurring.need.cardOffer":   "{name} was paid only with {card}. Mark it on {card} so it is not taken off your cash.",
	"web.recurring.act.review":       "Review",
	"web.recurring.act.move":         "Move money",
	"web.recurring.need.overdrawn":   "{name} is overdrawn by {amount}.",
	"web.recurring.need.short":       "{name} may be short by {amount} {day}.",
	"web.recurring.need.short.after": "{name} may be short by {amount} {day}, after {bill}.",

	"web.recurring.answer.enough":      "Everything due until {day} is covered, with at least {amount} left.",
	"web.recurring.answer.tight":       "Everything due until {day} is covered, but only {amount} is left {on}.",
	"web.recurring.answer.keep":        "You want to keep {keep}.",
	"web.recurring.answer.short":       "You will be {amount} short {on}.",
	"web.recurring.answer.short.after": "You will be {amount} short {on}, after {bill}.",
	"web.recurring.answer.worse":       "It gets down to {amount} below zero {on}.",
	"web.recurring.answer.noRate":      "Your cash is in {currencies}, and there is no exchange rate. Add one to see whether there is enough.",
	"web.recurring.answer.noCash":      "Add a checking, savings or cash account to see whether there is enough.",
	"web.recurring.answer.none":        "Nothing is due until {day}.",
	"web.recurring.answer.missing":     "That leaves out amounts in {currencies}, which have no exchange rate.",

	"web.recurring.group.late":         "Late",
	"web.recurring.group.until-income": "Until {income}, {to}",
	"web.recurring.group.after-income": "From {from} to {to}",
	"web.recurring.group.plain":        "Until {to}",
	"web.recurring.group.nothing":      "Nothing to pay before then",
	"web.recurring.group.year":         "{amount} a year",
	"web.recurring.group.year.missing": "{amount} a year (without {currencies})",
	"web.recurring.kind.commitment":    "Bills",
	"web.recurring.kind.subscription":  "Subscriptions",
	"web.recurring.kind.debt":          "Debt payments",
	"web.recurring.kind.income":        "Income",
	"web.recurring.kind.paused":        "Paused",
	"web.recurring.kind.cancelled":     "Cancelled",

	"web.recurring.fact.day":     "Due {day}",
	"web.recurring.fact.late":    "Was due {day}",
	"web.recurring.fact.entered": "Entered for {day}",
	"web.recurring.fact.other":   "Charged to {account}",
	"web.recurring.fact.into":    "Paid into {account}",
	"web.recurring.fact.paid":    "Paid",
	"web.recurring.fact.paidDue": "Paid (due {day})",
	"web.recurring.fact.paidOn":  "Paid {day}",
	"web.recurring.fact.over":    "{amount} more than expected",
	"web.recurring.fact.dearer":  "Costs more now",
	"web.recurring.fact.unknown": "Due {day}, no payment seen",
	"web.recurring.fact.minimum": "Minimum payment",
	"web.recurring.fact.moved":   "Moved from {day}",
	"web.recurring.fact.skipped": "Left out {day}",
	"web.recurring.fact.left":    "{amount} left",
	"web.recurring.fact.failed":  "CashFlux has not booked this yet. Open it to see whether its account is still right.",
	"web.recurring.fact.next":    "Next {day}",
	"web.recurring.fact.nothing": "Nothing left to pay {day}",

	"web.recurring.fact.waits.paidOff":  "{debt} is paid off",
	"web.recurring.fact.waits.archived": "Waiting, because {debt} is archived",
	"web.recurring.fact.waits.ends":     "Other bills pay off {debt} first",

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
	"web.recurring.every.every-4-weeks":    "Every four weeks",
	"web.recurring.every.every-4-weeks.in": "every four weeks",
	"web.recurring.every.semimonthly":      "Twice a month",
	"web.recurring.every.semimonthly.in":   "twice a month",
	"web.recurring.every.monthly":          "Every month",
	"web.recurring.every.monthly.in":       "every month",
	"web.recurring.every.quarterly":        "Every quarter",
	"web.recurring.every.quarterly.in":     "every quarter",
	"web.recurring.every.twice-a-year":     "Twice a year",
	"web.recurring.every.twice-a-year.in":  "twice a year",
	"web.recurring.every.yearly":           "Every year",
	"web.recurring.every.yearly.in":        "every year",

	"web.recurring.cash.least":       "Lowest point: {amount} {on}",
	"web.recurring.cash.least.after": "Lowest point: {amount} {on}, after {bill}",
	"web.recurring.cash.today":       "Lowest point: {amount}, today",
	"web.recurring.cash.today.until": "Lowest point: today. {income} comes in {on}.",
	"web.recurring.cash.below":       "Your cash runs out {on}",
	"web.recurring.cash.below.after": "Your cash runs out {on}, after {bill}",
	"web.recurring.cash.still":       "Nothing changes your cash until {until}",
	"web.recurring.cash.short":       "{amount} short",
	"web.recurring.cash.open":        "Open this day",
	"web.recurring.cash.open.day":    "Open {day}",
	"web.recurring.cash.ends":        "The line ends {on}, because {bill} is in {currency}, which has no exchange rate.",
	"web.recurring.cash.whole":       "This line counts everything, also what the filters leave out.",
	"web.recurring.cash.unknown":     "The line needs an exchange rate",
	"web.recurring.cash.unknownText": "A payment that is due today has none, so nobody can say what is left after it.",
	"web.recurring.cash.rates":       "Exchange rates",
	"web.recurring.try":              "Try a payment on another day",
	"web.recurring.try.bill":         "{name}, due {day}",
	"web.recurring.try.when":         "When to pay {name}",
	"web.recurring.try.title":        "{name} on another day",
	"web.recurring.try.start":        "See what another day for {name} does to your cash.",
	"web.recurring.try.higher":       "Your lowest point is {gain} higher: {low} {when}.",
	"web.recurring.try.lower":        "Your lowest point is {gain} lower: {low} {when}.",
	"web.recurring.try.same":         "Your lowest point stays the same: {low} {when}.",
	"web.recurring.try.enough":       "You would not go below zero.",
	"web.recurring.try.short":        "You would go below zero.",
	"web.recurring.try.late":         "It is due {day}, so paying then is late.",
	"web.recurring.try.until":        "Nothing changes until you say so.",
	"web.recurring.try.only":         "Nothing is changed yet.",
	"web.recurring.try.planned":      "As planned",
	"web.recurring.try.move":         "Move it",
	"web.recurring.try.back":         "Back",
	"web.recurring.day.left":         "{amount} is left at the end of the day.",
	"web.recurring.day.none":         "Nothing is due that day",
	"web.recurring.day.due":          "Due that day",
	"web.recurring.dearer.title":     "Costs more than last time",
	"web.recurring.month.title":      "Each month",
	"web.recurring.month.in":         "Comes in",
	"web.recurring.month.out":        "Goes out",
	"web.recurring.month.says":       "{out} goes out and {in} comes in, in an average month.",
	"web.recurring.month.missing":    "Leaves out {currencies}, which have no exchange rate.",
	"web.recurring.calendar.says":    "{pay} still to pay and {come} to come in {month}.",
	"web.recurring.calendar.pays":    "{pay} still to pay in {month}.",
	"web.recurring.calendar.comes":   "{come} still to come in {month}.",
	"web.recurring.calendar.paid":    "Nothing is left to pay in {month}.",
	"web.recurring.calendar.missing": "Amounts in {currencies} have no exchange rate.",
	"web.recurring.calendar.none":    "Nothing is due {day}",
	"web.recurring.calendar.empty":   "Nothing is due in {month}",
	"web.recurring.filter.kind":      "Kind",
	"web.recurring.filter.any":       "Any",
	"web.recurring.filter.account":   "Account",
	"web.recurring.filter.budget":    "Budget",
	"web.recurring.filter.noBudget":  "No budget",
	"web.recurring.filter.search":    "Search bills",
	"web.recurring.none.title":       "Nothing here matches",
	"web.recurring.none.clear":       "Clear filters",
	"web.recurring.empty.title":      "See what is due before it leaves your account",
	"web.recurring.empty.text":       "Add your rent, your subscriptions and your pay. CashFlux tells you whether there is enough, day by day.",
	"web.recurring.empty.look":       "Look at them",
}
