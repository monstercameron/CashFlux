// SPDX-License-Identifier: MIT

package transactions

import (
	"maps"

	"github.com/monstercameron/GoWebFrameWerks/i18n"
)

// Copy is the wording of the page.
var Copy = merged(pageCopy, answerCopy, filterCopy, rowCopy, doneCopy, formCopy, filingCopy, recordCopy, reviewCopy, emptyCopy)

func merged(parts ...i18n.Catalog) i18n.Catalog {
	out := i18n.Catalog{Messages: map[string]string{}, Plurals: map[string]i18n.PluralForms{}}
	for _, part := range parts {
		maps.Copy(out.Messages, part.Messages)
		maps.Copy(out.Plurals, part.Plurals)
	}
	return out
}

var pageCopy = i18n.Catalog{Messages: map[string]string{
	"web.transactions.title":         "Transactions",
	"web.transactions.one":           "Transaction",
	"web.transactions.add":           "Add transaction",
	"web.transactions.line":          "Add several in a row",
	"web.transactions.lately":        "What changed lately",
	"web.transactions.move":          "Move money",
	"web.transactions.import":        "Import",
	"web.transactions.templates":     "Templates",
	"web.transactions.duplicates":    "Duplicates",
	"web.transactions.download":      "Download",
	"web.transactions.rules":         "Rules",
	"web.transactions.bills":         "Bills & recurring",
	"web.transactions.everywhere":    "Search all dates ({count})",
	"web.transactions.about.account": "About this account",
	"web.transactions.about.budget":  "About this budget",
	"web.transactions.about.event":   "About this event",
	"web.transactions.on":            "on {day}",
	"web.transactions.yes":           "Yes",
	"web.transactions.no":            "No",
	"web.transactions.unnamed":       "No name",

	"web.transactions.alert.limit":        "“{view}” is at {spent}, over the {limit} you set for it.",
	"web.transactions.alert.limit.do":     "Show them",
	"web.transactions.alert.limit.remove": "Remove the limit",
	"web.transactions.alert.waiting.do":   "Review",
	"web.transactions.alert.twice.do":     "Compare",
	"web.transactions.alert.rate.do":      "Add rate",
}, Plurals: map[string]i18n.PluralForms{
	"web.transactions.strip.count": {One: "{count} transaction", Other: "{count} transactions"},
	"web.transactions.more":        {One: "Show {count} more", Other: "Show {count} more"},
	"web.transactions.alert.waiting": {
		One:   "{count} transaction needs a look.",
		Other: "{count} transactions need a look.",
	},
	"web.transactions.alert.waiting.sure":     {One: "{count} transaction can be filed now.", Other: "{count} transactions can be filed now."},
	"web.transactions.alert.waiting.unsure":   {One: "{count} transaction has a suggestion to check.", Other: "{count} transactions have a suggestion to check."},
	"web.transactions.alert.waiting.open":     {One: "{count} transaction of any date has no category.", Other: "{count} transactions of any date have no category."},
	"web.transactions.alert.waiting.transfer": {One: "{count} transaction may be a transfer.", Other: "{count} transactions may be transfers."},
	"web.transactions.alert.waiting.broken":   {One: "{count} transaction does not add up.", Other: "{count} transactions do not add up."},
	"web.transactions.alert.twice": {
		One:   "{count} transaction was probably entered more than once.",
		Other: "{count} transactions were probably entered more than once.",
	},
	"web.transactions.alert.rate": {
		One:   "There is no exchange rate for {currencies}, so {count} transaction is not counted.",
		Other: "There is no exchange rate for {currencies}, so {count} transactions are not counted.",
	},
}}

var filterCopy = i18n.Catalog{Messages: map[string]string{
	"web.transactions.home.show":     "Show on Home",
	"web.transactions.home.off":      "Take off Home",
	"web.transactions.search":        "Search transactions",
	"web.transactions.any":           "Any",
	"web.transactions.time":          "Time",
	"web.transactions.time.month":    "This month",
	"web.transactions.time.several":  "Last {count} months",
	"web.transactions.time.all":      "All dates",
	"web.transactions.days":          "{from} to {to}",
	"web.transactions.days.since":    "Since {from}",
	"web.transactions.days.until":    "Until {to}",
	"web.transactions.account":       "Account",
	"web.transactions.category":      "Category",
	"web.transactions.category.none": "No category",
	"web.transactions.member":        "For",
	"web.transactions.member.none":   "Everyone",
	"web.transactions.budget":        "Budget",
	"web.transactions.event":         "Event",
	"web.transactions.tag":           "Tag",
	"web.transactions.amount":        "Amount",
	"web.transactions.shop":          "Paid to or from",
	"web.transactions.bank":          "Bank",
	"web.transactions.kind":          "Kind of account",
	"web.transactions.document":      "Import",
	"web.transactions.document.one":  "One import",

	"web.transactions.flow":             "Kind",
	"web.transactions.flow.in":          "Money in",
	"web.transactions.flow.out":         "Money out",
	"web.transactions.flow.moved":       "Transfers",
	"web.transactions.flow.correction":  "Balance corrections",
	"web.transactions.state":            "Show only",
	"web.transactions.state.open":       "Not cleared",
	"web.transactions.state.cleared":    "Cleared",
	"web.transactions.state.left-out":   "Left out of reports",
	"web.transactions.state.receipt":    "With a receipt",
	"web.transactions.state.uneven":     "Parts that do not add up",
	"web.transactions.state.unpaired":   "Other side missing",
	"web.transactions.source":           "How it got here",
	"web.transactions.source.manual":    "Added by hand",
	"web.transactions.source.imported":  "From a file",
	"web.transactions.source.scanned":   "From a picture",
	"web.transactions.source.recurring": "Booked by a bill",
	"web.transactions.source.assistant": "Added by the assistant",

	"web.transactions.by.day":        "By day",
	"web.transactions.by.category":   "By category",
	"web.transactions.by.shop":       "By shop",
	"web.transactions.by.account":    "By account",
	"web.transactions.by.amount":     "Largest first",
	"web.transactions.view.calendar": "Calendar",
	"web.transactions.group.later":   "Later",
	"web.transactions.group.all":     "Show all {count}",
}, Plurals: map[string]i18n.PluralForms{
	"web.transactions.matches": {One: "Show {count} transaction", Other: "Show {count} transactions"},
}}

