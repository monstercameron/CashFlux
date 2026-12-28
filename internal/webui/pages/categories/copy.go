// SPDX-License-Identifier: MIT

package categories

import (
	"maps"

	"github.com/monstercameron/GoWebFrameWerks/i18n"
)

// Copy is the wording of the page.
var Copy = merged(pageCopy, answerCopy, listCopy, recordCopy, formCopy, taxCopy, iconsCopy)

func merged(parts ...i18n.Catalog) i18n.Catalog {
	out := i18n.Catalog{Messages: map[string]string{}, Plurals: map[string]i18n.PluralForms{}}
	for _, part := range parts {
		maps.Copy(out.Messages, part.Messages)
		maps.Copy(out.Plurals, part.Plurals)
	}
	return out
}

var pageCopy = i18n.Catalog{Messages: map[string]string{
	"web.categories.title":          "Categories",
	"web.categories.add":            "Add category",
	"web.categories.more.merge":     "Merge categories",
	"web.categories.more.unused":    "Delete unused categories",
	"web.categories.spending":       "Spending",
	"web.categories.income":         "Income",
	"web.categories.since":          "Last 12 months",
	"web.categories.search":         "Search categories",
	"web.categories.by.amount":      "Largest first",
	"web.categories.by.name":        "By name",
	"web.categories.none.title":     "Nothing matches",
	"web.categories.none.clear":     "Clear search",
	"web.categories.empty.title":    "Name what your money is for",
	"web.categories.empty.text":     "Categories such as Groceries or Rent show where your money goes, and budgets and rules use them.",
	"web.categories.empty.set":      "Start with a ready set",
	"web.categories.sep":            ", ",
	"web.categories.parts.two":      "{first} and {second}",
	"web.categories.parts.in":       "{name} in {parent}",
	"web.categories.missing.named":  "{place} ({name})",
	"web.categories.missing.review": "Still pointing to deleted categories (left unchanged): {places}.",
	"web.categories.missing.button": "Remove unused references",
	"web.categories.missing.done":   "Removed unused references to deleted categories.",
}}

var answerCopy = i18n.Catalog{Messages: map[string]string{
	"web.categories.answer.every":   "Every transaction of the last 12 months has a category.",
	"web.categories.answer.days":    "This is about the last 12 months.",
	"web.categories.answer.rate":    "Amounts in {currencies} are left out, because they have no exchange rate.",
	"web.categories.answer.sort":    "Sort them",
	"web.categories.answer.reports": "See spending by category",
	"web.categories.answer.addRate": "Add rate",
	"web.categories.twin.top":       "“{name}” is there twice.",
	"web.categories.twin.in":        "“{name}” is there twice in {parent}.",
	"web.categories.twin.merge":     "Merge them",
	"web.categories.twin.look":      "Look at one",
	"web.categories.twin.action":    "{action}: {name}",

	"web.categories.uneven.out":              "A receipt of {amount} from {payee} counts whole under “{category}”: its parts are {gap} short.",
	"web.categories.uneven.out.over":         "A receipt of {amount} from {payee} counts whole under “{category}”: its parts are {gap} more than that.",
	"web.categories.uneven.out.unnamed":      "A receipt of {amount} counts whole under “{category}”: its parts are {gap} short.",
	"web.categories.uneven.out.unnamed.over": "A receipt of {amount} counts whole under “{category}”: its parts are {gap} more than that.",
	"web.categories.uneven.in":               "Income of {amount} from {payee} counts whole under “{category}”: its parts are {gap} short.",
	"web.categories.uneven.in.over":          "Income of {amount} from {payee} counts whole under “{category}”: its parts are {gap} more than that.",
	"web.categories.uneven.in.unnamed":       "Income of {amount} counts whole under “{category}”: its parts are {gap} short.",
	"web.categories.uneven.in.unnamed.over":  "Income of {amount} counts whole under “{category}”: its parts are {gap} more than that.",
	"web.categories.uneven.several":          "{count} transactions each count whole in one category: their parts do not add up.",
	"web.categories.uneven.several.total":    "{count} transactions each count whole in one category, {amount} together: their parts do not add up.",
	"web.categories.uneven.open":             "Open it",
	"web.categories.uneven.review":           "Review them",
}, Plurals: map[string]i18n.PluralForms{
	"web.categories.answer.some": {
		One:   "{count} transaction has no category yet.",
		Other: "{count} transactions have no category yet.",
	},
	"web.categories.answer.waiting": {
		One:   "Your category is ready for the first transactions.",
		Other: "Your {count} categories are ready for the first transactions.",
	},
	"web.categories.missing.clean": {
		One:   "{count} unused reference points to a deleted category.",
		Other: "{count} unused references point to deleted categories.",
	},
}}

