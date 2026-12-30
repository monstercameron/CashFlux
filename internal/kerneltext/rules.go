// SPDX-License-Identifier: MIT

package kerneltext

// rules is what internal/kernel/rules says.
var rules = texts{
	"rules.problem.limits":    "Say what a transaction has to say, or add a limit.",
	"rules.problem.duplicate": "You already have this exact rule. Change something in it, or keep the one you have.",
	"rules.problem.does":      "Choose at least one thing the rule should do.",
	"rules.problem.amount":    "Type an amount without a minus sign.",
	"rules.problem.tooLarge":  "That amount is too large. Enter a smaller amount.",
	"rules.problem.currency":  "Use one currency for both amounts.",
	// %s = amount.
	"rules.problem.order": "Enter %s or more.",
	// %s = day.
	"rules.problem.lastDay":  "The last day can't be before %s.",
	"rules.problem.kept":     "This rule still has a limit that can't be read. Take it out first.",
	"rules.problem.category": "This category is gone. Choose another.",
	"rules.problem.account":  "This account is gone. Choose another.",
	"rules.problem.member":   "This person left the household. Choose someone else.",
	"rules.problem.pays":     "This account is gone. Choose another.",
	"rules.problem.raw":      "Type the name as it stands on the statement.",
	"rules.problem.shown":    "Type the name you want to read.",
	// %s = name as it stands on the statement.
	"rules.problem.nameTaken": "“%s” has a name already. Change that one.",
	"rules.rule.name":         "“%s” on statements would have two names: “%s” and “%s”.",

	// Rules screen (auto-categorization)
	"rules.add":    "Add rule",
	"rules.accept": "Add",
}
