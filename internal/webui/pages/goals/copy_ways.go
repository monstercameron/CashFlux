// SPDX-License-Identifier: MIT

package goals

import "github.com/monstercameron/GoWebFrameWerks/i18n"

// waysCopy is the wording of the picture and of the amounts tried in it.
var waysCopy = i18n.Catalog{
	Messages: map[string]string{
		"web.goals.ways.fine":      "Your goals are on their way",
		"web.goals.ways.rest":      "No goal needs money right now",
		"web.goals.ways.key":       "A goal is filled as far as it has come.",
		"web.goals.ways.steps":     "In equal steps, those that began before today would be filled up to today's line.",
		"web.goals.ways.late":      "Red is the time a goal takes beyond its day.",
		"web.goals.ways.ends":      "Reached in {month}",
		"web.goals.ways.never":     "No monthly amount set",
		"web.goals.ways.neverEnds": "Not reached as things go",
		"web.goals.ways.paused":    "Paused until {day}",

		"web.goals.trial.amount":   "Amount a month",
		"web.goals.trial.month":    "With {amount} a month, {goal} is reached in {month}.",
		"web.goals.trial.never":    "With {amount} a month, {goal} has no finish date yet.",
		"web.goals.trial.wanted":   "With {amount} a month, {goal} would be reached in {month}.",
		"web.goals.trial.lacks":    "After bills, spending, and debt payments, future months come up {short} short, pushing it to {month}.",
		"web.goals.trial.anyway":   "With {amount} a month, {goal} is still reached in {month}, even though future months come up {short} short after bills, spending, and debt payments.",
		"web.goals.trial.lacksAll": "After bills, spending, and debt payments, future months come up {short} short, so it is not reached as things go.",
		"web.goals.trial.moves":    "{goal} moves from {was} to {month}.",
		"web.goals.trial.stops":    "{goal} is then never reached.",
		"web.goals.trial.starts":   "{goal} is then reached in {month}.",
		"web.goals.trial.bill":     "The bill behind {goal} says what it gets each month.",
		"web.goals.trial.working":  "With {amount} a month, working it out…",
		"web.goals.trial.back":     "Back to now",
		"web.goals.trial.open":     "Open goal",

		"web.goals.money": "Where the money is",
	},
	Plurals: map[string]i18n.PluralForms{
		"web.goals.ways.behind":  {One: "{count} goal is behind", Other: "{count} goals are behind"},
		"web.goals.trial.sooner": {One: "With {amount} a month, {goal} is reached in {month}, {count} month sooner.", Other: "With {amount} a month, {goal} is reached in {month}, {count} months sooner."},
		"web.goals.trial.later":  {One: "With {amount} a month, {goal} is reached in {month}, {count} month later.", Other: "With {amount} a month, {goal} is reached in {month}, {count} months later."},
		"web.goals.trial.more":   {One: "{count} other goal moves too.", Other: "{count} other goals move too."},
		"web.goals.money.goals":  {One: "{count} goal", Other: "{count} goals"},
	},
}
