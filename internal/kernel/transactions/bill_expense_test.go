// SPDX-License-Identifier: MIT

package transactions_test

import (
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
)

// A loan can be paid by an expense that is linked to it, as an imported bank payment is. Bills settles the due
// day with it, so the bill's list has it too, and the drawer names the bill. When two bills pay one debt,
// an expense linked only to the debt is not guessed onto either bill.
func TestBillFilterHasAnExpenseThatPaysTheDebt(t *testing.T) {
	f, api := household(t)
	kerneltest.Seed(t, f, kernel.Accounts, domain.Account{ID: "loan", Name: "Auto Loan", Class: domain.ClassLiability, Type: domain.TypeLoan,
		Currency: "USD", OpeningBalance: usd(-10_000_00), DueDayOfMonth: 15, MinPayment: usd(300_00)})
	kerneltest.Seed(t, f, kernel.Recurring, domain.Recurring{ID: "car-bill", Label: "Auto loan payment", Amount: usd(-300_00), Cadence: domain.CadenceMonthly,
		NextDue: on(time.April, 15), AccountID: "checking", PaysAccountID: "loan"})
	paid := spent("paid", "Auto Loan", "", on(time.March, 15), 300_00)
	paid.BillAccountID = "loan"
	future := spent("future-paid", "Auto Loan", "", on(time.March, 28), 300_00)
	future.BillAccountID = "loan"
	kerneltest.Seed(t, f, kernel.Transactions, paid, future)

	if p := page(t, api, transactions.View{Time: transactions.Time{Kind: transactions.AllDays}, BillID: "car-bill"}); !slices.Equal(p.IDs, []string{"paid"}) {
		t.Errorf("the bill's list has %v, want [paid]", p.IDs)
	}
	if d := details(t, api, "paid"); !slices.ContainsFunc(d.Belongs, func(b transactions.Belongs) bool { return b.Kind == transactions.LinkBill && b.RecordID == "car-bill" }) {
		t.Errorf("the drawer names %+v, want the bill too", d.Belongs)
	}

	// Adding a second bill for the same debt must not guess which bill the expense paid.
	kerneltest.Seed(t, f, kernel.Recurring, domain.Recurring{ID: "car-bill-2", Label: "Auto loan extra", Amount: usd(-100_00), Cadence: domain.CadenceMonthly,
		NextDue: on(time.April, 20), AccountID: "checking", PaysAccountID: "loan"})
	for _, billID := range []string{"car-bill", "car-bill-2"} {
		if p := page(t, api, transactions.View{Time: transactions.Time{Kind: transactions.AllDays}, BillID: billID}); len(p.IDs) != 0 {
			t.Errorf("two bills for one debt: %s got %v, want empty without guessing", billID, p.IDs)
		}
	}
}
