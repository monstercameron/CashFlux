// SPDX-License-Identifier: MIT

package i18n

// notificationsKeys holds the wording of what raises alerts and of the problems of
// internal/kernel/notifications.
var notificationsKeys = Catalog{
	// %d = the most days an alert can be snoozed.
	"notifications.overdueByOne": "overdue by 1 day",
	// %d = how many alerts were dismissed.
	"notifications.dismissedMany": "%d notifications dismissed.",
	"notifHistory.cleared":        "History cleared.",
}

func init() {
	for k, v := range notificationsKeys {
		english[k] = v
	}
}
