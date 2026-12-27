// SPDX-License-Identifier: MIT

package syncengine

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/store"
)

func TestCompareDatasetSnapshotsCoversOpeningBalanceEquivalentAndUnshown(t *testing.T) {
	base := store.Dataset{
		Accounts: []domain.Account{{
			ID: "a1", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking,
			Currency: "USD", OpeningBalance: money.New(10000, "USD"),
		}},
		Settings: store.Settings{BaseCurrency: "USD"},
	}
	rawBase, err := store.Export(base)
	if err != nil {
		t.Fatal(err)
	}

	t.Run("revision-only equivalent snapshots", func(t *testing.T) {
		cmp, err := CompareDatasetSnapshots(rawBase, rawBase)
		if err != nil {
			t.Fatal(err)
		}
		if len(cmp.Changes) != 0 || !cmp.SnapshotsEquivalent || cmp.HasUnshownDifferences {
			t.Fatalf("got changes=%d equiv=%v unshown=%v, want 0/true/false", len(cmp.Changes), cmp.SnapshotsEquivalent, cmp.HasUnshownDifferences)
		}
	})

	t.Run("opening balance difference is surfaced in record diff", func(t *testing.T) {
		changed := base
		changed.Accounts = []domain.Account{{
			ID: "a1", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking,
			Currency: "USD", OpeningBalance: money.New(25000, "USD"),
		}}
		rawChanged, err := store.Export(changed)
		if err != nil {
			t.Fatal(err)
		}
		cmp, err := CompareDatasetSnapshots(rawBase, rawChanged)
		if err != nil {
			t.Fatal(err)
		}
		if len(cmp.Changes) != 1 || cmp.Changes[0].Entity != "account" || cmp.Changes[0].ID != "a1" {
			t.Fatalf("expected account balance change to be reported, got %+v", cmp.Changes)
		}
	})

	t.Run("non-listed settings difference is flagged as unshown", func(t *testing.T) {
		other := base
		other.Settings.BaseCurrency = "EUR"
		rawOther, err := store.Export(other)
		if err != nil {
			t.Fatal(err)
		}
		cmp, err := CompareDatasetSnapshots(rawBase, rawOther)
		if err != nil {
			t.Fatal(err)
		}
		if len(cmp.Changes) != 0 || cmp.SnapshotsEquivalent || !cmp.HasUnshownDifferences {
			t.Fatalf("got changes=%d equiv=%v unshown=%v, want 0/false/true", len(cmp.Changes), cmp.SnapshotsEquivalent, cmp.HasUnshownDifferences)
		}
	})

	t.Run("transaction moneyBack difference is surfaced in record diff", func(t *testing.T) {
		a := base
		a.Transactions = []domain.Transaction{{
			ID: "tx1", AccountID: "a1", Payee: "Refund", Amount: money.New(3500, "USD"), MoneyBack: false,
		}}
		b := base
		b.Transactions = []domain.Transaction{{
			ID: "tx1", AccountID: "a1", Payee: "Refund", Amount: money.New(3500, "USD"), MoneyBack: true,
		}}
		rawA, err := store.Export(a)
		if err != nil {
			t.Fatal(err)
		}
		rawB, err := store.Export(b)
		if err != nil {
			t.Fatal(err)
		}
		cmp, err := CompareDatasetSnapshots(rawA, rawB)
		if err != nil {
			t.Fatal(err)
		}
		if len(cmp.Changes) != 1 || cmp.Changes[0].Entity != "transaction" || cmp.Changes[0].ID != "tx1" {
			t.Fatalf("expected transaction moneyBack change to be reported, got %+v", cmp.Changes)
		}
	})
}
