// SPDX-License-Identifier: MIT

package i18n

// adminKeys is the enterprise/admin set of English strings registered into the
// source catalog at init time — kept separate from en.go (user WIP) so EC3
// changes do not land in the user's working tree.
var adminKeys = Catalog{
	// Nav + screen chrome
	"nav.admin":       "Admin",
	"screen.adminSub": "How your server is doing, and who uses it",

	// The figures
	"admin.overviewTitle": "The server",
	"admin.totalUsers":    "Users",
	"admin.waiting":       "Devices waiting for access",
	"admin.income":        "Income per month",
	"admin.unpriced":      "Subscriptions without a known price",
	"admin.subsActive":    "Active subscriptions",
	"admin.subsTrialing":  "On trial",
	"admin.subsPastDue":   "Payment late",
	"admin.subsCanceled":  "Canceled",
	"admin.totalStorage":  "Stored files",
	"admin.todayRequests": "AI requests today (UTC)",
	"admin.todayTokens":   "AI tokens today (UTC)",
	"admin.checked":       "Checked %s",

	// The users
	"admin.usersTitle":         "Users",
	"admin.noUsers":            "Your server has no users yet.",
	"admin.more":               "Show more",
	"admin.usersIncomplete":    "Your server did not send all of its users, so this list may not be complete.",
	"admin.colName":            "Name",
	"admin.colRole":            "Role",
	"admin.colPlan":            "Plan",
	"admin.colStatus":          "Status",
	"admin.colCreated":         "Joined",
	"admin.deviceUser":         "Device user, ends in %s",
	"admin.unnamedUser":        "User, ends in %s",
	"admin.role.owner":         "Owner",
	"admin.role.member":        "Member",
	"admin.role.viewer":        "Can only look",
	"admin.plan.none":          "—",
	"admin.plan.monthly":       "Pays monthly",
	"admin.plan.yearly":        "Pays yearly",
	"admin.plan.trial":         "On trial",
	"admin.plan.canceled":      "Canceled",
	"admin.status.suspended":   "Suspended",
	"admin.status.late":        "Payment late",
	"admin.status.unknown":     "—",
	"admin.status.neverSynced": "Never synced",
	"admin.status.synced":      "Synced %s",

	// When there is nothing to see
	"admin.signInTitle":  "Sign in to see your server",
	"admin.signInPrompt": "This page is for people who run a CashFlux server. Sign in to it as its owner. Your budget stays on this device either way.",
	"admin.signInCta":    "Connect or sign in",
	"admin.accessDenied": "Only the owner of the server can see this. Whoever runs it can change that in its console.",
	"admin.unsupported":  "This server has no admin page. It may be an older version, or part of another app.",
	"admin.loading":      "Loading how the server is doing…",
	"admin.retry":        "Try again",

	// Why the kernel has no answer
	"admin.problem.unreachable": "The server does not answer. Check that it is running and that you are online.",
	"admin.problem.failed":      "The server answered with an error (%v).",
	"admin.problem.unreadable":  "The server's answer could not be read.",
}

func init() {
	for k, v := range adminKeys {
		english[k] = v
	}
}
