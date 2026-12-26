// SPDX-License-Identifier: MIT

package planning

import (
	"maps"

	"github.com/monstercameron/GoWebFrameWerks/i18n"
)

// Copy is the wording of the page.
var Copy = i18n.Catalog{
	Messages: together(nowCopy, laterCopy),
	Plurals: map[string]i18n.PluralForms{
		"web.planning.cash.others.out": {One: "And {count} smaller payment", Other: "And {count} smaller payments"},
		"web.planning.cash.others.in":  {One: "And {count} smaller amount that comes in", Other: "And {count} smaller amounts that come in"},
		"web.planning.sum.usual":       {One: "{count} usual month", Other: "{count} usual months"},
		"web.planning.old.short":       {One: "Your savings would last about {years} year after you stop working in {year}.", Other: "Your savings would last about {years} years after you stop working in {year}."},
		"web.planning.old.lasts":       {One: "Your savings would last more than {years} year after you stop working in {year}.", Other: "Your savings would last more than {years} years after you stop working in {year}."},
		"web.planning.old.short.range": {One: "Your savings would last about {low} to {years} year after you stop working in {year}.", Other: "Your savings would last about {low} to {years} years after you stop working in {year}."},
		"web.planning.old.lasts.range": {One: "Your savings would last from about {low} to more than {years} year after you stop working in {year}.", Other: "Your savings would last from about {low} to more than {years} years after you stop working in {year}."},
		"web.planning.takes.futures":   {One: "Lasts {count} year in", Other: "Lasts {count} years in"},
		"web.planning.basis.pace":      {One: "Your usual month is the last whole month.", Other: "Your usual month is the average of the last {count} whole months."},
		"web.planning.basis.futures": {
			One:   "The futures are {count} simulation in which each year's growth is drawn at random around {percent}. Real markets have more extreme years.",
			Other: "The futures are {count} simulations in which each year's growth is drawn at random around {percent}. Real markets have more extreme years.",
		},
	},
}

// together makes one list of the wording in several files.
func together(parts ...map[string]string) map[string]string {
	out := map[string]string{}
	for _, part := range parts {
		maps.Copy(out, part)
	}
	return out
}

