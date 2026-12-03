// SPDX-License-Identifier: MIT

package transferpair

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestUnpairedFindsBothOutgoingAndIncomingOrphans(t *testing.T) {
	day := time.Date(2026, time.November, 2, 0, 0, 0, 0, time.UTC)
	accounts := []domain.Account{
		{ID: "chk", Class: domain.ClassAsset, Currency: "USD"},
		{ID: "sav", Class: domain.ClassAsset, Currency: "USD"},
	}
	txns := []domain.Transaction{
		{ID: "m1", AccountID: "chk", TransferAccountID: "sav", Date: day, Amount: money.New(-5000, "USD")},
		{ID: "m2", AccountID: "sav", TransferAccountID: "chk", Date: day, Amount: money.New(5000, "USD")},
		{ID: "orphan-in", AccountID: "sav", TransferAccountID: "chk", Date: day.AddDate(0, 0, 1), Amount: money.New(9137, "USD")},
		{ID: "orphan-out", AccountID: "chk", TransferAccountID: "sav", Date: day, Amount: money.New(-2500, "USD")},
	}
	got := Unpaired(txns, accounts)
	if len(got) != 2 || got[0].ID != "orphan-in" || got[1].ID != "orphan-out" {
		t.Fatalf("Unpaired = %+v, want [orphan-in, orphan-out]", got)
	}
}
