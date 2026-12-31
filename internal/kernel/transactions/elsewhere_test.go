// SPDX-License-Identifier: MIT

package transactions_test

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/integrity"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestElsewhereFilterCountsRefundsAndSplits(t *testing.T) {
	ctx := t.Context()
	now := time.Date(2026, time.April, 20, 12, 0, 0, 0, time.UTC)
	fx := kerneltest.New(t)
	fx.Broken("spending filed in an income category tests ElsewhereSpending", integrity.CheckCategoryDirection)
	fx.Clock.Set(now)
	txns := transactions.New(fx.Kernel)

	kerneltest.Seed(t, fx, kernel.Accounts,
		domain.Account{ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD"},
	)
	kerneltest.Seed(t, fx, kernel.Categories,
		domain.Category{ID: "shop", Name: "Shopping", Kind: domain.KindExpense},
		domain.Category{ID: "salary", Name: "Salary", Kind: domain.KindIncome},
	)
	day := func(d int) time.Time { return time.Date(2026, time.April, d, 0, 0, 0, 0, time.UTC) }
	kerneltest.Seed(t, fx, kernel.Transactions,
		domain.Transaction{ID: "buy", AccountID: "chk", CategoryID: "shop", Payee: "Store", Date: day(1), Amount: money.New(-100_00, "USD")},
		domain.Transaction{ID: "ret", AccountID: "chk", CategoryID: "shop", Payee: "Store Return", Date: day(2), Amount: money.New(65_00, "USD")},
		domain.Transaction{ID: "mb", AccountID: "chk", CategoryID: "shop", Payee: "Money Back", Date: day(3), Amount: money.New(20_00, "USD"), MoneyBack: true},
		domain.Transaction{ID: "fee", AccountID: "chk", CategoryID: "salary", Payee: "Bank Fee", Date: day(4), Amount: money.New(-15_00, "USD")},
		domain.Transaction{ID: "split-in", AccountID: "chk", Payee: "Mixed Deposit", Date: day(5), Amount: money.New(40_00, "USD"), Splits: []domain.CategorySplit{
			{CategoryID: "salary", Amount: money.New(25_00, "USD")},
			{CategoryID: "shop", Amount: money.New(15_00, "USD")},
		}},
		domain.Transaction{ID: "split-out", AccountID: "chk", Payee: "Mixed Charge", Date: day(6), Amount: money.New(-30_00, "USD"), Splits: []domain.CategorySplit{
			{CategoryID: "shop", Amount: money.New(-22_00, "USD")},
			{CategoryID: "salary", Amount: money.New(-8_00, "USD")},
		}},
	)

	period := transactions.Time{Kind: transactions.Days, From: day(1), To: day(20)}

	gotIn, err := txns.Page(ctx, transactions.View{Time: period, Elsewhere: transactions.ElsewhereIncome})
	if err != nil {
		t.Fatal(err)
	}
	// $65.00 return + $15.00 split line in Shopping; $20.00 money-back lowers spending and is excluded.
	if gotIn.Answer.In.Amount.Amount != 80_00 || gotIn.Count != 2 {
		t.Fatalf("elsewhere income = %d (%s), want 2 ($80.00)", gotIn.Count, gotIn.Answer.In.Amount)
	}

	gotOut, err := txns.Page(ctx, transactions.View{Time: period, Elsewhere: transactions.ElsewhereSpending})
	if err != nil {
		t.Fatal(err)
	}
	// $15.00 bank fee + $8.00 split line in Salary.
	if gotOut.Answer.Spent.Amount.Amount != 23_00 || gotOut.Count != 2 {
		t.Fatalf("elsewhere spending = %d (%s), want 2 ($23.00)", gotOut.Count, gotOut.Answer.Spent.Amount)
	}
}

