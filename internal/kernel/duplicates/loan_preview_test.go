// SPDX-License-Identifier: MIT

package duplicates_test

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/duplicates"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestCompareOnLoanPaymentsIncludesInterestAndEscrowRemoval(t *testing.T) {
	f := kerneltest.New(t)
	f.Clock.Set(time.Date(2026, time.April, 2, 12, 0, 0, 0, time.UTC))
	apr := 6.0
	esc := money.New(300_00, "USD")
	mar := time.Date(2026, time.March, 31, 0, 0, 0, 0, time.UTC)
	apr1 := time.Date(2026, time.April, 1, 0, 0, 0, 0, time.UTC)

	kerneltest.Seed(t, f, kernel.Accounts,
		domain.Account{ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OpeningBalance: usd(10_000_00)},
		domain.Account{ID: "home", Name: "Mortgage", Class: domain.ClassLiability, Type: domain.TypeMortgage, Currency: "USD",
			OpeningBalance: usd(-200_000_00), InterestRateAPR: &apr, MinPayment: usd(1_500_00), PaymentIncludes: &esc, DueDayOfMonth: 31},
	)
	kerneltest.Seed(t, f, kernel.Transactions,
		domain.Transaction{ID: "p-mar-out", AccountID: "chk", TransferAccountID: "home", TransferGroupID: "g-mar", Date: mar, Amount: usd(-1_500_00), Payee: "Mortgage", Source: domain.TxnSourceManual},
		domain.Transaction{ID: "p-mar-in", AccountID: "home", TransferAccountID: "chk", TransferGroupID: "g-mar", Date: mar, Amount: usd(1_500_00), Payee: "Checking", Source: domain.TxnSourceManual},
		domain.Transaction{ID: "loan-included-home-2026-03", AccountID: "home", Date: mar, Amount: usd(-300_00), Desc: "Taxes and insurance, estimated"},
		domain.Transaction{ID: "loan-interest-home-2026-03", AccountID: "home", Date: mar, Amount: usd(-1_000_00), Desc: "Interest, estimated"},
		domain.Transaction{ID: "p-apr-out", AccountID: "chk", TransferAccountID: "home", TransferGroupID: "g-apr", Date: apr1, Amount: usd(-1_500_00), Payee: "Mortgage", Source: domain.TxnSourceImported},
		domain.Transaction{ID: "p-apr-in", AccountID: "home", TransferAccountID: "chk", TransferGroupID: "g-apr", Date: apr1, Amount: usd(1_500_00), Payee: "Checking", Source: domain.TxnSourceImported},
		domain.Transaction{ID: "loan-included-home-2026-04", AccountID: "home", Date: apr1, Amount: usd(-300_00), Desc: "Taxes and insurance, estimated"},
		domain.Transaction{ID: "loan-interest-home-2026-04", AccountID: "home", Date: apr1, Amount: usd(-999_00), Desc: "Interest, estimated"},
	)

	svc := duplicates.New(f.Kernel)
	cmpRes, err := svc.Compare(t.Context(), "p-mar-out", nil)
	if err != nil {
		t.Fatal(err)
	}
	var homeEffect *duplicates.Effect
	for i := range cmpRes.Effects {
		if cmpRes.Effects[i].AccountID == "home" {
			homeEffect = &cmpRes.Effects[i]
		}
	}
	if homeEffect == nil {
		t.Fatalf("expected Mortgage effect in %+v", cmpRes.Effects)
	}
	// Removing Apr 1 payment ($1,500) also removes Apr 1 interest ($999) + escrow ($300), net +$201 owed -> $199,800.00.
	if homeEffect.After != usd(199_800_00) {
		t.Errorf("Mortgage preview After=%v, want $199,800.00", homeEffect.After)
	}
}