// nowCopy is the wording of the page, of Cash and of Purchase.
var nowCopy = map[string]string{
	"web.planning.title":           "Planning",
	"web.planning.view":            "What to plan",
	"web.planning.viewOnly":        "You can look here, but not make this change.",
	"web.planning.view.cash":       "Cash",
	"web.planning.view.purchase":   "Purchase",
	"web.planning.view.year":       "Year ahead",
	"web.planning.view.retirement": "Retirement",
	"web.planning.on":              "on {day}",
	"web.planning.about":           "About {amount}",
	"web.planning.partial":         "That leaves out amounts in {currencies}, which have no exchange rate.",
	"web.planning.noRate":          "Your accounts are in {currencies}, which has no exchange rate. Add one to see what lies ahead.",
	"web.planning.rate":            "Add rate for {currencies}",
	"web.planning.sep":             ", ",
	"web.planning.noPace":          "A whole month of records is needed to look ahead. You have one {day}.",
	"web.planning.noPace.now":      "Until then, choose \"Now\".",
	"web.planning.empty.title":     "Try a decision before you make it",
	"web.planning.empty.text":      "Add an account to see how long your cash lasts and what a change would do.",
	"web.planning.empty.add":       "Add account",

	"web.planning.nothingDue.title":    "See how long your cash lasts",
	"web.planning.nothingDue.text":     "Add your bills and income. Each of them counts on the day it is due.",
	"web.planning.nothingDue.add":      "Add bill or income",
	"web.planning.days":                "How far ahead",
	"web.planning.days.30":             "30 days",
	"web.planning.days.60":             "60 days",
	"web.planning.days.90":             "90 days",
	"web.planning.cash.keep":           "You would be down to {amount} {day}, less than you want to keep.",
	"web.planning.cash.out":            "You would be {amount} short {day}.",
	"web.planning.cash.lasts":          "Before everyday spending, your cash stays above about {amount} until {day}.",
	"web.planning.sum.free.why":        "After this month's bills and the money for your goals",
	"web.planning.cash.everyday":       "With your usual {usual} a month, about {amount} would be left on {day}.",
	"web.planning.cash.everyday.short": "With your usual {usual} a month, you would be about {amount} short on {day}.",
	"web.planning.cash.counts":         "That counts bills and income you entered, not everyday spending.",
	"web.planning.cash.daily":          "Besides what is due, you can spend about {amount} a day until your next income, {day}.",
	"web.planning.cash.daily.goals":    "Nothing extra is left to spend before your next income, {day}: {amount} is for your goals.",
	"web.planning.cash.daily.none":     "Nothing extra is left to spend before your next income, {day}.",
	"web.planning.cash.due":            "See what is due",
	"web.planning.cash.ends":           "About {amount} is left on {day}, before everyday spending",
	"web.planning.cash.runsOut":        "Your cash runs out {day}",
	"web.planning.cash.mark":           "{amount} {day}",
	"web.planning.cash.mark.low":       "Lowest: {amount} {day}",
	"web.planning.cash.mark.short":     "{amount} short {day}",
	"web.planning.cash.tonight":        "At the end of today",
	"web.planning.cash.late":           "{name}, overdue",
	"web.planning.cash.open":           "See the day in Bills",
	"web.planning.cash.kept":           "You want to keep at least {amount}.",
	"web.planning.cash.change":         "Change what you keep",
	"web.planning.cash.set":            "Set an amount to keep",
	"web.planning.cash.moves":          "What moves it most",
	"web.planning.cash.bills":          "All bills",
	"web.planning.cash.overdue":        "Overdue since {day}",
	"web.planning.cash.start":          "In your accounts now",
	"web.planning.cash.start.tonight":  "{amount} tonight, after what is due today",
	"web.planning.cash.in":             "Comes in",
	"web.planning.cash.outgo":          "Goes out",
	"web.planning.cash.end":            "Left on {day}, before everyday spending",

	"web.planning.buy.none":              "You can spend {amount} until {day}.",
	"web.planning.buy.noneLeft":          "You have nothing left to spend until {day}.",
	"web.planning.buy.overspent":         "You have spent {amount} more than you can until {day}.",
	"web.planning.buy.pace":              "You usually keep about {amount} a month.",
	"web.planning.buy.pace.debts":        "You usually keep about {amount} a month, and about {debts} of debt payments go out of that.",
	"web.planning.buy.never.debts":       "It never fits at your usual pace: you usually keep about {amount} a month, and about {debts} of debt payments go out of that.",
	"web.planning.sum.interest":          "Interest you owe and do not pay",
	"web.planning.sum.debts":             "Debt payments until then",
	"web.planning.buy.now":               "Yes. You would still have {amount} to spend until {day}.",
	"web.planning.buy.but.bill":          "Yes, but {day} you would be {amount} short for {name}.",
	"web.planning.buy.but.bill.already":  "Yes, but {day} you are short for {name} already, and would then be {amount} short.",
	"web.planning.buy.but.goal":          "Yes, but {day} the money for {name} would be {amount} short.",
	"web.planning.buy.but.goal.already":  "Yes, but {day} the money for {name} is short already, and would then be {amount} short.",
	"web.planning.buy.but.goals":         "Yes, but {day} the money for your goals would be {amount} short.",
	"web.planning.buy.but.goals.already": "Yes, but {day} the money for your goals is short already, and would then be {amount} short.",
	"web.planning.buy.but.keep":          "Yes, but {day} you would have {amount} less than the amount you keep.",
	"web.planning.buy.but.keep.already":  "Yes, but {day} you have less than the amount you keep already, and would then have {amount} less.",
	"web.planning.buy.but.cash":          "Yes, but it costs {amount} more than you have today.",
	"web.planning.touches.bill":          "If you buy it now, {day} you would be {amount} short for {name}.",
	"web.planning.touches.goal":          "If you buy it now, {day} the money for {name} would be {amount} short.",
	"web.planning.touches.goals":         "If you buy it now, {day} the money for your goals would be {amount} short.",
	"web.planning.touches.keep":          "If you buy it now, {day} you would have {amount} less than the amount you keep.",
	"web.planning.touches.cash":          "It costs {amount} more than you have today.",
	"web.planning.ahead":                 "With it, your cash is lowest {day}: {amount}",
	"web.planning.ahead.with":            "If you buy it",
	"web.planning.ahead.without":         "If you do not",
	"web.planning.ahead.price":           "Type a price, and your cash with and without it appears here.",
	"web.planning.ahead.later":           "The coming 60 days are drawn for a purchase now.",
	"web.planning.ahead.purchase":        "What you buy",
	"web.planning.cash.with":             "With everyday spending",
	"web.planning.ahead.counts":          "Only the bills and income you entered count here. Everyday spending comes on top.",
	"web.planning.buy.fits":              "Yes, at your usual pace. In {month} you would have about {amount} left to spend.",
	"web.planning.buy.short":             "Not now. You are {amount} short.",
	"web.planning.buy.shortThen":         "Not in {month}. You would be about {amount} short.",
	"web.planning.buy.by":                "At your usual pace it fits in {month}.",
	"web.planning.buy.never.overspent":   "It never fits at your usual pace: about {amount} more goes out than comes in each month.",
	"web.planning.buy.never.even":        "It never fits at your usual pace: about as much goes out as comes in each month.",
	"web.planning.buy.never.goals":       "It never fits at your usual pace: your goals ask for a part of the {amount} that is left each month.",
	"web.planning.buy.never.long":        "With about {amount} left each month, you would need more than fifty years.",
	"web.planning.buy.fields":            "What would you buy?",
	"web.planning.buy.price":             "Price",
	"web.planning.buy.when":              "When",
	"web.planning.buy.whenNow":           "Now",
	"web.planning.buy.goal":              "Save up for it",
	"web.planning.sum":                   "How it adds up",
	"web.planning.sum.free":              "To spend now",
	"web.planning.sum.goals":             "Set aside for goals until then",
	"web.planning.sum.keep":              "For the amount you keep",
	"web.planning.sum.price":             "Price",
	"web.planning.sum.left":              "Left",
	"web.planning.sum.missing":           "Missing",
}
