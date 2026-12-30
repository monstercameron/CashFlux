// SPDX-License-Identifier: MIT

package wrong

import "github.com/monstercameron/GoWebFrameWerks/i18n"

// Copy is the wording of what cannot be right. Each sentence says what the pages do without it.
var Copy = i18n.Catalog{
	Messages: map[string]string{
		"web.wrong.entry":          "The transaction “{name}” is in another currency than its account, so the balance leaves it out.",
		"web.wrong.entry.noName":   "A transaction without a name is in another currency than its account, so the balance leaves it out.",
		"web.wrong.goal":           "The monthly amount or the expected growth of your goal “{name}” can't be right, so it isn't counted until you enter it again.",
		"web.wrong.goal.noName":    "The monthly amount or the expected growth of a goal without a name can't be right, so it isn't counted until you enter it again.",
		"web.wrong.waiting":        "An amount you set aside for “{name}” is in another currency than its account, so it isn't counted.",
		"web.wrong.waiting.noName": "An amount you set aside is in another currency than its account, so it isn't counted.",
		"web.wrong.budget":         "The budget “{name}” can't be read by this version, so totals leave it out.",
		"web.wrong.budget.noName":  "A budget without a name can't be read by this version, so totals leave it out.",
		"web.wrong.look":           "Look at it in Settings",
		"web.wrong.rate":           "The saved exchange rate for {name} can't be right, so amounts in {name} are left out until you enter it again.",

		"web.wrong.saved.preferences": "Your saved preferences can't be read. CashFlux uses the usual ones, so some figures can be different.",
		"web.wrong.saved.paid":        "The list of bills you marked as paid can't be read, so some bills can show as not paid.",
		"web.wrong.saved.keep":        "The amount you want to keep can't be read, so nothing is held back for it.",
		"web.wrong.saved.everyday":    "The amounts for everyday spending by month can't be read, so the usual amount counts.",
		"web.wrong.saved.debts":       "Your plan for paying off debts can't be read, so the usual order counts, without anything extra.",
		"web.wrong.saved.leftover":    "The rule for leftover budget money can't be read, so it is off.",
		"web.wrong.saved.roundUps":    "The rule for rounding up purchases can't be read, so it is off.",
		"web.wrong.saved.taxes":       "What you entered for your taxes can't be read, so it isn't counted.",
		"web.wrong.saved.retirement":  "What you assumed for retirement can't be read, so the usual assumptions count.",
		"web.wrong.saved.reports":     "Your saved reports can't be read, so you see the usual one.",
		"web.wrong.saved.menu":        "The menu you arranged can't be read, so you see the usual one.",
		"web.wrong.saved.views":       "Your saved views can't be read, so none are shown.",
		"web.wrong.saved.templates":   "Your saved templates can't be read, so none are shown.",
		"web.wrong.saved.other":       "Something that was saved can't be read, so CashFlux goes on without it.",
	},
	Plurals: map[string]i18n.PluralForms{
		"web.wrong.several": {One: "{count} saved thing can't be right, so CashFlux goes on without it.", Other: "{count} saved things can't be right, so CashFlux goes on without them."},
	},
}
