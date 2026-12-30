// SPDX-License-Identifier: MIT

package kerneltext

// allocation is why internal/kernel/allocation refused a plan for spare money.
var allocation = texts{
	"allocation.problem.amount": "Enter an amount above zero.",
	"allocation.problem.from":   "Choose a checking, savings or cash account in use to take the money from.",
	// %s = name of the account, %s = amount.
	"allocation.problem.free":    "“%s” only has %s that is free. The rest is set aside, waits to be transferred or is needed for bills.",
	"allocation.problem.fixed":   "The amounts you chose come to more than there is, or more than a place can take. Lower one of them.",
	"allocation.problem.nothing": "Nothing would move with this. Enter another amount, or change the places it can go to.",
	"allocation.problem.weights": "Choose at least one thing to count.",
	"allocation.problem.points":  "Enter points from 0 to 100 for every kind of place.",
	"allocation.problem.most":    "Enter a limit above zero in your main currency.",
	"allocation.problem.mix":     "Choose one of the listed ways to share money out.",
	"allocation.problem.mixName": "Enter a name that you do not use yet.",
}
