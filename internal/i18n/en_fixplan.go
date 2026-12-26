// SPDX-License-Identifier: MIT

package i18n

// fixplanKeys holds the English wording for problem codes from internal/kernel/fixplan.
var fixplanKeys = Catalog{
	"fixplan.problem.step":   "This step is not a question that can be answered.",
	"fixplan.problem.answer": "Choose one of the answers offered for this step.",
	"fixplan.problem.plan":   "Choose one of the known plans.",
}

func init() {
	for k, v := range fixplanKeys {
		english[k] = v
	}
}
