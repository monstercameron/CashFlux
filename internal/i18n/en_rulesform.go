// SPDX-License-Identifier: MIT

package i18n

// rulesFormKeys holds the words of the form for a rule, and of what a rule says about its limits.
var rulesFormKeys = Catalog{
	"rules.limitsLabel":      "Only when",
	"rules.limitsHint":       "All of these have to fit. Leave empty what does not matter.",
	"rules.exactLabel":       "The payee is exactly this text",
	"rules.eitherWay":        "In or out",
	"rules.fromLabel":        "Amount from",
	"rules.toLabel":          "Amount up to",
	"rules.currencyLabel":    "Currency of the amounts",
	"rules.accountLabel":     "Account",
	"rules.anyAccount":       "Any account",
	"rules.firstDayLabel":    "From day",
	"rules.lastDayLabel":     "Up to day",
	"rules.amountUnreadable": "Type the amounts as numbers, such as 12.50.",
	"rules.dayUnreadable":    "Choose the days from the calendar.",
	// %s = the path of an income category.
	"rules.incomePath": "Income: %s",
	// %s = the text of another rule.
	"rules.goesAbove": "It goes above “%s”, which would otherwise come first.",

	"rules.saved":             "Rule saved.",
	"rules.deleted":           "Rule deleted.",
	"rules.fillExisting":      "Fill in what is missing",
	"rules.fillExistingTitle": "Use the rules on saved transactions, without replacing a category you chose",
	"rules.unknownAccount":    "an account that is gone",
	"rules.unknownMember":     "a person who is gone",
	// %s = an account that is a debt.
	"rules.paysMeta": "pays %s",

	// One limit of a rule. They are joined with rls.cond.joiner.
	"rls.cond.says":       "it says “%s”",
	"rls.cond.in":         "money comes in",
	"rls.cond.out":        "money goes out",
	"rls.cond.dateFrom":   "it's dated %s or later",
	"rls.cond.dateUntil":  "it's dated %s or earlier",
	"rls.cond.unreadable": "a condition that cannot be read",
}

func init() {
	for key, text := range rulesFormKeys {
		english[key] = text
	}
}
