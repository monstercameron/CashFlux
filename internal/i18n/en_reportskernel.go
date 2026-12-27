// SPDX-License-Identifier: MIT

package i18n

// reportsKernelKeys holds the wording for the codes internal/kernel/reports reports. None of them takes
// an argument, so a percent sign stands alone.
var reportsKernelKeys = Catalog{
	"reports.problem.name":     "Enter a name for the report.",
	"reports.problem.rate":     "Enter a rate above 0% and below 100%.",
	"reports.problem.amount":   "Enter an amount of zero or more.",
	"reports.problem.tooLarge": "That amount is too large. Enter a smaller amount.",
	"reports.problem.category": "Choose income categories from the list.",
}

func init() {
	for key, text := range reportsKernelKeys {
		english[key] = text
	}
}
