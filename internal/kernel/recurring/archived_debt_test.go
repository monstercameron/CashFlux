// SPDX-License-Identifier: MIT

package recurring_test

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/recurring"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestArchivedDebtBillWaitsInPostDuePayAndPage(t *testing.T) {
	f := kerneltest.New(t)
	now := time.Date(2026, time.March, 15, 12, 0, 0, 0, time.UTC)
	f.Clock.Set(now)
	apr := 6.0
	kerneltest.Seed(t, f, kernel.Accounts,
		domain.Account{ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OpeningBalance: money.New(5_000_00, "USD")},
		domain.Account{ID: "loan", Name: "Old Loan", Class: domain.ClassLiability, Type: domain.TypeLoan, Currency: "USD",
			OpeningBalance: money.New(-1_000_00, "USD"), InterestRateAPR: &apr, MinPayment: money.New(500_00, "USD"), DueDayOfMonth: 15, Archived: true},
	)
	kerneltest.Seed(t, f, kernel.Recurring,
		domain.Recurring{ID: "bill-loan", Label: "Old Loan", Amount: money.New(-500_00, "USD"), Cadence: domain.CadenceMonthly,
			NextDue: time.Date(2026, time.March, 15, 0, 0, 0, 0, time.UTC), AccountID: "chk", PaysAccountID: "loan", Autopost: true,
			CreatedAt: time.Date(2026, time.March, 1, 0, 0, 0, 0, time.UTC)},
	)
	svc := recurring.New(f.Kernel)
	posted, err := svc.PostDue(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if posted.Count != 0 {
		t.Fatalf("PostDue posted %d for archived debt bill, want 0", posted.Count)
	}
	if _, err := svc.Pay(t.Context(), recurring.Payment{
		ID: "bill-loan", Due: time.Date(2026, time.March, 15, 0, 0, 0, 0, time.UTC), On: now,
	}); err == nil {
		t.Fatal("Pay succeeded for archived debt bill")
	}
	page, err := svc.Page(t.Context(), recurring.View{})
	if err != nil {
		t.Fatal(err)
	}
	if page.Out.Month.Amount.Amount != 0 || page.ToPost != 0 {
		t.Errorf("archived debt bill counted in Page: Out.Month=%v ToPost=%d", page.Out.Month.Amount, page.ToPost)
	}
}
