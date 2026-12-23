// SPDX-License-Identifier: MIT

package admin

import "github.com/monstercameron/GoWebFrameWerks/i18n"

// Copy is the wording of the page.
var Copy = i18n.Catalog{
	Messages: map[string]string{
		"web.admin.title":   "Server admin",
		"web.admin.console": "Open the console",
		"web.admin.again":   "Check again",

		"web.admin.checking": "Checking",
		"web.admin.home":     "Go to Home",

		"web.admin.answer.runs":      "Your server is running.",
		"web.admin.answer.none":      "Your server is running, and nobody is waiting for access.",
		"web.admin.answer.noUsers":   "It has no users yet.",
		"web.admin.answer.runsEmpty": "Your server is running and has no users yet.",
		"web.admin.answer.unchecked": "Who is waiting could not be checked.",

		"web.admin.trouble.silent": "Your server does not answer.",
		"web.admin.trouble.wrong":  "Something is wrong with your server.",
		"web.admin.trouble.since":  "Last answer: {time}. What you see below is from then.",
		"web.admin.trouble.check":  "Check that it is running and that you are online.",
		"web.admin.trouble.said":   "{problem}",
		"web.admin.trouble.retry":  "Try again",

		"web.admin.waiting":         "Waiting for access",
		"web.admin.waiting.note":    "These are the names the devices give themselves. Approve a device in the console only if you know whose it is.",
		"web.admin.waiting.asked":   "Asked at {time}",
		"web.admin.waiting.ends":    "Ends at {time}",
		"web.admin.waiting.all":     "See all of them in the console",
		"web.admin.waiting.unnamed": "Device without a name",

		"web.admin.users":            "Users",
		"web.admin.users.search":     "Search users",
		"web.admin.users.more":       "Show more users",
		"web.admin.users.old":        "This list is older",
		"web.admin.users.incomplete": "Your server did not send all of its users, so this list may not be complete.",
		"web.admin.users.none":       "No user matches",
		"web.admin.users.clear":      "Clear search",
		"web.admin.user.device":      "Device user, ends in {end}",
		"web.admin.user.unnamed":     "User, ends in {end}",

		"web.admin.status.suspended": "Suspended",
		"web.admin.status.late":      "Payment late",
		"web.admin.status.never":     "Never synced",
		"web.admin.status.synced":    "Synced {day}",
		"web.admin.role.owner":       "Owner",
		"web.admin.role.viewer":      "Can only look",
		"web.admin.plan.monthly":     "Pays monthly",
		"web.admin.plan.yearly":      "Pays yearly",
		"web.admin.plan.other":       "Plan: {name}",
		"web.admin.plan.trial":       "On trial",
		"web.admin.plan.canceled":    "Canceled",
		"web.admin.joined":           "Joined {day}",

		"web.admin.server":          "The server",
		"web.admin.server.files":    "Stored files",
		"web.admin.server.requests": "AI requests today (UTC)",
		"web.admin.server.tokens":   "AI tokens today (UTC)",
		"web.admin.server.checked":  "Checked",

		"web.admin.subs":            "Subscriptions",
		"web.admin.subs.active":     "Active",
		"web.admin.subs.trial":      "On trial",
		"web.admin.subs.late":       "Payment late",
		"web.admin.subs.canceled":   "Canceled",
		"web.admin.subs.income":     "Income per month",
		"web.admin.subs.incomeNote": "Active subscriptions at the price of their plan, before fees. A yearly one counts as a twelfth.",

		"web.admin.noServer.title":    "This app has no server",
		"web.admin.noServer.text":     "This page is for people who run a CashFlux server.",
		"web.admin.noServer.do":       "Connect a server",
		"web.admin.signedOut.title":   "Sign in to see your server",
		"web.admin.signedOut.text":    "Use the sign-in of the server's owner.",
		"web.admin.signedOut.do":      "Sign in",
		"web.admin.refused.title":     "Only for the owner of the server",
		"web.admin.refused.text":      "Whoever runs it can make you an owner in its console.",
		"web.admin.unsupported.title": "This server has no admin page",
		"web.admin.unsupported.text":  "It may be an older version, or part of another app.",
	},
	Plurals: map[string]i18n.PluralForms{
		"web.admin.answer.waiting":  {One: "{number} device is waiting for access.", Other: "{number} devices are waiting for access."},
		"web.admin.answer.users":    {One: "It has {number} user.", Other: "It has {number} users."},
		"web.admin.answer.runsWith": {One: "Your server is running and has {number} user.", Other: "Your server is running and has {number} users."},
		"web.admin.devices":         {One: "{count} device", Other: "{count} devices"},
		"web.admin.subs.unpriced": {
			One:   "It leaves out {count} subscription that has no known price.",
			Other: "It leaves out {count} subscriptions that have no known price.",
		},
	},
}
