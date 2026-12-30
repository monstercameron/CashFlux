// SPDX-License-Identifier: MIT

package i18n

// householdKernelKeys holds the wording for the codes internal/kernel/household reports.
var householdKernelKeys = Catalog{}

// householdScreenKeys holds wording of the old household screens.
var householdScreenKeys = Catalog{
	// %s = the codes of the currencies without a rate.
	"household.without":      "(without %s: no exchange rate)",
	"household.nobodySet":    "No person set",
	"members.saved":          "Member saved",
	"members.removed":        "Member removed",
	"members.defaultChanged": "Default member changed",
	// %s = an account, %d = the percentage of it.
	"members.leavePercent": "%s (%d%%)",
	"members.leaveTasks":   "%d open to-dos",
	"split.saved":          "Shared cost saved",
	// %s = who paid, whom, and how much.
	"split.recorded": "%s paid %s %s",
	"split.record":   "Record: %s pays %s %s",
	"split.pays":     "%s pays %s",
	"split.someone":  "Somebody who left",
}

func init() {
	for key, text := range householdScreenKeys {
		english[key] = text
	}

	for key, text := range householdKernelKeys {
		english[key] = text
	}
}
