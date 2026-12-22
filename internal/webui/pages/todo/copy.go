// SPDX-License-Identifier: MIT

package todo

import "github.com/monstercameron/GoWebFrameWerks/i18n"

// Copy is the wording of the page.
var Copy = i18n.Catalog{
	Messages: map[string]string{
		"web.todo.title": "To-do",

		"web.todo.add.day": "Add for {day}",

		"web.todo.view":          "View",
		"web.todo.view.list":     "List",
		"web.todo.view.board":    "Board",
		"web.todo.view.calendar": "Calendar",

		"web.todo.board.lane":  "Priority shown",
		"web.todo.board.count": "{priority} {count}",
		"web.todo.board.empty": "Nothing here",

		"web.todo.calendar.empty":      "Nothing is due on this day",
		"web.todo.calendar.emptyMonth": "Nothing is due in this month",

		"web.todo.suggest":        "Suggested for you",
		"web.todo.suggest.stale":  "Update the balance of {name}",
		"web.todo.suggest.over":   "Bring {name} back under its limit",
		"web.todo.suggest.add":    "Add",
		"web.todo.suggest.later":  "Not now",
		"web.todo.suggest.hidden": "Hidden for 30 days",

		"web.todo.answer.next": "Nothing is due today. Next is {todo}, due {day}.",
		"web.todo.answer.done": "Everything on the list is done.",

		"web.todo.group.overdue":  "Late",
		"web.todo.group.today":    "Today",
		"web.todo.group.soon":     "Next 7 days",
		"web.todo.group.later":    "Later",
		"web.todo.group.someday":  "No day",
		"web.todo.group.high":     "Important",
		"web.todo.group.med":      "Normal",
		"web.todo.group.low":      "Low",
		"web.todo.group.open":     "Open",
		"web.todo.group.done":     "Done",
		"web.todo.group.allToday": "Move all to today",
		"web.todo.group.more":     "Show 20 more",

		"web.todo.fact.late":      "Was due {day}",
		"web.todo.fact.due":       "Due {day}",
		"web.todo.fact.important": "Important",
		"web.todo.fact.stepOf":    "Step of {title}",
		"web.todo.fact.about":     "About {name}",
		"web.todo.fact.review":    "About payments waiting for review",
		"web.todo.fact.aboutGone": "About something that was removed",
		"web.todo.fact.for":       "For {name}",
		"web.todo.fact.forGone":   "For someone who left",
		"web.todo.fact.closes":    "Closes by itself",
		"web.todo.fact.note":      "With a note",

		"web.todo.repeat.never":       "Does not repeat",
		"web.todo.repeat.daily":       "Every day",
		"web.todo.repeat.weekly":      "Every week",
		"web.todo.repeat.biweekly":    "Every two weeks",
		"web.todo.repeat.semimonthly": "Twice a month",
		"web.todo.repeat.monthly":     "Every month",
		"web.todo.repeat.quarterly":   "Every quarter",
		"web.todo.repeat.yearly":      "Every year",

		"web.todo.tick":          "Mark {title} as done",
		"web.todo.untick":        "Reopen {title}",
		"web.todo.do.edit":       "Edit",
		"web.todo.do.delete":     "Delete",
		"web.todo.goTo":          "Go to {name}",
		"web.todo.move":          "Move to",
		"web.todo.move.today":    "Today",
		"web.todo.move.tomorrow": "Tomorrow",
		"web.todo.move.week":     "In a week",
		"web.todo.move.month":    "In a month",
		"web.todo.move.none":     "No day",
		"web.todo.move.top":      "Move to top",
		"web.todo.move.up":       "Move up",
		"web.todo.move.down":     "Move down",

		"web.todo.priority":      "Priority",
		"web.todo.priority.high": "Important",
		"web.todo.priority.med":  "Normal",
		"web.todo.priority.low":  "Low",

		"web.todo.did.doneNext": "To-do done. The next one is due {day}.",
		"web.todo.did.reopened": "To-do reopened",
		"web.todo.did.ordered":  "Order changed",
		"web.todo.did.added":    "To-do added",
		"web.todo.did.step":     "Step added",
		"web.todo.did.saved":    "To-do saved",

		"web.todo.form.add":     "Add to-do",
		"web.todo.form.edit":    "Edit to-do",
		"web.todo.form.step":    "Add step",
		"web.todo.form.save":    "Save to-do",
		"web.todo.form.title":   "What needs doing",
		"web.todo.form.day":     "Day",
		"web.todo.form.dayHelp": "Give it a day to repeat it or to be reminded.",
		"web.todo.form.repeat":  "Repeats",
		"web.todo.form.remind":  "Remind me",
		"web.todo.form.for":     "For",
		"web.todo.form.nobody":  "Nobody in particular",
		"web.todo.form.left":    "Someone who left",
		"web.todo.form.which":   "Which one",
		"web.todo.form.payment": "{name}, {day}, {amount}",
		"web.todo.form.note":    "Note",
		"web.todo.remind.day":   "On the day",

		"web.todo.about":        "About",
		"web.todo.kind.nothing": "Nothing",
		"web.todo.kind.account": "An account",
		"web.todo.kind.budget":  "A budget",
		"web.todo.kind.goal":    "A goal",
		"web.todo.kind.payment": "A payment",
		"web.todo.kind.review":  "Payments waiting for review",

		"web.todo.empty.title": "Keep your money chores in one place",
		"web.todo.empty.text":  "Write down what needs doing, such as “Call the insurer”, and give it a day.",
		"web.todo.empty.look":  "Nothing is on the list yet",
		"web.todo.none.title":  "No to-do matches",
		"web.todo.none.clear":  "Clear filters",
		"web.todo.none.add":    "Add “{text}” as a to-do",
	},
	Plurals: map[string]i18n.PluralForms{
		"web.todo.suggest.review": {One: "Review {count} waiting payment", Other: "Review {count} waiting payments"},

		"web.todo.answer.late":      {One: "{todo} is late. It was due {day}.", Other: "{count} to-dos are late."},
		"web.todo.answer.alsoToday": {One: "{count} more is due today.", Other: "{count} more are due today."},
		"web.todo.answer.today":     {One: "{todo} is due today. Nothing is late.", Other: "{count} to-dos are due today. Nothing is late."},
		"web.todo.answer.noDays":    {One: "{count} to-do is open. It has no day.", Other: "{count} to-dos are open. None of them has a day."},

		"web.todo.fact.steps":    {One: "{done} of {count} step is done", Other: "{done} of {count} steps done"},
		"web.todo.remind.before": {One: "{count} day before", Other: "{count} days before"},

		"web.todo.did.done":     {One: "To-do done", Other: "{count} to-dos done"},
		"web.todo.did.moved":    {One: "To-do moved", Other: "{count} to-dos moved"},
		"web.todo.did.priority": {One: "Priority changed", Other: "Priority of {count} to-dos changed"},
		"web.todo.did.deleted":  {One: "To-do deleted", Other: "{count} to-dos deleted, steps included"},
	},
}
