// SPDX-License-Identifier: MIT

package domain

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/money"
)

func TestNeedsCategory(t *testing.T) {
	tests := map[string]struct {
		t    Transaction
		want bool
	}{
		"none":             {Transaction{}, true},
		"has one":          {Transaction{CategoryID: "food"}, false},
		"transfer":         {Transaction{TransferAccountID: "savings"}, false},
		"correction":       {Transaction{BalanceCheckpointAt: time.Unix(1, 0)}, false},
		"matched":          {Transaction{ID: AdjustmentPrefix + "1"}, false},
		"left out":         {Transaction{ExcludeFromReports: true}, true},
		"one that is gone": {Transaction{CategoryID: "gone"}, true},
		"split":            {Transaction{Splits: []CategorySplit{{CategoryID: "food"}, {CategoryID: "car"}}}, false},
		"part without it":  {Transaction{CategoryID: "food", Splits: []CategorySplit{{CategoryID: "food"}, {}}}, true},
		"uneven with own":  {Transaction{CategoryID: "food", Amount: money.New(-100, "USD"), Splits: []CategorySplit{{CategoryID: "food", Amount: money.New(-60, "USD")}, {Amount: money.New(-10, "USD")}}}, false},
		"uneven no own":    {Transaction{Amount: money.New(-100, "USD"), Splits: []CategorySplit{{CategoryID: "food", Amount: money.New(-60, "USD")}, {CategoryID: "car", Amount: money.New(-10, "USD")}}}, true},
	}
	for name, test := range tests {
		if got := test.t.NeedsCategory(func(id string) bool { return id == "food" || id == "car" }); got != test.want {
			t.Errorf("%s: got %v", name, got)
		}
	}
}
