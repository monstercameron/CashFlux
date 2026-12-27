// SPDX-License-Identifier: MIT

package kernelread_test

import (
	"reflect"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/integrity"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/ledger"
	"github.com/monstercameron/CashFlux/internal/money"
)

// The balances that debts were read with are those of every account, and whoever asks what is owed on
// an archived one still hears that nobody knows.
func TestDebtsShareTheBalancesOfAllAccounts(t *testing.T) {
	old := card("old", 10_00)
	old.Archived = true
	euros := domain.Account{ID: "eur", Name: "Euros", Class: domain.ClassAsset, Type: domain.TypeSavings, Currency: "EUR", OpeningBalance: money.New(70_00, "EUR")}
	f := debtHousehold(t, card("c1", 200_00), old, euros)
	f.Broken("one transaction has no account", integrity.CheckOrphanAccount)
	kerneltest.Seed(t, f, kernel.Transactions,
		domain.Transaction{ID: "t1", AccountID: "eur", TransferAccountID: "c1", Date: june(1), Amount: money.New(-40_00, "EUR")},
		domain.Transaction{ID: "t2", AccountID: "c1", TransferAccountID: "eur", Date: june(1), Amount: money.New(43_00, "USD")},
		domain.Transaction{ID: "t3", AccountID: "old", Date: june(2), Amount: money.New(-5_00, "USD")},
		domain.Transaction{ID: "t4", AccountID: "eur", Date: june(1).AddDate(1, 0, 0), Amount: money.New(9_00, "EUR")},
		domain.Transaction{ID: "t5", AccountID: "gone", Date: june(1), Amount: money.New(9_00, "EUR")},
	)
	debts := readDebts(t, f)
	_, accounts, _, transactions := debts.SharedLists()
	want, err := ledger.BalancesThrough(accounts, transactions, debts.Today)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := debts.Balances(); err != nil || !reflect.DeepEqual(got, want) || len(got) != 3 {
		t.Errorf("balances are %v, %v, want %v", got, err, want)
	}
	for _, account := range accounts {
		stated, known := debts.Stated(account)
		if known == account.Archived {
			t.Errorf("%s: %d, %v", account.ID, stated, known)
		}
	}
}

// One account that cannot be worked out takes nothing from the others, and the error says so.
func TestBalancesNameWhatCannotBeWorkedOut(t *testing.T) {
	broken := card("c2", 1_00)
	broken.OpeningBalance = money.New(1_00, "EUR")
	f := debtHousehold(t, card("c1", 200_00), broken)
	f.Broken("the opening balance has another currency", integrity.CheckBalance)
	debts := readDebts(t, f)
	balances, err := debts.Balances()
	if _, there := balances["c1"]; err == nil || !there || len(balances) != 1 {
		t.Errorf("balances are %v, %v", balances, err)
	}
	if _, known := debts.Stated(broken); known {
		t.Error("the broken one is known")
	}
}
