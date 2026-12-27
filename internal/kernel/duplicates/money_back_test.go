// SPDX-License-Identifier: MIT

package duplicates

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestGatherPreservesMoneyBack(t *testing.T) {
	to := domain.Transaction{ID: "a", Amount: money.New(35_00, "USD")}
	from := domain.Transaction{ID: "b", Amount: money.New(35_00, "USD"), MoneyBack: true}
	gather(&to, from)
	if !to.MoneyBack {
		t.Fatal("gather dropped MoneyBack from merged duplicate")
	}

	// Transfers never become MoneyBack.
	transfer := domain.Transaction{ID: "t", TransferAccountID: "sav", Amount: money.New(35_00, "USD")}
	gather(&transfer, from)
	if transfer.MoneyBack {
		t.Fatal("gather set MoneyBack on a transfer")
	}
}
