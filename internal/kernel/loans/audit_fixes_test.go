// SPDX-License-Identifier: MIT

package loans_test

import (
	"errors"
	"math"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/integrity"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/loans"
	"github.com/monstercameron/CashFlux/internal/money"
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

	second := with(carLoan(), func(a *domain.Account) {
		a.ID = "future2"
		a.Name = "Later Car Loan"
		a.OpeningBalance = usd(0)
		a.OriginationDate = time.Date(2027, 4, 1, 0, 0, 0, 0, time.UTC)
		a.TermMonths = 60
		a.DueDayOfMonth = 1
	})
	f2, api2 := service(t, future, second)
	f2.Clock.Set(time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC))
	multi, err := api2.Page(t.Context(), loans.View{})
	if err != nil {
		t.Fatal(err)
	}
	wantStart := time.Date(2027, 2, 1, 0, 0, 0, 0, time.UTC)
	if multi.Answer.Case != loans.NotStarted || multi.Answer.Loan != "" || !multi.Answer.Last.Equal(wantStart) {
		t.Errorf("multi NotStarted Answer = %+v, want Case=notStarted Loan=\"\" Last=%s", multi.Answer, wantStart.Format(time.DateOnly))
	}

	paidOff := with(carLoan(), func(a *domain.Account) {
		a.ID = "done"
		a.Name = "Old Loan"
		a.OpeningBalance = usd(0)
	})
	f3, api3 := service(t, future, paidOff)
	f3.Clock.Set(time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC))
	mixed, err := api3.Page(t.Context(), loans.View{})
	if err != nil {
		t.Fatal(err)
	}
	if mixed.Answer.Case != loans.NotStarted || mixed.Answer.Loan != "" || !mixed.Answer.Last.Equal(wantStart) {
		t.Errorf("NotStarted+PaidOff Answer = %+v, want Case=notStarted Loan=\"\" Last=%s", mixed.Answer, wantStart.Format(time.DateOnly))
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

func TestLoansUnknownMemberReturnsNotFoundAndSharedOnly(t *testing.T) {
	mine := with(carLoan(), func(a *domain.Account) { a.OwnerID = "m1" })
	f, api := service(t, mine)
	kerneltest.Seed(t, f, kernel.Members, domain.Member{ID: "m1", Name: "Alice"})

	if _, err := api.Page(t.Context(), loans.View{MemberID: "ghost"}); !errors.Is(err, kernel.ErrNotFound) {
		t.Fatalf("unknown MemberID err = %v, want kernel.ErrNotFound", err)
	}
	shared, err := api.Page(t.Context(), loans.View{MemberID: "none"})
	if err != nil {
		t.Fatal(err)
	}
	if !shared.SharedOnly || shared.Member != "" || len(shared.Loans) != 0 {
		t.Fatalf("MemberID=none: SharedOnly=%v Member=%q len(Loans)=%d, want true, \"\", 0", shared.SharedOnly, shared.Member, len(shared.Loans))
	}
}

func TestLoansPageMarksMinInt64BalanceUnknown(t *testing.T) {
	bad := with(carLoan(), func(a *domain.Account) {
		a.ID = "bad"
		a.OpeningBalance = usd(math.MinInt64)
	})
	f, api := service(t, bad)
	f.Broken("overflowing balance", integrity.CheckNetWorth)

	for _, view := range []loans.View{{}, {AccountID: "bad"}} {
		got, err := api.Page(t.Context(), view)
		if err != nil {
			t.Fatalf("Page(%+v) err = %v, want nil with State=unknown", view, err)
		}
		if len(got.Loans) != 1 || got.Loans[0].State != loans.Unknown {
			t.Errorf("Page(%+v) Loans = %+v, want 1 loan with State=unknown", view, got.Loans)
		}
	}
}

func TestSetTermsRejectsUnknownRateKindAndCrossCurrencyIncludes(t *testing.T) {
	fresh := with(carLoan(), func(a *domain.Account) { a.ID = "fresh" })
	_, api := service(t, fresh)
	form, err := api.Form(t.Context(), "fresh")
	if err != nil {
		t.Fatal(err)
	}
	// Unknown RateKind must be rejected even with no booked interest.
	_, err = api.SetTerms(t.Context(), loans.Edit{
		Terms: loans.Terms{AccountID: "fresh", Rate: percent(t, 7), RateKind: loans.RateKind("garbage")},
		Stamp: form.Stamp,
	})
	var inv *kernel.InvalidError
	if !errors.As(err, &inv) || len(inv.Problems) != 1 || inv.Problems[0].Field != "rateKind" || inv.Problems[0].Code != loans.ProblemRateKind {
		t.Fatalf("SetTerms(garbage RateKind) err = %v, want InvalidError(rateKind, %s)", err, loans.ProblemRateKind)
	}
	// Wrong-currency Payment must not falsely flag valid USD Includes.
	eurPay := money.New(10_00, "EUR")
	usdInc := usd(50_00)
	_, err = api.SetTerms(t.Context(), loans.Edit{
		Terms: loans.Terms{AccountID: "fresh", Payment: &eurPay, Includes: &usdInc},
		Stamp: form.Stamp,
	})
	if !errors.As(err, &inv) || len(inv.Problems) != 1 || inv.Problems[0].Field != "payment" || inv.Problems[0].Code != loans.ProblemCurrency {
		t.Fatalf("SetTerms(EUR payment, USD includes) err = %v, want only payment currency error", err)
	}
}
