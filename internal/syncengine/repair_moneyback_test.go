// SPDX-License-Identifier: MIT

package syncengine

import (
	"encoding/json"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/moneyback"
	"github.com/monstercameron/CashFlux/internal/store"
)

func withPay(kind domain.CategoryKind, category string, back bool) store.Dataset {
	ds := household(domain.Transaction{ID: "pay", AccountID: "checking", Payee: "Job", Desc: "Job", Amount: money.New(100_00, "USD"), CategoryID: category, MoneyBack: back})
	ds.Categories = []domain.Category{{ID: "extra", Name: "Extra", Kind: kind}, {ID: "shop", Name: "Shopping", Kind: domain.KindExpense}}
	return ds
}

// One device files money back under Extra while the other one makes Extra a category for income. Whichever
// way the two are put together, no money back ends up under income.
func TestCombiningHouseholdsPutsNoMoneyBackUnderIncome(t *testing.T) {
	base, filed, turned := withPay(domain.KindExpense, "shop", true), withPay(domain.KindExpense, "extra", true), withPay(domain.KindIncome, "shop", true)
	for _, side := range []struct {
		name          string
		local, server store.Dataset
		waiting       []store.RecordChange
	}{
		{"filed on this device", filed, turned, changesBetween(t, base, filed)},
		{"turned on this device", turned, filed, categoryChange(t, base, turned)},
	} {
		for _, prefer := range []MergePreference{PreferLocal, PreferServer} {
			for name, waiting := range map[string][]store.RecordChange{"records": side.waiting, "copies": nil} {
				t.Run(side.name+", prefer "+string(prefer)+", "+name, func(t *testing.T) {
					merged, _, err := MergeDatasets(raw2JSON(t, side.local), raw2JSON(t, side.server), waiting, nil, prefer)
					if err != nil {
						t.Fatal(err)
					}
					// As it is stored, before reading it could mend it.
					var ds store.Dataset
					if err := json.Unmarshal(merged, &ds); err != nil {
						t.Fatal(err)
					}
					if len(ds.Transactions) != 1 || moneyback.Wrong(ds.Transactions[0], moneyback.KindsOf(ds.Categories)) {
						t.Errorf("%+v with %+v", ds.Transactions, ds.Categories)
					}
				})
			}
		}
	}
}

func categoryChange(t *testing.T, before, after store.Dataset) []store.RecordChange {
	t.Helper()
	change, err := changeOf(categoryTable, "extra", before.Categories[0], after.Categories[0])
	if err != nil {
		t.Fatal(err)
	}
	return []store.RecordChange{change}
}

// The repair changes the payment and remembers its category, each with an entry in the history, once. What
// another device sent is repaired in the store as well, although reading it shows it mended already.
func TestRepairingMoneyBack(t *testing.T) {
	ds := withPay(domain.KindIncome, "extra", true)
	raw := raw2JSON(t, ds)
	read, err := store.Import(raw)
	if err != nil {
		t.Fatal(err)
	}
	if err := moneyBackAsStored(raw, &read); err != nil || read.Transactions[0].CategoryID != "extra" || len(read.KV) != 0 {
		t.Fatalf("as stored: %+v, %q, %v", read.Transactions, read.KV, err)
	}
	changes, err := repairMoneyBack(&read)
	if err != nil || len(changes) != 4 {
		t.Fatalf("%d changes, %v", len(changes), err)
	}
	if p := read.Transactions[0]; p.CategoryID != "" || read.KV[moneyback.Key("pay")] != `{"category":"extra"}` {
		t.Errorf("repaired: %+v, %q", p, read.KV)
	}
	for _, e := range read.AuditEntries {
		if e.Command != repairCommand || len(e.Changes) != 1 {
			t.Errorf("entry: %+v", e)
		}
	}
	if again, err := repairMoneyBack(&read); err != nil || len(again) != 0 {
		t.Errorf("a second time: %+v, %v", again, err)
	}
	fine := withPay(domain.KindExpense, "extra", true)
	if changes, err := repairMoneyBack(&fine); err != nil || len(changes) != 0 || fine.Transactions[0].CategoryID != "extra" {
		t.Errorf("what is right: %+v, %v", changes, err)
	}
}

// Extra is a category for spending by now, so money back gets it again. The store has to be changed for that as well, not
// only what reading it shows.
func TestRepairingMoneyBackGivesItsCategoryBack(t *testing.T) {
	ds := withPay(domain.KindExpense, "", true)
	ds.KV = map[string]string{moneyback.Key("pay"): `{"category":"extra"}`}
	raw := raw2JSON(t, ds)
	read, err := store.Import(raw)
	if err != nil {
		t.Fatal(err)
	}
	if err := moneyBackAsStored(raw, &read); err != nil {
		t.Fatal(err)
	}
	changes, err := repairMoneyBack(&read)
	if err != nil || len(changes) != 4 || read.Transactions[0].CategoryID != "extra" || len(read.KV) != 0 {
		t.Errorf("%d changes, %v; %+v, %q", len(changes), err, read.Transactions, read.KV)
	}
}
