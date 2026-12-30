// SPDX-License-Identifier: MIT

package notificationview

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestNoSpendStreak(t *testing.T) {
	now := time.Date(2026, 3, 9, 8, 0, 0, 0, time.FixedZone("after DST", -4*3600))
	expense := func(offset int) domain.Transaction {
		return domain.Transaction{Date: now.AddDate(0, 0, offset), Amount: money.New(-100, "USD")}
	}
	transfer := expense(-1)
	transfer.TransferAccountID = "other"
	income := expense(-1)
	income.Amount = money.New(100, "USD")
	old := expense(-200)
	for _, tc := range []struct {
		name      string
		txns      []domain.Transaction
		max, want int
	}{
		{"no history yet", nil, 90, 0},
		{"only since the first transaction", []domain.Transaction{income}, 90, 1},
		{"at most the limit", []domain.Transaction{old}, 90, 90},
		{"yesterday expense", []domain.Transaction{expense(-1)}, 90, 0},
		{"today excluded", []domain.Transaction{expense(0), expense(-3)}, 90, 2},
		{"transfers and income excluded", []domain.Transaction{transfer, income, expense(-3)}, 90, 2},
		{"balance checkpoint excluded", []domain.Transaction{{Date: now.AddDate(0, 0, -1), Amount: money.New(-500, "USD"), BalanceCheckpointAt: now}, expense(-5)}, 90, 4},
		{"report excluded entry excluded", []domain.Transaction{{Date: now.AddDate(0, 0, -1), Amount: money.New(-500, "USD"), ExcludeFromReports: true}, expense(-5)}, 90, 4},
		{"future expense excluded", []domain.Transaction{expense(2), expense(-5)}, 90, 4},
		{"zero bound", nil, 0, 0},
		{"negative bound", nil, -1, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			since, got := NoSpendStreak(tc.txns, now, tc.max)
			if first := time.Date(2026, 3, 9-tc.want, 0, 0, 0, 0, time.UTC); tc.want > 0 && tc.want < tc.max && !since.Equal(first) {
				t.Errorf("since %v, not %v", since, first)
			}
			if got != tc.want {
				t.Fatalf("got %d want %d", got, tc.want)
			}
		})
	}
}
