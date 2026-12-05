// SPDX-License-Identifier: MIT

package txnclassify

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestBatchesDeduplicatesExactReciprocalPair273(t *testing.T) {
	d := time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)
	accounts := []domain.Account{
		{ID: "chk", Name: "Joint Checking", Type: domain.TypeChecking, Currency: "USD"},
		{ID: "sav", Name: "Joint Savings", Type: domain.TypeSavings, Currency: "USD"},
	}
	txns := []domain.Transaction{
		{ID: "out-leg", AccountID: "chk", Date: d, Desc: "TRANSFER TO SAVINGS", Amount: money.New(-12347, "USD")},
		{ID: "in-leg", AccountID: "sav", Date: d, Desc: "TRANSFER FROM CHECKING", Amount: money.New(12347, "USD")},
	}
	suspects := Suspects(txns, nil)
	batches := Batches(suspects, nil, accounts, txns)
	if len(batches) != 1 {
		t.Fatalf("len(batches) = %d, want 1 deduplicated pair; got %+v", len(batches), batches)
	}
	b := batches[0]
	if len(b.Rows) != 1 || b.Rows[0].ID != "out-leg" {
		t.Fatalf("primary Rows = %+v, want [out-leg]", b.Rows)
	}
	if len(b.ReciprocalRows) != 1 || b.ReciprocalRows[0].ID != "in-leg" {
		t.Fatalf("ReciprocalRows = %+v, want [in-leg]", b.ReciprocalRows)
	}
	if b.CounterpartyID != "sav" {
		t.Fatalf("CounterpartyID = %q, want %q", b.CounterpartyID, "sav")
	}
}
