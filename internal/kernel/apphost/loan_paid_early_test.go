// SPDX-License-Identifier: MIT

package apphost

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/debt"
	"github.com/monstercameron/CashFlux/internal/money"
)

// A payment that comes three days before its day has its interest booked with it. Loans and Debt charged
// the same month again until the day had passed: $1,345.49 of interest to go, and $1,233.31 after it.
func TestAnEarlyPaymentOwesItsInterestOnce(t *testing.T) {
	now, apr := utcOn(2026, 3, 12).Add(12*time.Hour), 7.4
	h, _, _ := openLoanApp(t, func() time.Time { return now }, []domain.Account{
		{ID: "checking", Name: "Checking", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, Class: domain.ClassAsset, Type: domain.TypeChecking,
			Currency: "USD", OpeningBalance: money.New(20_000_00, "USD")},
		{ID: "home", Name: "Car loan", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, Class: domain.ClassLiability, Type: domain.TypeLoan,
			Currency: "USD", OpeningBalance: money.New(-16_200_00, "USD"), InterestRateAPR: &apr, MinPayment: money.New(700_00, "USD"), DueDayOfMonth: 15},
	}, nil, nil)
	if _, err := h.Accounts.Transfer(t.Context(), accounts.Transfer{ID: "early", FromAccountID: "checking", ToAccountID: "home", Amount: money.New(700_00, "USD"), Day: utcOn(2026, 3, 12)}); err != nil {
		t.Fatal(err)
	}
	for _, day := range []int{12, 15, 16, 31} {
		now = utcOn(2026, 3, day).Add(12 * time.Hour)
		page := loanPage(t, h)
		detail, err := h.Debt.Detail(t.Context(), "home", debt.View{})
		if err != nil {
			t.Fatal(err)
		}
		if got := page.Answer.Interest.Amount.Amount; got != 1_233_31 || detail.Interest.Amount != got || !page.Loan.Next.Day.Equal(utcOn(2026, 4, 15)) {
			t.Errorf("on 03-%d: %d of interest to go on Loans and %v on Debt, next payment %s", day, got, detail.Interest, page.Loan.Next.Day.Format(time.DateOnly))
		}
	}
}
