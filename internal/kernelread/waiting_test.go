// SPDX-License-Identifier: MIT

package kernelread

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/reviewqueue"
)

func TestWaiting(t *testing.T) {
	now := time.Date(2026, time.June, 15, 12, 0, 0, 0, time.UTC)
	w := Waiting{Exists: func(id string) bool { return id == "food" }, Orphans: map[string]bool{"lone": true}, Now: now, Asides: reviewqueue.Resolutions{}}
	w.Asides.Dismiss("done")
	w.Asides.Snooze("later", now.AddDate(0, 0, 7))
	w.Asides.Snooze("back", now.AddDate(0, 0, -1))
	half := []domain.CategorySplit{{CategoryID: "food", Amount: money.New(-5_00, "USD")}}
	for name, test := range map[string]struct {
		t    domain.Transaction
		want bool
	}{
		"filed":                {domain.Transaction{CategoryID: "food"}, false},
		"no category":          {domain.Transaction{}, true},
		"after today":          {domain.Transaction{Date: now.AddDate(0, 1, 0)}, true},
		"category gone":        {domain.Transaction{CategoryID: "gone"}, true},
		"left out":             {domain.Transaction{ExcludeFromReports: true}, false},
		"done with":            {domain.Transaction{ID: "done"}, false},
		"put off":              {domain.Transaction{ID: "later"}, false},
		"put off until before": {domain.Transaction{ID: "back"}, true},
		"transfer":             {domain.Transaction{ID: "pair", TransferAccountID: "savings"}, false},
		"half a transfer":      {domain.Transaction{ID: "lone", TransferAccountID: "savings"}, true},
		"stated balance":       {domain.Transaction{BalanceCheckpointAt: now}, false},
		"uneven split":         {domain.Transaction{Amount: money.New(-9_00, "USD"), Splits: half}, true},
		"part without one":     {domain.Transaction{Amount: money.New(-5_00, "USD"), Splits: []domain.CategorySplit{{CategoryID: "gone", Amount: money.New(-5_00, "USD")}}}, true},
		"split":                {domain.Transaction{Amount: money.New(-5_00, "USD"), Splits: half}, false},
	} {
		if got := w.Has(test.t); got != test.want {
			t.Errorf("%s: got %v", name, got)
		}
	}
}
