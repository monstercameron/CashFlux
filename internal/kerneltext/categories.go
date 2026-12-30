// SPDX-License-Identifier: MIT

package kerneltext

// categories is what internal/kernel/categories says.
var categories = texts{
	"categories.problem.name":        "Enter a name.",
	"categories.problem.nameTooLong": "Keep the name to %d characters or fewer.",
	// %s = the name of a category, in kindBudget that of a budget, in kindUsed that of a bill or a goal.
	"categories.problem.nameTaken":    "There is already a category called %s in the same place. Enter another name.",
	"categories.problem.kindBudget":   "The budget %s counts this category, so its kind cannot change. Take it out of the budget first.",
	"categories.problem.kindUsed":     "“%s” spends from this category, so it cannot become an income category. Choose another category there first.",
	"categories.problem.kindIncome":   "Your budgets or your tax estimate count this category as income, so it cannot become a spending category. Take it out there first.",
	"categories.problem.kindExpenses": "This category has spending in it, so it cannot become an income category. Move the spending to another category first.",
	"categories.problem.used":         "%s is in use now. Choose the category that takes over.",
	"categories.problem.intoName":     "There is already a category called %s. Choose it from the list, or enter another name.",
	"categories.problem.intoSeveral":  "There are several categories called %s. Choose one from the list.",
	"categories.problem.kind":         "A category and what it is part of have to be of the same kind. Choose another one.",
	"categories.problem.part":         "A category cannot be part of itself or of one that is in it. Choose another one.",
	// What a change would leave behind, also an Undo of an older one.
	"categories.rule.circle":      "“%s” and “%s” would be part of each other.",
	"categories.rule.kind":        "“%s” and “%s”, which it is part of, would not both be for spending or both for income.",
	"categories.rule.name":        "There would be two categories called “%s” in the same place.",
	"categories.rule.spends":      "“%s” spends from “%s”, which would be a category for income.",
	"categories.rule.spent":       "“%s” would be a category for income, and there is spending in it.",
	"categories.rule.incomes":     "“%s” would be a category for spending, and your budgets or your tax estimate count it as income.",
	"categories.problem.taxLine":  "This line is not on Schedule C. Choose another.",
	"categories.problem.into":     "Choose two different categories of the same kind.",
	"categories.problem.icon":     "Choose a glyph from the list.",
	"categories.problem.agreed":   "Ask for the offer again before sending.",
	"categories.problem.offline":  "There is no connection. No glyphs were changed. Try again when you are online.",
	"categories.problem.key":      "The AI service did not accept your key. Check it in Settings.",
	"categories.problem.credit":   "The account at the AI service has no credit left. Add credit there, then try again.",
	"categories.problem.busy":     "The AI service is busy. Try again in a moment.",
	"categories.problem.settings": "Check the AI settings before asking again.",
	"categories.problem.limit":    "This month's limit for the AI service is reached. You can raise it in Settings.",
	"categories.problem.cost":     "This can cost more than is left of this month's limit. You can raise the limit in Settings.",
	"categories.problem.price":    "There is a monthly limit, and what this model costs is not known. Choose another model or remove the limit.",
	"categories.problem.answer":   "The AI service returned an answer that cannot be used. Try again.",
	"categories.problem.service":  "The AI service gave no answer. Try again.",
}
