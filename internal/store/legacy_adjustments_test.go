// SPDX-License-Identifier: MIT

package store

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestImportMigratesLegacyBalanceAdjustments(t *testing.T) {
	day := time.Date(2026, time.August, 17, 0, 0, 0, 0, time.UTC)
	ds := Dataset{
		SchemaVersion: 2,
		Accounts: []domain.Account{
			{ID: "prop", Name: "Home", Type: domain.TypeProperty, Class: domain.ClassAsset, Currency: "USD"},
			{ID: "inv", Name: "Brokerage", Type: domain.TypeInvestment, Class: domain.ClassAsset, Currency: "USD"},
			{ID: "util", Name: "Electric", Type: domain.TypeUtilities, Class: domain.ClassLiability, Currency: "USD"},
		},
		Categories: []domain.Category{
			{ID: "misc", Name: "Misc", Kind: domain.KindExpense},
		},
		Transactions: []domain.Transaction{
			{
				ID: "legacy-market", AccountID: "prop", Date: day, Desc: "Balance adjustment",
				Amount: money.New(32_500_00, "USD"), ExcludeFromReports: true,
				Tags: []string{"account-adjustment", "offset"},
			},
			{
				ID: "legacy-reconcile", AccountID: "inv", Date: day, Desc: "Balance adjustment",
				Amount: money.New(2_700_00, "USD"), ExcludeFromReports: true,
				Tags: []string{"reconciliation-checkpoint", "offset"},
			},
			{
				ID: "legacy-util", AccountID: "util", Date: day, Desc: "Balance adjustment",
				Amount: money.New(1_100_00, "USD"), ExcludeFromReports: true,
				Tags: []string{"utility-zero-balance", "offset"},
			},
			{
				// Categorized excluded purchase must NOT become a checkpoint.
				ID: "excluded-purchase", AccountID: "inv", Date: day, CategoryID: "misc",
				Desc: "Manual fee", Amount: money.New(-50_00, "USD"), ExcludeFromReports: true,
				Tags: []string{"account-adjustment"},
			},
			{
				// Non-excluded entry with an adjustment tag must NOT become a checkpoint.
				ID: "counted-row", AccountID: "inv", Date: day,
				Desc: "Dividend", Amount: money.New(25_00, "USD"), ExcludeFromReports: false,
				Tags: []string{"account-adjustment"},
			},
		},
	}
	raw, err := json.Marshal(ds)
	if err != nil {
		t.Fatal(err)
	}
	got, err := Import(raw)
	if err != nil {
		t.Fatalf("Import failed: %v", err)
	}
	byID := map[string]domain.Transaction{}
	for _, tx := range got.Transactions {
		byID[tx.ID] = tx
	}
	for _, id := range []string{"legacy-market", "legacy-reconcile", "legacy-util"} {
		tx := byID[id]
		if !tx.IsBalanceCheckpoint() || !tx.OnlyCorrects() {
			t.Errorf("%s: want BalanceCheckpoint & OnlyCorrects, got BalanceCheckpointAt=%v OnlyCorrects=%v", id, tx.BalanceCheckpointAt, tx.OnlyCorrects())
		}
		if !tx.BalanceCheckpointAt.Equal(day) {
			t.Errorf("%s: BalanceCheckpointAt = %v, want %v", id, tx.BalanceCheckpointAt, day)
		}
	}
	for _, id := range []string{"excluded-purchase", "counted-row"} {
		tx := byID[id]
		if tx.IsBalanceCheckpoint() || tx.OnlyCorrects() {
			t.Errorf("%s: should remain a normal transaction, got BalanceCheckpointAt=%v OnlyCorrects=%v", id, tx.BalanceCheckpointAt, tx.OnlyCorrects())
		}
	}
}

func TestImportAcceptsUTF8BOM(t *testing.T) {
	raw, err := Export(Dataset{
		Accounts: []domain.Account{{ID: "chk", Name: "Checking", Type: domain.TypeChecking, Class: domain.ClassAsset, Currency: "USD"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	withBOM := append([]byte{0xef, 0xbb, 0xbf}, raw...)
	got, err := Import(withBOM)
	if err != nil {
		t.Fatalf("Import with UTF-8 BOM failed: %v", err)
	}
	if len(got.Accounts) != 1 || got.Accounts[0].ID != "chk" {
		t.Fatalf("got accounts %+v, want [chk]", got.Accounts)
	}
}
