// SPDX-License-Identifier: MIT

package i18n

// menuKernelKeys holds the wording for the codes internal/kernel/menu reports.
var menuKernelKeys = Catalog{
	"menu.problem.name": "Give it a name that no other group of yours has.",
	// %d = the most characters.
	"menu.problem.long":    "Use at most %d characters.",
	"menu.problem.address": "Use an address that begins with https://, or a page of the app such as /budgets.",
	"menu.problem.empty":   "Choose a page or add a link.",
	// %d = the most there may be.
	"menu.problem.many":   "There is room for %d at most.",
	"menu.problem.layout": "Choose one of the layouts.",
}

func init() {
	for key, text := range menuKernelKeys {
		english[key] = text
	}
}
