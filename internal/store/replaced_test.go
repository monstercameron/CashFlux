// SPDX-License-Identifier: MIT

package store

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestReplacedRecordCount(t *testing.T) {
	export := func(ds Dataset) []byte {
		t.Helper()
		raw, err := Export(ds)
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}

	base := EmptyDataset()
	base.Accounts = []domain.Account{
		{ID: "acc-1", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OpeningBalance: money.New(1000, "USD")},
	}
	base.Tasks = []domain.Task{
		{ID: "t-1", Title: "Pay rent", Status: domain.StatusOpen},
	}
	baseJSON := export(base)

	// Identical copies replace nothing.
	if n, err := ReplacedRecordCount(baseJSON, baseJSON); err != nil || n != 0 {
		t.Fatalf("identical = (%d, %v), want (0, nil)", n, err)
	}

	// Strictly additive incoming copy replaces nothing.
	added := base
	added.Accounts = append([]domain.Account(nil), base.Accounts...)
	added.Accounts = append(added.Accounts, domain.Account{
		ID: "acc-2", Name: "Savings", Class: domain.ClassAsset, Type: domain.TypeSavings, Currency: "USD", OpeningBalance: money.New(500, "USD"),
	})
	if n, err := ReplacedRecordCount(baseJSON, export(added)); err != nil || n != 0 {
		t.Fatalf("additive = (%d, %v), want (0, nil)", n, err)
	}

	// Device-local KV/SettingsKV differences are ignored.
	kvOnly := base
	kvOnly.KV = map[string]string{"ui": "diff"}
	kvOnly.SettingsKV = map[string]string{"theme": "dark"}
	if n, err := ReplacedRecordCount(baseJSON, export(kvOnly)); err != nil || n != 0 {
		t.Fatalf("kv-only = (%d, %v), want (0, nil)", n, err)
	}

	// Removing one record and turning back an edit on another counts both.
	older := EmptyDataset()
	older.Accounts = []domain.Account{
		{ID: "acc-1", Name: "Old name", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OpeningBalance: money.New(1000, "USD")},
	}
	if n, err := ReplacedRecordCount(baseJSON, export(older)); err != nil || n != 2 {
		t.Fatalf("removed+changed = (%d, %v), want (2, nil)", n, err)
	}

	// PayeeAlias removed counts 1.
	withAlias := base
	withAlias.PayeeAliases = []domain.PayeeAlias{{ID: "pa-1", RawPayee: "AMZN", Display: "Amazon"}}
	if n, err := ReplacedRecordCount(export(withAlias), baseJSON); err != nil || n != 1 {
		t.Fatalf("removed alias = (%d, %v), want (1, nil)", n, err)
	}

	// Changed settings counts 1.
	diffSettings := base
	diffSettings.Settings.BaseCurrency = "EUR"
	if n, err := ReplacedRecordCount(export(diffSettings), baseJSON); err != nil || n != 1 {
		t.Fatalf("changed settings = (%d, %v), want (1, nil)", n, err)
	}
}
