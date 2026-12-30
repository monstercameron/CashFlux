// SPDX-License-Identifier: MIT

package accounts

import "github.com/monstercameron/CashFlux/internal/money"

// DebtAnswer is one way to settle a debt.
type DebtAnswer struct {
	Reading DebtReading
	// Balance is what the debt comes to with it. Stays is set when it shows that already.
	Balance money.Money
	Stays   bool
	// Expected is the balance with the entries dated ahead, for DebtRepair.Expected.
	Expected money.Money
}

// Answers are the ways to settle the debt. There is none while something else has to be put right first.
func (r DebtRepairRow) Answers() []DebtAnswer {
	var out []DebtAnswer
	add := func(reading DebtReading, balance, expected *money.Money) {
		if balance != nil {
			out = append(out, DebtAnswer{Reading: reading, Balance: *balance, Stays: *balance == r.Before, Expected: *expected})
		}
	}
	if r.State == DebtLeft {
		add(DebtUndecided, &r.After, &r.Full.After)
		return out
	}
	add(DebtAsShown, r.Shown, r.Full.Shown)
	add(DebtAsTyped, r.Typed, r.Full.Typed)
	return out
}
