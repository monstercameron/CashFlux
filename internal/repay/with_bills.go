// SPDX-License-Identifier: MIT

package repay

import (
	"cmp"
	"slices"

	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
)

// WithBills returns accounts in which a card has the day and the amount of the bills that pay it when nobody saved its
// own: without them nobody could say which due date a payment is for. lent has the ids of those cards (Household.Lent).
func WithBills(accounts []domain.Account, items []domain.Recurring, rates currency.Rates) (out []domain.Account, lent map[string]bool) {
	payers := bills.PayersOf(accounts, items, rates)
	out, lent = slices.Clone(accounts), map[string]bool{}
	for i := range out {
		card := &out[i]
		list := payers.Covering(card.ID)
		if !card.Type.IsRevolving() || hasBill(*card) || len(list) == 0 {
			continue
		}
		if card.MinPayment.IsZero() {
			each, err := payers.EachMonth(card.ID, card.Currency, rates)
			if err != nil {
				continue // there is no exchange rate
			}
			card.MinPayment = each
		}
		card.DueDayOfMonth = cmp.Or(card.DueDayOfMonth, list[0].NextDue.Day())
		lent[card.ID] = true
	}
	return out, lent
}
