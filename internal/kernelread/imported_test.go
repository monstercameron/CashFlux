// SPDX-License-Identifier: MIT

package kernelread_test

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/money"
)

// Rent was typed in, confirmed by one file and moved. Another file booked it again.
func TestCopiesThatTwoFilesBooked(t *testing.T) {
	f := kerneltest.New(t)
	kerneltest.Seed(t, f, kernel.Accounts, domain.Account{ID: "a", Name: "Checking", Currency: "USD"})
	kerneltest.Seed(t, f, kernel.Documents, domain.Document{ID: "csv"}, domain.Document{ID: "ofx"}, domain.Document{ID: "old"}, domain.Document{ID: "photo"})
	kerneltest.Seed(t, f, kernel.Transactions,
		domain.Transaction{ID: "typed", AccountID: "a", Desc: "Landlord", Date: day(1), Amount: money.New(-900, "USD"), Source: domain.TxnSourceManual},
		domain.Transaction{ID: "again", AccountID: "a", Desc: "RENT", Date: day(20), Amount: money.New(-900, "USD"), Source: domain.TxnSourceImported, SourceDocID: "ofx"})
	line := func(id, state string) string {
		return `[{"id":"1"},{"id":"2","done":{"state":"` + state + `","key":"k","day":"2026-03-20T00:00:00Z","text":"RENT","amount":-900,"transaction":"` + id + `"}}]`
	}
	f.Store.Write(t, "appkv", "cashflux:import:csv", `{"id":"csv","kind":"statement","account":"a","added":"2026-03-21T00:00:00Z","separator":44,"header":["Date"]}`)
	f.Store.Write(t, "appkv", "cashflux:import-lines:csv", line("typed", "here"))
	if copies := read(t, f, kernelread.Copies); len(copies) != 0 {
		t.Fatalf("one file alone: %+v", copies)
	}
	f.Store.Write(t, "appkv", "cashflux:import:ofx", `{"id":"ofx","kind":"statement","account":"a","added":"2026-03-22T00:00:00Z","bank":true}`)
	f.Store.Write(t, "appkv", "cashflux:import-lines:ofx", line("again", "new"))
	f.Store.Write(t, "appkv", "cashflux:import:photo", `{"id":"photo","kind":"receipt","account":"a","added":"2026-03-22T00:00:00Z"}`)
	copies := read(t, f, kernelread.Copies)
	if len(copies) != 1 || !copies[0].Has("typed") || !copies[0].Has("again") || !copies[0].Likely {
		t.Fatalf("got %+v", copies)
	}
	// The same with an import of an earlier version, which kept its lines in another way.
	f.Store.Write(t, "appkv", "cashflux:import:csv", `{"id":"csv","kind":"statement","account":"a","taken":"2026-03-23T00:00:00Z"}`)
	f.Store.Write(t, "appkv", "cashflux:import-trail:old", `[{"key":"a|2026-03-20|-900|USD|rent","id":"typed"}]`)
	if copies = read(t, f, kernelread.Copies); len(copies) != 1 || !copies[0].Has("typed") {
		t.Fatalf("got %+v", copies)
	}
	// It was merged into the other one.
	f.Store.Write(t, "appkv", "cashflux:gone:old-one", `{"at":"2026-03-23T00:00:00Z","into":"again"}`)
	f.Store.Write(t, "appkv", "cashflux:import-trail:old", `[{"key":"a|2026-03-20|-900|USD|rent","id":"old-one"}]`)
	if copies = read(t, f, kernelread.Copies); len(copies) != 0 {
		t.Fatalf("got %+v", copies)
	}
	for _, name := range []string{"cashflux:gone:old-one", "cashflux:import-trail:old", "cashflux:import-lines:ofx", "cashflux:import:ofx"} {
		f.Store.Write(t, "appkv", name, "{")
		if _, err := kernel.Query(t.Context(), f.Kernel, kernelread.Copies); err != nil {
			t.Errorf("a damaged %s closes the page of copies: %v", name, err)
		}
	}
}