var rowCopy = i18n.Catalog{Messages: map[string]string{
	"web.transactions.to":             "To {account}",
	"web.transactions.from":           "From {account}",
	"web.transactions.between":        "{from} to {to}",
	"web.transactions.moved":          "Moved {amount}",
	"web.transactions.transfer":       "Transfer",
	"web.transactions.correction":     "Balance correction",
	"web.transactions.for":            "For {name}",
	"web.transactions.after":          "{balance} after it",
	"web.transactions.note.later":     "Not counted yet",
	"web.transactions.note.later.day": "{day}, not counted yet",
	"web.transactions.note.part":      "Part of {amount}",
	"web.transactions.note.short":     "Its parts are {amount} short",
	"web.transactions.note.over":      "Its parts are {amount} more than the payment",
	"web.transactions.note.part.bare": "A part of it needs a category",
	"web.transactions.note.back":      "{amount} of it came back",
	"web.transactions.note.back.in":   "Money back for a purchase",
	"web.transactions.note.twice":     "Possibly entered twice",
	"web.transactions.note.unpaired":  "The other side is missing",
	"web.transactions.note.high":      "{count} times what you usually pay here",
	"web.transactions.note.left":      "Left out of reports",
	"web.transactions.note.found":     "Found in the note: “{text}”",

	"web.transactions.do.use":      "Use {category}",
	"web.transactions.do.other":    "Other category",
	"web.transactions.do.choose":   "Choose category",
	"web.transactions.do.category": "Change category",
	"web.transactions.do.edit":     "Edit",
	"web.transactions.do.rest":     "File the rest",
	"web.transactions.do.parts":    "Correct the parts",
	"web.transactions.do.split":    "Split",
	"web.transactions.do.right":    "Looks right",
	"web.transactions.do.unfile":   "Take the category off",
	"web.transactions.do.delete":   "Delete",
	"web.transactions.do.transfer": "Make it a transfer",
	"web.transactions.do.payment":  "This was not a transfer",
	"web.transactions.do.link":     "Link to something",
	"web.transactions.do.unlink":   "Unlink",
	"web.transactions.do.leave":    "Leave out of reports",
	"web.transactions.do.rule":     "Always file it like this",
	"web.transactions.do.rename":   "Rename everywhere",
	"web.transactions.do.todo":     "Add a to-do",
	"web.transactions.do.template": "Save as template",
	"web.transactions.do.history":  "History",
	"web.transactions.bulk.change": "Change",
	"web.transactions.bulk.right":  "Mark as looked at",
	"web.transactions.bulk.group":  "Count as one purchase",
}, Plurals: map[string]i18n.PluralForms{
	"web.transactions.parts": {One: "{count} category", Other: "{count} categories"},
}}

var emptyCopy = i18n.Catalog{Messages: map[string]string{
	"web.transactions.account.title":     "Add an account first",
	"web.transactions.account.text":      "Every transaction belongs to an account, such as your checking account, a card or the cash in your wallet.",
	"web.transactions.account.do":        "Add an account",
	"web.transactions.empty.look":        "No transactions yet",
	"web.transactions.empty.title":       "Add what you paid last",
	"web.transactions.empty.text":        "One is enough to start. You can also bring in a file from your bank.",
	"web.transactions.empty.import":      "Import from your bank",
	"web.transactions.none.search":       "Nothing found for “{text}”",
	"web.transactions.none.search.month": "Nothing found for “{text}” in {month}",
	"web.transactions.none.both":         "Nothing found for “{text}” with these filters",
	"web.transactions.none.both.month":   "Nothing found for “{text}” in {month} with these filters",
	"web.transactions.none.filter":       "No transaction fits these filters",
	"web.transactions.none.filter.month": "No transaction in {month} fits these filters",
	"web.transactions.none.clear":        "Clear search",
	"web.transactions.none.month":        "Nothing in {month}",
	"web.transactions.none.range":        "Nothing in this time",
	"web.transactions.none.all":          "Show all dates",
	"web.transactions.ahead.title":       "Nothing is booked in {month} yet",
	"web.transactions.ahead.do":          "See bills still to come",
	"web.transactions.done.title":        "Everything is filed",
	"web.transactions.done.do":           "Show all transactions",
	"web.transactions.strip":             "What you spent on each day",
	"web.transactions.strip.day":         "Show only this day",
	"web.transactions.strip.all":         "Show the whole month",
	"web.transactions.strip.in":          "{amount} came in",
	"web.transactions.strip.noRate":      "No exchange rate for {currencies}",
	"web.transactions.strip.without":     "without {currencies}",
	"web.transactions.cal.label":         "Transactions by day",
	"web.transactions.cal.pick":          "Choose a day to see what is on it",
	"web.transactions.cal.quiet":         "Nothing",
	"web.transactions.cal.none":          "Nothing on this day",
	"web.transactions.cal.day":           "{day}",
	"web.transactions.cal.week":          "This week {amount}",
}, Plurals: map[string]i18n.PluralForms{
	"web.transactions.cal.sum": {One: "{count} transaction, {amount}", Other: "{count} transactions, {amount} in all"},
}}
