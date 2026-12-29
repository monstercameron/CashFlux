// SPDX-License-Identifier: MIT

package kerneltext

// menu is why internal/kernel/menu refused a change of the menu.
var menu = texts{
	"menu.problem.name": "Give it a name that no other group of yours has.",
	// %d = the most characters.
	"menu.problem.long":    "Use at most %d characters.",
	"menu.problem.address": "Use an address that begins with https://, or a page of the app such as /budgets.",
	"menu.problem.empty":   "Choose a page or add a link.",
	// %d = the most there may be.
	"menu.problem.many":   "There is room for %d at most. Take one out first.",
	"menu.problem.layout": "Choose one of the layouts.",
}
