// SPDX-License-Identifier: MIT

package kernelread_test

import (
	"reflect"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestReadDebtsRowsMatchesReference(t *testing.T) {
	c1 := card("c1", 200_00)
	c2 := card("c2", 50_00)
	arch := card("arch", 10_00)
	arch.Archived = true
	chk := domain.Account{ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OpeningBalance: money.New(500_00, "USD")}
	f := debtHousehold(t, c1, c2, arch, chk)

	txns := []domain.Transaction{
		{ID: "t1", AccountID: "chk", BillAccountID: "c1", Date: june(10), Amount: money.New(-40_00, "USD")},
		{ID: "t2", AccountID: "chk", BillAccountID: "chk", Date: june(11), Amount: money.New(-10_00, "USD")},
		{ID: "t3", AccountID: "c1", BillAccountID: "c2", Date: june(12), Amount: money.New(-25_00, "USD")},
		{ID: "t4", AccountID: "arch", Date: june(12), Amount: money.New(-5_00, "USD")},
		{ID: "t5", AccountID: "chk", Date: june(28), Amount: money.New(100_00, "USD")},
		{ID: "t6", AccountID: "chk", Date: june(15), Amount: money.Zero("USD")},
	}
	kerneltest.Seed(t, f, kernel.Transactions, txns...)

	got := readDebts(t, f)
	want := map[string][]domain.Transaction{}
	loaded := read(t, f, func(r kernel.Reader) ([]domain.Transaction, error) {
		return kernel.List(r, kernel.Transactions)
	})
	for _, row := range loaded {
		want[row.AccountID] = append(want[row.AccountID], row)
		if row.BillAccountID != "" && row.BillAccountID != row.AccountID {
			want[row.BillAccountID] = append(want[row.BillAccountID], row)
		}
	}
	for _, id := range []string{"chk", "c1", "c2", "arch", "missing"} {
		if !reflect.DeepEqual(got.Rows(id), want[id]) {
			t.Errorf("Rows(%q) mismatch:\ngot:  %+v\nwant: %+v", id, got.Rows(id), want[id])
		}
	}
	// Verify SharedLists returns the same transactions and accounts as direct reads.
	_, accs, _, sharedTxns := got.SharedLists()
	if len(accs) != 4 || len(sharedTxns) != len(txns) {
		t.Errorf("SharedLists: accounts=%d txns=%d, want 4 and %d", len(accs), len(sharedTxns), len(txns))
	}
	_ = time.UTC
}
