// SPDX-License-Identifier: MIT

package accounts_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/reconcile"
)

// Hundreds of statements on one account must keep exact running balances, cap history at
// reconcile.MaxHistory (36) and drafts cleanly without unbounded growth, and handle pre-existing
// accounts with 250 stored reconciliations.
func TestHundredsOfStatementsOnOneAccount(t *testing.T) {
	const count = 250
	now := time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)
	f := kerneltest.New(t)
	f.Clock.Set(now)
	api := accounts.New(f.Kernel)
	ctx := t.Context()

	acctID := "checking-250"
	kerneltest.Seed(t, f, kernel.Accounts, domain.Account{
		ID: acctID, Name: "Busy Checking", Type: domain.TypeChecking, Class: domain.ClassAsset,
		Currency: "USD", OpeningBalance: money.New(1000_00, "USD"), BalanceAsOf: now,
	})

	startDay := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	running := int64(1000_00)
	for i := range count {
		d := startDay.AddDate(0, 0, i)
		txID := fmt.Sprintf("tx-%03d", i)
		amt := int64(10_00)
		if i%3 == 0 {
			amt = -5_00
		}
		running += amt
		kerneltest.Seed(t, f, kernel.Transactions, domain.Transaction{
			ID: txID, AccountID: acctID, Date: d, Amount: money.New(amt, "USD"),
			Payee: fmt.Sprintf("Merchant %03d", i),
		})
		stmt := accounts.Statement{Balance: new(money.New(running, "USD")), Day: d}
		if _, err := api.KeepStatement(ctx, acctID, stmt); err != nil {
			t.Fatalf("KeepStatement #%d (%s): %v", i, d.Format(time.DateOnly), err)
		}
		if _, err := api.SetCleared(ctx, acctID, true, txID); err != nil {
			t.Fatalf("SetCleared #%d: %v", i, err)
		}
		if _, err := api.FinishReconciliation(ctx, acctID, accounts.Finish{Statement: stmt}); err != nil {
			t.Fatalf("FinishReconciliation #%d: %v", i, err)
		}
	}

	rec, err := api.Reconciliation(ctx, acctID, nil)
	if err != nil {
		t.Fatalf("Reconciliation: %v", err)
	}
	if len(rec.History) != reconcile.MaxHistory {
		t.Fatalf("len(History) = %d, want MaxHistory=%d", len(rec.History), reconcile.MaxHistory)
	}
	lastDay := startDay.AddDate(0, 0, count-1)
	if !rec.History[0].Day.Equal(lastDay) || rec.History[0].Balance.Amount != running {
		t.Fatalf("newest history = %+v, want day %s balance %d", rec.History[0], lastDay.Format(time.DateOnly), running)
	}
	oldestKept := startDay.AddDate(0, 0, count-reconcile.MaxHistory)
	if !rec.History[len(rec.History)-1].Day.Equal(oldestKept) {
		t.Fatalf("oldest kept day = %s, want %s", rec.History[len(rec.History)-1].Day.Format(time.DateOnly), oldestKept.Format(time.DateOnly))
	}

	// Verify draft value stayed bounded (maxForms = 24) rather than growing to 250 entries.
	draftRaw, err := kernel.Query(ctx, f.Kernel, func(r kernel.Reader) (string, error) {
		v, _, err := kernel.Value(r, kernel.Values, reconcile.DraftKey(acctID))
		return v, err
	})
	if err != nil || len(draftRaw) > 8192 {
		t.Fatalf("draft size = %d (err=%v), expected bounded draft storage", len(draftRaw), err)
	}

	page, err := api.Page(ctx, accounts.View{})
	if err != nil {
		t.Fatalf("Page: %v", err)
	}
	if page.Opening.Cash.Amount.Amount != running {
		t.Fatalf("Page cash = %v, want %d", page.Opening.Cash.Amount, running)
	}

	details, err := api.Details(ctx, acctID, 12)
	if err != nil {
		t.Fatalf("Details: %v", err)
	}
	if !details.Matched.Equal(lastDay) {
		t.Fatalf("Details.Matched = %s, want %s", details.Matched.Format(time.DateOnly), lastDay.Format(time.DateOnly))
	}

	// Reopen the 250th statement, verify 35 remain, then undo the reopen -> back to 36.
	reopenReceipt, err := api.ReopenReconciliation(ctx, acctID, lastDay)
	if err != nil {
		t.Fatalf("ReopenReconciliation: %v", err)
	}
	recAfter, err := api.Reconciliation(ctx, acctID, nil)
	if err != nil {
		t.Fatalf("Reconciliation after reopen: %v", err)
	}
	if len(recAfter.History) != reconcile.MaxHistory-1 || !recAfter.Resumed {
		t.Fatalf("after reopen: len(History)=%d Resumed=%v, want %d true", len(recAfter.History), recAfter.Resumed, reconcile.MaxHistory-1)
	}
	if _, err := f.Kernel.Undo(ctx, reopenReceipt); err != nil {
		t.Fatalf("Undo reopen: %v", err)
	}
	recUndone, err := api.Reconciliation(ctx, acctID, nil)
	if err != nil {
		t.Fatalf("Reconciliation after undo: %v", err)
	}
	if len(recUndone.History) != reconcile.MaxHistory || recUndone.Resumed {
		t.Fatalf("after undo reopen: len(History)=%d Resumed=%v, want %d false", len(recUndone.History), recUndone.Resumed, reconcile.MaxHistory)
	}

	// Also verify an account loaded from a hand-made backup with 250 stored reconciliations.
	var bulk []domain.Reconciliation
	for i := range count {
		d := startDay.AddDate(0, 0, i)
		bulk = append(bulk, domain.Reconciliation{
			At: d, StatementDate: d, StatementBalance: money.New(100_00, "USD"),
		})
	}
	bulkID := "bulk-250"
	kerneltest.Seed(t, f, kernel.Accounts, domain.Account{
		ID: bulkID, Name: "Imported 250", Type: domain.TypeChecking, Class: domain.ClassAsset,
		Currency: "USD", OpeningBalance: money.New(100_00, "USD"), BalanceAsOf: now,
		Reconciliations: bulk,
	})
	bulkRec, err := api.Reconciliation(ctx, bulkID, nil)
	if err != nil {
		t.Fatalf("Reconciliation on 250-history imported account: %v", err)
	}
	if len(bulkRec.History) != count || !bulkRec.History[0].Day.Equal(lastDay) {
		t.Fatalf("bulk History len=%d newest=%s, want %d %s", len(bulkRec.History), bulkRec.History[0].Day.Format(time.DateOnly), count, lastDay.Format(time.DateOnly))
	}
}
