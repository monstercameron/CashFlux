// SPDX-License-Identifier: MIT

package appstate

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

func expectedTxn(id, desc string) domain.Transaction {
	return domain.Transaction{ID: id, AccountID: "checking", Date: time.Date(2026, 5, 2, 0, 0, 0, 0, time.UTC),
		Desc: desc, Payee: desc, Amount: money.New(-1299, "USD")}
}

func TestDeleteTransactionExpectedRequiresPreviewedTransferPartner(t *testing.T) {
	a := newApp(t, false)
	when := time.Date(2026, 5, 2, 0, 0, 0, 0, time.UTC)
	left := domain.Transaction{ID: "out", AccountID: "checking", TransferAccountID: "savings", TransferGroupID: "pair", Date: when, Desc: "Transfer", Amount: money.New(-5000, "USD")}
	right := domain.Transaction{ID: "in", AccountID: "savings", TransferAccountID: "checking", TransferGroupID: "pair", Date: when, Desc: "Transfer", Amount: money.New(5000, "USD")}
	for _, row := range []domain.Transaction{left, right} {
		if err := a.Store().PutTransaction(row); err != nil {
			t.Fatal(err)
		}
	}
	if err := a.DeleteTransactionExpected(left.ID, []domain.Transaction{left}); err == nil {
		t.Fatal("delete without previewing paired leg unexpectedly succeeded")
	}
	if got := len(a.Transactions()); got != 2 {
		t.Fatalf("refused delete changed ledger; rows=%d", got)
	}
	if err := a.DeleteTransactionExpected(left.ID, []domain.Transaction{left, right}); err != nil {
		t.Fatal(err)
	}
	if got := len(a.Transactions()); got != 0 {
		t.Fatalf("paired deletion left %d rows", got)
	}
}
