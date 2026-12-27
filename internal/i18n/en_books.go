// SPDX-License-Identifier: MIT

package i18n

// booksKeys holds the wording of the data health findings that say the books do not tie out.
var booksKeys = Catalog{
	// Shown in place of all other findings when the check itself could not run.
	"health.unreadable": "Some of your records could not be read, so your data could not be checked.",
	// %s = account name, what the app shows, what its opening balance and entries come to.
	"health.balance": "\"%s\" shows a balance of %s, but its opening balance and entries add up to %s.",
	// %s = what the app shows, what the accounts add up to.
	"health.netWorth": "Your net worth does not match your accounts: %s against %s. A missing exchange rate can cause this.",
	// %s = account name.
	"health.ownership": "The shares of the people who own \"%s\" do not add up to 100%%.",
	// %s = transaction description.
	"health.splitCurrency": "\"%s\" is split into lines in different currencies, so the lines can't be added up.",
	// %s = transaction description.
	"health.transferMismatch": "\"%s\" is marked as one transfer with entries that don't belong together.",
	// %s = transaction description, amount.
	"health.transferUnlinked": "\"%s\" (%s) is a transfer, but the entry in the other account is not marked as one, so it counts as income or spending.",
	// %s = bill name, number of payments.
	"health.paidTwice": "\"%s\" has %d payments for the same due date.",
	// %s = transaction description, number of due dates.
	"health.paysTwoDates": "\"%s\" counts as the payment for %d due dates.",
	// %s = account name, what the goals set aside, what the account has.
	"health.reserved":          "Your goals set aside %[2]s in \"%[1]s\", which has %[3]s.",
	"health.reservedAccount":   "A goal sets money aside in an account that no longer exists.",
	"health.transferExtras":    "\"%s\" is a transfer that still carries a category, bill or money-back mark.",
	"health.splitCategory":     "\"%s\" is split into parts and still carries a separate category of its own.",
	"health.categoryDirection": "\"%s\" is spending filed in an income category.",
	"health.moneyBackCategory": "\"%s\" is marked as money back in an income category or on outgoing money.",
}

func init() {
	for k, v := range booksKeys {
		english[k] = v
	}
}
