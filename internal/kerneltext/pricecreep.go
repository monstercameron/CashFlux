// SPDX-License-Identifier: MIT

package kerneltext

// pricecreep is what the app says about a price that went up, and the to-do about it.
var pricecreep = texts{
	"pricecreep.taskTitle":         "Review the price of %s",
	"pricecreep.taskNotes":         "%s has gone up from its expected price. Cancel it, ask about a lower price, or accept the increase.",
	"pricecreep.acceptedAndRaised": "Updated %s to %s and raised its budget.",

	// --- XC5 price-creep accept flow ---
	"pricecreep.acceptTitle":    "Accept the new price?",
	"pricecreep.crept":          "%s was set at %s but now charges about %s.",
	"pricecreep.impactBefore":   "%s budget: %d%% used now.",
	"pricecreep.impactAfter":    "After the increase: %d%% used.",
	"pricecreep.impactNoBudget": "This bill isn't in a budget yet.",
	"pricecreep.acceptPrice":    "Accept new price",
	"pricecreep.acceptAndRaise": "Accept and raise the budget",
	"pricecreep.makeTask":       "Make it a task to cancel",
	"pricecreep.cancel":         "Not now",
	"pricecreep.accepted":       "Updated %s to %s.",
	"pricecreep.taskCreated":    "Added a task to cancel or downgrade %s.",
	// Notice line on /recurring naming the drift, with the Review action beside it.
	"pricecreep.noticeLine": "%s has gone up: set at %s, now charging about %s.",
	"pricecreep.review":     "Review",
	// Collapsed summary when several bills crept at once (one line, not a wall).
	"pricecreep.summaryLine": "%d bills have gone up since their prices were set.",
	"pricecreep.showAll":     "Review them",
}
