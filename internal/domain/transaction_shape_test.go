// SPDX-License-Identifier: MIT

package domain

import (
	"slices"
	"testing"
	"time"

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

func TestCategoryKinds(t *testing.T) {
	links := []TxnLink{EventLink("trip", "back", time.Time{}), RefundLink("bought", "back", time.Time{})}
	for id, want := range map[string]bool{"back": true, "bought": false, "": false} {
		if got := IsRefund(links, id); got != want {
			t.Errorf("IsRefund(%q) = %v", id, got)
		}
	}
	for _, tc := range []struct {
		minor             int64
		moneyBack, linked bool
		want              []CategoryKind
	}{
		{-5, false, false, []CategoryKind{KindExpense}},
		{-5, false, true, []CategoryKind{KindExpense}},
		{5, false, false, []CategoryKind{KindIncome}},
		{5, false, true, []CategoryKind{KindIncome, KindExpense}},
		{5, true, false, []CategoryKind{KindExpense}},
		{5, true, true, []CategoryKind{KindExpense}},
	} {
		in := Transaction{Amount: money.New(tc.minor, "USD"), MoneyBack: tc.moneyBack}
		got := in.CategoryKinds(tc.linked)
		if !slices.Equal(got, tc.want) {
			t.Errorf("%+v: %v", tc, got)
		}
		for _, kind := range got {
			if !in.CategoryFits(kind) {
				t.Errorf("%+v: %s is offered and does not fit", tc, kind)
			}
		}
	}
	for _, none := range []Transaction{{TransferAccountID: "other"}, {BalanceCheckpointAt: time.Unix(1, 0)}} {
		if none.TakesCategory() {
			t.Errorf("%+v takes a category", none)
		}
	}
	if !(Transaction{}).TakesCategory() {
		t.Error("a payment takes no category")
	}
}

func TestDropUnfit(t *testing.T) {
	kindOf := func(id string) (CategoryKind, bool) {
		kind, there := map[string]CategoryKind{"pay": KindIncome, "food": KindExpense}[id]
		return kind, there
	}
	split := func(ids ...string) (out []CategorySplit) {
		for _, id := range ids {
			out = append(out, CategorySplit{CategoryID: id})
		}
		return out
	}
	for name, tt := range map[string]struct {
		in             Transaction
		category       string
		lines, dropped []string
	}{
		"spending keeps what is for spending": {Transaction{CategoryID: "food", Amount: money.New(-1, "USD")}, "food", nil, nil},
		"spending loses income":               {Transaction{CategoryID: "pay", Amount: money.New(-1, "USD")}, "", nil, []string{"pay"}},
		"income keeps both":                   {Transaction{CategoryID: "pay", Amount: money.New(1, "USD")}, "pay", nil, nil},
		"money back loses income":             {Transaction{CategoryID: "pay", Amount: money.New(1, "USD"), MoneyBack: true}, "", nil, []string{"pay"}},
		"line by line":                        {Transaction{Splits: split("pay", "food", "pay", "gone"), Amount: money.New(-1, "USD")}, "", []string{"", "food", "", "gone"}, []string{"pay"}},
		"a transfer is left alone":            {Transaction{CategoryID: "pay", TransferAccountID: "b", Amount: money.New(-1, "USD")}, "pay", nil, nil},
	} {
		was := slices.Clone(tt.in.Splits)
		got := tt.in
		dropped := got.DropUnfit(kindOf)
		var lines []string
		for _, line := range got.Splits {
			lines = append(lines, line.CategoryID)
		}
		if got.CategoryID != tt.category || !slices.Equal(lines, tt.lines) || !slices.Equal(dropped, tt.dropped) {
			t.Errorf("%s: %q %q, dropped %q", name, got.CategoryID, lines, dropped)
		}
		if !slices.Equal(was, tt.in.Splits) {
			t.Errorf("%s: it changed the lines it was given", name)
		}
	}
}
