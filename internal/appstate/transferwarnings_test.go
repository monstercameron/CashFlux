 // SPDX-License-Identifier: MIT

package appstate

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// Test that cross‑currency transfers generate at most one warning and that the
// warning uses the conversion amount rather than incorrectly summing magnitudes.
func TestGenerateTransferWarningsCrossCurrency(t *testing.T) {
	// Build a pair of transactions representing a $10 → €9.26 transfer.
	// The source leg is in USD, the target leg is in EUR.
	src := domain.Transaction{
		ID:               "tx1",
		AccountID:        "acct-usd",
		TransferAccountID: "acct-eur",
		Amount:           money.New(-1000, "USD"), // -$10.00
		ConvertedAmount:  money.New(-1000, "USD"), // same as source for simplicity
		TransferID:       "tx2",
	}
	dst := domain.Transaction{
		ID:               "tx2",
		AccountID:        "acct-eur",
		TransferAccountID: "acct-usd",
		Amount:           money.New(926, "EUR"), // €9.26
		TransferID:       "tx1",
	}
	all := []domain.Transaction{src, dst}
	warns := generateTransferWarnings(src, all)
	if len(warns) != 1 {
		t.Fatalf("expected exactly one warning, got %d: %v", len(warns), warns)
	}
	if !contains(warns[0], "converted") {
		t.Errorf("warning should mention conversion, got: %s", warns[0])
	}
}

// contains is a helper used only in this test file.
func contains(a, b string) bool {
	return strings.Contains(a, b)
}
import "strings"
