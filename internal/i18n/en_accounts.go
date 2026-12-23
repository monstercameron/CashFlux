// SPDX-License-Identifier: MIT

package i18n

// accountsProblemKeys holds the wording of the problem codes from internal/kernel/accounts.
var accountsProblemKeys = Catalog{
	"accounts.problem.hasTransactions":  "This account still has transactions. Archive it to keep the history, or move or delete those transactions first.",
	"accounts.problem.defaultArchived":  "Archived accounts cannot be a default account.",
	"accounts.problem.groupName":        "Give the group a name.",
	"accounts.problem.institutionName":  "Give the institution a name.",
	"accounts.problem.institutionColor": "Pick the colour again. It has to be a hex value such as #7c83ff.",
	"accounts.problem.missing":          "Fill this in.",
	"accounts.problem.unusable":         "Check this value. It cannot be used as it is.",
	"accounts.problem.range":            "Use a number from %d to %d.",
	"accounts.problem.negative":         "This cannot be less than zero.",
	"accounts.problem.shares":           "The shares add up to %d%%. They have to add up to 100%%.",
	"accounts.problem.handleTaken":      "The account %s already uses this formula name. Pick another one.",
	"accounts.problem.custom":           "Check the value of %s.",
	"accounts.problem.currencyFixed":    "The currency cannot change any more, because there are amounts recorded in it.",
	"accounts.problem.kindFixed":        "This account has transactions, so it cannot change between something you own and something you owe.",
	"accounts.problem.archived":         "%s is archived. Restore it first.",
	"accounts.problem.futureBalance":    "Pick today or an earlier day.",
	"accounts.problem.notOnStatement":   "%s cannot be ticked here. It is not a transaction of this account.",
	"accounts.problem.difference":       "The ticked transactions do not match the statement yet. The difference is %s.",
	"accounts.problem.sameAccount":      "Choose two different accounts.",
	"accounts.problem.noCash":           "%s only has a value. Money cannot be moved into it or out of it.",
	"accounts.problem.noRate":           "There is no exchange rate from %s to %s. Enter the amount that arrived.",
	"accounts.problem.debtUnclear":      "Some entries do not show whether they were money in or money out. Choose which balance is right.",
	"accounts.problem.debtChecked":      "This would change a balance that was already checked. Choose the balance the account shows now.",
	"accounts.problem.debtRange":        "An amount on this account is too large to work with.",
	"accounts.problem.noCopy":           "Nothing was changed, because a copy of your data could not be saved first.",
	"accounts.problem.notPositive":      "Enter an amount of more than zero.",
	"workflows.sweepTransfer":           "Surplus sweep",
	"workflows.roundUpTransfer":         "Round-up savings",
	"accounts.problem.accountGone":      "One of its accounts is gone. Remove this rule.",
	"accounts.problem.notSpendable":     "%s does not hold cash, so nothing can be moved out of it like this.",
	"accounts.problem.otherCurrency":    "Choose two accounts with the same currency.",
	"accounts.problem.balanceUnknown":   "The balance of %s cannot be worked out, so nothing is suggested.",
	"accounts.problem.reservedUnknown":  "It is not clear how much of %s is set aside for goals, so nothing is suggested. Check the exchange rates.",
	"accounts.problem.automaticAccount": "The monthly transfer did not run, because one of its accounts cannot be used. Choose another one under Workflows.",
	"accounts.problem.fileEmpty":        "That file is empty, so it cannot be attached.",
	"accounts.problem.fileTooLarge":     "That file is too large to attach. The limit is %d MB.",
	"accounts.problem.fileUnnamed":      "That file has no name, so it cannot be attached.",
	"accounts.problem.fileType":         "That kind of file cannot be attached. Use a PDF or an image.",
	"accounts.problem.fileNoRoom":       "There is no room left on this device. Free some space and try again.",
	"accounts.notice.reopened":          "The match of %s with your %s statement is open again, because one of its entries changed.",
	"accounts.renewalTitle":             "Renew %s",
	"accounts.renewalUnnamed":           "Renew a document",
	"accounts.renewalNotes":             "This document runs out soon. The task completes itself when you file a newer one with the same name.",
	"accounts.problem.automaticRate":    "The monthly transfer did not run, because there is no exchange rate from %s to %s.",
}

func init() {
	for k, v := range accountsProblemKeys {
		english[k] = v
	}
}
