// SPDX-License-Identifier: MIT

package recurringview

import (
	"cmp"

	"github.com/monstercameron/CashFlux/internal/domain"
)

// AmountCurrency returns the currency in which the form of a recurring item takes its amount: that
// of the chosen account, because the account is where it is booked. As long as the item stays on its
// account it keeps its own currency, so that opening and saving a form never changes what an amount
// means. An item without an account or currency uses the household's.
func AmountCurrency(itemCurrency, itemAccountID, accountID string, accounts []domain.Account, household string) string {
	if itemCurrency != "" && accountID == itemAccountID {
		return itemCurrency
	}
	for _, a := range accounts {
		if a.ID == accountID && a.Currency != "" {
			return a.Currency
		}
	}
	return cmp.Or(itemCurrency, household)
}
