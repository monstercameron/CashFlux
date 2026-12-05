// SPDX-License-Identifier: MIT

package txntable

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/txnfilter"
)

func TestPresetCountsWithAccountsCollapsesPairedTransfers_269(t *testing.T) {
	now := time.Date(2026, 12, 15, 0, 0, 0, 0, time.UTC)
	accounts := []domain.Account{
		{ID: "chk", Name: "Checking", Type: domain.TypeChecking, Currency: "USD"},
		{ID: "sav", Name: "Savings", Type: domain.TypeSavings, Currency: "USD"},
	}
	rows := []domain.Transaction{
		{ID: "pay", AccountID: "chk", Date: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), Amount: money.New(470000, "USD"), Payee: "Salary", CategoryID: "inc"},
		{ID: "rent", AccountID: "chk", Date: time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC), Amount: money.New(-185000, "USD"), Payee: "Rent", CategoryID: "housing"},
		{ID: "xfer-out", AccountID: "chk", Date: time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC), Amount: money.New(-120000, "USD"), Payee: "Transfer to Savings", TransferAccountID: "sav"},
		{ID: "xfer-in", AccountID: "sav", Date: time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC), Amount: money.New(120000, "USD"), Payee: "Transfer from Checking", TransferAccountID: "chk"},
		{ID: "small", AccountID: "chk", Date: time.Date(2026, 12, 6, 0, 0, 0, 0, time.UTC), Amount: money.New(-1500, "USD"), Payee: "Coffee"},
	}
	rates := currency.Rates{Base: "USD"}
	labels := txnfilter.Labels{BaseCurrency: "USD"}
	scope := txnfilter.Criteria{From: "2026-12-01", To: "2026-12-31"}

	got := PresetCountsWithAccounts(rows, accounts, scope, labels, rates, "USD", now)

	// Large ($100+) should match the 3 visible rows (Salary, Rent, 1 grouped Transfer), not 4 raw legs.
	if got.Large != 3 {
		t.Fatalf("Large = %d, want 3 (transfer pair must count as 1 visible row)", got.Large)
	}
	// ThisMonth should also collapse the transfer pair: 4 visible rows instead of 5 raw legs.
	if got.ThisMonth != 4 {
		t.Fatalf("ThisMonth = %d, want 4", got.ThisMonth)
	}
	// Uncategorized excludes transfers, so only Coffee counts.
	if got.Uncategorized != 1 {
		t.Fatalf("Uncategorized = %d, want 1", got.Uncategorized)
	}

	// Single-account scope keeps the transfer leg visible for that account (no partner to collapse with).
	single := scope
	single.Account = "chk"
	gotSingle := PresetCountsWithAccounts(rows, accounts, single, labels, rates, "USD", now)
	if gotSingle.Large != 3 {
		t.Fatalf("single-account Large = %d, want 3", gotSingle.Large)
	}
}
