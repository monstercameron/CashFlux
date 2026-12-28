// SPDX-License-Identifier: MIT

package kerneltext

// events is what internal/kernel/events says.
var events = texts{
	"events.add":  "Add event",
	"events.edit": "Edit",
	// Problem codes from internal/kernel/events.
	"events.problem.name":            "Give the event a name.",
	"events.problem.firstDay":        "Choose the first day.",
	"events.problem.lastDay":         "The last day can't be before %s.",
	"events.problem.planned":         "Enter what the event may cost, or leave it blank.",
	"events.problem.plannedCurrency": "Add an exchange rate for this currency first.",
	"events.problem.tooLarge":        "That amount is too large. Enter a smaller amount.",
}
