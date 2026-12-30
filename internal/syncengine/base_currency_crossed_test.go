// SPDX-License-Identifier: MIT

package syncengine

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/store"
)

func TestCrossedDetectsBaseCurrencyConflict(t *testing.T) {
	eurRate, err := money.ParseRate("1.25")
	if err != nil {
		t.Fatal(err)
	}
	usdRate, err := money.ParseRate("0.8")
	if err != nil {
		t.Fatal(err)
	}
	dbBase, err := store.NewMemory()
	if err != nil {
		t.Fatal(err)
	}
	defer dbBase.Close()
	if err := dbBase.PutSettings(store.Settings{
		BaseCurrency: "USD",
		FXRates:      map[string]money.Rate{"EUR": eurRate},
	}); err != nil {
		t.Fatal(err)
	}
	base, err := dbBase.Snapshot()
	if err != nil {
		t.Fatal(err)
	}

	// Device A switches base USD -> EUR.
	dbA, err := store.NewMemory()
	if err != nil {
		t.Fatal(err)
	}
	defer dbA.Close()
	if err := dbA.Load(base); err != nil {
		t.Fatal(err)
	}
	curA, err := dbA.ChangeCursor()
	if err != nil {
		t.Fatal(err)
	}
	sA, err := dbA.GetSettings()
	if err != nil {
		t.Fatal(err)
	}
	sA.BaseCurrency = "EUR"
	sA.FXRates = map[string]money.Rate{"USD": usdRate}
	if err := dbA.PutSettings(sA); err != nil {
		t.Fatal(err)
	}
	_, changesA, err := dbA.ChangesSince(curA)
	if err != nil {
		t.Fatal(err)
	}

	// Device B creates a plan in USD without touching settings/app.
	dbB, err := store.NewMemory()
	if err != nil {
		t.Fatal(err)
	}
	defer dbB.Close()
	if err := dbB.Load(base); err != nil {
		t.Fatal(err)
	}
	curB, err := dbB.ChangeCursor()
	if err != nil {
		t.Fatal(err)
	}
	if err := dbB.PutPlan(domain.Plan{
		ID:            "p-crossed",
		Name:          "Crossed Plan",
		HorizonMonths: 12,
		StartBalance:  250000,
		From:          time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC),
	}); err != nil {
		t.Fatal(err)
	}
	_, changesB, err := dbB.ChangesSince(curB)
	if err != nil {
		t.Fatal(err)
	}

	log := []logEntry{
		{own: false, batch: ChangeBatch{Kind: BatchKindRecords, Changes: changesA}},
		{own: true, batch: ChangeBatch{Kind: BatchKindRecords, Changes: changesB}},
	}
	keys, conflict := crossed(log)
	want := RecordKey{Table: "settings", ID: "app"}
	if !conflict {
		t.Fatalf("crossed([other:SetBase, own:NewPlan]) conflict=false keys=%v, want conflict=true with %v", keys, want)
	}
	found := false
	for _, k := range keys {
		if k == want {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("crossed keys=%v, want %v included", keys, want)
	}
}
