// SPDX-License-Identifier: MIT

package i18n

// baseCurrencyKeys are the words for another main currency: the question, and what changes with it.
var baseCurrencyKeys = Catalog{
	"settings.baseRatePrompt": "What is 1 %s worth in %s?",
	"settings.baseConfirm":    "Change the main currency to %s? This changes with it. Accounts, transactions, budgets and goals keep their own currency.",
	"settings.baseConfirmBtn": "Change to %s",
	"settings.baseRateMove":   "1 %s: %s %s before, %s %s after",
	"settings.baseRateNew":    "1 %s: %s %s",
	"settings.baseAmountMove": "%s: %s before, %s after",
	"settings.baseMissing":    "Without an exchange rate, and so left out of totals: %s",
	"settings.rateRemoved":    "The exchange rate for %s is removed. Amounts in it are left out of totals.",

	"settings.baseAmount.income":          "Monthly income",
	"settings.baseAmount.paycheck":        "The least that counts as pay",
	"settings.baseAmount.flexible":        "Flexible budget",
	"settings.baseAmount.large":           "Alert: large transaction",
	"settings.baseAmount.low":             "Alert: low balance",
	"settings.baseAmount.pay":             "Alert: pay came in",
	"settings.baseAmount.unusual":         "Alert: unusual charge",
	"settings.baseAmount.sweepKeep":       "Kept back before spare money moves",
	"settings.baseAmount.roundUpStep":     "Step for rounding up",
	"settings.baseAmount.retirementAdd":   "Retirement: added each year",
	"settings.baseAmount.retirementSpend": "Retirement: spent each year",
	"settings.baseAmount.keep":            "Cash to have at all times",
	"settings.baseAmount.divide":          "Allocate: amount to divide",
	"settings.baseAmount.divideKeep":      "Allocate: held back",
	"settings.baseAmount.divideMost":      "Allocate: the most for one place",
	"settings.baseAmount.debtExtra":       "Debt payoff: extra each month",
	"settings.baseAmount.taxLast":         "Taxes: tax of last year",
	"settings.baseAmount.taxIncome":       "Taxes: income of last year",
	"settings.baseAmount.taxPaid":         "Taxes: paid ahead this year",
	"settings.baseAmount.viewLimit":       "Saved view %s: tell me from",
	"settings.baseAmount.viewFrom":        "Saved view %s: amounts from",
	"settings.baseAmount.viewTo":          "Saved view %s: amounts up to",
	"settings.baseAmount.planStart":       "Plan %s: it begins with",
	"settings.baseAmount.planItem":        "Plan %s: %s",
	"settings.baseAmount.essential":       "Goal %s: what you need in a month",
}

func init() {
	for key, text := range baseCurrencyKeys {
		english[key] = text
	}
}
