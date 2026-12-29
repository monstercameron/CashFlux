// SPDX-License-Identifier: MIT

package loans_test

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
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
