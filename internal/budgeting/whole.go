// SPDX-License-Identifier: MIT

package budgeting

import (
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// WholeIn returns a split payment with its amounts in a currency. The payment is converted once, and
// each line gets what the converted running total gains by it, so that the lines add up to the
// payment. That is the rule of package counted; lines that are converted one by one can miss the
// payment, and what other pages show, by a cent each.
//
// Everything else is returned as it is: a payment without lines, or whose lines do not add up to it,
// one in that currency already, and one that cannot be converted. Whoever counts that last one finds
// out when converting it.
func WholeIn(t domain.Transaction, rates currency.Rates, code string) domain.Transaction {
	if !t.HasSplits() || t.Amount.Currency == code || !t.SplitsReconcile() {
		return t
	}
	lines := make([]domain.CategorySplit, len(t.Splits))
	running, before := money.Zero(t.Amount.Currency), money.Zero(code)
	for i, line := range t.Splits {
		if own := line.Amount.Currency; own != "" && own != t.Amount.Currency {
			return t
		}
		var err error
		if running, err = running.Add(money.New(line.Amount.Amount, running.Currency)); err != nil {
			return t
		}
		now, err := rates.Convert(running, code)
		if err != nil {
			return t
		}
		lines[i] = line
		if lines[i].Amount, err = now.Sub(before); err != nil {
			return t
		}
		before = now
	}
	t.Splits, t.Amount = lines, before
	return t
}
