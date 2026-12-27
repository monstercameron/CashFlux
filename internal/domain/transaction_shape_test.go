// SPDX-License-Identifier: MIT

package domain

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/money"
)

func TestJoinTransferClearsExtras(t *testing.T) {
	row := Transaction{
		ID:               "t1",
		AccountID:        "a1",
		Amount:           money.New(250_00, "USD"),
		CategoryID:       "c-shop",
		Splits:           []CategorySplit{{CategoryID: "c-a", Amount: money.New(250_00, "USD")}},
		MoneyBack:        true,
		BillAccountID:    "a-card",
		SubscriptionName: "Gym",
	}
	if row.HasTransferExtras() {
		t.Fatal("non-transfer reported HasTransferExtras")
	}
	row.JoinTransfer("a2", "g1")
	if !row.IsTransfer() || row.TransferAccountID != "a2" || row.TransferGroupID != "g1" {
		t.Fatalf("JoinTransfer did not link transfer: %+v", row)
	}
	if row.HasTransferExtras() {
		t.Fatalf("JoinTransfer left transfer extras: %+v", row)
	}
	if row.CategoryID != "" || len(row.Splits) != 0 || row.MoneyBack || row.BillAccountID != "" || row.SubscriptionName != "" {
		t.Fatalf("fields not cleared: %+v", row)
	}

	for name, mutate := range map[string]func(*Transaction){
		"category":     func(x *Transaction) { x.CategoryID = "c1" },
		"splits":       func(x *Transaction) { x.Splits = []CategorySplit{{CategoryID: "c1"}} },
		"moneyBack":    func(x *Transaction) { x.MoneyBack = true },
		"bill":         func(x *Transaction) { x.BillAccountID = "a-card" },
		"subscription": func(x *Transaction) { x.SubscriptionName = "News" },
	} {
		t.Run(name, func(t *testing.T) {
			dirty := row
			mutate(&dirty)
			if !dirty.HasTransferExtras() {
				t.Fatalf("expected HasTransferExtras for %s", name)
			}
			dirty.ClearTransferExtras()
			if dirty.HasTransferExtras() {
				t.Fatalf("ClearTransferExtras did not clear %s", name)
			}
		})
	}
}

func TestSetSplitsAndSetCategory(t *testing.T) {
	row := Transaction{ID: "t1", CategoryID: "c-old", Amount: money.New(-100_00, "USD")}
	row.SetSplits([]CategorySplit{
		{CategoryID: "c-a", Amount: money.New(-60_00, "USD")},
		{CategoryID: "c-b", Amount: money.New(-40_00, "USD")},
	})
	if row.HasStaleSplitCategory() || row.CategoryID != "" || len(row.Splits) != 2 {
		t.Fatalf("SetSplits left stale category: %+v", row)
	}
	row.CategoryID = "c-stale"
	if !row.HasStaleSplitCategory() {
		t.Fatal("expected HasStaleSplitCategory to report stale CategoryID")
	}
	row.SetCategory("c-new")
	if row.HasStaleSplitCategory() || row.CategoryID != "c-new" || len(row.Splits) != 0 {
		t.Fatalf("SetCategory left splits: %+v", row)
	}
}

func TestCategoryFitsAndMisplacedMoneyBack(t *testing.T) {
	cases := []struct {
		name      string
		kind      CategoryKind
		comesIn   bool
		moneyBack bool
		want      bool
	}{
		{"expense in expense", KindExpense, false, false, true},
		{"expense in income", KindIncome, false, false, false},
		{"income in income", KindIncome, true, false, true},
		{"income in expense (refund)", KindExpense, true, false, true},
		{"money back in expense", KindExpense, true, true, true},
		{"money back in income", KindIncome, true, true, false},
	}
	for _, tc := range cases {
		if got := CategoryFits(tc.kind, tc.comesIn, tc.moneyBack); got != tc.want {
			t.Errorf("%s: CategoryFits = %v, want %v", tc.name, got, tc.want)
		}
	}
	out := Transaction{Amount: money.New(-10_00, "USD"), MoneyBack: true}
	if !out.HasMisplacedMoneyBack() {
		t.Error("outgoing MoneyBack should report HasMisplacedMoneyBack")
	}
	in := Transaction{Amount: money.New(10_00, "USD"), MoneyBack: true}
	if in.HasMisplacedMoneyBack() {
		t.Error("incoming MoneyBack should not report HasMisplacedMoneyBack")
	}
}