var listCopy = i18n.Catalog{Messages: map[string]string{
	"web.categories.row.own":                "{amount} in {name} itself",
	"web.categories.row.share.spending":     "{percent}% of spending",
	"web.categories.row.share.income":       "{percent}% of income",
	"web.categories.row.without":            "Without {currencies}",
	"web.categories.row.twin":               "Another one has the same name",
	"web.categories.row.twinIn":             "“{name}” is in it more than once",
	"web.categories.row.fold":               "Show what is in {name}",
	"web.categories.row.tax":                "Tax-deductible",
	"web.categories.row.back":               "{amount} came back",
	"web.categories.row.last":               "Last used {month}",
	"web.categories.row.noRate":             "No exchange rate for {currencies}",
	"web.categories.row.never":              "Nothing in it",
	"web.categories.row.none":               "Without a category",
	"web.categories.row.elsewhere.spending": "Spent from income categories",
	"web.categories.row.elsewhere.income":   "Received in spending categories",
	"web.categories.do.edit":                "Edit",
	"web.categories.do.merge":               "Merge into another",
	"web.categories.do.addIn":               "Add a category in it",
	"web.categories.do.rule":                "Add a rule",
	"web.categories.do.budget":              "Give it a budget",
	"web.categories.do.delete":              "Delete",
	"web.categories.do.transactions":        "Transactions",
	"web.categories.did.add":                "Category added",
	"web.categories.did.save":               "Changes saved",
	"web.categories.did.merge":              "Merged into {into}",
	"web.categories.did.delete":             "Category deleted",
	"web.categories.did.deleteUp":           "Category deleted. {names} moved up.",
	"web.categories.did.unused":             "Unused categories deleted",
}}

var recordCopy = i18n.Catalog{Messages: map[string]string{
	"web.categories.one":            "Category",
	"web.categories.one.in":         "In it",
	"web.categories.one.used":       "Used by",
	"web.categories.one.back":       "{amount} more came back to {name} than was spent in the last 12 months.",
	"web.categories.one.gave":       "{amount} more was given back from {name} than came in during the last 12 months.",
	"web.categories.one.last":       "Nothing was filed in {name} in the last 12 months. The last time was in {month}.",
	"web.categories.one.never":      "Nothing is filed in {name} yet.",
	"web.categories.one.own":        "{amount} is in {name} itself.",
	"web.categories.one.taxes":      "Taxes",
	"web.categories.use.budget":     "Budget",
	"web.categories.use.goal":       "Goal",
	"web.categories.use.bill":       "Bill or repeating payment",
	"web.categories.use.favorite":   "Favorite transaction",
	"web.categories.use.workflow":   "Workflow",
	"web.categories.use.filter":     "Saved filter",
	"web.categories.use.tile":       "Tile",
	"web.categories.use.income":     "Income for your budgets",
	"web.categories.use.taxes":      "Income in the tax estimate",
	"web.categories.use.essentials": "Essential in a usual month",
	"web.categories.use.ignored":    "Left out when looking for subscriptions",
}, Plurals: map[string]i18n.PluralForms{
	"web.categories.one.spent": {
		One:   "{amount} went to {name} in the last 12 months, in {count} transaction.",
		Other: "{amount} went to {name} in the last 12 months, in {count} transactions.",
	},
	"web.categories.one.earned": {
		One:   "{amount} came from {name} in the last 12 months, in {count} transaction.",
		Other: "{amount} came from {name} in the last 12 months, in {count} transactions.",
	},
	"web.categories.use.rules": {
		One:   "{count} rule",
		Other: "{count} rules",
	},
	"web.categories.use.transactions": {
		One:   "{count} transaction",
		Other: "{count} transactions",
	},
}}

