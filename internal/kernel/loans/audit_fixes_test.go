// SPDX-License-Identifier: MIT

package loans_test

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/loans"
)

func TestFutureStartingLoanIsNotPaidOff(t *testing.T) {
	future := with(carLoan(), func(a *domain.Account) {
		a.ID = "future"
		a.Name = "Future Car Loan"
		a.OpeningBalance = usd(0)
		a.OriginationDate = time.Date(2027, 2, 1, 0, 0, 0, 0, time.UTC)
		a.TermMonths = 60
		a.DueDayOfMonth = 1
	})
	f, api := service(t, future)
	f.Clock.Set(time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC))

	got, err := api.Page(t.Context(), loans.View{})
	if err != nil {
		t.Fatal(err)
	}
	if len(got.PaidOff) != 0 {
		t.Errorf("PaidOff = %+v, want empty for future-starting loan", got.PaidOff)
	}
	if len(got.Loans) != 1 || got.Loans[0].State != loans.NotStarted {
		t.Errorf("Loans = %+v, want 1 loan with State=notStarted", got.Loans)
	}
	if got.Loans[0].Old {
		t.Errorf("Old = true, want false before loan starts")
	}
	if got.Answer.Case != loans.NotStarted {
		t.Errorf("Answer.Case = %q, want %q", got.Answer.Case, loans.NotStarted)
	}
	if got.Loan == nil || got.Loan.State != loans.NotStarted {
		t.Errorf("Loan = %+v, want State=notStarted", got.Loan)
	}
}

func TestLoanBalancesAreStrictlyIncreasingWhenLate(t *testing.T) {
	late := with(carLoan(), func(a *domain.Account) {
		a.ID = "late-loan"
		a.Name = "Late Loan"
		a.OpeningBalance = usd(-10000_00)
		a.DueDayOfMonth = 25
		a.MinPayment = usd(400_00)
		a.BalanceAsOf = time.Date(2026, 11, 25, 0, 0, 0, 0, time.UTC)
	})
	f, api := service(t, late)
	f.Clock.Set(time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC))
	kerneltest.Seed(t, f, kernel.Transactions,
		domain.Transaction{ID: "p-out", AccountID: "checking", Date: time.Date(2026, 11, 25, 0, 0, 0, 0, time.UTC), Amount: usd(-400_00), TransferAccountID: "late-loan", TransferGroupID: "nov"},
		domain.Transaction{ID: "p-in", AccountID: "late-loan", Date: time.Date(2026, 11, 25, 0, 0, 0, 0, time.UTC), Amount: usd(400_00), TransferAccountID: "checking", TransferGroupID: "nov"},
	)
	got, err := api.Page(t.Context(), loans.View{})
	if err != nil {
		t.Fatal(err)
	}
	if got.Loan == nil || len(got.Loan.Balances) == 0 {
		t.Fatalf("expected Loan.Balances, got %+v", got.Loan)
	}
	pts := got.Loan.Balances
	for i := 1; i < len(pts); i++ {
		if !pts[i].Day.After(pts[i-1].Day) {
			t.Errorf("Balances[%d].Day = %s not after Balances[%d].Day = %s", i, pts[i].Day.Format(time.DateOnly), i-1, pts[i-1].Day.Format(time.DateOnly))
		}
	}
}
