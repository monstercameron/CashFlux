// SPDX-License-Identifier: MIT

package accounts

import "github.com/monstercameron/GoWebFrameWerks/i18n"

// heldCopy is the wording of the picture.
var heldCopy = i18n.Catalog{Messages: map[string]string{
	"web.accounts.held.own":               "You own {amount}",
	"web.accounts.held.own.member":        "Owned: {amount}",
	"web.accounts.held.owe":               "You owe {amount}",
	"web.accounts.held.owe.member":        "Debts: {amount}",
	"web.accounts.held.most.own":          "{account} is {percent}% of what you own",
	"web.accounts.held.most.own.member":   "{account} is {percent}% of what is owned",
	"web.accounts.held.most.owe":          "{account} is {percent}% of what you owe",
	"web.accounts.held.most.owe.member":   "{account} is {percent}% of what is owed",
	"web.accounts.held.all.own":           "{account} is all you own",
	"web.accounts.held.all.own.member":    "{account} is all that is owned",
	"web.accounts.held.all.owe":           "{account} is all you owe",
	"web.accounts.held.all.owe.member":    "{account} is all that is owed",
	"web.accounts.held.part.own":          "{percent}% of what you own",
	"web.accounts.held.part.own.member":   "{percent}% of what is owned",
	"web.accounts.held.part.owe":          "{percent}% of what you owe",
	"web.accounts.held.part.owe.member":   "{percent}% of what is owed",
	"web.accounts.held.little.own":        "less than 1% of what you own",
	"web.accounts.held.little.own.member": "less than 1% of what is owned",
	"web.accounts.held.little.owe":        "less than 1% of what you owe",
	"web.accounts.held.little.owe.member": "less than 1% of what is owed",
	"web.accounts.held.old":               "{part}, needs confirming",
	"web.accounts.held.open":              "Open {account}",
	"web.accounts.held.doubt":             "Striped, because the balance needs confirming: {accounts}.",
	"web.accounts.held.doubts":            "Striped parts are balances that need confirming.",
	"web.accounts.held.noRate":            "Not in the picture, because there is no exchange rate: {accounts}.",
	"web.accounts.held.noRate.short":      "Not in the picture: {accounts}.",
	"web.accounts.held.leftOut":           "Not in the picture, because you keep it out of the totals: {accounts}.",
}}
