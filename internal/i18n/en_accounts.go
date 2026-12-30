// SPDX-License-Identifier: MIT

package i18n

// accountsProblemKeys holds the wording of the problem codes from internal/kernel/accounts.
var accountsProblemKeys = Catalog{
	"accounts.debtRepairCopy": "Before debts were corrected",
	"accounts.debtLateCopy":   "Before entries from another device were corrected",
	"accounts.debtRaised":     "%s now shows %s instead of %s, because purchases had lowered it.",
	"accounts.debtLowered":    "%s now shows %s instead of %s, because payments had raised it.",
	"accounts.debtMoreOne":    "%d more debt changed as well, see Accounts.",
	"accounts.debtMore":       "%d more debts changed as well, see Accounts.",
	"accounts.debtMonthsOne":  "The spending or income of %d month counts differently now.",
	"accounts.debtMonths":     "The spending or income of %d months counts differently now.",
	"accounts.debtFailed":     "%s could not be corrected, so its balance can still be wrong. CashFlux tries again when you open it the next time.",
	"accounts.debtFailedTwo":  "%s and %s could not be corrected, so their balances can still be wrong. CashFlux tries again when you open it the next time.",
	"accounts.debtFailedMore": "%s and %d more debts could not be corrected, so their balances can still be wrong. CashFlux tries again when you open it the next time.",
	"accounts.debtCopy":       "Settings has a copy of your data from before.",
}

func init() {
	for k, v := range accountsProblemKeys {
		english[k] = v
	}
}
