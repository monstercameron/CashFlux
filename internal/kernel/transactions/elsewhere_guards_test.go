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

func TestElsewhereAnswerCaseExcludesTransfersAndRoundTripsSavedView(t *testing.T) {
	ctx := t.Context()
	now := time.Date(2026, time.April, 20, 12, 0, 0, 0, time.UTC)
	fx := kerneltest.New(t)
	fx.Broken("transfer carrying category tests Elsewhere exclusion", integrity.CheckTransferExtras)
	fx.Clock.Set(now)
	txns := transactions.New(fx.Kernel)

	kerneltest.Seed(t, fx, kernel.Accounts,
		domain.Account{ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD"},
		domain.Account{ID: "sav", Name: "Savings", Class: domain.ClassAsset, Type: domain.TypeSavings, Currency: "USD"},
	)
	kerneltest.Seed(t, fx, kernel.Categories,
		domain.Category{ID: "shop", Name: "Shopping", Kind: domain.KindExpense},
	)
	day := func(d int) time.Time { return time.Date(2026, time.April, d, 0, 0, 0, 0, time.UTC) }
	kerneltest.Seed(t, fx, kernel.Transactions,
		domain.Transaction{ID: "dep", AccountID: "chk", CategoryID: "shop", Payee: "Refund", Date: day(1), Amount: money.New(25_00, "USD")},
		domain.Transaction{ID: "xfer", AccountID: "chk", TransferAccountID: "sav", CategoryID: "shop", Payee: "Move", Date: day(2), Amount: money.New(100_00, "USD")},
		domain.Transaction{ID: "xfer2", AccountID: "sav", TransferAccountID: "chk", Payee: "Move", Date: day(2), Amount: money.New(-100_00, "USD")},
	)

	period := transactions.Time{Kind: transactions.Days, From: day(1), To: day(20)}
	view := transactions.View{Time: period, Elsewhere: transactions.ElsewhereIncome}
	pg, err := txns.Page(ctx, view)
	if err != nil {
		t.Fatal(err)
	}
	if pg.Answer.Case != transactions.FoundIn {
		t.Fatalf("Answer.Case = %q, want %q", pg.Answer.Case, transactions.FoundIn)
	}
	if pg.Count != 1 {
		t.Fatalf("Count = %d, want 1 (transfer must be excluded)", pg.Count)
	}

	if _, err := txns.SaveView(ctx, "v1", "Elsewhere income", view); err != nil {
		t.Fatal(err)
	}
	pg2, err := txns.Page(ctx, transactions.View{Time: period})
	if err != nil {
		t.Fatal(err)
	}
	if len(pg2.Views) != 1 || pg2.Views[0].View.Elsewhere != transactions.ElsewhereIncome {
		t.Fatalf("saved views = %+v, want Elsewhere=%q", pg2.Views, transactions.ElsewhereIncome)
	}
}
