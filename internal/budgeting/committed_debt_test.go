// SPDX-License-Identifier: MIT

package budgeting

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// A transfer to the debt that a bill pays settles the bill, whatever it is called and whatever it comes to.
func TestATransferToTheDebtOfABillSettlesIt(t *testing.T) {
	usd := func(minor int64) money.Money { return money.New(minor, "USD") }
	on := func(day int) time.Time { return time.Date(2026, time.March, day, 0, 0, 0, 0, time.UTC) }
	budget := domain.Budget{ID: "b", Name: "Transport", CategoryID: "transport", Period: domain.PeriodMonthly, Limit: usd(130000)}
	debt := func(id string) domain.Account {
		return domain.Account{ID: id, Name: id, Class: domain.ClassLiability, Currency: "USD", MinPayment: usd(62000)}
	}
	accounts := []domain.Account{{ID: "chk", Name: "Checking", Class: domain.ClassAsset, Currency: "USD"}, debt("car"), debt("boat")}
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
		"to another loan":                   {[]domain.Recurring{bill("a", "car", 70000)}, []domain.Transaction{moved("t", "boat", 70000)}, 0, 70000},
		"nobody said which one":             {[]domain.Recurring{bill("a", "", 70000)}, []domain.Transaction{moved("t", "car", 70000)}, 0, 70000},
		"it is the payment of another bill": {[]domain.Recurring{bill("a", "car", 62000), bill("extra", "car", 10000)}, []domain.Transaction{moved("t", "car", 10000)}, 10000, 62000},
	} {
		got, err := CommittedWithAccounts(budget, c.bills, c.posted, accounts, usd(130000), on(1), on(32), currency.Rates{Base: "USD"})
		if err != nil {
			t.Fatal(err)
		}
		if got.PaidByTransfer != usd(c.byTransfer) || got.Required != usd(c.to) || got.Free.Amount != 130000-c.byTransfer-c.to {
			t.Errorf("%s: %v paid, %v to pay, %v free", name, got.PaidByTransfer, got.Required, got.Free)
		}
		paid, err := PaidByTransferWithAccounts(budget, c.bills, c.posted, accounts, on(1), on(32), "USD", currency.Rates{Base: "USD"})
		if err != nil || paid != usd(c.byTransfer) {
			t.Errorf("%s: %v paid once it is over, %v", name, paid, err)
		}
	}
}
