// SPDX-License-Identifier: MIT

package txntable

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestDeriveRowAutoRuleInfoText(t *testing.T) {
	tx := domain.Transaction{
		ID:         "t1",
		AccountID:  "a1",
		Payee:      "Planet Fitness",
		Desc:       "Monthly membership",
		Amount:     money.New(-2500, "USD"),
		Date:       time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC),
		CategoryID: "c-gym",
		Source:     domain.TxnSourceImported,
	}
	ctx := RowContext{
		Index: Index{
			Transactions:  map[string]domain.Transaction{"t1": tx},
			AccountNames:  map[string]string{"a1": "Checking"},
			CategoryNames: map[string]string{"c-gym": "Gym"},
		},
		Labels: Labels{
			T: func(key string, args ...any) string {
				if len(args) > 0 {
					return fmt.Sprintf("%s:%v", key, args[0])
				}
				return key
			},
			Ledger: func(m money.Money, _ bool) (string, string) { return "-$25.00", "neg" },
			Money:  func(m money.Money) string { return "$25.00" },
		},
	}

	got := DeriveRow(ctx, RowInput{
		ID:            "t1",
		Amount:        tx.Amount,
		Date:          tx.Date,
		Automatic:     true,
		AutomaticRule: "Planet Fitness",
	})
	if !strings.Contains(got.InfoText, "uxt5.autoRule:Planet Fitness") {
		t.Fatalf("InfoText = %q, want uxt5.autoRule:Planet Fitness", got.InfoText)
	}
	if got.AutoRule != "Planet Fitness" {
		t.Fatalf("AutoRule = %q, want Planet Fitness", got.AutoRule)
	}
}
