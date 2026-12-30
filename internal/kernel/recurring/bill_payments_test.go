// SPDX-License-Identifier: MIT

package recurring

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

// A bill for a debt that was paid by transfers or a linked expense counts each payment once, so its
// drawer leads to them.
func TestPaymentsOfADebtBillAreItsTransfers(t *testing.T) {
	loanBill := domain.Recurring{ID: "loan-bill", Label: "Car loan", Amount: usd(-48000), Cadence: domain.CadenceMonthly, NextDue: day(4, 15), AccountID: "chk", PaysAccountID: "car"}
	f, api := setup(t, loanBill)
	out := domain.Transaction{ID: "out", AccountID: "chk", TransferAccountID: "car", TransferGroupID: "g", Date: day(3, 15), Payee: "Car Loan", Desc: "Car Loan", Amount: usd(-48000)}
	in := out
	in.ID, in.AccountID, in.TransferAccountID, in.Amount = "in", "car", "chk", usd(48000)
	kerneltest.Seed(t, f, kernel.Transactions, out, in)

	d, err := api.Item(t.Context(), "loan-bill")
	if err != nil {
		t.Fatal(err)
	}
	if d.Payments != 1 {
		t.Errorf("one transfer with two legs: got Payments=%d, want 1", d.Payments)
	}

	out2 := domain.Transaction{ID: "out2", AccountID: "chk", TransferAccountID: "car", TransferGroupID: "g2", Date: day(3, 14), Payee: "Car Loan", Desc: "Car Loan", Amount: usd(-24000)}
	in2 := out2
	in2.ID, in2.AccountID, in2.TransferAccountID, in2.Amount = "in2", "car", "chk", usd(24000)
	kerneltest.Seed(t, f, kernel.Transactions, out2, in2)

	d, err = api.Item(t.Context(), "loan-bill")
	if err != nil {
		t.Fatal(err)
	}
	if d.Payments != 2 {
		t.Errorf("two transfers: got Payments=%d, want 2", d.Payments)
	}
}

func TestPaymentsOfADebtBillIncludeLinkedExpense(t *testing.T) {
	loanBill := domain.Recurring{ID: "loan-bill", Label: "Car loan", Amount: usd(-48000), Cadence: domain.CadenceMonthly, NextDue: day(4, 15), AccountID: "chk", PaysAccountID: "car"}
	f, api := setup(t, loanBill)
	exp := domain.Transaction{ID: "exp", AccountID: "chk", BillAccountID: "car", Date: day(3, 15), Payee: "Car Loan", Desc: "Car Loan", Amount: usd(-48000)}
	kerneltest.Seed(t, f, kernel.Transactions, exp)

	d, err := api.Item(t.Context(), "loan-bill")
	if err != nil {
		t.Fatal(err)
	}
	if d.Payments != 1 {
		t.Errorf("one linked expense: got Payments=%d, want 1", d.Payments)
	}
}
