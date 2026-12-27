// SPDX-License-Identifier: MIT

package plans

import "github.com/monstercameron/GoWebFrameWerks/i18n"

// Copy is the wording of the page. Every line is a promise: add one only together with the code that
// keeps it. Cloud has no way to subscribe, no trial and no line about backups or AI until #636 to
// #640 are settled.
var Copy = i18n.Catalog{Messages: map[string]string{
	// It stands where the prices of Cloud would be, until the kernel says that somebody can subscribe.
	"web.plans.cloud.closed": "CashFlux Cloud is not open for subscriptions yet.",

	"web.plans.title":  "Plans",
	"web.plans.answer": "CashFlux costs {price} on this device, forever.",

	// Somebody who has or had a subscription, or a server of their own.
	"web.plans.trial":       "You are trying Cloud.",
	"web.plans.trial.until": "You are trying Cloud until {day}.",
	"web.plans.has":         "You have Cloud.",
	"web.plans.has.until":   "You have Cloud, paid until {day}.",
	"web.plans.ends":        "You have Cloud until {day}.",
	"web.plans.then":        "After that you are back on the free plan.",
	"web.plans.late":        "The last payment did not go through. Your data stays on this device.",
	"web.plans.ended":       "Your Cloud subscription has ended. Your data is still on this device.",
	"web.plans.ownServer":   "You sync with your own server, so there is nothing to pay.",
	"web.plans.unknown":     "Your own plan could not be checked.",
	"web.plans.checked":     "Checked {day}. The server cannot be reached right now.",

	"web.plans.compare": "Free and Cloud compared",
	// Short, because a heading does not wrap: with large letters the table has to fit a tablet.
	"web.plans.what":        "Compare",
	"web.plans.free":        "Free",
	"web.plans.free.yours":  "Free, your plan",
	"web.plans.cloud":       "Cloud add-on",
	"web.plans.cloud.yours": "Cloud, your plan",
	"web.plans.included":    "Included",

	"web.plans.price":       "Price",
	"web.plans.price.free":  "{price}, forever",
	"web.plans.price.year":  "{price}/year",
	"web.plans.price.month": "or {price}/month, billed monthly",

	"web.plans.budgets":  "Full budgeting, goals, and reports",
	"web.plans.planning": "Planning, debt payoff, and insights",
	"web.plans.ai":       "AI with your own OpenAI key",

	"web.plans.data":       "Your data",
	"web.plans.data.free":  "On this device",
	"web.plans.data.cloud": "On your devices, and an encrypted copy on the server",

	// Sync carries records only, so the contents of files are on one device.
	"web.plans.files":       "Files you add",
	"web.plans.files.free":  "On this device",
	"web.plans.files.cloud": "Not synced: on the device where you add them",

	"web.plans.account":       "Account",
	"web.plans.account.free":  "Not needed",
	"web.plans.account.cloud": "Needed",

	"web.plans.sync":     "Sync between devices",
	"web.plans.sync.own": "With a server of your own",
	"web.plans.sync.no":  "Not included",

	"web.plans.selfHost":      "Sync without Cloud",
	"web.plans.selfHost.text": "Run your own CashFlux server: same app, your data, no lock-in.",
	"web.plans.selfHost.link": "Set up sync",
}}
