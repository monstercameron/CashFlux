// SPDX-License-Identifier: MIT

package i18n

// recurringKernelKeys holds the wording for the codes internal/kernel/recurring reports.
var recurringKernelKeys = Catalog{
	// %s = currency code.
	"recurring.cadenceFourWeeks":  "Every 4 weeks",
	"recurring.cadenceTwiceAYear": "Twice a year",
	// The note on a payment that is booked on another day than it was due. %s = date.
	"recurring.paymentFor": "Payment for %s",
	// Read from the form before the kernel is asked.
	"recurring.problem.date": "Choose a date from the calendar.",
}

func init() {
	for key, text := range recurringKernelKeys {
		english[key] = text
	}
}
