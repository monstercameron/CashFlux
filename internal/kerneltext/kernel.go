// SPDX-License-Identifier: MIT

package kerneltext

// kernel is what any page can meet when it saves something.
var kernel = texts{
	"kernel.noFiles":            "This browser does not let CashFlux keep files. Check whether it blocks storage for this site.",
	"kernel.openElsewhere":      "CashFlux is open in another window. Close it there and try again.",
	"kernel.notSaved":           "This is done, but not saved on this device yet. Keep CashFlux open until it is.",
	"kernel.conflict":           "Someone changed this while you were editing. Nothing was saved. Open it again to see the latest.",
	"kernel.notFound":           "This no longer exists. It may have been deleted on another device.",
	"kernel.forbidden":          "You can look at this household's records, but not change them.",
	"kernel.unread":             "CashFlux could not read who may change this household, so nothing can be changed right now. Try again, or reload the page.",
	"kernel.busy":               "Your records are being updated. Please try again in a moment.",
	"kernel.problem.unreadable": "Something saved that this needs can't be read any more, so nothing was changed. Settings names it under “Check the records”.",
	"kernel.overflow":           "The amounts are too large to add up. Check for a mistake in the balances or exchange rates.",
	"kernel.failed":             "That didn't work and nothing was saved. Please try again.",

	"kernel.problem.long":   "This text is too long. Use at most %d characters.",
	"kernel.problem.unseen": "This name has nothing that can be seen. Write it with letters.",
	"kernel.problem.day":    "Check the year of this date. It has to be from %d to %d.",

	// Why something cannot be undone.
	"kernel.undo.noValues":     "This can't be undone, because the values from before were not kept.",
	"kernel.undo.tooOld":       "This can't be undone any more. The values from before are kept for 90 days.",
	"kernel.undo.inUse":        "This can't be undone, because something else still uses it.",
	"kernel.undo.changedSince": "This can't be undone, because it has changed since.",
	"kernel.undo.onlyNow":      "You can only undo this here.",
}
