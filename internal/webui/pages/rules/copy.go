// SPDX-License-Identifier: MIT

package rules

import (
	"maps"

	"github.com/monstercameron/GoWebFrameWerks/i18n"
)

// Copy is the wording of the page.
var Copy = i18n.Catalog{Messages: together(pageCopy, ruleCopy, drawerCopy, formCopy, nameCopy), Plurals: plurals}

// together joins the parts of the catalogue. No two of them have a key in common.
func together(parts ...map[string]string) map[string]string {
	out := map[string]string{}
	for _, part := range parts {
		maps.Copy(out, part)
	}
	return out
}

var pageCopy = map[string]string{
	"web.rules.title":          "Rules",
	"web.rules.add":            "Add rule",
	"web.rules.view":           "View",
	"web.rules.view.rules":     "Rules",
	"web.rules.view.names":     "Merchant names",
	"web.rules.more.order":     "Change the order",
	"web.rules.more.past":      "Go over past transactions",
	"web.rules.more.assistant": "Ask the assistant for rules",
	"web.rules.more.studio":    "Workflows in Studio",
	"web.rules.list":           "Your rules",
	"web.rules.list.note":      "The first rule that fits decides.",
	"web.rules.sep":            ", ",
	"web.rules.sentenceSep":    ". ",
	"web.rules.action":         "{action}: {name}",
	"web.rules.gone":           "A category that is gone",

	"web.rules.answer.every":   "Your rules cover every transaction of the last 12 months.",
	"web.rules.answer.nothing": "None of your rules fits a transaction of the last 12 months.",
	"web.rules.answer.waiting": "Your rules are ready for the first transactions.",
	"web.rules.answer.show":    "Show them",

	"web.rules.trouble.category": "“{rule}” files into a category that is gone.",
	"web.rules.trouble.account":  "“{rule}” names an account that is gone.",
	"web.rules.trouble.member":   "“{rule}” is for someone who left.",
	"web.rules.trouble.limit":    "“{rule}” has a limit that cannot be read, so it never fits.",
	"web.rules.trouble.hidden":   "“{rule}” never decides anything: “{other}” above it comes first.",
	"web.rules.trouble.double":   "“{rule}” is there twice.",
	"web.rules.note.category":    "Its category is gone",
	"web.rules.note.account":     "Its account is gone",
	"web.rules.note.member":      "It is for someone who left",
	"web.rules.note.limit":       "A limit cannot be read, so it never fits",
	"web.rules.note.hidden":      "“{other}” above it always comes first",
	"web.rules.note.double":      "The same rule stands above it",
	"web.rules.fix.choose":       "Choose another",
	"web.rules.fix.limit":        "Put it right",
	"web.rules.fix.up":           "Move it up",
	"web.rules.fix.delete":       "Delete the second",
	"web.rules.fix.look":         "Look at it",

	"web.rules.suggest":       "Suggested for you",
	"web.rules.suggest.why":   "{count} of {total} went to {category}.",
	"web.rules.suggest.add":   "Add",
	"web.rules.suggest.later": "Not now",

	"web.rules.empty.title":     "Teach it once",
	"web.rules.empty.text":      "A rule files transactions by what they say, such as everything from Netflix into Subscriptions. You can also start from a transaction, with “Always file like this”.",
	"web.rules.none.title":      "Nothing matches",
	"web.rules.search":          "Search rules",
	"web.rules.filter.category": "Category",
	"web.rules.filter.any":      "Any category",
}

var ruleCopy = map[string]string{
	"web.rules.rule.in":        "Money coming in",
	"web.rules.rule.out":       "Money going out",
	"web.rules.rule.all":       "Every transaction",
	"web.rules.does.category":  "Goes to {category}",
	"web.rules.does.gone":      "Goes to a category that is gone",
	"web.rules.does.rename":    "Renames it to {name}",
	"web.rules.does.member":    "For {name}",
	"web.rules.does.pays":      "Counts as a payment to {account}",
	"web.rules.does.reviewed":  "Marks it as reviewed",
	"web.rules.does.leave":     "Left out of budgets and reports",
	"web.rules.does.moneyBack": "Counts as money back, not as income",
	"web.rules.only.exact":     "Only this exact name",
	"web.rules.only.in":        "Only money coming in",
	"web.rules.only.out":       "Only money going out",
	"web.rules.only.from":      "Only from {amount}",
	"web.rules.only.to":        "Only up to {amount}",
	"web.rules.only.between":   "Only {from} to {to}",
	"web.rules.only.amount":    "Only {amount}",
	"web.rules.only.account":   "Only in {account}",
	"web.rules.only.since":     "Only since {day}",
	"web.rules.only.until":     "Only until {day}",
	"web.rules.only.days":      "Only {from} to {to}",
	"web.rules.kept.text":      "Also says “{text}”",
	"web.rules.kept.detail":    "The description says “{text}”",
	"web.rules.kept.name":      "The merchant is “{text}”",
	"web.rules.kept.unlike":    "Not exactly {amount}",
	"web.rules.kept.above":     "Balance change above {amount}",
	"web.rules.kept.below":     "Balance change below {amount}",
	"web.rules.kept.other":     "Not in {account}",
	"web.rules.kept.unknown":   "A limit that cannot be read",
	"web.rules.times.never":    "Never",
}

