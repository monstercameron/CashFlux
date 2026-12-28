// SPDX-License-Identifier: MIT

package i18n

// householdKernelKeys holds the wording for the codes internal/kernel/household reports.
var householdKernelKeys = Catalog{
	"household.problem.amount":     "Enter an amount above zero.",
	"household.problem.tooLarge":   "That amount is too large. Enter a smaller amount.",
	"household.problem.currency":   "Choose a currency from the list.",
	"household.problem.payer":      "Choose who paid.",
	"household.problem.sharedBy":   "Choose who shares the cost.",
	"household.problem.onlyPayer":     "Choose somebody besides the person who paid. Otherwise there is nothing to share.",
	"household.problem.splitTooSmall": "That amount is too small to split between more than one person.",
	"household.problem.partsRange": "Enter a whole number from 0 to 1000.",
	"household.problem.partsNone":  "Give at least one person a part.",
	"household.problem.division":   "The parts were saved for another amount or other people. Choose how to divide the cost.",
	"household.problem.futureDay":  "Choose today or a day before.",
	// %d = the most characters.
	"household.problem.long":        "Use at most %d characters.",
	"household.problem.personGone":  "This person is no longer in the household. Choose somebody else.",
	"household.problem.alreadySplit":    "This payment is already split with the household.",
	"household.problem.transactionGone": "This payment is gone. Split the cost on its own instead.",
	"household.notice.paymentChanged":   "The shared cost on Household was left as you saved it. Edit it there if the split should change.",
	"household.notice.paymentDeleted":   "The shared cost stays on Household, no longer linked to this payment.",
	"household.problem.paid":        "This was already paid.",
	"household.problem.debtChanged": "What is owed has changed since. Look at it again.",
	// %s = what is owed.
	"household.problem.tooMuch": "Enter at most %s, which is what is owed.",
	"household.problem.name":    "Enter a name.",
	// %s = the name.
	"household.problem.nameTaken": "Somebody in the household is already called %s.",
	// %s = the names of two shared costs.
	"household.rule.oneSplit": "“%s” and “%s” would both be the shared cost of one payment.",
	// %s = the name.
	"household.rule.name":  "Two people in the household would be called %s.",
	// %s = the name of the one who would be an owner again.
	"household.rule.owner": "Nobody would be an owner any more, so %s would be one without being asked. Make somebody an owner first.",
	"household.problem.role":      "Choose what this person can do.",
	// %s = the name of the only owner.
	"household.problem.lastOwner": "%s is the only owner. Make somebody else an owner first.",
	// %s = the name of the person who leaves.
	"household.problem.openDebts": "Settle up first. The open payments of %s would have nobody to pay them.",
	"household.problem.unclear":   "Correct or remove the shared costs that cannot be added up first.",
	"household.problem.account":   "This account is gone or archived. Choose another one.",
	"household.problem.dateStyle": "Choose a way to write dates from the list.",
	// %s = the name of the field.
	"household.problem.custom": "Check what you entered for %s.",
	// %d = the fewest characters.
	"household.problem.pinShort":  "Use at least %d characters.",
	"household.problem.pinSimple": "This PIN is easy to guess. Do not repeat a character or count up or down.",
	"household.problem.pinWrong":  "This is not the right PIN.",
	"household.problem.pinWait":   "Too many wrong tries. You can try again in %d min.",
}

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
