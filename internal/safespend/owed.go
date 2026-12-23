// SPDX-License-Identifier: MIT

package safespend

import (
	"fmt"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/accountkind"
	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/domain"
)

// Owed are the payments nobody has dealt with that have to come out of cash by the end of the month.
type Owed struct {
	// Late are those whose day has passed. An item that is behind is listed once, however many due
	// dates it missed; bills.Outstanding says why.
	Late []bills.Bill
	// Open are due from today until the last day of the month, every due date by itself. Before them are the
	// payments of debts whose day has passed and that are not late yet; see bills.Bill.Waiting.
	Open []bills.Bill
}

// All returns the late bills and the open ones.
func (o Owed) All() []bills.Bill { return slices.Concat(o.Late, o.Open) }

// Owe lists what is owed. Whatever is charged to a card or to another account that holds no cash is
// left out: it takes cash when the card is paid, and that payment is due by itself. An item that
// names no account counts as paid from cash.
func Owe(accounts []domain.Account, recurring []domain.Recurring, settled bills.Settled, today time.Time) (Owed, error) {
	if settled == nil {
		settled = func(string, time.Time) (bool, error) { return false, nil }
	}
	if err := fits(accounts, recurring); err != nil {
		return Owed{}, err
	}
	due, err := bills.Outstanding(accounts, recurring, settled, today, Until(today))
	if err != nil {
		return Owed{}, err
	}
	elsewhere := map[string]bool{}
	for _, account := range accounts {
		if !accountkind.Counts(account) || accountkind.Of(account, today) != accountkind.Cash {
			elsewhere[account.ID] = true
		}
	}
	charged := map[string]bool{}
	for _, item := range recurring {
		charged[bills.RecurringBill(item.ID)] = elsewhere[item.AccountID]
	}
	var out Owed
	for _, bill := range due {
		switch {
		case charged[bill.AccountID]:
		case bill.DaysUntil < 0:
			out.Late = append(out.Late, bill)
		default:
			out.Open = append(out.Open, bill)
		}
	}
	return out, nil
}

// fits refuses amounts that have no opposite, because a bill states its amount without a sign.
func fits(accounts []domain.Account, recurring []domain.Recurring) error {
	for _, account := range accounts {
		if _, err := account.MinPayment.AbsChecked(); err != nil {
			return fmt.Errorf("safespend: minimum payment of %s: %w", account.ID, err)
		}
	}
	for _, item := range recurring {
		if _, err := item.Amount.AbsChecked(); err != nil {
			return fmt.Errorf("safespend: amount of %s: %w", item.ID, err)
		}
	}
	return nil
}
