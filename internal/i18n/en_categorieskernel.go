// SPDX-License-Identifier: MIT

package i18n

// categoriesKernelKeys holds the wording for the codes internal/kernel/categories reports.
var categoriesKernelKeys = Catalog{
	"categories.problem.name": "Enter a name.",
	// %s = the name of a category, or in kindBudget that of a budget.
	"categories.problem.nameTaken":   "There is already a category called %s in the same place.",
	"categories.problem.kindBudget":  "The budget %s counts this category, so its kind cannot change.",
	"categories.problem.used":        "%s is in use now. Choose the category that takes over.",
	"categories.problem.intoName":    "There is already a category called %s.",
	"categories.problem.intoSeveral": "There are several categories called %s. Choose one from the list.",
	"categories.problem.kind":        "A category and what it is part of have to be of the same kind.",
	"categories.problem.part":        "A category cannot be part of itself or of one that is in it.",
	"categories.problem.taxLine":     "This line is not on Schedule C. Choose another.",
	"categories.problem.into":        "Choose two different categories of the same kind.",
}

func init() {
	for key, text := range categoriesKernelKeys {
		english[key] = text
	}
}
