// SPDX-License-Identifier: MIT

package recurringview

import "github.com/monstercameron/CashFlux/internal/money"

// Balances returns the balance at the end of each day, given what moves on each, and which of them
// is the first with the lowest balance. See CashFlux.Recurring.play and low in formal/lean.
func Balances(start money.Money, days [][]money.Money) (balances []money.Money, low int, err error) {
	balance := start
	for i, moves := range days {
		for _, move := range moves {
			if balance, err = balance.Add(move); err != nil {
				return nil, 0, err
			}
		}
		balances = append(balances, balance)
		if balance.Amount < balances[low].Amount {
			low = i
		}
	}
	return balances, low, nil
}
