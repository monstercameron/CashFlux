// SPDX-License-Identifier: MIT

package budgeting

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestEvaluateFlexCountsTransferPaidFixedBills(t *testing.T) {
	cats := []domain.Category{
		{ID: "car", Name: "Car", Kind: domain.KindExpense, CategoryClass: domain.ClassFixed},
		{ID: "food", Name: "Food", Kind: domain.KindExpense, CategoryClass: domain.ClassFlex},
	}
	accounts := []domain.Account{
		{ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD"},
		{ID: "loan", Name: "Car loan", Class: domain.ClassLiability, Type: domain.TypeLoan, Currency: "USD"},
	}
	recs := []domain.Recurring{
		{
			ID: "r-car", Label: "Car payment", Amount: money.New(-30000, "USD"),
			Cadence: domain.CadenceMonthly, NextDue: time.Date(2026, time.December, 10, 0, 0, 0, 0, time.UTC),
			AccountID: "chk", CategoryID: "car",
		},
	}
	txns := []domain.Transaction{
		{ID: "t1", AccountID: "chk", TransferAccountID: "loan", Date: time.Date(2026, time.December, 10, 0, 0, 0, 0, time.UTC), Payee: "Car payment", Desc: "Car payment", Amount: money.New(-30000, "USD")},
		{ID: "t2", AccountID: "loan", TransferAccountID: "chk", Date: time.Date(2026, time.December, 10, 0, 0, 0, 0, time.UTC), Payee: "Car payment", Desc: "Car payment", Amount: money.New(30000, "USD")},
	}
	start := time.Date(2026, time.December, 1, 0, 0, 0, 0, time.UTC)
	end := time.Date(2027, time.January, 1, 0, 0, 0, 0, time.UTC)
	rates := currency.Rates{Base: "USD"}

	got, err := FlexInput{Categories: cats, Ledger: NewNettedLedger(txns), Recurring: recs, Accounts: accounts, Target: 100000, Rates: rates, Start: start, End: end}.Evaluate()
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Fixed) != 1 {
		t.Fatalf("Fixed rows = %d, want 1", len(got.Fixed))
	}
	row := got.Fixed[0]
	if !row.Paid || row.Actual.Amount != 30000 || row.Expected.Amount != 30000 {
		t.Fatalf("Fixed Car row = Expected:%v Actual:%v Paid:%v, want $300 / $300 / true", row.Expected, row.Actual, row.Paid)
	}
}