func TestElsewhereFilterExcludesFullyLinkedRefundsAndZero(t *testing.T) {
	ctx := t.Context()
	now := time.Date(2026, time.April, 20, 12, 0, 0, 0, time.UTC)
	fx := kerneltest.New(t)
	fx.Broken("spending filed in an income category tests ElsewhereSpending", integrity.CheckCategoryDirection)
	fx.Clock.Set(now)
	txns := transactions.New(fx.Kernel)

	kerneltest.Seed(t, fx, kernel.Accounts,
		domain.Account{ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD"},
	)
	kerneltest.Seed(t, fx, kernel.Categories,
		domain.Category{ID: "shop", Name: "Shopping", Kind: domain.KindExpense},
		domain.Category{ID: "salary", Name: "Salary", Kind: domain.KindIncome},
	)
	day := func(d int) time.Time { return time.Date(2026, time.April, d, 0, 0, 0, 0, time.UTC) }
	kerneltest.Seed(t, fx, kernel.Transactions,
		domain.Transaction{ID: "buy", AccountID: "chk", CategoryID: "shop", Payee: "Store", Date: day(1), Amount: money.New(-50_00, "USD")},
		domain.Transaction{ID: "ref", AccountID: "chk", CategoryID: "shop", Payee: "Store Refund", Date: day(2), Amount: money.New(50_00, "USD")},
		domain.Transaction{ID: "buy2", AccountID: "chk", CategoryID: "shop", Payee: "Store 2", Date: day(3), Amount: money.New(-50_00, "USD")},
		domain.Transaction{ID: "ref2", AccountID: "chk", CategoryID: "shop", Payee: "Store 2 Surplus", Date: day(4), Amount: money.New(70_00, "USD")},
		domain.Transaction{ID: "zero", AccountID: "chk", CategoryID: "shop", Payee: "Zero", Date: day(5), Amount: money.Zero("USD")},
		domain.Transaction{ID: "incPos", AccountID: "chk", CategoryID: "shop", Payee: "Deposit", Date: day(6), Amount: money.New(25_00, "USD")},
		domain.Transaction{ID: "salZero", AccountID: "chk", CategoryID: "salary", Payee: "Zero Fee", Date: day(7), Amount: money.Zero("USD")},
		domain.Transaction{ID: "salOut", AccountID: "chk", CategoryID: "salary", Payee: "Fee", Date: day(8), Amount: money.New(-10_00, "USD")},
	)
	kerneltest.Seed(t, fx, kernel.TxnLinks,
		domain.TxnLink{ID: "l1", Kind: domain.TxnLinkRefundPair, TxnIDs: []string{"buy", "ref"}},
		domain.TxnLink{ID: "l2", Kind: domain.TxnLinkRefundPair, TxnIDs: []string{"buy2", "ref2"}},
	)
	period := transactions.Time{Kind: transactions.Days, From: day(1), To: day(20)}

	gotIn, err := txns.Page(ctx, transactions.View{Time: period, Elsewhere: transactions.ElsewhereIncome})
	if err != nil {
		t.Fatal(err)
	}
	// Only incPos ($25.00) and ref2 surplus ($20.00) count; fully-offset ref and zero are excluded.
	if gotIn.Answer.In.Amount.Amount != 45_00 || gotIn.Count != 2 {
		t.Fatalf("elsewhere income = %d (%s), want 2 ($45.00)", gotIn.Count, gotIn.Answer.In.Amount)
	}

	gotOut, err := txns.Page(ctx, transactions.View{Time: period, Elsewhere: transactions.ElsewhereSpending})
	if err != nil {
		t.Fatal(err)
	}
	// Only salOut ($10.00) counts; salZero is excluded.
	if gotOut.Answer.Spent.Amount.Amount != 10_00 || gotOut.Count != 1 {
		t.Fatalf("elsewhere spending = %d (%s), want 1 ($10.00)", gotOut.Count, gotOut.Answer.Spent.Amount)
	}
}

func TestSideFilterUncategorizedMoneyBackAndIncome(t *testing.T) {
	ctx := t.Context()
	now := time.Date(2026, time.April, 20, 12, 0, 0, 0, time.UTC)
	fx := kerneltest.New(t)
	fx.Clock.Set(now)
	txns := transactions.New(fx.Kernel)

	kerneltest.Seed(t, fx, kernel.Accounts,
		domain.Account{ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD"},
	)
	day := func(d int) time.Time { return time.Date(2026, time.April, d, 0, 0, 0, 0, time.UTC) }
	kerneltest.Seed(t, fx, kernel.Transactions,
		domain.Transaction{ID: "buy", AccountID: "chk", Payee: "Store", Date: day(1), Amount: money.New(-100_00, "USD")},
		domain.Transaction{ID: "mb", AccountID: "chk", Payee: "Store Refund", Date: day(2), Amount: money.New(20_00, "USD"), MoneyBack: true},
		domain.Transaction{ID: "inc", AccountID: "chk", Payee: "Employer", Date: day(3), Amount: money.New(900_00, "USD")},
	)

	allDays := transactions.Time{Kind: transactions.AllDays}
	spendView := transactions.View{CategoryIDs: []string{transactions.None}, Side: transactions.SideSpending, Time: allDays}
	gotSpend, err := txns.Page(ctx, spendView)
	if err != nil {
		t.Fatal(err)
	}
	if gotSpend.Count != 2 || gotSpend.Answer.Spent.Amount.Amount != 80_00 {
		t.Fatalf("side spending = %d (%s), want 2 ($80.00)", gotSpend.Count, gotSpend.Answer.Spent.Amount)
	}

	gotIn, err := txns.Page(ctx, transactions.View{CategoryIDs: []string{transactions.None}, Side: transactions.SideIncome, Time: allDays})
	if err != nil {
		t.Fatal(err)
	}
	if gotIn.Count != 1 || gotIn.Answer.In.Amount.Amount != 900_00 {
		t.Fatalf("side income = %d (%s), want 1 ($900.00)", gotIn.Count, gotIn.Answer.In.Amount)
	}

	// Single account + Side disqualifies OneAccount answer case.
	acctSpend, err := txns.Page(ctx, transactions.View{AccountIDs: []string{"chk"}, Side: transactions.SideSpending, Time: allDays})
	if err != nil {
		t.Fatal(err)
	}
	if acctSpend.Answer.Case != transactions.FoundSpent {
		t.Fatalf("account+side Answer.Case = %q, want %q", acctSpend.Answer.Case, transactions.FoundSpent)
	}

	// SaveView round-trips Side.
	if _, err := txns.SaveView(ctx, "sv-side", "Uncategorized spending", spendView); err != nil {
		t.Fatal(err)
	}
	pg, err := txns.Page(ctx, transactions.View{Time: allDays})
	if err != nil {
		t.Fatal(err)
	}
	if len(pg.Views) != 1 || pg.Views[0].View.Side != transactions.SideSpending {
		t.Fatalf("saved views = %+v, want Side=%q", pg.Views, transactions.SideSpending)
	}
}
