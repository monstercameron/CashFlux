// SPDX-License-Identifier: MIT

package i18n

// categoriesKernelKeys holds the wording for the codes internal/kernel/categories reports.
var categoriesKernelKeys = Catalog{
	"categories.problem.name":        "Enter a name.",
	"categories.problem.nameTooLong": "Keep the name to %d characters or fewer.",
	// %s = the name of a category, in kindBudget that of a budget, in kindUsed that of a bill or a goal.
	"categories.problem.nameTaken":    "There is already a category called %s in the same place.",
	"categories.problem.kindBudget":   "The budget %s counts this category, so its kind cannot change.",
	"categories.problem.kindUsed":     "“%s” spends from this category, so it cannot become an income category.",
	"categories.problem.kindIncome":   "Your budgets or your tax estimate count this category as income, so it cannot become a spending category.",
	"categories.problem.kindExpenses": "This category has spending in it, so it cannot become an income category.",
	"categories.problem.used":         "%s is in use now. Choose the category that takes over.",
	"categories.problem.intoName":     "There is already a category called %s.",
	"categories.problem.intoSeveral":  "There are several categories called %s. Choose one from the list.",
	"categories.problem.kind":         "A category and what it is part of have to be of the same kind.",
	"categories.problem.part":         "A category cannot be part of itself or of one that is in it.",
	// What a change would leave behind, also an Undo of an older one.
	"categories.rule.circle":           "“%s” and “%s” would be part of each other.",
	"categories.rule.kind":             "“%s” and “%s”, which it is part of, would not both be for spending or both for income.",
	"categories.rule.name":             "There would be two categories called “%s” in the same place.",
	"categories.rule.spends":           "“%s” spends from “%s”, which would be a category for income.",
	"categories.rule.spent":            "“%s” would be a category for income, and there is spending in it.",
	"categories.rule.incomes":          "“%s” would be a category for spending, and your budgets or your tax estimate count it as income.",
	"categories.problem.taxLine":       "This line is not on Schedule C. Choose another.",
	"categories.problem.into":          "Choose two different categories of the same kind.",
	"categories.problem.icon":          "Choose a glyph from the list.",
	"categories.problem.agreed":        "Ask for the offer again before sending.",
	"categories.problem.offline":       "There is no connection. No glyphs were changed.",
	"categories.problem.key":           "The AI service did not accept your key.",
	"categories.problem.credit":        "The account at the AI service has no credit left.",
	"categories.problem.busy":          "The AI service is busy. Try again in a moment.",
	"categories.problem.settings":      "Check the AI settings before asking again.",
	"categories.problem.limit":         "This month's limit for the AI service is reached.",
	"categories.problem.cost":          "This can cost more than is left of this month's limit.",
	"categories.problem.price":         "There is a monthly limit, and what this model costs is not known.",
	"categories.problem.answer":        "The AI service returned an answer that cannot be used.",
	"categories.problem.service":       "The AI service gave no answer. Try again.",
	"categories.missingRepairOne":      "%d unused reference points to a deleted category.",
	"categories.missingRepairMany":     "%d unused references point to deleted categories.",
	"categories.missingRepairBtn":      "Remove unused references",
	"categories.missingRepairedOne":    "Removed %d unused reference to a deleted category.",
	"categories.missingRepairedMany":   "Removed %d unused references to deleted categories.",
	"categories.missingReview":         "Still pointing to deleted categories (left unchanged): %s.",
	"categories.missingUse.budget":     "Budget",
	"categories.missingUse.goal":       "Goal",
	"categories.missingUse.bill":       "Bill",
	"categories.missingUse.rules":      "Rules",
	"categories.missingUse.favorite":   "Favorite",
	"categories.missingUse.workflow":   "Workflow",
	"categories.missingUse.filter":     "Saved filter",
	"categories.missingUse.tile":       "Tile",
	"categories.missingUse.income":     "Income for your budgets",
	"categories.missingUse.taxes":      "Income for tax estimate",
	"categories.missingUse.essentials": "Essential categories",
	"categories.missingUse.ignored":    "Ignored subscriptions",
	"budgets.incomeCategoriesGone":     "Your budget income names deleted categories. Choose them again in Budget income.",
}

func init() {
	for key, text := range categoriesKernelKeys {
		english[key] = text
	}
}
