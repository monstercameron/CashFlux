// SPDX-License-Identifier: MIT

package i18n

var loanTermKeys = Catalog{
	"loans.leftOfTerm": "%d of %d payments are left, counted from the start in %s.",
	"loans.pastTerm":   "This loan started in %s, so its term is over, but a balance is still owed. Check the term.",
}

func init() {
	for key, value := range loanTermKeys {
		english[key] = value
	}
}
