// SPDX-License-Identifier: MIT

package i18n

// acctGroupKeys are the section headings of every account picker, in the order
// pickers show them (see acctsort.Group).
var acctGroupKeys = Catalog{
	"acctGroup.bank":         "Bank accounts",
	"acctGroup.credit":       "Credit cards",
	"acctGroup.loans":        "Loans",
	"acctGroup.investments":  "Investments",
	"acctGroup.property":     "Property and vehicles",
	"acctGroup.other":        "Other accounts",
	"acctPicker.placeholder": "Choose an account",
	"acctPicker.search":      "Search accounts",
}

func init() {
	for key, value := range acctGroupKeys {
		english[key] = value
	}
}
