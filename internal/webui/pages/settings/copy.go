// SPDX-License-Identifier: MIT

package settings

import (
	"maps"

	"github.com/monstercameron/GoWebFrameWerks/i18n"
)

// Copy is the wording of the page.
var Copy = merged(pageCopy, currencyCopy, calendarCopy, lookCopy, alertCopy, aiCopy, fileCopy, restoreCopy, bookCopy, syncCopy, lockCopy)

func merged(parts ...i18n.Catalog) i18n.Catalog {
	out := i18n.Catalog{Messages: map[string]string{}, Plurals: map[string]i18n.PluralForms{}}
	for _, part := range parts {
		maps.Copy(out.Messages, part.Messages)
		maps.Copy(out.Plurals, part.Plurals)
	}
	return out
}

var pageCopy = i18n.Catalog{
	Messages: map[string]string{
		"web.settings.title":       "Settings",
		"web.settings.for.all":     "For everyone in the household.",
		"web.settings.for.device":  "Only on this device.",
		"web.settings.group.count": "How we count",
		"web.settings.group.you":   "The app",
		"web.settings.group.data":  "Your data",

		"web.settings.currencies.title": "Currencies",
		"web.settings.calendar.title":   "Calendar and dates",
		"web.settings.fields.title":     "Own fields",
		"web.settings.appearance.title": "Look",
		"web.settings.alerts.title":     "Alerts",
		"web.settings.ai.title":         "AI",
		"web.settings.data.title":       "Backup and files",
		"web.settings.cloud.title":      "Sync",
		"web.settings.vault.title":      "Lock and sign-ins",
		"web.settings.workspaces.title": "Workspaces",
		"web.settings.erase.title":      "Start over or erase",

		// What this version cannot do says so in one sentence.
		"web.settings.later.title":       "Coming later",
		"web.settings.appearance.notYet": "You cannot change anything else about the look yet.",
		"web.settings.ai.notYet":         "You cannot choose an AI service here yet.",
		"web.settings.data.notYet":       "You cannot save a backup or bring one back here yet.",
		"web.settings.cloud.notYet":      "Cloud is not available yet. Your records are not synced with other devices.",
		"web.settings.vault.notYet":      "You cannot lock CashFlux with a passcode yet. Anybody who can use this device can open it.",
		"web.settings.workspaces.notYet": "You cannot keep more than one workspace here yet.",
		"web.settings.erase.notYet":      "You cannot start over or erase this device here yet.",

		// Each takes two lines on a wide page and three on a phone, the room that a waiting page keeps.
		"web.settings.answer.synced":      "Your records are synced with the server. Your last backup is from {day}.",
		"web.settings.answer.local":       "Sync is off; only AI features send data. Last backup: {day}.",
		"web.settings.answer.synced.none": "Your records are synced with the server, but there is {none} yet.",
		"web.settings.answer.local.none":  "Sync is off; only AI features send data, and there is {none} yet.",
		"web.settings.answer.none":        "no backup",
		"web.settings.answer.sample":      "You are looking at the sample household. Nothing here is yours yet.",

		"web.settings.alert.sync.do":           "Open sync",
		"web.settings.alert.missingRate.do":    "Add rate",
		"web.settings.alert.missingRate.other": "There is no exchange rate for {currency}, so some totals leave it out.",
		"web.settings.alert.backup.do":         "Back up now",
		"web.settings.alert.assumed.do":        "Say the currency",

		"web.settings.assumed.title":     "Older amounts without a currency",
		"web.settings.assumed.note":      "They count in {currency}, but nothing says that this is right.",
		"web.settings.assumed.answer":    "Say the currency",
		"web.settings.assumed.says":      "An earlier version of CashFlux did not keep the currency of these budgets, bills, transfers and templates. Each answer shows what the amounts are with it.",
		"web.settings.assumed.field":     "The amounts are in",
		"web.settings.assumed.save":      "Save currency",
		"web.settings.assumed.saved":     "Currency of older amounts saved",
		"web.settings.alert.oldRates.do": "Check rates",
		"web.settings.alert.rates.look":  "See rates",
		"web.settings.alert.backup.none": "There is no backup of your data yet. If this device is lost, your data is lost too.",

		"web.settings.summary.alerts":   "{on} of {all} are on",
		"web.settings.summary.ai.off":   "Off",
		"web.settings.summary.ai.on":    "On",
		"web.settings.summary.noBackup": "No backup",

		"web.settings.on":        "On",
		"web.settings.off":       "Off",
		"web.settings.always":    "Always on",
		"web.settings.saved":     "Saved",
		"web.settings.change":    "Change",
		"web.settings.stepBack":  "Back",
		"web.settings.moved":     "{before} → {after}",
		"web.settings.and":       "{some} and {last}",
		"web.settings.sep":       ", ",
		"web.settings.action.of": "{action}: {name}",

		"web.settings.again":         "Type it again",
		"web.settings.again.differs": "The two are not the same. Type them again.",

		"web.settings.count.both": "{accounts} and {transactions}",

		// A count of nothing has words of its own.
		"web.settings.summary.fields.zero": "None",
		"web.settings.ai.facts.count.zero": "Nothing yet",
		"web.settings.check.count.zero":    "Nothing found",
		"web.settings.field.removed.zero":  "Field removed",
		"web.settings.sync.running.zero":   "Syncing.",
	},
	Plurals: map[string]i18n.PluralForms{
		"web.settings.alert.missingRate": {
			One:   "There is no exchange rate for {currency}, so {count} account is not counted.",
			Other: "There is no exchange rate for {currency}, so {count} accounts are not counted.",
		},
		"web.settings.alert.backup": {One: "Your last backup is {count} day old.", Other: "Your last backup is {count} days old."},
		"web.settings.alert.assumed": {
			One: "{count} older amount does not say its currency.", Other: "{count} older amounts do not say their currency.",
		},
		"web.settings.alert.oldRates": {
			One: "{count} exchange rate is older than 30 days.", Other: "{count} exchange rates are older than 30 days.",
		},
		"web.settings.summary.rates":      {One: "{currency}, {count} rate", Other: "{currency}, {count} rates"},
		"web.settings.summary.fields":     {One: "{count} field", Other: "{count} fields"},
		"web.settings.summary.workspaces": {One: "{count} workspace", Other: "{count} workspaces"},
		"web.settings.count.accounts":     {One: "{count} account", Other: "{count} accounts"},
		"web.settings.count.transactions": {One: "{count} transaction", Other: "{count} transactions"},
	},
}
