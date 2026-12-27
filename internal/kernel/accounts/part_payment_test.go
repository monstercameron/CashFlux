// SPDX-License-Identifier: MIT

package accounts_test

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
)

// Paying $50 of the $200 that are due leaves $150 to pay on the same day; the bill of the next month
// must not take its place.
func TestPartOfABillLeavesTheRest(t *testing.T) {
	f, api := wealthy(t)
	loan := in("USD", debt("loan", "Loan", domain.TypeLoan, domain.LiabilityNegativeOwed), -8_000_00)
	loan.DueDayOfMonth, loan.MinPayment = 28, usd(200_00)
	kerneltest.Seed(t, f, kernel.Accounts, loan)
	bill := func() accounts.TransferBill {
		t.Helper()
		form, err := api.TransferForm(t.Context(), "checking", "loan")
		if err != nil || form.Bill == nil {
			t.Fatalf("the bill is %+v, %v", form.Bill, err)
		}
		return *form.Bill
	}
	before := bill()
	pay := payCard()
	pay.ToAccountID, pay.Amount, pay.Bill = "loan", usd(50_00), &before.BillDue
	done, err := api.Transfer(t.Context(), pay)
	if err != nil {
		t.Fatal(err)
	}
	if after := bill(); after.BillDue != before.BillDue || after.Amount != usd(150_00) {
		t.Errorf("after $50 the bill is %+v, before it was %+v", after, before)
	}
	if _, err := f.Undo(t.Context(), done.Receipt); err != nil {
		t.Fatal(err)
	}
	if again := bill(); again != before {
		t.Errorf("after Undo the bill is %+v", again)
	}
	for _, step := range []struct {
		id   string
		size money.Money
	}{{"first", usd(50_00)}, {"rest", usd(150_00)}} {
		pay.ID, pay.Amount = step.id, step.size
		if _, err := api.Transfer(t.Context(), pay); err != nil {
			t.Fatal(err)
		}
	}
	if form, err := api.TransferForm(t.Context(), "checking", "loan"); err != nil || form.Bill != nil {
		t.Errorf("after $50 and $150 the bill is still offered: %+v, %v", form.Bill, err)
	}
}

func TestLeftAfter(t *testing.T) {
	due := accounts.TransferBill{Amount: usd(200_00)}
	for name, c := range map[string]struct{ arrives, want money.Money }{
		"nothing":          {usd(0), usd(200_00)},
		"a part":           {usd(50_00), usd(150_00)},
		"a cent too few":   {usd(199_99), usd(1)},
		"all of it":        {usd(200_00), usd(0)},
		"more":             {usd(500_00), usd(0)},
		"another currency": {money.New(50_00, "EUR"), usd(0)},
	} {
		if got := due.LeftAfter(c.arrives); got != c.want {
			t.Errorf("%s: %v is left, want %v", name, got, c.want)
		}
	}
}
