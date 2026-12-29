// SPDX-License-Identifier: MIT

package kerneltext

// activity is what internal/kernel/activity says, and what would not add up after an Undo, by the check of
// internal/integrity that found it.
var activity = texts{
	"activity.problem.blocked": "This cannot be undone now. Close this change and open it again to see what is in the way.",

	// %s = account name.
	"activity.rule.balance": "The balance of “%s” could not be worked out any more.",
	// %s = budget name.
	"activity.rule.budget-limit": "The budget “%s” would have no amount.",
	// %s = payment name, %s = category name.
	"activity.rule.category-direction": "The payment “%s” would be in “%s”, which is a category for income.",
	// %s = payment name.
	"activity.rule.currency-mismatch": "“%s” would be in another currency than its account.",
	// %s = goal name.
	"activity.rule.goal-arithmetic": "The goal “%s” would have no target, or less than nothing saved.",
	// %s = payment name.
	"activity.rule.money-back-category": "“%s” is marked as money back, and would be a payment or in a category for income.",
	"activity.rule.net-worth":           "Your net worth could not be worked out any more.",
	// %s = payment name.
	"activity.rule.orphan-account": "The account of “%s” would be missing.",
	// %s = account name.
	"activity.rule.ownership-shares": "The shares of the owners of “%s” would not add up to 100%%.",
	// %s = bill name, %s = date.
	"activity.rule.paid-twice": "“%s” would have two payments for the one due on %s.",
	// %s = payment name.
	"activity.rule.pays-two-dates": "The payment “%s” would pay two due dates.",
	"activity.rule.reserved":       "Money would be set aside for a goal in an account that is gone.",
	// %s = payment name.
	"activity.rule.split-category": "“%s” is split into parts, and would have a category of its own as well.",
	// %s = payment name.
	"activity.rule.split-currency": "A part of “%s” would be in another currency than the whole.",
	// %s = payment name.
	"activity.rule.split-sum": "The parts of “%s” would not add up to the whole amount.",
	// %s = transfer name.
	"activity.rule.transfer-extras": "The transfer “%s” would have a category or something else that only a payment has.",
	// %s = transfer name.
	"activity.rule.transfer-legs-disagree": "The two sides of the transfer “%s” would not be the same amount.",
	// %s = transfer name.
	"activity.rule.transfer-mismatch": "The sides of the transfer “%s” would not belong together.",
	// %s = transfer name.
	"activity.rule.transfer-orphan": "The transfer “%s” would have only one of its two sides.",
}
