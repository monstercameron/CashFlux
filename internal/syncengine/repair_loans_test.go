// SPDX-License-Identifier: MIT

package syncengine

import (
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/repay"
	"github.com/monstercameron/CashFlux/internal/store"
)

func TestRepairLoansIgnoresCreditShareCategoryAndUsesShareMonth(t *testing.T) {
	apr := 12.0
	loan := domain.Account{
		ID: "car", Name: "Car Loan", Class: domain.ClassLiability, Type: domain.TypeLoan,
		Currency: "USD", LiabilitySign: domain.LiabilityNegativeOwed,
		OpeningBalance: money.New(-10_000_00, "USD"), InterestRateAPR: &apr,
		DueDayOfMonth: 15, MinPayment: money.New(500_00, "USD"),
		BalanceAsOf: time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC),
	}
	checking := domain.Account{
		ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking,
		Currency: "USD", OpeningBalance: money.New(50_000_00, "USD"),
	}
	// Earlier interest share was turned into a positive credit (refund) with an income category.
	// A newer expense interest share should NOT inherit that income category during sync repair.
	pApr := domain.Transaction{
		ID: "p-apr", AccountID: "car", TransferAccountID: "chk", TransferGroupID: "g-apr",
		Date: time.Date(2026, 4, 15, 0, 0, 0, 0, time.UTC), Amount: money.New(500_00, "USD"),
	}
	creditShare := domain.Transaction{
		ID: repay.InterestPrefix + "car-2026-04", AccountID: "car",
		Date: time.Date(2026, 4, 15, 0, 0, 0, 0, time.UTC), Amount: money.New(25_00, "USD"),
		CategoryID: "cat-income", ShareSource: domain.ShareByPerson,
	}
	pMay := domain.Transaction{
		ID: "p-may", AccountID: "car", TransferAccountID: "chk", TransferGroupID: "g-may",
		Date: time.Date(2026, 5, 15, 0, 0, 0, 0, time.UTC), Amount: money.New(500_00, "USD"),
	}
	loanNoAPR := loan
	loanNoAPR.InterestRateAPR = nil
	sideA := store.Dataset{
		Accounts:     []domain.Account{checking, loan},
		Transactions: []domain.Transaction{pApr, creditShare},
	}
	sideB := store.Dataset{
		Accounts:     []domain.Account{checking, loanNoAPR},
		Transactions: []domain.Transaction{pApr, creditShare, pMay},
	}
	merged := store.Dataset{
		Accounts:     []domain.Account{checking, loan},
		Transactions: []domain.Transaction{pApr, creditShare, pMay},
	}
	if _, err := repairLoans(&merged, time.Date(2026, 5, 20, 0, 0, 0, 0, time.UTC), sideA, sideB); err != nil {
		t.Fatal(err)
	}
	idx := slices.IndexFunc(merged.Transactions, func(r domain.Transaction) bool {
		return r.ID == repay.InterestPrefix+"car-2026-05"
	})
	if idx < 0 {
		t.Fatalf("expected May interest share to be booked, got %+v", merged.Transactions)
	}
	if got := merged.Transactions[idx].CategoryID; got != "" {
		t.Fatalf("May interest expense inherited credit share's category %q, want empty", got)
	}

	// Verify loanSideOf records the share's due month ("2026-01") when its payment date is in Feb.
	lateShare := domain.Transaction{
		ID: repay.InterestPrefix + "car-2026-01", AccountID: "car",
		Date: time.Date(2026, 2, 3, 0, 0, 0, 0, time.UTC), Amount: money.New(-100_00, "USD"),
	}
	ls := loanSideOf(store.Dataset{Accounts: []domain.Account{loan}}, loan, []domain.Transaction{lateShare})
	if ls.scope.From != "2026-01" {
		t.Fatalf("loanSideOf scope.From = %q, want 2026-01", ls.scope.From)
	}
}
