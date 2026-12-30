// SPDX-License-Identifier: MIT

package i18n

// categoriesKernelKeys holds the wording for the codes internal/kernel/categories reports.
var categoriesKernelKeys = Catalog{
	// What a change would leave behind, also an Undo of an older one.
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
