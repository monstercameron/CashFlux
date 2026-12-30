// SPDX-License-Identifier: MIT

package apphost

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/debt"
	"github.com/monstercameron/CashFlux/internal/kernel/loans"
	"github.com/monstercameron/CashFlux/internal/money"
)

func utcOn(year int, month time.Month, day int) time.Time {
	return time.Date(year, month, day, 0, 0, 0, 0, time.UTC)
}

// homeLoan is a loan of $200,000.00 at 4%, with the payment of March made, whose rate is 6.5% from 1 July.
func homeLoan(t *testing.T, change func(*domain.Account)) (*Host, *time.Time) {
	t.Helper()
	now := utcOn(2026, 3, 20).Add(12 * time.Hour)
	home := domain.Account{ID: "home", Name: "Home loan", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, Class: domain.ClassLiability,
		Type: domain.TypeMortgage, Currency: "USD", LiabilitySign: domain.LiabilityNegativeOwed, OpeningBalance: money.New(-200_000_00, "USD"),
		MinPayment: money.New(1200_00, "USD"), DueDayOfMonth: 10, InterestRateAPR: domain.APR(4), IncludeInPayoff: new(true)}
	if change != nil {
		change(&home)
	}
	h, _, _ := openLoanApp(t, func() time.Time { return now }, []domain.Account{home, {ID: "checking", Name: "Checking", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
		Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OpeningBalance: money.New(500_000_00, "USD")}}, nil, nil)
	payHome(t, h, utcOn(2026, 3, 10), home.MinPayment)
	form, err := h.Loans.Form(t.Context(), "home")
	if err != nil {
		t.Fatal(err)
	}
	rate, err := money.Percent(6.5)
	if err != nil {
		t.Fatal(err)
	}
	edit := form.Edit
	edit.Rate, edit.RateKind, edit.RateFrom = &rate, loans.RateChanged, utcOn(2026, 7, 1)
	if _, err := h.Loans.SetTerms(t.Context(), edit); err != nil {
		t.Fatal(err)
	}
	return h, &now
}

func payHome(t *testing.T, h *Host, day time.Time, amount money.Money) {
	t.Helper()
	if amount.IsZero() {
		amount = money.New(1000_00, "USD")
	}
	if _, err := h.Accounts.Transfer(t.Context(), accounts.Transfer{ID: "pay" + day.Format(time.DateOnly), FromAccountID: "checking", ToAccountID: "home", Amount: amount, Day: day}); err != nil {
		t.Fatal(err)
	}
}

func loanPage(t *testing.T, h *Host) loans.Page {
	t.Helper()
	page, err := h.Loans.Page(t.Context(), loans.View{AccountID: "home"})
	if err != nil {
		t.Fatal(err)
	}
	return page
}

