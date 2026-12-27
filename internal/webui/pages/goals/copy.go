// SPDX-License-Identifier: MIT

package goals

import (
	"maps"

	"github.com/monstercameron/GoWebFrameWerks/i18n"
)

// Copy is the wording of the page.
var Copy = merged(pageCopy, answerCopy, listCopy, placeCopy, goalCopy, sectionCopy, waysCopy, debtCopy, asideCopy, formCopy, changeCopy, photoCopy)

func merged(parts ...i18n.Catalog) i18n.Catalog {
	out := i18n.Catalog{Messages: map[string]string{}, Plurals: map[string]i18n.PluralForms{}}
	for _, part := range parts {
		maps.Copy(out.Messages, part.Messages)
		maps.Copy(out.Plurals, part.Plurals)
	}
	return out
}

var pageCopy = i18n.Catalog{Messages: map[string]string{
	"web.goals.title":          "Goals",
	"web.goals.sep":            ", ",
	"web.goals.goal":           "Goal",
	"web.goals.aside":          "Set aside",
	"web.goals.add":            "Add goal",
	"web.goals.order":          "Order of goals",
	"web.goals.roundups":       "Round-ups",
	"web.goals.byAccount":      "Money by account",
	"web.goals.finished.show":  "Show finished goals",
	"web.goals.shared":         "The household",
	"web.goals.back":           "Back to goals",
	"web.goals.all":            "Show all goals",
	"web.goals.everyone":       "Show everyone",
	"web.goals.title.new":      "Add goal",
	"web.goals.title.aside":    "Set aside this month",
	"web.goals.title.order":    "Order of goals",
	"web.goals.title.roundups": "Round-ups",

	"web.goals.empty.title":   "What are you saving for?",
	"web.goals.empty.text":    "Say how much you need and by when. CashFlux tells you what to set aside each month.",
	"web.goals.empty.look":    "There are no goals yet",
	"web.goals.empty.member":  "{name} has no goals",
	"web.goals.empty.shared":  "No goal belongs to the whole household",
	"web.goals.empty.account": "No goal has money in this account",
	"web.goals.empty.places":  "No goal has money set aside yet",

	"web.goals.idea.emergency": "Emergency fund",
	"web.goals.idea.trip":      "Trip",
	"web.goals.idea.bill":      "Yearly bill",
	"web.goals.idea.car":       "Car",
	"web.goals.idea.repairs":   "Car repairs",
	"web.goals.idea.wedding":   "Wedding",
	"web.goals.idea.baby":      "Baby",
	"web.goals.idea.home":      "Home down payment",
	"web.goals.idea.move":      "Moving",
}}