var drawerCopy = map[string]string{
	"web.rules.one.goes":         "Goes to {category}.",
	"web.rules.one.gone":         "Goes to a category that is gone.",
	"web.rules.one.other":        "It chooses no category.",
	"web.rules.one.unused":       "It applies to no transaction of the last 12 months.",
	"web.rules.one.details":      "Details",
	"web.rules.one.only":         "Only when",
	"web.rules.one.then":         "Then",
	"web.rules.one.so":           "So far",
	"web.rules.one.never":        "No transactions",
	"web.rules.one.transactions": "Transactions of the last 12 months",
	"web.rules.one.more":         "Show 20 more",
	"web.rules.one.noCategory":   "No category",
	"web.rules.one.split":        "Split into several categories",

	"web.rules.do.edit":   "Edit",
	"web.rules.do.top":    "Move to top",
	"web.rules.do.up":     "Move up",
	"web.rules.do.down":   "Move down",
	"web.rules.do.past":   "Use on past transactions",
	"web.rules.do.delete": "Delete",

	"web.rules.past":        "Past transactions",
	"web.rules.past.leave":  "Leave them as they are",
	"web.rules.past.fill":   "Fill in what is missing",
	"web.rules.past.change": "Change them too",
	"web.rules.past.alone":  "What you have reviewed or split stays as it is.",
	"web.rules.past.title":  "Use {rule} on past transactions",
	"web.rules.past.all":    "Go over the past",
	"web.rules.past.since":  "How far back",
	"web.rules.past.year":   "This year",
	"web.rules.past.12":     "The last 12 months",
	"web.rules.past.always": "All the way back",
	"web.rules.past.do":     "What to do",
	"web.rules.past.save":   "Change transactions",

	"web.rules.order.title":  "Change the order",
	"web.rules.order.handle": "Move {rule}",
	"web.rules.order.up":     "Move {rule} up",
	"web.rules.order.down":   "Move {rule} down",
	"web.rules.order.moved":  "{rule} is number {place} of {count}",

	"web.rules.did.add":        "Rule added",
	"web.rules.did.save":       "Rule saved",
	"web.rules.did.delete":     "Rule deleted",
	"web.rules.did.move":       "Order changed",
	"web.rules.did.past":       "Past transactions changed",
	"web.rules.did.later":      "Hidden for 30 days",
	"web.rules.did.nameAdd":    "Name added",
	"web.rules.did.name":       "Name saved",
	"web.rules.did.nameRemove": "Name removed",
}

var formCopy = map[string]string{
	"web.rules.form.add":          "Add rule",
	"web.rules.form.edit":         "Edit rule",
	"web.rules.form.save":         "Save rule",
	"web.rules.form.text":         "When a transaction says",
	"web.rules.form.textHelp":     "The beginning of a word is enough.",
	"web.rules.form.only":         "Only when",
	"web.rules.form.flow":         "Direction",
	"web.rules.form.either":       "Either way",
	"web.rules.form.from":         "Amount from",
	"web.rules.form.to":           "Amount up to",
	"web.rules.form.currency":     "Currency",
	"web.rules.form.account":      "Account",
	"web.rules.form.firstDay":     "First day",
	"web.rules.form.lastDay":      "Last day",
	"web.rules.form.exact":        "Only this exact name",
	"web.rules.form.kept":         "Also",
	"web.rules.form.category":     "File it into",
	"web.rules.form.categoryHelp": "Type a new name to add a category.",
	"web.rules.form.spending":     "Spending",
	"web.rules.form.income":       "Income",
	"web.rules.form.also":         "And also",
	"web.rules.form.tags":         "Tags",
	"web.rules.form.tagsHelp":     "Separate them with commas.",
	"web.rules.form.rename":       "Rename it to",
	"web.rules.form.member":       "For",
	"web.rules.form.nobody":       "Leave as it is",
	"web.rules.form.pays":         "Counts as a payment to",
	"web.rules.form.reviewed":     "Mark as reviewed",
	"web.rules.form.leaveOut":     "Leave out of budgets and reports",

	"web.rules.tried":        "The transactions",
	"web.rules.tried.moved":  "Category changes",
	"web.rules.tried.other":  "Only details change",
	"web.rules.tried.always": "All the way back, not only the last 12 months.",
	"web.rules.tried.recent": "In the last 12 months.",
	"web.rules.tried.fits":   "What it fits",
	"web.rules.tried.into":   "Into {category}",
	"web.rules.tried.moves":  "From {from} to {to}",

	"web.rules.sources.hand": "Filed without a rule",
	"web.rules.sources.open": "No rule and no category",
	"web.rules.sources.show": "Open the rule",

	"web.rules.answer.fill": "File them",

	"web.rules.try.none":    "Fits no transaction of the last 12 months.",
	"web.rules.try.nothing": "No past transaction changes.",
	"web.rules.try.wide":    "They are in {categories} categories now, so the rule may fit too much.",
	"web.rules.try.above":   "It goes above “{rule}”, which would have come first.",
}

