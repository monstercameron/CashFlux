// SPDX-License-Identifier: MIT

package apphost

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/debt"
	"github.com/monstercameron/CashFlux/internal/kernel/loans"
	"github.com/monstercameron/CashFlux/internal/money"
)

// A small bill for something extra does not take the place of the payment that follows from the term, on no page.
func TestASmallBillDoesNotReplaceTheWorkedOutPayment(t *testing.T) {
	now := time.Date(2026, 3, 10, 12, 0, 0, 0, time.UTC)
	apr := 6.0
	h, _, _ := openLoanApp(t, func() time.Time { return now }, []domain.Account{
		{ID: "checking", Name: "Checking", OwnerID: domain.GroupOwnerID, Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OpeningBalance: money.New(10_000_00, "USD")},
		{ID: "car", Name: "Car loan", OwnerID: domain.GroupOwnerID, Class: domain.ClassLiability, Type: domain.TypeLoan, Currency: "USD",
			OpeningBalance: money.New(-25_000_00, "USD"), InterestRateAPR: &apr, TermMonths: 60, OriginationDate: utcOn(2026, 3, 15), DueDayOfMonth: 15},
	}, []domain.Transaction{
		{ID: "pay", AccountID: "checking", Date: utcOn(2026, 1, 5), Desc: "Salary", Amount: money.New(5_000_00, "USD")},
		{ID: "pay2", AccountID: "checking", Date: utcOn(2026, 2, 5), Desc: "Salary", Amount: money.New(5_000_00, "USD")},
		{ID: "shop", AccountID: "checking", Date: utcOn(2026, 2, 6), Desc: "Shop", Amount: money.New(-1_000_00, "USD")},
	}, nil)
	for _, c := range []struct{ bill, want int64 }{{0, 483_32}, {50_00, 483_32}, {483_32, 483_32}, {600_00, 600_00}} {
		if c.bill > 0 {
			if _, err := h.Kernel.Do(t.Context(), kernel.Command{Name: "test.bill", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
				return kernel.Put(tx, kernel.Recurring, domain.Recurring{ID: "extra", Label: "Car extra", Amount: money.New(-c.bill, "USD"), Cadence: domain.CadenceMonthly,
					NextDue: utcOn(2026, 3, 15), AccountID: "checking", PaysAccountID: "car", CreatedAt: utcOn(2026, 3, 1)})
			}}); err != nil {
				t.Fatal(err)
			}
		}
		page, err := h.Loans.Page(t.Context(), loans.View{AccountID: "car"})
		if err != nil || page.Loan == nil || page.Loan.State != loans.Ends || page.Loan.Payment.Amount != c.want {
			t.Errorf("a bill of %d: Loans: %+v, %v; want %d", c.bill, page.Loan, err, c.want)
		}
		detail, err := h.Debt.Detail(t.Context(), "car", debt.View{})
		if err != nil || detail.Next.Amount.Amount != c.want {
			t.Errorf("a bill of %d: Debt: %v, %v; want %d", c.bill, detail.Next, err, c.want)
		}
		health, err := h.Health.Page(t.Context())
		if err != nil || health.Payments == nil {
			t.Fatal(health.Payments, err)
		}
		if got := health.Payments.Debts; len(got) != 1 || !got[0].Known || got[0].Amount.Amount != c.want {
			t.Errorf("a bill of %d: Health: %+v; want %d", c.bill, got, c.want)
		}
	}
}
