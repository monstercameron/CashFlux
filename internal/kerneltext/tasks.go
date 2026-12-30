// SPDX-License-Identifier: MIT

package kerneltext

// tasks is what internal/kernel/tasks says, and the to-dos that the app adds by itself.
var tasks = texts{
	"tasks.budgetOverNotes":  "Budget %s is at %d%% of its limit.",
	"tasks.problem.title":    "Enter what needs doing.",
	"tasks.problem.priority": "Choose a priority.",
	"tasks.problem.repeat":   "Choose how often it repeats.",
	"tasks.problem.reminder": "Choose when to be reminded.",
	"tasks.problem.link":     "Choose what this to-do is about, or set the link to none.",
	"tasks.problem.member":   "Choose someone from your household, or nobody.",
	"tasks.problem.parent":   "The to-do this step belongs to no longer exists. Add it as a to-do of its own.",
	"tasks.problem.place":    "A to-do can only be moved among its own steps or among the top-level to-dos.",
	"tasks.problem.steps":    "Every step of the checklist needs a title.",
	"tasks.problem.when":     "Choose a day to move it to.",
	// %d = the most characters a name can have.
	"tasks.problem.viewName": "Give the view a name of up to %d characters.",
	// %d = the most views a household can save.
	"tasks.problem.viewsFull": "You already have %d saved views. Delete one to make room.",
	// %s = the title of a to-do, and of the one it is a step of, which can be the same.
	"tasks.rule.circle": "“%s” would be a step of “%s” and of itself. Make one of them a to-do of its own first.",
	// %s = the title of a step.
	"tasks.rule.step": "“%s” is a step, and the to-do it belongs to would be gone.",
	// %s = the to-do's title.
	"tasks.notice.doneForYou":     "Done for you: %s",
	"tasks.notice.nextKept":       "The next \"%s\" stays on your list because you changed it.",
	"tasks.budgetOverLimit":       "Budget over limit: %s",
	"tasks.budgetSavingShortfall": "Savings target needs funding: %s",
	"tasks.everydayOverLimit":     "More than the everyday amount was spent",
	"tasks.everydayOverNotes":     "Everyday spending is at %d%% of its amount.",
}
