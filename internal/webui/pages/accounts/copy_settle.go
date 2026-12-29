// SPDX-License-Identifier: MIT

package accounts

import "github.com/monstercameron/GoWebFrameWerks/i18n"

// settleCopy is the wording for old debts that CashFlux cannot read for sure.
var settleCopy = i18n.Catalog{
	Messages: map[string]string{
		"web.accounts.act.settle": "Decide",
		"web.accounts.act.look":   "Look",

		"web.accounts.settle":             "Settle an old debt",
		"web.accounts.settle.why":         "Earlier versions of CashFlux wrote down debts in two ways. Some entries on {account} do not show which one was used, so only a person can say which balance is right. A bill or statement from that time can help.",
		"web.accounts.settle.why.checked": "Earlier versions of CashFlux wrote down debts in two ways. The entries on {account} do not fit a balance that was already confirmed, so only a person can say how to count them.",
		"web.accounts.settle.why.left":    "The correction of {account} was taken back. Until it is corrected again, purchases can lower what you owe on it.",
		"web.accounts.settle.entries":     "What this is about",
		"web.accounts.settle.purchases":   "Purchases with either answer",
		"web.accounts.settle.in":          "Written as money in",
		"web.accounts.settle.out":         "Written as money out",

		"web.accounts.settle.shown":  "Let the entries go on counting as they do now.",
		"web.accounts.settle.before": "Count them the way they counted before this debt was corrected: money in adds to the debt, and money out lowers it.",
		"web.accounts.settle.typed":  "Take them for what they say: money out adds to the debt, and money in lowers it.",
		"web.accounts.settle.alone":  "All of these are purchases, and none is a payment.",
		"web.accounts.settle.left":   "Purchases add to the debt, and payments lower it.",

		"web.accounts.settle.stays":   "The balance stays the same: {after}.",
		"web.accounts.settle.becomes": "The balance changes from {before} to {after}.",
		"web.accounts.settle.certain": "The balance still changes from {before} to {after}, because other entries are certain and get corrected too.",

		"web.accounts.settle.shown.use":  "Count them as now: {balance}",
		"web.accounts.settle.before.use": "Count them as before: {balance}",
		"web.accounts.settle.typed.use":  "Count them as written: {balance}",
		"web.accounts.settle.alone.use":  "They are all purchases: {balance}",
		"web.accounts.settle.left.use":   "Correct it again: {balance}",

		"web.accounts.settle.only":       "Any other answer would change a balance that was already confirmed, so there is only this one.",
		"web.accounts.settle.viewer":     "Somebody who can change records has to decide this.",
		"web.accounts.settle.statements": "See its statements",

		"web.accounts.settle.owed":    "{amount} owed",
		"web.accounts.settle.credit":  "{amount} in your favor",
		"web.accounts.settle.nothing": "nothing owed",

		"web.accounts.settle.sure":         "Settle this debt?",
		"web.accounts.settle.sure.becomes": "{account} will show {after} instead of {before}.",
		"web.accounts.settle.sure.stays":   "{account} goes on showing {after}.",
		"web.accounts.settle.sure.more":    "The spending and income of past months can change too. You can undo this until there is a new entry on the debt. CashFlux also saves a copy of your data first. You can go back to it in Settings, which takes back everything you enter from now on.",
		"web.accounts.settle.do":           "Settle this debt",
		"web.accounts.settle.done":         "{account} is settled and shows {after}",

		"web.accounts.settle.none":      "There is nothing to decide here",
		"web.accounts.settle.none.text": "This debt may have been settled already, or its entries show by now how they were meant.",
	},
	Plurals: map[string]i18n.PluralForms{
		"web.accounts.need.settle": {
			One:   "CashFlux cannot tell for sure what you owe on {accounts}.",
			Other: "CashFlux cannot tell for sure what you owe on {accounts}.",
		},
		"web.accounts.need.settle.count": {
			One:   "CashFlux cannot tell for sure what you owe on {count} debt.",
			Other: "CashFlux cannot tell for sure what you owe on {count} debts.",
		},
		"web.accounts.need.settleLater": {
			One:   "The balance of {accounts} waits for news from your other devices.",
			Other: "The balances of {accounts} wait for news from your other devices.",
		},
		"web.accounts.need.settleLeft": {
			One:   "The correction of {accounts} was taken back, so it can show a wrong balance.",
			Other: "The correction of {accounts} was taken back, so they can show wrong balances.",
		},
		"web.accounts.need.settleLeft.count": {
			One:   "The correction of {count} debt was taken back, so it can show a wrong balance.",
			Other: "The correction of {count} debts was taken back, so they can show wrong balances.",
		},
		"web.accounts.need.settleLater.count": {
			One:   "The balance of {count} debt waits for news from your other devices.",
			Other: "The balances of {count} debts wait for news from your other devices.",
		},
	},
}
