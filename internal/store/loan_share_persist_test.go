// SPDX-License-Identifier: MIT

package store

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestShareSourceSurvivesSQLiteAndExportImport(t *testing.T) {
	s, err := NewMemory()
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	day := time.Date(2026, 5, 5, 0, 0, 0, 0, time.UTC)
	if err := s.PutAccount(domain.Account{
		ID: "car", Name: "Car loan", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
		Class: domain.ClassLiability, Type: domain.TypeLoan, Currency: "USD",
		OpeningBalance: money.New(-16200_00, "USD"), BalanceAsOf: day,
	}); err != nil {
		t.Fatal(err)
	}
	corrected := domain.Transaction{
		ID: "loan-interest-car-2026-05", AccountID: "car", Date: day,
		Desc: "Interest, from statement", Amount: money.New(-98_00, "USD"),
		ShareSource: domain.ShareByPerson,
	}
	if err := s.PutTransaction(corrected); err != nil {
		t.Fatal(err)
	}
	got, ok, err := s.GetTransaction(corrected.ID)
	if err != nil || !ok || got.ShareSource != domain.ShareByPerson {
		t.Fatalf("SQLite round-trip: ok=%v shareSource=%q err=%v", ok, got.ShareSource, err)
	}

	snap, err := s.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	raw, err := Export(snap)
	if err != nil {
		t.Fatal(err)
	}
	imported, err := Import(raw)
	if err != nil {
		t.Fatal(err)
	}
	if len(imported.Transactions) != 1 || imported.Transactions[0].ShareSource != domain.ShareByPerson {
		t.Fatalf("export/import round-trip: %+v", imported.Transactions)
	}
}
