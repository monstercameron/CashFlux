// SPDX-License-Identifier: MIT

package safespend

import (
	"fmt"
	"time"

	"github.com/monstercameron/CashFlux/internal/accountkind"
	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/ledger"
	"github.com/monstercameron/CashFlux/internal/money"
)

// Household is what "You can spend" is worked out from. Every amount below is in the base currency of
// Rates. A missing exchange rate is an error here; Home, which can name the currency, adds up by
// itself from the same lists.
type Household struct {
	Accounts     []domain.Account
	Transactions []domain.Transaction
	Recurring    []domain.Recurring
	Goals        []domain.Goal
	// Settled knows which bills are dealt with. Without it none is.
	Settled bills.Settled
	Rates   currency.Rates
	Today   time.Time
	// Balances are those at the end of today, by account, for a caller that has them already.
	Balances map[string]money.Money
}

// Answer says what is left to spend, and why.
type Answer struct {
	Parts
	Verdict Verdict
	// Left and all the parts that are taken off add up to Cash.
	Left, Lacking int64
}

// Answer works out what is left to spend until the end of the month.
func (h Household) Answer() (out Answer, err error) {
	if out.Cash, err = h.CashTotal(); err != nil {
		return Answer{}, err
	}
	if out.Late, out.Bills, err = h.BillTotals(); err != nil {
		return Answer{}, err
	}
	if out.Goals, err = GoalContributionsProratedChecked(h.Goals, h.Today, h.Rates); err != nil {
		return Answer{}, err
	}
	out.Verdict, out.Left, out.Lacking, err = out.Judge()
	return out, err
}

// CashTotal adds up cash and savings: the accounts that accountkind.Spendable accepts.
func (h Household) CashTotal() (int64, error) {
	balances := h.Balances
	if balances == nil {
		var err error
		if balances, err = ledger.BalancesThrough(h.Accounts, h.Transactions, h.Today); err != nil {
			return 0, fmt.Errorf("safespend: balances: %w", err)
		}
	}
	var amounts []money.Money
	for _, account := range h.Accounts {
		if !accountkind.Counts(account) || accountkind.Of(account, h.Today) != accountkind.Cash {
			continue
		}
		balance, known := balances[account.ID]
		if !known {
			return 0, fmt.Errorf("safespend: account %s has no balance", account.ID)
		}
		if accountkind.Spendable(account, balance.Amount, h.Today) {
			amounts = append(amounts, balance)
		}
	}
	return h.sum("cash", amounts)
}

// BillTotals adds up what is late and what is open until the end of the month; see Owe.
func (h Household) BillTotals() (late, open int64, err error) {
	owed, err := Owe(h.Accounts, h.Recurring, h.Transactions, h.Settled, h.Today)
	if err != nil {
		return 0, 0, err
	}
	if late, err = h.sum("late bills", amountsOf(owed.Late)); err != nil {
		return 0, 0, err
	}
	open, err = h.sum("bills", amountsOf(owed.Open))
	return late, open, err
}

func amountsOf(list []bills.Bill) []money.Money {
	out := make([]money.Money, len(list))
	for i, bill := range list {
		out[i] = bill.Amount
	}
	return out
}

func (h Household) sum(what string, amounts []money.Money) (int64, error) {
	var total int64
	for _, amount := range amounts {
		converted, err := h.Rates.Convert(amount, h.Rates.Base)
		if err == nil {
			total, err = money.Add(total, converted.Amount)
		}
		if err != nil {
			return 0, fmt.Errorf("safespend: %s: %w", what, err)
		}
	}
	return total, nil
}
