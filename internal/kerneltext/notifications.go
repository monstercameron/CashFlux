// SPDX-License-Identifier: MIT

package kerneltext

// notifications is what internal/kernel/notifications says, and what an alert about findings says.
var notifications = texts{
	"notifications.snooze":        "Snooze…",
	"notifications.dismiss":       "Dismiss",
	"notifications.overdueOneDay": "Overdue by 1 day.",
	"notifications.overdueDays":   "Overdue by %d days.",

	"notifications.finding": "Something new looks unusual",
	// %d = number of findings.
	"notifications.findings": "%d new things look unusual",
	// %d = the most days an alert can be snoozed.
	"notifications.problem.days": "Choose between 1 and %d days.",
	"notifications.problem.note": "This notification has no title, so it was not added.",
}