var nameCopy = map[string]string{
	"web.rules.names.list":       "Shown the way you chose",
	"web.rules.names.add":        "Add a name",
	"web.rules.names.edit":       "Edit name",
	"web.rules.names.save":       "Save name",
	"web.rules.names.raw":        "On statements",
	"web.rules.names.from":       "On statements: {name}",
	"web.rules.names.show":       "Show as",
	"web.rules.names.old":        "Earlier names",
	"web.rules.names.until":      "Until {day}",
	"web.rules.names.remove":     "Remove",
	"web.rules.names.emptyTitle": "Give merchants names you know",
	"web.rules.names.emptyText":  "Statements often say things like “SQ *BLUE BOTTLE 47”. Choose what you want to read instead. The original stays on the transaction.",
	"web.rules.search.names":     "Search names",
}

var plurals = map[string]i18n.PluralForms{
	"web.rules.answer.some":     {One: "Your rules cover {covered} of the {count} transaction of the last 12 months.", Other: "Your rules cover {covered} of the {count} transactions of the last 12 months."},
	"web.rules.answer.open":     {One: "{open} has no category yet.", Other: "{open} have no category yet."},
	"web.rules.answer.fillable": {One: "Your rules can file {fillable} of them now.", Other: "Your rules can file {fillable} of them now."},
	"web.rules.sources.most":    {One: "“{rule}” covers the most: {count} transaction.", Other: "“{rule}” covers the most: {count} transactions."},
	"web.rules.sources.others":  {One: "{count} other rule", Other: "{count} other rules"},
	"web.rules.answer.none":     {One: "You have no rules yet. {ready} is ready, from how you file by hand.", Other: "You have no rules yet. {ready} are ready, from how you file by hand."},
	"web.rules.answer.names":    {One: "{names} name on statements is shown the way you chose.", Other: "{names} names on statements are shown the way you chose."},
	"web.rules.does.tags":       {One: "Adds the tag {tags}", Other: "Adds the tags {tags}"},
	"web.rules.times":           {One: "Once", Other: "{count} times"},
	"web.rules.one.used":        {One: "It applies to {times} transaction of the last 12 months.", Other: "It applies to {times} transactions of the last 12 months."},
	"web.rules.one.total":       {One: "{count} transaction, last on {day}", Other: "{count} transactions, last on {day}"},
	"web.rules.try.fits":        {One: "Fits {count} transaction of the last 12 months, such as {names}.", Other: "Fits {count} transactions of the last 12 months, such as {names}."},
	"web.rules.try.could":       {One: "{count} past transaction could be filled in too.", Other: "{count} past transactions could be filled in too."},
	"web.rules.try.fill":        {One: "Something is filled in on {count} past transaction.", Other: "Something is filled in on {count} past transactions."},
	"web.rules.try.change":      {One: "Changes {count} past transaction.", Other: "Changes {count} past transactions."},
	"web.rules.try.move":        {One: "Moves {count} past transaction to another category.", Other: "Moves {count} past transactions to another category."},
	"web.rules.try.replace":     {One: "{count} of them goes to another category.", Other: "{count} of them go to another category."},
	"web.rules.names.try":       {One: "Changes how {count} transaction is shown.", Other: "Changes how {count} transactions are shown."},
	"web.rules.names.count":     {One: "{count} transaction", Other: "{count} transactions"},
	"web.rules.matches":         {One: "Show {count} rule", Other: "Show {count} rules"},
}
