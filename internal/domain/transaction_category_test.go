// SPDX-License-Identifier: MIT

package domain

import (
	"testing"
	"time"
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
	}
	for name, test := range tests {
		if got := test.t.NeedsCategory(func(id string) bool { return id == "food" || id == "car" }); got != test.want {
			t.Errorf("%s: got %v", name, got)
		}
	}
}
