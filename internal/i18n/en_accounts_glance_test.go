// SPDX-License-Identifier: MIT

package i18n

import "testing"

func TestAccountsGlanceKeysRegistered(t *testing.T) {
	required := []string{
		"accountsGlance.eyebrow",
		"accountsGlance.pillCurrent",
		"accountsGlance.pillStaleOne",
		"accountsGlance.pillStaleMany",
		"accountsGlance.pillNegative",
		"accountsGlance.kpiAvailable",
		"accountsGlance.kpiAssets",
		"accountsGlance.kpiDebt",
		"accountsGlance.kpiFreshness",
		"accountsGlance.detailsLabel",
		"accountsGlance.typeBill",
		"accountsGlance.typeRevolving",
		"accountsGlance.typeLoan",
		"accountsGlance.typeMortgage",
		"accountsGlance.typeRetirement",
		"accountsGlance.typeInvest",
		"accountsGlance.typeHeld",
		"accountsGlance.specPayment",
		"accountsGlance.specAPR",
		"accountsGlance.specDue",
		"accountsGlance.specCreditUsed",
		"accountsGlance.sortLabel",
		"accountsGlance.sortAria",
		"accountsGlance.sortAttention",
		"accountsGlance.sortType",
		"accountsGlance.sortBalanceDesc",
		"accountsGlance.sortBalanceAsc",
		"accountsGlance.sortName",
		"accountsGlance.sortDue",
		"accountsGlance.sortAPRDesc",
		"accountsGlance.sortStaleOldest",
	}
	for _, k := range required {
		if got := english[k]; got == "" {
			t.Errorf("missing English catalog entry %q", k)
		}
	}
}
