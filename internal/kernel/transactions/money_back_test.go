// SPDX-License-Identifier: MIT

package transactions_test

import (
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestMoneyBackLifecycleAndUndo(t *testing.T) {
	ctx := t.Context()
	now := time.Date(2026, time.April, 20, 12, 0, 0, 0, time.UTC)
	fx := kerneltest.New(t)
	fx.Clock.Set(now)
	api := transactions.New(fx.Kernel)

	kerneltest.Seed(t, fx, kernel.Accounts,
		domain.Account{ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD"},
		domain.Account{ID: "sav", Name: "Savings", Class: domain.ClassAsset, Type: domain.TypeSavings, Currency: "USD"},
	)
	kerneltest.Seed(t, fx, kernel.Categories,
		domain.Category{ID: "shop", Name: "Shopping", Kind: domain.KindExpense},
		domain.Category{ID: "home", Name: "Home", Kind: domain.KindExpense},
		domain.Category{ID: "salary", Name: "Salary", Kind: domain.KindIncome},
	)

	day := func(d int) time.Time { return time.Date(2026, time.April, d, 0, 0, 0, 0, time.UTC) }
	amt := func(n int64) *money.Money { m := money.New(n, "USD"); return &m }

	// Add salary ($1000) and a purchase ($100 in Shopping).
	if _, err := api.Add(ctx, transactions.Draft{ID: "pay", AccountID: "chk", CategoryID: "salary", Payee: "Job", Day: day(1), Amount: amt(1000_00), ComesIn: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := api.Add(ctx, transactions.Draft{ID: "buy", AccountID: "chk", CategoryID: "shop", Payee: "Store", Day: day(5), Amount: amt(100_00)}); err != nil {
		t.Fatal(err)
	}

	// MoneyBack rejects an income category.
	if _, err := api.Add(ctx, transactions.Draft{ID: "bad", AccountID: "chk", CategoryID: "salary", Payee: "Store", Day: day(10), Amount: amt(35_00), ComesIn: true, MoneyBack: true}); err == nil {
		t.Fatal("expected income category to be rejected on MoneyBack draft")
	}

	// Add $35 unlinked MoneyBack in Shopping on April 10.
	if _, err := api.Add(ctx, transactions.Draft{ID: "mb", AccountID: "chk", CategoryID: "shop", Payee: "Store", Day: day(10), Amount: amt(35_00), ComesIn: true, MoneyBack: true}); err != nil {
		t.Fatal(err)
	}

	// Page totals: $1000 in, $65 spent (not $1035 in, $100 spent).
	page, err := api.Page(ctx, transactions.View{Time: transactions.Time{Kind: transactions.ThisMonth}})
	if err != nil {
		t.Fatal(err)
	}
	if page.Answer.In.Amount.Amount != 1000_00 || page.Answer.Spent.Amount.Amount != 65_00 {
		t.Fatalf("Page Answer = in:%d spent:%d, want in:100000 spent:6500", page.Answer.In.Amount.Amount, page.Answer.Spent.Amount.Amount)
	}

	// Calendar on April 10: $0 income, $0 spent, $35 Back (never counted as DaySum.In).
	cal, err := api.Calendar(ctx, transactions.View{Time: transactions.Time{Kind: transactions.ThisMonth}})
	if err != nil {
		t.Fatal(err)
	}
	var apr10 transactions.DaySum
	for _, d := range cal.Days {
		if d.Day.Equal(day(10)) {
			apr10 = d
		}
	}
	if apr10.In.Amount.Amount != 0 || apr10.Spent.Amount.Amount != 0 || apr10.Back.Amount.Amount != 35_00 || apr10.Total.Amount.Amount != 35_00 {
		t.Fatalf("Apr 10 DaySum = %+v, want in=0 spent=0 back=3500 total=3500", apr10)
	}

	// Row details & MarkBack.
	det, err := api.Transaction(ctx, "mb")
	if err != nil {
		t.Fatal(err)
	}
	if !det.MoneyBack || det.Mark != transactions.MarkBack {
		t.Fatalf("Details = MoneyBack:%v Mark:%q, want true / MarkBack", det.MoneyBack, det.Mark)
	}

	// Form round-trips MoneyBack and SetDirection/SetMoneyBack helpers.
	form, err := api.Form(ctx, "mb", transactions.Seed{})
	if err != nil {
		t.Fatal(err)
	}
	if !form.MoneyBack {
		t.Fatal("Form did not load MoneyBack=true")
	}
	d := form.Draft
	form.SetDirection(&d, false)
	if d.MoneyBack {
		t.Fatal("SetDirection(false) did not clear MoneyBack")
	}
	d2 := transactions.Draft{ComesIn: true, CategoryID: "salary"}
	form.SetMoneyBack(&d2, true)
	if !d2.MoneyBack || d2.CategoryID != "" {
		t.Fatalf("SetMoneyBack(true) = %+v, want MoneyBack=true and income category cleared", d2)
	}

	// Split a MoneyBack transaction across spending categories.
	splitRec, err := api.Split(ctx, transactions.Split{
		Ref: det.Ref,
		Lines: []transactions.SplitLine{
			{ID: "1", CategoryID: "shop", Amount: amt(20_00)},
			{ID: "2", CategoryID: "home", Amount: amt(15_00)},
		},
	})
	if err != nil {
		t.Fatalf("Split MoneyBack failed: %v", err)
	}
	// Undo the split.
	if _, err := fx.Undo(ctx, splitRec); err != nil {
		t.Fatalf("Undo split failed: %v", err)
	}

	// Link the MoneyBack transaction to the April 5 purchase: linked-refund rule applies, never double counted.
	det, _ = api.Transaction(ctx, "mb")
	linkRec, err := api.Link(ctx, transactions.Link{Transaction: det.Ref, Kind: transactions.LinkRefund, RecordID: "buy"})
	if err != nil {
		t.Fatalf("Link failed: %v", err)
	}
	page, _ = api.Page(ctx, transactions.View{Time: transactions.Time{Kind: transactions.ThisMonth}})
	if page.Answer.In.Amount.Amount != 1000_00 || page.Answer.Spent.Amount.Amount != 65_00 {
		t.Fatalf("After link: in=%d spent=%d, want 100000 / 6500 (no double count)", page.Answer.In.Amount.Amount, page.Answer.Spent.Amount.Amount)
	}
	// Undo link restores unlinked MoneyBack cleanly.
	if _, err := fx.Undo(ctx, linkRec); err != nil {
		t.Fatalf("Undo link failed: %v", err)
	}

	// SetMoneyBack turns off & Undo restores.
	det, _ = api.Transaction(ctx, "mb")
	offRec, err := api.SetMoneyBack(ctx, det.Ref, false)
	if err != nil {
		t.Fatalf("SetMoneyBack(false) failed: %v", err)
	}
	page, _ = api.Page(ctx, transactions.View{Time: transactions.Time{Kind: transactions.ThisMonth}})
	if page.Answer.In.Amount.Amount != 1035_00 || page.Answer.Spent.Amount.Amount != 100_00 {
		t.Fatalf("After SetMoneyBack(false): in=%d spent=%d, want 103500 / 10000", page.Answer.In.Amount.Amount, page.Answer.Spent.Amount.Amount)
	}
	if _, err := fx.Undo(ctx, offRec); err != nil {
		t.Fatalf("Undo SetMoneyBack failed: %v", err)
	}
	page, _ = api.Page(ctx, transactions.View{Time: transactions.Time{Kind: transactions.ThisMonth}})
	if page.Answer.In.Amount.Amount != 1000_00 || page.Answer.Spent.Amount.Amount != 65_00 {
		t.Fatalf("After Undo SetMoneyBack: in=%d spent=%d, want 100000 / 6500", page.Answer.In.Amount.Amount, page.Answer.Spent.Amount.Amount)
	}

	// SetMoneyBack refuses outgoing transactions.
	buyDet, _ := api.Transaction(ctx, "buy")
	if _, err := api.SetMoneyBack(ctx, buyDet.Ref, true); err == nil {
		t.Fatal("SetMoneyBack accepted outgoing transaction")
	}

	// Bulk Change can toggle MoneyBack and assign a spending category together.
	det, _ = api.Transaction(ctx, "mb")
	yes, no := true, false
	if _, err := api.Change(ctx, transactions.Change{Transactions: []transactions.Ref{det.Ref}, MoneyBack: &no}); err != nil {
		t.Fatal(err)
	}
	det, _ = api.Transaction(ctx, "mb")
	if det.MoneyBack {
		t.Fatal("Bulk Change(MoneyBack=false) did not clear MoneyBack")
	}
	homeCat := "home"
	if _, err := api.Change(ctx, transactions.Change{Transactions: []transactions.Ref{det.Ref}, MoneyBack: &yes, CategoryID: &homeCat}); err != nil {
		t.Fatal(err)
	}
	det, _ = api.Transaction(ctx, "mb")
	if !det.MoneyBack || det.CategoryID != "home" {
		t.Fatalf("Bulk Change(MoneyBack=true, CategoryID=home) = MoneyBack:%v Cat:%q", det.MoneyBack, det.CategoryID)
	}

	// CSV export includes money_back=true.
	file, err := api.Export(ctx, transactions.View{Time: transactions.Time{Kind: transactions.ThisMonth}}, []string{"mb"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(file.Data), "money_back") || !strings.Contains(string(file.Data), ",true") {
		t.Fatalf("Export CSV missing money_back=true:\n%s", string(file.Data))
	}
}
