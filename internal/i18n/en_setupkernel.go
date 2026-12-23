// SPDX-License-Identifier: MIT

package i18n

// setupKernelKeys say why the kernel refused an answer of the first-run setup.
var setupKernelKeys = Catalog{
	"setup.problem.currency":      "Choose a currency from the list.",
	"setup.problem.currencyFixed": "Amounts or exchange rates are already saved in this currency. Change it in Settings, where they are converted.",
	"setup.problem.weekStart":     "Choose Sunday, Monday or Saturday.",
	"setup.problem.step":          "This is not a step you can skip.",
	"setup.problem.own":           "Something was added or changed since you read this. Look again at what goes away, then decide.",
	"setup.problem.noSample":      "The sample household is gone already.",
	"setup.problem.notEmpty":      "Something is recorded in this household already, so the sample household was not loaded over it.",
}

func init() {
	for key, text := range setupKernelKeys {
		english[key] = text
	}
}
