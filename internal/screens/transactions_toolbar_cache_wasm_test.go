// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"testing"
	"time"
)

func TestTxnToolbarLedgerCacheTracksContentAndDataset(t *testing.T) {
	first := primarySmartApp(t, "Cafe")
	second := primarySmartApp(t, "Other")
	indexes := txnToolbarIndexes{categoryNames: map[string]string{}}
	previous := txnPerfObserve
	t.Cleanup(func() { txnPerfObserve = previous })
	builds := 0
	txnPerfObserve = func(stage string, _ time.Duration) {
		if stage == "ledger-summary" {
			builds++
		}
	}
	initial := txnToolbarLedgerSummary(first, indexes, 0)
	if initial.duplicates == 0 {
		t.Fatal("fixture must contain duplicates")
	}
	if err := first.SetKV("cashflux:tx-filter", `{"periodPreset":"last-month"}`); err != nil {
		t.Fatal(err)
	}
	if got := txnToolbarLedgerSummary(first, indexes, 0); got.duplicates != initial.duplicates || builds != 1 {
		t.Fatalf("filter change should reuse ledger summary: got %+v, builds %d", got, builds)
	}
	row := first.Transactions()[0]
	row.Desc, row.Payee = "A different merchant", "A different merchant"
	if err := first.PutTransaction(row); err != nil {
		t.Fatal(err)
	}
	if got := txnToolbarLedgerSummary(first, indexes, 0); got.duplicates != 0 || builds != 2 {
		t.Fatalf("content edit must refresh duplicate count: got %+v, builds %d", got, builds)
	}
	if got := txnToolbarLedgerSummary(second, indexes, 0); got.duplicates == 0 || builds != 3 {
		t.Fatalf("another dataset must not reuse the first summary: got %+v, builds %d", got, builds)
	}
}
