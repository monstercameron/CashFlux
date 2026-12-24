// SPDX-License-Identifier: MIT

package i18n

// dupeScopeKeys holds the strings for account-scoped duplicate review (C688).
// Merged via init so this file never touches en.go.
var dupeScopeKeys = Catalog{
	// Shown on each group, because "same day, same amount, same description" is
	// only a duplicate WITHIN one account, and the reader should see which.
	"duplicates.onAccount": "on %s",
}

func init() {
	for k, v := range dupeScopeKeys {
		english[k] = v
	}
}