var answerCopy = i18n.Catalog{
	Messages: map[string]string{
		"web.goals.answer.open":           "Set aside {amount} this month. After all goals, you can spend {spendable}.",
		"web.goals.answer.open.member":    "Set aside {amount} this month for {member}'s goals. After all goals, you can spend {spendable}.",
		"web.goals.answer.partly":         "Set aside {amount} more this month. After all goals, you can spend {spendable}.",
		"web.goals.answer.partly.member":  "Set aside {amount} more this month for {member}'s goals. After all goals, you can spend {spendable}.",
		"web.goals.answer.done":           "This month is done: you have set aside {amount}.",
		"web.goals.answer.done.member":    "This month is done for {member}'s goals: {amount} is set aside.",
		"web.goals.answer.lacking":        "Your goals need {amount} more this month than the {free} that is left after bills.",
		"web.goals.answer.lacking.member": "{member}'s goals need {amount} more this month than the {free} that is left after bills.",
		"web.goals.answer.noPlan":         "You have set aside {amount} of the {target} your goals need.",
		"web.goals.answer.noPlan.member":  "{member} has set aside {amount} of {target}.",
		"web.goals.answer.paused":         "All your goals that are not reached yet are paused.",
		"web.goals.answer.paused.member":  "All of {member}'s goals that are not reached yet are paused.",
		"web.goals.answer.reached":        "All your goals are reached.",
		"web.goals.answer.reached.member": "All of {member}'s goals are reached.",

		"web.goals.answer.account":            "Your goals have set aside {amount} in {account}, and {free} is free.",
		"web.goals.answer.account.member":     "{member}'s goals have set aside {amount} in {account}, and {free} is free.",
		"web.goals.answer.accountOver":        "Your goals have set aside {amount} in {account}, which holds {balance}.",
		"web.goals.answer.accountOver.member": "{member}'s goals have set aside {amount} in {account}, which holds {balance}.",
		"web.goals.answer.partial":            "That leaves out amounts in {currencies}, which have no exchange rate.",
		"web.goals.answer.noRate":             "Add an exchange rate for {currencies} to see what your goals need.",

		"web.goals.need.late":       "{goal} was meant for {day} and is {amount} short.",
		"web.goals.need.overbooked": "Your goals have set aside {amount} in {account}, which holds {free}.",
		"web.goals.need.behind":     "{goal} needs {amount} a month. After usual bills, spending, and debt payments, a typical future month only leaves {free}.",

		"web.goals.act.allocate": "Share out free money",
		"web.goals.act.move":     "Move to {day}",
		"web.goals.act.moved":    "{goal} moved to {day}",
		"web.goals.act.day":      "Choose a new day",
		"web.goals.act.right":    "Put it right",
		"web.goals.act.order":    "Change the order",
		"web.goals.act.change":   "Change goal",
		"web.goals.act.rate":     "Add rate",
		"web.goals.act.bill":     "See the bill",
	},
	Plurals: map[string]i18n.PluralForms{
		"web.goals.answer.doneBehind": {
			One:   "This month's {amount} is set aside, but {count} goal is still behind.",
			Other: "This month's {amount} is set aside, but {count} goals are still behind.",
		},
		"web.goals.answer.doneBehind.member": {
			One:   "This month's {amount} is set aside for {member}'s goals, but {count} goal is still behind.",
			Other: "This month's {amount} is set aside for {member}'s goals, but {count} goals are still behind.",
		},
		"web.goals.answer.doneBehind.free": {
			One:   "This month's {amount} is set aside, but {count} goal is still behind, and {spendable} is free.",
			Other: "This month's {amount} is set aside, but {count} goals are still behind, and {spendable} is free.",
		},
		"web.goals.answer.doneBehind.free.member": {
			One:   "This month's {amount} is set aside for {member}'s goals, but {count} goal is still behind, and {spendable} is free.",
			Other: "This month's {amount} is set aside for {member}'s goals, but {count} goals are still behind, and {spendable} is free.",
		},
		"web.goals.answer.others": {One: "{done} of {count} goal is done.", Other: "{done} of {count} goals are done."},
		"web.goals.need.shared": {
			One:   "{count} goal needs more than the {free} left in a typical future month after bills, spending, and debt payments.",
			Other: "{count} goals need more than the {free} left in a typical future month after bills, spending, and debt payments.",
		},
		"web.goals.need.unrated": {
			One:   "There is no exchange rate for {currencies}, so {count} goal is not counted.",
			Other: "There is no exchange rate for {currencies}, so {count} goals are not counted.",
		},
	},
}

var listCopy = i18n.Catalog{
	Messages: map[string]string{
		"web.goals.group.look":     "Needs a look",
		"web.goals.group.track":    "On track",
		"web.goals.group.noDay":    "Without a day",
		"web.goals.group.paused":   "Paused",
		"web.goals.group.reached":  "Reached",
		"web.goals.group.finished": "Finished",

		"web.goals.row.of":       "{amount} of {target}",
		"web.goals.row.by":       "{amount} of {target} by {day}",
		"web.goals.row.day":      "By {day}",
		"web.goals.row.month":    "{amount} this month",
		"web.goals.row.done":     "Done this month",
		"web.goals.row.short":    "{amount} short",
		"web.goals.row.lacks":    "{amount} short a month",
		"web.goals.row.toGo":     "{amount} to go",
		"web.goals.row.until":    "Until {day}",
		"web.goals.row.reached":  "Reached",
		"web.goals.row.finished": "Finished {day}",
		"web.goals.row.streak":   "{count} in a row",
		"web.goals.row.isDone":   "Done",
		"web.goals.row.rate":     "Needs an exchange rate for {currencies}",
		"web.goals.row.marker":   "Planned for today: {percent}%",

		"web.goals.done":        "Mark done",
		"web.goals.done.label":  "Mark done: {goal}",
		"web.goals.done.saved":  "{goal} is done",
		"web.goals.check":       "Check in",
		"web.goals.check.label": "Check in: {goal}",
		"web.goals.check.saved": "Checked in",
	},
	Plurals: map[string]i18n.PluralForms{
		"web.goals.row.steps":      {One: "{done} of {count} step", Other: "{done} of {count} steps"},
		"web.goals.row.steps.day":  {One: "{done} of {count} step by {day}", Other: "{done} of {count} steps by {day}"},
		"web.goals.row.checks":     {One: "{done} of {count} check-in", Other: "{done} of {count} check-ins"},
		"web.goals.row.checks.day": {One: "{done} of {count} check-in by {day}", Other: "{done} of {count} check-ins by {day}"},
	},
}

var placeCopy = i18n.Catalog{Messages: map[string]string{
	"web.goals.place.free":    "{amount} free",
	"web.goals.place.over":    "{amount} more than it holds",
	"web.goals.place.loose":   "Not tied to an account",
	"web.goals.place.outside": "Not in CashFlux",
}}
