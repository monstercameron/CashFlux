// SPDX-License-Identifier: MIT

package store

import "testing"

// In a file with signs, a column for the type names the kind of entry and changes nothing (#659).
func TestATypeColumnDoesNotTurnSignedAmounts(t *testing.T) {
	txns, skipped, err := TransactionsFromCSVResilient([]byte("date,payee,amount,type\n"+
		"2026-11-11,Market,-45.10,Sale\n"+
		"2026-11-12,Payment thank you,500.00,Payment\n"+
		"2026-11-13,Card purchase returned,20.00,Purchase\n"), "USD", nil)
	if err != nil || len(skipped) != 0 || len(txns) != 3 {
		t.Fatalf("got %d entries, skipped %v, %v", len(txns), skipped, err)
	}
	for i, want := range []int64{-4510, 50000, 2000} {
		if got := txns[i].Amount.Amount; got != want {
			t.Errorf("row %d = %d, want %d", i+1, got, want)
		}
	}
}
