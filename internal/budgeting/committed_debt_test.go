// SPDX-License-Identifier: MIT

package budgeting

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// A transfer to the debt that a bill pays is a payment of the bill, whatever it is called and whatever it comes to. Parts
// add up, and what is paid to a card beyond its bill is for what was bought with it.
func TestATransferToTheDebtOfABillPaysIt(t *testing.T) {
	usd := func(minor int64) money.Money { return money.New(minor, "USD") }
	on := func(day int) time.Time { return time.Date(2026, time.March, day, 0, 0, 0, 0, time.UTC) }
	budget := domain.Budget{ID: "b", Name: "Transport", CategoryID: "transport", Period: domain.PeriodMonthly, Limit: usd(130000)}
	debt := func(id string) domain.Account {
		return domain.Account{ID: id, Name: id, Class: domain.ClassLiability, Currency: "USD", MinPayment: usd(62000)}
	}
	accounts := []domain.Account{{ID: "chk", Name: "Checking", Class: domain.ClassAsset, Currency: "USD"}, debt("car"), debt("boat"), debt("card")}
	accounts[3].Type = domain.TypeCreditCard
	bill := func(id, pays string, amount int64) domain.Recurring {
		return domain.Recurring{ID: id, Label: "Honda", Amount: usd(-amount), Cadence: domain.CadenceMonthly, NextDue: on(12), AccountID: "chk", CategoryID: "transport", PaysAccountID: pays}
	}
	moved := func(id, to string, amount int64) domain.Transaction {
		return domain.Transaction{ID: id, AccountID: "chk", TransferAccountID: to, Date: on(12), Desc: "Transfer", Amount: usd(-amount)}
	}
	for name, c := range map[string]struct {
		bills          []domain.Recurring
		posted         []domain.Transaction
		byTransfer, to int64 // paid by transfer, and still to pay
	}{
		"nothing was paid":                  {[]domain.Recurring{bill("a", "car", 70000)}, nil, 0, 70000},
		"what the bill says":                {[]domain.Recurring{bill("a", "car", 70000)}, []domain.Transaction{moved("t", "car", 70000)}, 70000, 0},
		"another amount":                    {[]domain.Recurring{bill("a", "car", 70000)}, []domain.Transaction{moved("t", "car", 81000)}, 81000, 0},
		"a part":                            {[]domain.Recurring{bill("a", "car", 70000)}, []domain.Transaction{moved("t", "car", 20000)}, 20000, 50000},
		"in two parts":                      {[]domain.Recurring{bill("a", "car", 70000)}, []domain.Transaction{moved("t", "car", 20000), moved("u", "car", 50000)}, 70000, 0},
		"in two parts, the large one first": {[]domain.Recurring{bill("a", "car", 70000)}, []domain.Transaction{moved("t", "car", 50000), moved("u", "car", 20000)}, 70000, 0},
		"and something more":                {[]domain.Recurring{bill("a", "car", 70000)}, []domain.Transaction{moved("t", "car", 70000), moved("u", "car", 11000)}, 81000, 0},
		"a part, and another bill whole":    {[]domain.Recurring{bill("a", "car", 62000), bill("extra", "car", 10000)}, []domain.Transaction{moved("t", "car", 10000), moved("u", "car", 30000)}, 40000, 32000},
		"twice a month":                     {[]domain.Recurring{bill("a", "car", 35000), bill("b", "car", 35000)}, []domain.Transaction{moved("t", "car", 35000), moved("u", "car", 35000)}, 70000, 0},
		"a card, and what was bought":       {[]domain.Recurring{bill("a", "card", 5000)}, []domain.Transaction{moved("t", "card", 5000), moved("u", "card", 90000)}, 5000, 0},
		"a card, all at once":               {[]domain.Recurring{bill("a", "card", 5000)}, []domain.Transaction{moved("t", "card", 95000)}, 5000, 0},
		"to another loan":                   {[]domain.Recurring{bill("a", "car", 70000)}, []domain.Transaction{moved("t", "boat", 70000)}, 0, 70000},
		"nobody said which one":             {[]domain.Recurring{bill("a", "", 70000)}, []domain.Transaction{moved("t", "car", 70000)}, 0, 70000},
		"it is the payment of another bill": {[]domain.Recurring{bill("a", "car", 62000), bill("extra", "car", 10000)}, []domain.Transaction{moved("t", "car", 10000)}, 10000, 62000},
	} {
		got, err := CommittedWithAccounts(budget, c.bills, c.posted, Known{Accounts: accounts}, usd(130000), on(1), on(32), currency.Rates{Base: "USD"}, nil)
		if err != nil {
			t.Fatal(err)
		}
		if got.PaidByTransfer != usd(c.byTransfer) || got.Required != usd(c.to) || got.Free.Amount != 130000-c.byTransfer-c.to {
			t.Errorf("%s: %v paid, %v to pay, %v free", name, got.PaidByTransfer, got.Required, got.Free)
		}
		paid, err := PaidByTransferWithAccounts(budget, c.bills, c.posted, Known{Accounts: accounts}, on(1), on(32), "USD", currency.Rates{Base: "USD"})
		if err != nil || paid != usd(c.byTransfer) {
			t.Errorf("%s: %v paid once it is over, %v", name, paid, err)
		}
	}
}
