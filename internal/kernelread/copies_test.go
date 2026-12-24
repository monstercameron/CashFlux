// SPDX-License-Identifier: MIT

package kernelread_test

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/dedupe"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestCopies(t *testing.T) {
	f := kerneltest.New(t)
	kerneltest.Seed(t, f, kernel.Accounts, domain.Account{ID: "euro", Name: "Euro", Currency: "EUR"})
	for _, id := range []string{"typed", "filed", "alone"} {
		entry := domain.Transaction{ID: id, AccountID: "euro", Desc: "Shop", Date: day(15), Amount: money.New(-900, "EUR"), Source: domain.TxnSourceManual}
		switch id {
		case "filed":
			entry.Source, entry.SourceDocID = domain.TxnSourceImported, "march"
		case "alone":
			entry.Desc = "Cafe"
		}
		kerneltest.Seed(t, f, kernel.Transactions, entry)
	}
	copies := read(t, f, kernelread.Copies)
	if len(copies) != 1 || !copies[0].Has("typed") || !copies[0].Has("filed") || !copies[0].Likely || len(kernelread.Open(copies)) != 1 {
		t.Fatalf("got %+v", copies)
	}

	// Somebody says that both are real.
	for id, other := range map[string]string{"typed": "filed", "filed": "typed"} {
		text, err := dedupe.ApartText([]string{other})
		if err != nil {
			t.Fatal(err)
		}
		f.Store.Write(t, "appkv", dedupe.ApartName(id), text)
	}
	copies = read(t, f, kernelread.Copies)
	if len(copies) != 1 || !copies[0].Apart || len(kernelread.Open(copies)) != 0 {
		t.Errorf("got %+v", copies)
	}

	f.Store.Write(t, "appkv", dedupe.ApartName("typed"), "{")
	if _, err := kernel.Query(t.Context(), f.Kernel, kernelread.Copies); err == nil {
		t.Error("a value that cannot be read was passed over")
	}
	f.Store.Write(t, "appkv", dedupe.ApartNamesName("cafe"), "{")
	if _, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) ([]string, error) { return kernelread.ApartNames(r, "cafe") }); err == nil {
		t.Error("names that cannot be read were passed over")
	}
	for _, table := range []string{"payeealiases", "recurring", "txnlinks", "accounts", "transactions"} {
		f.Unreadable("a record is damaged")
		f.Store.Write(t, table, "damaged", 7)
		if _, err := kernel.Query(t.Context(), f.Kernel, kernelread.Copies); err == nil {
			t.Errorf("a damaged record of %s was passed over", table)
		}
	}
}
