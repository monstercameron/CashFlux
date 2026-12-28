// SPDX-License-Identifier: MIT

package domain

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/money"
)

// A correction of a balance is no spending and no income. The one that makes an account match its statement is, once a
// person says what it was.
func TestACorrectionCountsOnceItIsFiled(t *testing.T) {
	entry := func(id string, edit func(*Transaction)) Transaction {
		out := Transaction{ID: id, Amount: money.New(25_00, "USD")}
		if edit != nil {
			edit(&out)
		}
		return out
	}
	const adjustment = AdjustmentPrefix + "z"
	for name, c := range map[string]struct {
		entry  Transaction
		counts bool
	}{
		"a payment":                  {entry("p", nil), true},
		"a balance that was said":    {entry("s", func(t *Transaction) { t.BalanceCheckpointAt = time.Unix(1, 0) }), false},
		"a statement":                {entry(adjustment, nil), false},
		"a statement, filed":         {entry(adjustment, func(t *Transaction) { t.CategoryID = "food" }), true},
		"a statement, divided":       {entry(adjustment, func(t *Transaction) { t.Splits = []CategorySplit{{Amount: t.Amount}} }), true},
		"a statement, money back":    {entry(adjustment, func(t *Transaction) { t.MoneyBack = true }), true},
		"a statement, a transfer":    {entry(adjustment, func(t *Transaction) { t.TransferAccountID = "savings" }), true},
		"a statement, filed and out": {entry(adjustment, func(t *Transaction) { t.CategoryID, t.ExcludeFromReports = "food", true }), false},
	} {
		if got := c.entry.CountsInReports(); got != c.counts {
			t.Errorf("%s: counts is %v", name, got)
		}
	}
}
