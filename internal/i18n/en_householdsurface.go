// SPDX-License-Identifier: MIT

package i18n

// householdSurfaceKeys holds the English strings for the redesigned /household
// people-ledger surface: the hero (household net worth + figure chips + the
// plain-English takeaway), the roster rows, and the per-person analytics tab.
// Merged via init so this file does not touch en.go.
var householdSurfaceKeys = Catalog{
	"household.heroTitle":     "Your household",
	"household.heroLabel":     "Household net worth",
	"household.peopleOne":     "1 person",
	"household.peopleN":       "%d people",
	"household.baseSuffix":    "%s base",
	"household.chipShared":    "Shared pot",
	"household.chipPeople":    "People",
	"household.rosterTitle":   "Who's in the house",
	"members.worthLabel":      "net worth",
	"members.spentSub":        "spent %s this month",
	"members.pinBadge":        "PIN set",
	"members.menuAria":        "Member actions",
	"household.byPersonTitle": "Where each person stands",
	"members.netWorthTake":    "Net worth by person.",
	"members.spendTake":       "Who spent what this month.",
	"members.incomeTake":      "Who got what this month.",
	"members.customLegend":    "Your fields",
}

func init() {
	for k, v := range householdSurfaceKeys {
		english[k] = v
	}
}
