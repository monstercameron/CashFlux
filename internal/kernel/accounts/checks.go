// SPDX-License-Identifier: MIT

package accounts

import (
	"context"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/accountkind"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
)

// Checks are the balances to go through with the banks at hand.
type Checks struct {
	Today   time.Time
	Banks   []Bank
	CanEdit bool
}

// Bank is the accounts held in one place. Name is empty for those without one.
type Bank struct {
	Name string
	// Rows start with the balance checked longest ago.
	Rows []Check
}

// Check is one balance to confirm or correct.
type Check struct {
	AccountID string
	Name      string
	// Checked is the day it was last confirmed, or zero. Old is set when that is too long ago.
	Checked      time.Time
	Old          bool
	CheckedToday bool
	// Debt is set for an account meant for money owed, whichever way it stands now.
	Debt bool
	// Valued is set for things that somebody has to put a value on.
	Valued bool
	// Shown is the balance to send along as BalanceUpdate.Shown, and Amount the same without its
	// sign.
	Shown  money.Money
	Amount money.Money
}

// Reading is what somebody read at their bank: the balance of a day, or nothing when they only looked.
type Reading struct {
	Amount *money.Money
	Day    time.Time
}

// OfToday reports that the reading is about the balance on the screen, which is the one of today.
func (r Reading) OfToday(today time.Time) bool { return r.Day.Equal(today) }

// Confirms reports that the reading says no more than that the balance on the screen is right. Another day needs its own
// amount.
func (r Reading) Confirms(today time.Time) bool { return r.Amount == nil && r.OfToday(today) }

func (s service) Checks(ctx context.Context) (Checks, error) {
	return kernel.Query(ctx, s.k, func(r kernel.Reader) (Checks, error) {
		b, err := readPageBooks(r, s.k.Now(), s.k.Today())
		if err != nil {
			return Checks{}, err
		}
		out := Checks{Today: b.today, CanEdit: s.k.Allows(kernel.EditRecords)}
		for _, group := range b.byBank(b.plainRows()) {
			bank := Bank{Name: group.Name}
			for _, row := range group.Rows {
				account := b.accounts[row.AccountID]
				if !accountkind.Confirmable(account) || row.Amount == nil {
					continue
				}
				absAmount, err := row.Amount.AbsChecked()
				if err != nil {
					return Checks{}, err
				}
				check := Check{AccountID: row.AccountID, Name: row.Name, Checked: row.Checked, Old: row.Old,
					CheckedToday: row.Checked.Equal(b.today), Debt: account.IsLiability(),
					Valued: valued(row.Kind), Shown: *row.Amount, Amount: absAmount}
				bank.Rows = append(bank.Rows, check)
			}
			slices.SortStableFunc(bank.Rows, func(x, y Check) int { return x.Checked.Compare(y.Checked) })
			if len(bank.Rows) > 0 {
				out.Banks = append(out.Banks, bank)
			}
		}
		return out, nil
	})
}
