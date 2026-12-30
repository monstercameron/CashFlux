// SPDX-License-Identifier: MIT

package kerneltext

// wfpreset are the names and the texts of the ready-made automations of internal/wfpreset.
var wfpreset = texts{
	// C405 — ready-made automations + two more checklist templates.
	"wfpreset.title":                        "Ready-made automations",
	"wfpreset.lede":                         "Complete automations you can add in one click, then edit like any other.",
	"wfpreset.add":                          "Add this",
	"wfpreset.addAgain":                     "Added — add another",
	"wfpreset.added":                        "Added the \"%s\" automation. It is running.",
	"wfpreset.priceChange.name":             "Tell me when a subscription's price changes",
	"wfpreset.priceChange.desc":             "When a charge lands more than 15% above what that merchant normally bills, make a to-do to check it. Merchants with too little history are left alone.",
	"wfpreset.overdueBill.name":             "Turn a bill that comes due into a to-do",
	"wfpreset.overdueBill.desc":             "When a bill reaches its due date, add a to-do to pay it, so it leaves the calendar and joins the list you actually work.",
	"wfpreset.bigCharge.name":               "Flag big charges for review",
	"wfpreset.bigCharge.desc":               "When a charge over $500 is added, tag it for review and say so. Edit the amount after adding.",
	"wfpreset.monthlyRecon.name":            "Reconcile every month",
	"wfpreset.monthlyRecon.desc":            "Once a month, sort what the rules can sort, then add a to-do to match balances against statements.",
	"wfpreset.quarterlyAccounts.name":       "Update the accounts that do not sync",
	"wfpreset.quarterlyAccounts.desc":       "Every quarter, add a to-do to refresh the balances the app cannot see for itself — retirement, property, loans.",
	"wfpreset.budgetOver.name":              "Make a to-do for every budget that goes over",
	"wfpreset.budgetOver.desc":              "When a budget passes its limit, create a to-do for it so going over is something you decide about, not something you notice later.",
	"wfpreset.priceChange.task.title":       "Check the price change at {{txn_payee}}",
	"wfpreset.priceChange.task.notes":       "This charge was {{txn_abs}}; this merchant normally bills {{txn_payee_typical}}. Worth confirming whether the plan changed, and whether it is still worth it.",
	"wfpreset.overdueBill.task.title":       "Pay the bill that is due",
	"wfpreset.overdueBill.task.notes":       "A bill reached its due date. Pay it, then mark this done.",
	"wfpreset.bigCharge.notify.msg":         "Flagged a {{txn_abs}} charge from {{txn_payee}} for review.",
	"wfpreset.monthlyRecon.task.title":      "Reconcile last month",
	"wfpreset.monthlyRecon.task.notes":      "Match every account's balance to its statement, clear what has settled, and check that nothing is left uncategorized.",
	"wfpreset.quarterlyAccounts.task.title": "Update the accounts that do not sync",
	"wfpreset.quarterlyAccounts.task.notes": "Refresh balances for anything the app cannot see automatically — retirement, property, loans — so net worth is telling the truth.",
}
