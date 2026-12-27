// SPDX-License-Identifier: MIT

package categories_test

import (
	"reflect"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/integrity"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/categories"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
)

// parted is a transaction with a part of each amount in Eating out.
func parted(t domain.Transaction, cents ...int64) domain.Transaction {
	for _, amount := range cents {
		t.Splits = append(t.Splits, domain.CategorySplit{CategoryID: "out", Amount: money.New(amount, t.Amount.Currency)})
	}
	return t
}

func usd(cents int64) money.Money { return money.New(cents, "USD") }

// Issue 700: a receipt whose parts do not add up to it counts whole, and the page says so.
func TestAReceiptThatDoesNotAddUpCountsWhole(t *testing.T) {
	yen := row("ramen", today, "shop", -980)
	yen.Amount, yen.AccountID = money.New(-980, "JPY"), "yen"
	transfer := parted(row("moved", today, "", -5000), -100)
	transfer.TransferAccountID = "second"
	other := domain.Transaction{ID: "arrived", AccountID: "second", Date: today, Amount: usd(5000), TransferAccountID: "bank"}
	left := parted(row("left out", today, "shop", -5000), -100)
	left.ExcludeFromReports = true
	tests := map[string]struct {
		in   []domain.Transaction
		want categories.Uneven
	}{
		"none":       {nil, categories.Uneven{}},
		"it adds up": {[]domain.Transaction{parted(row("club", today, "", -9000), -4000, -5000)}, categories.Uneven{}},
		"not in the figures": {[]domain.Transaction{transfer, other, left, parted(row("later", today.AddDate(0, 0, 1), "shop", -5000), -100),
			parted(row("old", today.AddDate(-1, 0, -20), "shop", -5000), -100)}, categories.Uneven{}},
		"short": {[]domain.Transaction{parted(row("club", today, "shop", -9000), -3000, -1000)},
			categories.Uneven{Count: 1, Total: kernel.Total{Amount: usd(9000)}, ID: "club", Payee: "club", Category: "Groceries", Amount: usd(9000), Gap: usd(5000)}},
		"over": {[]domain.Transaction{parted(row("club", today, "gone", -9000), -9000, -100)},
			categories.Uneven{Count: 1, Total: kernel.Total{Amount: usd(9000)}, ID: "club", Payee: "club", Amount: usd(9000), Gap: usd(100), Over: true}},
		"a part the wrong way": {[]domain.Transaction{parted(row("club", today, "", -9000), 1000)},
			categories.Uneven{Count: 1, Total: kernel.Total{Amount: usd(9000)}, ID: "club", Payee: "club", Amount: usd(9000), Gap: usd(10000)}},
		"money in": {[]domain.Transaction{parted(row("job", today, "pay", 9000), 100)},
			categories.Uneven{Count: 1, Total: kernel.Total{Amount: usd(9000)}, ID: "job", Payee: "job", Category: "Pay", Income: true, Amount: usd(9000), Gap: usd(8900)}},
		"no rate": {[]domain.Transaction{parted(yen, -900)},
			categories.Uneven{Count: 1, Total: kernel.Total{Amount: usd(0), Missing: []string{"JPY"}}, ID: "ramen", Payee: "ramen", Category: "Groceries",
				Amount: money.New(980, "JPY"), Gap: money.New(80, "JPY")}},
		"several": {[]domain.Transaction{parted(row("club", today, "shop", -9000), -3000), parted(row("job", today, "pay", 7000), 100), parted(yen, -900)},
			categories.Uneven{Count: 3, Total: kernel.Total{Amount: usd(16000), Missing: []string{"JPY"}}}},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			f, api := household(t)
			before := page(t, api, "")
			if name != "none" && name != "it adds up" {
				broken := []integrity.Check{integrity.CheckSplitSum}
				if name != "a part the wrong way" {
					broken = append(broken, integrity.CheckSplitCategory)
				}
				if name == "not in the figures" {
					broken = append(broken, integrity.CheckTransferExtras)
				}
				f.Broken("a split that does not add up is what the page tells about", broken...)
			}
			kerneltest.Seed(t, f, kernel.Transactions, test.in...)
			after := page(t, api, "nothing is called this")
			if !reflect.DeepEqual(after.Uneven, test.want) {
				t.Errorf("got %+v, want %+v", after.Uneven, test.want)
			}
			added := after.Spending.Total.Amount.Amount + after.Income.Total.Amount.Amount - before.Spending.Total.Amount.Amount - before.Income.Total.Amount.Amount
			if test.want.Count > 0 && added != test.want.Total.Amount.Amount {
				t.Errorf("the figures went up by %d", added)
			}
		})
	}
}

// Money that came back is taken off what the receipt counts for. The receipt still says what it said.
func TestAnUnevenReceiptWithMoneyBack(t *testing.T) {
	f, api := household(t)
	f.Broken("the parts of the receipt are short on purpose", integrity.CheckSplitSum, integrity.CheckSplitCategory)
	kerneltest.Seed(t, f, kernel.Transactions, parted(row("club", today, "shop", -9000), -4000), row("returned", today, "shop", 2000))
	kerneltest.Seed(t, f, kernel.TxnLinks, domain.TxnLink{ID: "l", Kind: domain.TxnLinkRefundPair, TxnIDs: []string{"club", "returned"}})
	want := categories.Uneven{Count: 1, Total: kernel.Total{Amount: usd(7000)}, ID: "club", Payee: "club", Category: "Groceries", Amount: usd(9000), Gap: usd(5000)}
	if got := page(t, api, "").Uneven; !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
}
