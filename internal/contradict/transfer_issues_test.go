// SPDX-License-Identifier: MIT

package contradict

import (
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestCheckTransfersCrossCurrencyAndIncomingUnmatched(t *testing.T) {
	day := time.Date(2026, time.November, 2, 0, 0, 0, 0, time.UTC)
	accounts := []domain.Account{
		{ID: "chk", Name: "Joint Checking", Class: domain.ClassAsset, Currency: "USD", OpeningBalance: money.New(100_000, "USD")},
		{ID: "sav", Name: "Joint Savings", Class: domain.ClassAsset, Currency: "USD", OpeningBalance: money.New(50_000, "USD")},
		{ID: "eurcard", Name: "Travel Card (EUR)", Class: domain.ClassLiability, LiabilitySign: domain.LiabilityNegativeOwed, Currency: "EUR", OpeningBalance: money.New(0, "EUR")},
	}

	// #45: Healthy cross-currency transfer (-$10 USD to +€9.26 EUR on negative-owed card) must emit 0 findings.
	healthyFX := Check(Data{
		Accounts: accounts,
		Transactions: []domain.Transaction{
			{ID: "fx-out", AccountID: "chk", TransferAccountID: "eurcard", Date: day, Amount: money.New(-1_000, "USD")},
			{ID: "fx-in", AccountID: "eurcard", TransferAccountID: "chk", Date: day, Amount: money.New(926, "EUR")},
		},
	})
	if len(healthyFX) != 0 {
		t.Fatalf("healthy cross-currency transfer produced findings: %+v", healthyFX)
	}

	// #45: Same-direction corrupted cross-currency pair emits at most 1 finding with HasDelta=false (never sums USD+EUR).
	badFX := Check(Data{
		Accounts: accounts,
		Transactions: []domain.Transaction{
			{ID: "fx-a", AccountID: "chk", TransferAccountID: "eurcard", Date: day, Amount: money.New(-1_000, "USD")},
			{ID: "fx-b", AccountID: "eurcard", TransferAccountID: "chk", Date: day, Amount: money.New(-926, "EUR")},
		},
	})
	if len(badFX) != 1 || badFX[0].HasDelta {
		t.Fatalf("corrupted cross-currency transfer findings = %+v, want 1 with HasDelta=false", badFX)
	}

	// #54 + #46: Unmatched incoming transfer leg is detected with account name, date, and currency.
	incoming := Check(Data{
		Accounts: accounts,
		Transactions: []domain.Transaction{
			{ID: "inc-only", AccountID: "sav", TransferAccountID: "chk", Date: day, Amount: money.New(9_137, "USD")},
		},
	})
	if len(incoming) != 1 || incoming[0].Kind != KindOneSidedTransfer || incoming[0].DeltaMinor != 9_137 || incoming[0].Currency != "USD" {
		t.Fatalf("unmatched incoming transfer findings = %+v", incoming)
	}
	if desc := Describe(incoming[0]); !strings.Contains(desc, "Joint Savings") || !strings.Contains(desc, "2026-11-02") {
		t.Fatalf("unmatched incoming description missing context: %q", desc)
	}

	// #38: Holdings vs balance finding identifies the affected account by name.
	holdings := Check(Data{
		Accounts: []domain.Account{
			{ID: "inv1", Name: "Joint Brokerage", Class: domain.ClassAsset, Currency: "USD", OpeningBalance: money.New(100_000, "USD")},
		},
		Holdings: []domain.Holding{
			{ID: "h1", AccountID: "inv1", Shares: 10, CurrentPriceMinorPerShare: 15_000},
		},
	})
	if len(holdings) != 1 || !strings.Contains(Describe(holdings[0]), "Joint Brokerage") || holdings[0].Currency != "USD" {
		t.Fatalf("holdings finding = %+v", holdings)
	}
}
