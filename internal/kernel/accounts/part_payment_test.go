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

// The payment of March was due yesterday and the statement closes on the 25th. A payment of today is for March or something
// extra, and marking the bill of April as paid with it took that one off every list.
func TestAPaymentBeforeTheStatementIsNotForTheNextBill(t *testing.T) {
	f, api := wealthy(t)
	card := in("USD", debt("visa-2", "Second Visa", domain.TypeCreditCard, domain.LiabilityNegativeOwed), -4_850_00)
	card.DueDayOfMonth, card.StatementDay, card.MinPayment = 17, 25, usd(145_00)
	kerneltest.Seed(t, f, kernel.Accounts, card)
	form, err := api.TransferForm(t.Context(), "checking", "visa-2")
	if err != nil || form.Bill == nil {
		t.Fatalf("the bill is %+v, %v", form.Bill, err)
	}
	if april := day(17).AddDate(0, 1, 0); !form.Bill.Day.Equal(april) || !form.Bill.From.Equal(day(26)) {
		t.Errorf("the bill is due on %s and paid from %s on", form.Bill.Day, form.Bill.From)
	}
	for on, want := range map[int]bool{18: false, 25: false, 26: true} {
		if got := form.Bill.PaidBy(day(on)); got != want {
			t.Errorf("a payment on March %d is for April: %v", on, got)
		}
	}
}

func TestLeftAfter(t *testing.T) {
	eur := func(minor int64) money.Money { return money.New(minor, "EUR") }
	yen := func(minor int64) money.Money { return money.New(minor, "JPY") }
	same := accounts.TransferBill{Amount: usd(200_00), InDebt: usd(200_00)}
	// €160.00 is $200.00 at 1.25.
	other := accounts.TransferBill{Amount: eur(160_00), InDebt: usd(200_00)}
	noRate := accounts.TransferBill{Amount: eur(160_00)}
	for name, c := range map[string]struct {
		due                 accounts.TransferBill
		sent, arrives, want money.Money
	}{
		"nothing":                               {same, usd(0), usd(0), usd(200_00)},
		"a part":                                {same, usd(50_00), usd(50_00), usd(150_00)},
		"a cent too few":                        {same, usd(199_99), usd(199_99), usd(1)},
		"all of it":                             {same, usd(200_00), usd(200_00), usd(0)},
		"more":                                  {same, usd(500_00), usd(500_00), usd(0)},
		"a part of a bill in euros, in dollars": {other, usd(50_00), usd(50_00), usd(150_00)},
		"a part of a bill in euros, in euros":   {other, eur(60_00), usd(75_00), eur(100_00)},
		"all of a bill in euros, in dollars":    {other, usd(200_00), usd(200_00), usd(0)},
		"all euros of the bill, and the bank gave too few":    {other, eur(160_00), usd(198_00), eur(0)},
		"a part from an account in yen":                       {other, yen(7500), usd(50_00), usd(150_00)},
		"a part from an account in yen, of a bill in dollars": {same, yen(7500), usd(50_00), usd(150_00)},
		"without a rate the person decides":                   {noRate, usd(50_00), usd(50_00), money.Money{}},
		"without a rate, in the currency of the bill":         {noRate, eur(60_00), usd(75_00), eur(100_00)},
	} {
		if got := c.due.LeftAfter(c.sent, c.arrives); got != c.want {
			t.Errorf("%s: %v is left, want %v", name, got, c.want)
		}
	}
}
