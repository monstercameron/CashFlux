// SPDX-License-Identifier: MIT

package i18n

// allocationKernelKeys holds the wording for the codes internal/kernel/allocation reports, and what the
// old Allocate screen says about its figures.
var allocationKernelKeys = Catalog{
	// %s = amount.
	"allocate.concern.short":  "That is %s more than is free in the account.",
	"allocate.concern.goals":  "Your goals still need %s this month.",
	"allocate.concern.spoken": "Bills and goals need %s of this before the month ends.",
	// %s = what is left, %s = what the household wants to keep.
	"allocate.concern.keep": "After bills and goals that leaves %s. You want to keep at least %s.",
	"allocate.freeLabel":    "Money you can put to work",
	// %s = amount.
	"allocate.freeDesc":  "%s is not needed for bills or goals this month.",
	"allocate.freeApply": "Use %s",
	// %s = name of the place, %s = amount.
	"allocate.confirmStay": "%s · %s stays there",
	"allocate.applyStays":  "Nothing has to move. The money stays where it is.",
	// %s = percent, like 4.5.
	"allocate.rateAsset": "%s%% expected",
	"allocate.rateDebt":  "%s%% APR saved",
	"allocate.waitTitle": "Transfers you still have to make",
	"allocate.waitDesc":  "This money is still in your accounts, but it is not counted as free. A transfer leaves the list when you enter it.",
	// %s = amount, %s = from, %s = to.
	"allocate.waitFrom": "%s from %s to %s",
	// %s = amount, %s = to.
	"allocate.waitTo":     "%s to %s",
	"allocate.waitDone":   "Done",
	"allocate.waitForget": "Not any more",
}

func init() {
	for key, text := range allocationKernelKeys {
		english[key] = text
	}
}
