// SPDX-License-Identifier: MIT

package transactions

import "github.com/monstercameron/GoWebFrameWerks/i18n"

var recordCopy = i18n.Catalog{Messages: map[string]string{
	"web.transactions.is.out":         "You spent {amount} at {payee} {day}.",
	"web.transactions.is.in":          "{amount} came in from {payee} {day}.",
	"web.transactions.is.moved":       "You moved {amount} from {account} to {other} {day}.",
	"web.transactions.is.unmatched":   "{amount} moved {day}, and only {account} knows about it.",
	"web.transactions.is.correction":  "The balance of {account} was corrected by {amount} {day}.",
	"web.transactions.is.back.out":    "{back} of it came back.",
	"web.transactions.is.back.in":     "{back} of it is money back for a purchase.",
	"web.transactions.is.left":        "It is left out of your reports.",
	"web.transactions.is.waiting":     "It needs a category.",
	"web.transactions.is.waiting.do":  "Choose category",
	"web.transactions.is.part":        "A part of it needs a category.",
	"web.transactions.is.part.do":     "Choose category",
	"web.transactions.is.short":       "Its parts are {amount} short. Until they add up, the payment counts whole and its parts are set aside.",
	"web.transactions.is.over":        "Its parts are {amount} more than the payment. Until they add up, the payment counts whole and its parts are set aside.",
	"web.transactions.is.unpaired":    "The other side of this transfer is missing.",
	"web.transactions.is.unpaired.do": "Find it",
	"web.transactions.is.twice":       "It was probably entered twice.",
	"web.transactions.is.twice.do":    "Compare",

	"web.transactions.sec.details":  "Details",
	"web.transactions.sec.parts":    "Parts",
	"web.transactions.sec.other":    "The other side",
	"web.transactions.sec.belongs":  "Belongs to",
	"web.transactions.sec.receipts": "Receipts",
	"web.transactions.sec.shop":     "This shop",

	"web.transactions.d.rule":        "Category",
	"web.transactions.d.rule.show":   "A rule chose it",
	"web.transactions.d.itself":      "Chosen by",
	"web.transactions.d.itself.show": "CashFlux, and nobody has checked it yet",
	"web.transactions.d.bank":        "What the bank wrote",
	"web.transactions.d.text":        "Description",
	"web.transactions.d.file":        "From {file}",
	"web.transactions.d.agreed":      "Added by the assistant after {name} agreed",
	"web.transactions.d.statement":   "Statement",
	"web.transactions.d.matched":     "Matched with the {day} statement",

	"web.transactions.belongs.bill":    "Pays this bill",
	"web.transactions.belongs.refund":  "Money back",
	"web.transactions.belongs.debt":    "Payment on this debt",
	"web.transactions.belongs.order":   "Order",
	"web.transactions.belongs.goal":    "Goal",
	"web.transactions.belongs.event":   "Event",
	"web.transactions.belongs.holding": "Investment",
	"web.transactions.belongs.due":     "Due {day}",

	"web.transactions.receipt.add": "Add receipt",
	"web.transactions.receipt.off": "Take off",
	"web.transactions.shop.usual":  "You usually pay {low} to {high} here.",
	"web.transactions.shop.about":  "You usually pay {amount} here.",
	"web.transactions.shop.all":    "Show them",
}, Plurals: map[string]i18n.PluralForms{
	"web.transactions.shop.sum": {
		One:   "{count} payment, {amount} in the last 12 months.",
		Other: "{count} payments, {amount} in the last 12 months.",
	},
}}

var reviewCopy = i18n.Catalog{Messages: map[string]string{
	"web.transactions.review.label":    "Transactions that need a look",
	"web.transactions.review.start":    "One at a time",
	"web.transactions.review.rule":     "{category}, because of a rule",
	"web.transactions.review.known":    "{category}, because CashFlux knows this shop",
	"web.transactions.review.smart":    "{category}, suggested by Smart+",
	"web.transactions.review.sure":     "Suggestions we are sure of",
	"web.transactions.review.unsure":   "Suggestions to check",
	"web.transactions.review.open":     "No suggestion",
	"web.transactions.review.transfer": "Might be between your own accounts",
	"web.transactions.review.broken":   "Something does not fit",
	"web.transactions.review.to":       "Looks like a payment to {account}",
	"web.transactions.review.pay":      "It is a payment",
	"web.transactions.review.sum":      "The parts do not add up",
}, Plurals: map[string]i18n.PluralForms{
	"web.transactions.review.title": {One: "{count} transaction needs a look.", Other: "{count} transactions need a look."},
	"web.transactions.review.all.title": {
		One:   "{count} transaction of any date needs a look.",
		Other: "{count} transactions of any date need a look.",
	},
	"web.transactions.review.ready": {One: "{count} of them has a suggestion.", Other: "{count} of them have a suggestion."},
	"web.transactions.review.all":   {One: "Use {count}", Other: "Use all {count}"},
	"web.transactions.review.count": {One: "{count} payment", Other: "{count} payments"},
	"web.transactions.review.before": {
		One:   "{category}, because you filed it there {count} time",
		Other: "{category}, because you filed it there {count} times",
	},
}}
