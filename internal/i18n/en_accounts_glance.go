// SPDX-License-Identifier: MIT

package i18n

// accountsGlanceKeys holds plain-English copy for the glanceable Accounts
// redesign: status hero eyebrow, status pills, 4-KPI strip, asset composition
// bar, and labelled row Details toggle. Merged into the English catalog in init.
var accountsGlanceKeys = Catalog{
	"accountsGlance.eyebrow":           "Accounts at a glance",
	"accountsGlance.pillCurrent":       "Balances current",
	"accountsGlance.pillStaleOne":      "1 balance needs update",
	"accountsGlance.pillStaleMany":     "%d balances need update",
	"accountsGlance.pillNegative":      "Net worth negative",
	"accountsGlance.pillNeutral":       "Getting started",
	"accountsGlance.mixAria":           "Asset composition by liquidity",
	"accountsGlance.kpiAvailable":      "Available cash",
	"accountsGlance.kpiAvailableSub":   "Spendable right now",
	"accountsGlance.kpiAssets":         "Total assets",
	"accountsGlance.kpiAssetsSubOne":   "1 asset account",
	"accountsGlance.kpiAssetsSubMany":  "%d asset accounts",
	"accountsGlance.kpiDebt":           "Total liabilities",
	"accountsGlance.kpiDebtSubNone":    "No debt accounts",
	"accountsGlance.kpiDebtSubRatio":   "%d%% of total assets · %d accounts",
	"accountsGlance.kpiDebtSubOne":     "%d%% of total assets · 1 account",
	"accountsGlance.kpiFreshness":      "Balance freshness",
	"accountsGlance.kpiFreshAll":       "All current",
	"accountsGlance.kpiFreshRatio":     "%d / %d",
	"accountsGlance.kpiFreshSubAll":    "All %d accounts up to date",
	"accountsGlance.kpiFreshSubOne":    "1 account needs a balance check",
	"accountsGlance.kpiFreshSubMany":   "%d accounts need a balance check",
	"accountsGlance.detailsLabel":      "Details",
	"accountsGlance.detailsHideLabel":  "Hide",

	// Account-type archetype pills & inline type-specific specs.
	"accountsGlance.typeBill":          "Monthly bill",
	"accountsGlance.typeRevolving":     "Monthly statement",
	"accountsGlance.typeLoan":          "Installment loan",
	"accountsGlance.typeMortgage":      "Mortgage",
	"accountsGlance.typeRetirement":    "Retirement",
	"accountsGlance.typeInvest":        "Investment",
	"accountsGlance.typeHeld":          "Estimated value",
	"accountsGlance.specPayment":       "%s/mo",
	"accountsGlance.specMinPayment":    "Min %s/mo",
	"accountsGlance.specAPR":           "%s%% APR",
	"accountsGlance.specAPY":           "%s%% APY",
	"accountsGlance.specDue":           "Due %s",
	"accountsGlance.specTermYears":     "%d yr term",
	"accountsGlance.specTermMonths":    "%d mo term",
	"accountsGlance.specMonthlySave":   "+%s/mo saved",
	"accountsGlance.specCreditUsed":    "%d%% of %s",

	// Accounts list sort selector in the command toolbar.
	"accountsGlance.sortLabel":       "Sort",
	"accountsGlance.sortAria":        "Sort accounts by",
	"accountsGlance.sortAttention":   "Needs attention",
	"accountsGlance.sortType":        "Account type",
	"accountsGlance.sortBalanceDesc": "Balance: high to low",
	"accountsGlance.sortBalanceAsc":  "Balance: low to high",
	"accountsGlance.sortName":        "Name (A–Z)",
	"accountsGlance.sortDue":         "Due date",
	"accountsGlance.sortAPRDesc":     "Interest rate (APR)",
	"accountsGlance.sortStaleOldest": "Least recently updated",
}

func init() {
	for k, v := range accountsGlanceKeys {
		english[k] = v
	}
}
