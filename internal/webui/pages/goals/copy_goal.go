// SPDX-License-Identifier: MIT

package goals

import "github.com/monstercameron/GoWebFrameWerks/i18n"

// goalCopy is what the drawer of one goal says and offers.
var goalCopy = i18n.Catalog{
	Messages: map[string]string{
		"web.goals.open.has":          "{goal} has {amount} of {target}.",
		"web.goals.open.track":        "It is on track for {day}, with {monthly} a month.",
		"web.goals.open.track.spent":  "It is on track for {day}: {monthly} this month, then {later} a month, because {used} was spent.",
		"web.goals.open.track.back":   "It is on track for {day}: {monthly} this month, then {later} a month, because money came back.",
		"web.goals.open.spent":        "After this month it takes {later} a month, because {used} was spent.",
		"web.goals.open.back":         "After this month it takes {later} a month, because money came back.",
		"web.goals.open.finish":       "With {monthly} a month it is reached in {month}.",
		"web.goals.open.noPlan":       "{left} to go. Say what it gets each month to see when it is reached.",
		"web.goals.open.paused":       "It is paused until {until}. After that it needs {monthly} a month.",
		"web.goals.open.pausedDebt":   "It is paused until {until}. With what is owed today, it needs {monthly} a month after that.",
		"web.goals.open.pausedOnly":   "It is paused until {until}.",
		"web.goals.open.reached":      "It has what it needs.",
		"web.goals.open.over":         "That is {over} more than it needs.",
		"web.goals.open.finished":     "It was finished {finished}.",
		"web.goals.open.finishedOnce": "It is finished.",
		"web.goals.open.done":         "It is done.",
		"web.goals.open.notDone":      "It is not done yet.",
		"web.goals.open.by":           "It is meant for {day}.",
		"web.goals.open.growth":       "This counts {percent} growth in a whole year.",
		"web.goals.open.flat":         "Without growth it takes {flat} a month.",
		"web.goals.open.bill":         "This saves for {bill}.",
		"web.goals.open.toBill":       "See the bill",

		"web.goals.edit":              "Edit",
		"web.goals.pause":             "Pause",
		"web.goals.resume":            "Resume",
		"web.goals.resumed":           "{goal} resumed",
		"web.goals.finish":            "Finish goal",
		"web.goals.finish.done":       "{goal} finished",
		"web.goals.finish.done.freed": "{goal} finished. {amount} is free again.",
		"web.goals.reopen":            "Open again",
		"web.goals.reopened":          "{goal} is open again",
		"web.goals.todo":              "Add to-do",
		"web.goals.ask":               "Ask the assistant",
		"web.goals.remove":            "Delete goal",
		"web.goals.removed":           "{goal} deleted",
		"web.goals.removed.freed":     "{goal} deleted. {amount} is free again.",
	},
	Plurals: map[string]i18n.PluralForms{
		"web.goals.open.steps":  {One: "{goal} has {done} of {count} step done.", Other: "{goal} has {done} of {count} steps done."},
		"web.goals.open.checks": {One: "{goal} has {done} of {count} check-in.", Other: "{goal} has {done} of {count} check-ins."},
	},
}

var sectionCopy = i18n.Catalog{
	Messages: map[string]string{
		"web.goals.past":        "Set aside so far",
		"web.goals.past.months": "At the end of each month",
		"web.goals.past.finish": "Reached in {month}",
		"web.goals.past.name":   "Set aside",
		"web.goals.past.plan":   "To be in time",
		"web.goals.where":       "Where it is",

		"web.goals.try":            "Another amount each month",
		"web.goals.try.amount":     "Amount a month",
		"web.goals.try.extra":      "Extra a month",
		"web.goals.try.extra.help": "On top of the {bills} paid by bills each month.",
		"web.goals.try.month":      "Reached in {month}.",
		"web.goals.try.same":       "Reached in {month}, as now.",
		"web.goals.try.never":      "That is not enough to get there.",
		"web.goals.try.tooMuch":    "After bills, spending, and debt payments, future months come up {amount} short.",
		"web.goals.try.wanted":     "With that, it would be reached in {month}.",
		"web.goals.try.use":        "Use this amount",
		"web.goals.try.used":       "{goal} has a new monthly amount",

		"web.goals.steps":     "Steps",
		"web.goals.steps.all": "See them in To-do",

		"web.goals.log":                "What was set aside",
		"web.goals.log.show":           "Show the last entries",
		"web.goals.log.aside":          "Set aside",
		"web.goals.log.roundUp":        "Round-ups",
		"web.goals.log.out":            "Taken out",
		"web.goals.log.spent":          "Spent on {payee}",
		"web.goals.log.back":           "Put back",
		"web.goals.log.before":         "From before",
		"web.goals.log.entry":          "{day}, {account}",
		"web.goals.log.takeBack":       "Take back",
		"web.goals.log.takeBack.label": "Take back {amount}",
		"web.goals.log.backDone":       "{amount} taken back",
		"web.goals.details":            "Details",
	},
	Plurals: map[string]i18n.PluralForms{
		"web.goals.log.months": {One: "{done} of the last month had what it needed", Other: "{done} of the last {count} had what they needed"},
		"web.goals.try.sooner": {One: "Reached in {month}, {count} month sooner.", Other: "Reached in {month}, {count} months sooner."},
		"web.goals.try.later":  {One: "Reached in {month}, {count} month later.", Other: "Reached in {month}, {count} months later."},
		"web.goals.steps.open": {One: "{count} open to-do", Other: "{count} open to-dos"},
	},
}

var changeCopy = i18n.Catalog{Messages: map[string]string{
	"web.goals.pause.title": "Pause {goal}",
	"web.goals.pause.day":   "Start again on",
	"web.goals.pause.cost":  "Reached in {month} instead of {before}.",
	"web.goals.pause.done":  "{goal} paused until {day}",

	"web.goals.order.text":       "The first goal gets its amount for the month first, then the next.",
	"web.goals.order.row":        "{amount} to go, {month} a month",
	"web.goals.order.never":      "No end in sight",
	"web.goals.order.was":        "Was {month}",
	"web.goals.order.up":         "Up",
	"web.goals.order.up.label":   "Up: {goal}",
	"web.goals.order.down":       "Down",
	"web.goals.order.down.label": "Down: {goal}",
	"web.goals.order.place":      "{goal} is now {place} of {count}",
	"web.goals.order.save":       "Save order",
	"web.goals.order.saved":      "Order saved",

	"web.goals.round.on":       "Round up what we spend",
	"web.goals.round.text":     "Each purchase counts up to the next whole amount. The change waits here until you set it aside.",
	"web.goals.round.goal":     "For",
	"web.goals.round.accounts": "From these accounts",
	"web.goals.round.all":      "All accounts",
	"web.goals.round.jar":      "{amount} since {day}",
	"web.goals.round.saved":    "Round-ups saved",
}}