// The day a loan ends was June 2046 with $91,754.97 of interest until the new rate began, and jumped to
// January 2062 and $312,849.50 on that day when nothing was paid in between. With the payments it is
// December 2060.
func TestTheEndOfALoanCountsWithARateThatBeginsLater(t *testing.T) {
	h, now := homeLoan(t, nil)
	page := loanPage(t, h)
	if !page.Answer.Last.Equal(utcOn(2060, 12, 10)) || page.Answer.Interest.Amount.Amount != 300_803_38 {
		t.Errorf("paid off on %s for %v", page.Answer.Last.Format(time.DateOnly), page.Answer.Interest.Amount)
	}
	next := page.Answer.Next
	if next == nil || !next.From.Equal(utcOn(2026, 7, 1)) || next.Rate.Cmp(mustPercent(t, 6.5)) != 0 || next.Payment != nil || page.Loan.Facts.Next == nil {
		t.Errorf("the new rate is %+v", next)
	}

	// Debt, for the loan by itself and as the only one in the plan.
	detail, err := h.Debt.Detail(t.Context(), "home", debt.View{})
	if err != nil {
		t.Fatal(err)
	}
	if !detail.Own.Equal(page.Answer.Last) || !detail.Done.Equal(page.Answer.Last) || detail.Interest != page.Answer.Interest.Amount {
		t.Errorf("Debt says %s, %s and %v; Loans says %s and %v", detail.Own, detail.Done, detail.Interest, page.Answer.Last, page.Answer.Interest.Amount)
	}
	if detail.NextRate == nil || !detail.RateFrom.Equal(utcOn(2026, 7, 1)) {
		t.Errorf("Debt says %v from %s", detail.NextRate, detail.RateFrom)
	}

	// The form says that the rate is saved.
	form, err := h.Accounts.Form(t.Context(), "home")
	if err != nil || form.NextRate == nil || !form.RateBegins.Equal(utcOn(2026, 7, 1)) || form.APR == nil || *form.APR != 4 {
		t.Errorf("the account has %v from %s, %v", form.NextRate, form.RateBegins, err)
	}

	// Paid as planned, the page says the same day after the new rate began, and the interest is what the
	// schedule had left.
	later := page.Loan.Years[0].Months
	left := page.Answer.Interest.Amount.Amount
	for i, day := range []time.Time{utcOn(2026, 4, 10), utcOn(2026, 5, 10), utcOn(2026, 6, 10), utcOn(2026, 7, 10), utcOn(2026, 8, 10)} {
		*now = day.Add(12 * time.Hour)
		payHome(t, h, day, money.New(1200_00, "USD"))
		left -= later[i].Interest.Amount
		if got := loanPage(t, h); !got.Answer.Last.Equal(page.Answer.Last) || got.Answer.Interest.Amount.Amount != left {
			t.Errorf("on %s: %s and %v, planned %s and %d", day.Format(time.DateOnly), got.Answer.Last.Format(time.DateOnly), got.Answer.Interest.Amount, page.Answer.Last.Format(time.DateOnly), left)
		}
	}
	if got := loanPage(t, h).Answer.Next; got != nil {
		t.Errorf("the rate began, and the page still announces %+v", got)
	}
}

// A payment that is worked out from the term is worked out again, and the page says what it becomes.
func TestAWorkedOutPaymentFollowsTheRate(t *testing.T) {
	h, now := homeLoan(t, func(a *domain.Account) {
		a.MinPayment, a.OriginationDate, a.TermMonths = money.Money{}, utcOn(2026, 3, 10), 360
	})
	page := loanPage(t, h)
	if !page.Answer.Last.Equal(utcOn(2056, 2, 10)) || page.Answer.Next == nil || page.Answer.Next.Payment == nil || page.Answer.Next.Payment.Amount <= page.Loan.Payment.Amount {
		t.Fatalf("%+v with %+v", page.Answer, page.Answer.Next)
	}
	becomes := *page.Answer.Next.Payment
	for month := time.April; month <= time.June; month++ {
		*now = utcOn(2026, month, 10).Add(12 * time.Hour)
		payHome(t, h, utcOn(2026, month, 10), page.Loan.Payment)
	}
	*now = utcOn(2026, 7, 1).Add(12 * time.Hour)
	if got := loanPage(t, h); got.Loan.Payment.Amount-becomes.Amount > 1 || becomes.Amount-got.Loan.Payment.Amount > 1 {
		t.Errorf("the payment becomes %v, and was announced as %v", got.Loan.Payment, becomes)
	}
}

// A payment that covers the interest only until the new rate begins says from when it does not.
func TestARateThatMakesALoanStayOpen(t *testing.T) {
	h, _ := homeLoan(t, func(a *domain.Account) { a.MinPayment = money.New(1000_00, "USD") })
	page := loanPage(t, h)
	if a := page.Answer; a.Case != loans.NeverEnds || !a.Short.Equal(utcOn(2026, 7, 10)) || a.MonthInterest.Amount <= 1000_00 || a.Next == nil {
		t.Errorf("%+v", a)
	}
	if next := page.Loan.Next; next == nil || !next.Principal.IsPositive() {
		t.Errorf("the next payment is %+v", next)
	}
}

func mustPercent(t *testing.T, percent float64) money.Rate {
	t.Helper()
	rate, err := money.Percent(percent)
	if err != nil {
		t.Fatal(err)
	}
	return rate
}
