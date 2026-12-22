// SPDX-License-Identifier: MIT

package i18n

// accountsProblemKeys holds the wording of the problem codes from internal/kernel/accounts.
var accountsProblemKeys = Catalog{
	"accounts.problem.hasTransactions":  "This account still has transactions. Archive it to keep the history, or move or delete those transactions first.",
	"accounts.problem.defaultArchived":  "Archived accounts cannot be a default account.",
	"accounts.problem.groupName":        "Give the group a name.",
	"accounts.problem.institutionName":  "Give the institution a name.",
	"accounts.problem.institutionColor": "Pick the colour again. It has to be a hex value such as #7c83ff.",
}

func init() {
	for k, v := range accountsProblemKeys {
		english[k] = v
	}
}
