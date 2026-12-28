// SPDX-License-Identifier: MIT

package recurring

import (
	"cmp"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// beside is what Choices.Beside needs of the household.
type beside struct {
	accounts []domain.Account
	items    []domain.Recurring
	rates    currency.Rates
	today    time.Time
}

// Beside is what the loan or card of a draft asks for itself each month when the draft would come on top of it,
// and false when the bill would stand for that payment. The form says so before somebody saves a part of the
// payment as a second bill: from the amounts alone, nobody can tell the two apart.
func (c Choices) Beside(d Draft) (money.Money, bool) {
	at := slices.IndexFunc(c.beside.items, func(item domain.Recurring) bool { return item.ID == d.ID })
	item := domain.Recurring{ID: d.ID, CreatedAt: c.beside.today}
	if at >= 0 && c.beside.items[at].Amount == d.Amount {
		item = c.beside.items[at]
	}
	// A bill without a name or a day yet, or one that is paused, is judged as it will be.
	item.Label, item.NextDue, item.Paused = cmp.Or(d.Name, d.ID), d.NextDue, false
	if item.NextDue.IsZero() {
		item.NextDue = c.beside.today
	}
	item.Amount, item.Cadence, item.AccountID = d.Amount, d.Cadence, d.AccountID
	item.PaysAccountID, item.PaysNoDebt = d.PaysAccountID, d.PaysNoDebt
	others := slices.DeleteFunc(slices.Clone(c.beside.items), func(other domain.Recurring) bool { return other.ID == d.ID })
	payers := bills.PayersOf(c.beside.accounts, append(others, item), c.beside.rates)
	debt, _ := payers.Debt(d.ID)
	return payers.Beside(debt)
}