var formCopy = i18n.Catalog{Messages: map[string]string{
	"web.categories.form.add":       "Add category",
	"web.categories.edit.title":     "Edit {name}",
	"web.categories.form.save":      "Save changes",
	"web.categories.form.name":      "Name",
	"web.categories.form.need":      "Need or want",
	"web.categories.form.needAuto":  "Automatic",
	"web.categories.form.needHelp":  "Needs get half your income in a 50/30/20 plan. Leave on automatic to count bills and fixed costs as needs.",
	"web.categories.form.needNo":    "Want",
	"web.categories.form.needYes":   "Need",
	"web.categories.form.kind":      "Kind",
	"web.categories.form.part":      "Part of",
	"web.categories.form.partHelp":  "Leave empty to keep it on its own.",
	"web.categories.merge.title":    "Merge {name}",
	"web.categories.merge.text":     "Everything in {name} moves to the category you choose, and {name} is deleted.",
	"web.categories.merge.textAny":  "Everything in the first moves to the second, and the first is deleted.",
	"web.categories.merge.from":     "Merge",
	"web.categories.merge.taken":    "You already have {name}.",
	"web.categories.merge.instead":  "Merge into {name}",
	"web.categories.merge.into":     "Move everything to",
	"web.categories.merge.intoHelp": "Type a new name to add a category.",
	"web.categories.merge.save":     "Merge",
	"web.categories.merge.double":   "These budgets then count the same spending: {budgets}. Keep only one of them.",
	"web.categories.merge.tax":      "This also changes your tax-deductible spending this year. By how much is not known without an exchange rate for {currencies}.",
	"web.categories.merge.taxLess":  "Your tax-deductible spending this year goes down by {amount}.",
	"web.categories.merge.taxMore":  "Your tax-deductible spending this year goes up by {amount}.",
	"web.categories.unused.text":    "No transaction, budget, rule or anything else uses these.",
	"web.categories.unused.list":    "Categories",
	"web.categories.unused.save":    "Delete",
}, Plurals: map[string]i18n.PluralForms{
	"web.categories.merge.moves": {One: "{count} transaction moves.", Other: "{count} transactions move."},
}}

// taxCopy names the lines of Schedule C close to the wording of the form.
var taxCopy = i18n.Catalog{Messages: map[string]string{
	"web.categories.tax.is":          "Tax-deductible",
	"web.categories.tax.yes":         "Yes",
	"web.categories.tax.no":          "No",
	"web.categories.tax.line":        "Line on Schedule C",
	"web.categories.tax.lineHelp":    "For the US tax return of a business.",
	"web.categories.tax.noLine":      "Not chosen yet",
	"web.categories.tax.sum":         "This year so far",
	"web.categories.line.8":          "{line}: Advertising",
	"web.categories.line.9":          "{line}: Car and truck expenses",
	"web.categories.line.10":         "{line}: Commissions and fees",
	"web.categories.line.11":         "{line}: Contract labor",
	"web.categories.line.14":         "{line}: Employee benefit programs",
	"web.categories.line.15":         "{line}: Insurance (other than health)",
	"web.categories.line.16a":        "{line}: Interest on a mortgage",
	"web.categories.line.16-vehicle": "{line}: Interest on a vehicle loan",
	"web.categories.line.16b":        "{line}: Other interest",
	"web.categories.line.17":         "{line}: Legal and professional services",
	"web.categories.line.18":         "{line}: Office expense",
	"web.categories.line.19":         "{line}: Pension and profit-sharing plans",
	"web.categories.line.20a":        "{line}: Rent for vehicles, machinery and equipment",
	"web.categories.line.20b":        "{line}: Rent for other business property",
	"web.categories.line.21":         "{line}: Repairs and maintenance",
	"web.categories.line.22":         "{line}: Supplies",
	"web.categories.line.23":         "{line}: Taxes and licenses",
	"web.categories.line.24a":        "{line}: Travel",
	"web.categories.line.24b":        "{line}: Deductible meals",
	"web.categories.line.25":         "{line}: Utilities",
	"web.categories.line.26":         "{line}: Wages",
	"web.categories.line.27a":        "{line}: Other expenses",
	"web.categories.line.30":         "{line}: Business use of your home",
}}
