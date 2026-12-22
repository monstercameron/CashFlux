// SPDX-License-Identifier: MIT

package dashboard

import (
	"slices"

	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/kernelread/dues"
	"github.com/monstercameron/CashFlux/internal/money"
)

// cashLine plays the payments that Spendable takes off against the cash there is, day by day. It is
// nil when no account holds cash.
func (f *facts) cashLine(spendable Spendable) (*CashLine, error) {
	if spendable.State == Unknown {
		return nil, nil
	}
	owed, err := f.owed()
	if err != nil {
		return nil, err
	}
	out := &CashLine{Start: spendable.Cash, Keep: money.Zero(f.rates.Base), Missing: spendable.Cash.Missing}
	if !f.limited {
		if out.Keep, err = dues.Keep(f.r, f.rates); err != nil {
			return nil, err
		}
	}
	moves := slices.Concat(owed.Late, owed.Open)
	balance := spendable.Cash.Amount
	for day := f.today; !day.After(spendable.Until); day = day.AddDate(0, 0, 1) {
		for len(moves) > 0 && !moves[0].DueDate.After(day) {
			if balance, err = out.pay(f, balance, moves[0]); err != nil {
				return nil, err
			}
			moves = moves[1:]
		}
		out.Days = append(out.Days, CashDay{Day: day, Amount: balance})
		if len(out.Days) == 1 || balance.Amount < out.Low.Amount.Amount {
			out.Low = out.Days[len(out.Days)-1]
		}
	}
	out.Tight = dues.TightnessOf(out.Start.Amount.Amount, out.Low.Amount.Amount, out.Keep.Amount)
	return out, nil
}

// pay lists a payment and takes it off. One without an exchange rate is listed and not taken off.
func (c *CashLine) pay(f *facts, balance money.Money, bill bills.Bill) (money.Money, error) {
	amount, err := bill.Amount.NegChecked()
	if err != nil {
		return balance, err
	}
	move := CashMove{RecordID: bill.AccountID, Name: bill.Name, Day: bill.DueDate, Amount: amount, Late: bill.DaysUntil < 0}
	if move.Late {
		move.Day = f.today
	}
	c.Moves = append(c.Moves, move)
	value, err := f.sum([]money.Money{bill.Amount})
	if err != nil {
		return balance, err
	}
	c.Missing = union(c.Missing, value.Missing)
	return balance.Sub(value.Amount)
}
