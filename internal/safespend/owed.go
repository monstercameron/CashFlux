// SPDX-License-Identifier: MIT

package safespend

import (
	"fmt"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/accountkind"
	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// Owed are the payments nobody has dealt with that have to come out of cash by the end of the month.
type Owed struct {
	// Late are those whose day has passed. An item that is behind is listed once, however many due
	// dates it missed; bills.Outstanding says why.
	Late []bills.Bill
	// Open are due from today until the last day of the month, every due date by itself. Before them are the
	// payments of debts whose day has passed and that are not late yet; see bills.Bill.Waiting.
	Open []bills.Bill
	// Each is what bills bring to a debt in a month after this one, by the id of the debt and in its
	// currency; see Household.EachMonth. Nil for a caller that asks about this month only.
	Each map[string]money.Money
}

// All returns the late bills and the open ones.
func (o Owed) All() []bills.Bill { return slices.Concat(o.Late, o.Open) }

// Owe lists what is owed. Whatever is charged to a card or to another account that holds no cash is
// left out: it takes cash when the card is paid, and that payment is due by itself. An item that
// names no account counts as paid from cash.
func Owe(accounts []domain.Account, recurring []domain.Recurring, settled bills.Settled, today time.Time, rates currency.Rates) (Owed, error) {
	if settled == nil {
		settled = func(string, time.Time) (bool, error) { return false, nil }
	}
	if err := fits(accounts, recurring); err != nil {
		return Owed{}, err
	}
	due, err := bills.Outstanding(accounts, recurring, settled, today, Until(today), rates)
	if err != nil {
		return Owed{}, err
	}
	due = fromCash(due, accounts, recurring, today)
	var out Owed
	for _, bill := range due {
		if bill.DaysUntil < 0 {
			out.Late = append(out.Late, bill)
		} else {
			out.Open = append(out.Open, bill)
		}
	}
	return out, nil
}

// NextDays is how many days after Until Home looks ahead for bills that follow right after the
// period ends.
const NextDays = 7

// Next lists the unpaid bills of the view paid from cash whose due date falls in the NextDays days after
// Until(today), soonest first. One whose payment is entered for a day falls on that day.
func (h Household) Next() ([]bills.Bill, error) {
	settled := h.Settled
	if settled == nil {
		settled = func(string, time.Time) (bool, error) { return false, nil }
	}
	accounts, view := h.household()
	if err := fits(accounts, h.Recurring); err != nil {
		return nil, err
	}
	first := Until(h.Today).AddDate(0, 0, 1)
	last := Until(h.Today).AddDate(0, 0, NextDays)
	var out []bills.Bill
	for _, bill := range bills.OccurrencesWithin(accounts, h.Recurring, first, last, h.Rates) {
		named := bill.Named()
		done, err := settled(bill.AccountID, named)
		if err != nil {
			return nil, err
		}
		if !done && bill.AnchorAccountID != "" && bill.AnchorAccountID != bill.AccountID {
			done, err = settled(bill.AnchorAccountID, named)
			if err != nil {
				return nil, err
			}
		}
		if !done {
			out = append(out, bill)
		}
	}
	out = fromCash(view.Of(out), accounts, h.Recurring, h.Today)
	out, err := bills.Left(out, h.Rest)
	if err != nil {
		return nil, err
	}
	for _, bill := range view.Of(slices.Clone(h.Entered)) {
		if !bill.DueDate.Before(first) && !bill.DueDate.After(last) {
			out = append(out, bill)
		}
	}
	return bills.Sorted(out), nil
}

// fromCash leaves out the bills that are charged to an account that holds no cash.
func fromCash(due []bills.Bill, accounts []domain.Account, recurring []domain.Recurring, today time.Time) []bills.Bill {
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
	return slices.DeleteFunc(due, func(bill bills.Bill) bool { return charged[bill.AccountID] })
}

// EachMonth returns what bills bring to each debt in a month after this one: a twelfth of what they come
// to in the year that begins with the next month, rounded down, so that a bill of every month counts in
// full. What has no exchange rate is left out, as in Saving.
func (h Household) EachMonth() (map[string]money.Money, error) {
	first := Until(h.Today).AddDate(0, 0, 1)
	due := bills.OccurrencesWithin(h.Accounts, h.Recurring, first, first.AddDate(1, 0, -1), h.Rates)
	out := map[string]money.Money{}
	for _, bill := range fromCash(due, h.Accounts, h.Recurring, h.Today) {
		i := slices.IndexFunc(h.Accounts, func(a domain.Account) bool { return a.ID == pays(bill) && a.IsLiability() })
		if i < 0 {
			continue
		}
		debt := h.Accounts[i]
		amount, err := h.Rates.Convert(bill.Amount, debt.Currency)
		if currency.NoRate(err) {
			continue
		}
		if err == nil {
			amount.Amount, err = money.Add(out[debt.ID].Amount, amount.Amount)
		}
		if err != nil {
			return nil, fmt.Errorf("safespend: bills for debt %s: %w", debt.ID, err)
		}
		out[debt.ID] = amount
	}
	for id := range out {
		out[id] = money.New(out[id].Amount/12, out[id].Currency)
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
