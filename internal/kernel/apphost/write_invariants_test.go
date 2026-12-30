// SPDX-License-Identifier: MIT

package apphost_test

import (
	"context"
	"io"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/accountedit"
	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/integrity"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/apphost"
	"github.com/monstercameron/CashFlux/internal/kernel/categories"
	"github.com/monstercameron/CashFlux/internal/kernel/documents"
	"github.com/monstercameron/CashFlux/internal/kernel/household"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/money"
)

type writeTestEnv struct {
	t    *testing.T
	ctx  context.Context
	app  *appstate.App
	host *apphost.Host
	now  time.Time
}

func newWriteTestEnv(t *testing.T, now time.Time) *writeTestEnv {
	t.Helper()
	app, err := appstate.New(io.Discard, false)
	if err != nil {
		t.Fatalf("appstate.New: %v", err)
	}
	dev := new(household.Memory)
	env := &writeTestEnv{t: t, ctx: t.Context(), app: app, now: now}
	app.SetClock(func() time.Time { return env.now })
	app.SetActiveRoleFunc(func() domain.MemberRole { return domain.RoleOwner })
	h, err := apphost.New(app, apphost.Options{Device: dev, Settings: &paritySettingsHost{}})
	if err != nil {
		t.Fatalf("apphost.New: %v", err)
	}
	env.host = h
	return env
}

func (e *writeTestEnv) usd(cents int64) *money.Money {
	m := money.New(cents, "USD")
	return &m
}

func (e *writeTestEnv) addAccount(id, name string, typ domain.AccountType, opening int64) {
	e.t.Helper()
	start := &accounts.Start{Amount: money.New(opening, "USD")}
	if _, err := e.host.Accounts.Add(e.ctx, accounts.Draft{
		ID:      id,
		Details: accountedit.Details{Name: name, Type: typ, Currency: "USD", OwnerID: domain.GroupOwnerID},
		Start:   start,
	}); err != nil {
		e.t.Fatalf("Accounts.Add(%s): %v", id, err)
	}
}

func (e *writeTestEnv) addCategory(id, name string, kind categories.Kind) {
	e.t.Helper()
	if _, err := e.host.Categories.Add(e.ctx, categories.Draft{ID: id, Name: name, Kind: kind}); err != nil {
		e.t.Fatalf("Categories.Add(%s): %v", id, err)
	}
}

func (e *writeTestEnv) addTxn(d transactions.Draft) {
	e.t.Helper()
	if _, err := e.host.Transactions.Add(e.ctx, d); err != nil {
		e.t.Fatalf("Transactions.Add(%s): %v", d.ID, err)
	}
}

func (e *writeTestEnv) refOf(id string) transactions.Ref {
	e.t.Helper()
	refs, err := e.host.Transactions.Refs(e.ctx, []string{id})
	if err != nil || len(refs) != 1 {
		e.t.Fatalf("Transactions.Refs(%s): refs=%v err=%v", id, refs, err)
	}
	return refs[0]
}

func (e *writeTestEnv) assertCleanBooks(where string) {
	e.t.Helper()
	books, err := kernel.Query(e.ctx, e.host.Kernel, func(r kernel.Reader) (integrity.Input, error) {
		return kernelread.Books(r, dateutil.CalendarDayUTC(e.now))
	})
	if err != nil {
		e.t.Fatalf("%s: kernelread.Books: %v", where, err)
	}
	for _, f := range integrity.Run(books) {
		if f.Severity == integrity.SevWarning {
			e.t.Errorf("%s: integrity warning: %v", where, f)
		}
	}
}

func TestWriteInvariant_EditOpeningBalanceReopensReconciliation(t *testing.T) {
	now := time.Date(2026, time.April, 2, 12, 0, 0, 0, time.UTC)
	e := newWriteTestEnv(t, now)
	e.addAccount("a-chk", "Checking", domain.TypeChecking, 100_00)
	e.addCategory("c-pay", "Salary", categories.Income)
	e.addTxn(transactions.Draft{
		ID: "t-1", AccountID: "a-chk", Day: time.Date(2026, time.March, 15, 0, 0, 0, 0, time.UTC),
		Payee: "Employer", CategoryID: "c-pay", Amount: e.usd(900_00), ComesIn: true, Cleared: true,
	})
	stmt := accounts.Statement{Day: time.Date(2026, time.March, 31, 0, 0, 0, 0, time.UTC), Balance: e.usd(1000_00)}
	if _, err := e.host.Accounts.FinishReconciliation(e.ctx, "a-chk", accounts.Finish{Statement: stmt}); err != nil {
		t.Fatalf("FinishReconciliation: %v", err)
	}
	e.assertCleanBooks("after reconcile")

	form, err := e.host.Accounts.Form(e.ctx, "a-chk")
	if err != nil {
		t.Fatalf("Accounts.Form: %v", err)
	}
	newStart := accounts.Start{Amount: money.New(500_00, "USD")}
	if _, err := e.host.Accounts.Edit(e.ctx, accounts.Edit{
		Draft: accounts.Draft{ID: "a-chk", Details: form.Details, Start: &newStart},
		Stamp: form.Stamp,
	}); err != nil {
		t.Fatalf("Accounts.Edit: %v", err)
	}

	acct, ok, err := e.app.Store().GetAccount("a-chk")
	if err != nil || !ok {
		t.Fatalf("GetAccount: ok=%v err=%v", ok, err)
	}
	if len(acct.Reconciliations) != 0 {
		t.Errorf("editing opening balance left %d closed reconciliation(s) intact", len(acct.Reconciliations))
	}
	e.assertCleanBooks("after editing opening balance")
}

func TestWriteInvariant_EditTransferNoteKeepsReconciledOtherSideCleared(t *testing.T) {
	now := time.Date(2026, time.April, 2, 12, 0, 0, 0, time.UTC)
	e := newWriteTestEnv(t, now)
	e.addAccount("a-chk", "Checking", domain.TypeChecking, 1000_00)
	e.addAccount("a-sav", "Savings", domain.TypeSavings, 500_00)

	res, err := e.host.Accounts.Transfer(e.ctx, accounts.Transfer{
		ID: "tr-1", FromAccountID: "a-chk", ToAccountID: "a-sav",
		Amount: *e.usd(200_00), Day: time.Date(2026, time.March, 28, 0, 0, 0, 0, time.UTC), Description: "Move to savings",
	})
	if err != nil {
		t.Fatalf("Transfer: %v", err)
	}
	if _, err := e.host.Accounts.SetCleared(e.ctx, "a-sav", true, res.InID); err != nil {
		t.Fatalf("SetCleared(a-sav): %v", err)
	}
	stmt := accounts.Statement{Day: time.Date(2026, time.March, 31, 0, 0, 0, 0, time.UTC), Balance: e.usd(700_00)}
	if _, err := e.host.Accounts.FinishReconciliation(e.ctx, "a-sav", accounts.Finish{Statement: stmt}); err != nil {
		t.Fatalf("FinishReconciliation(a-sav): %v", err)
	}

	form, err := e.host.Transactions.Form(e.ctx, res.InID, transactions.Seed{})
	if err != nil {
		t.Fatalf("Transactions.Form(%s): %v", res.InID, err)
	}
	form.Note = "Emergency buffer"
	if _, err := e.host.Transactions.Edit(e.ctx, transactions.Edit{Draft: form.Draft, Stamp: form.Stamp}); err != nil {
		t.Fatalf("Transactions.Edit: %v", err)
	}

	savTxn, _, _ := e.app.Store().GetTransaction(res.InID)
	savAcct, _, _ := e.app.Store().GetAccount("a-sav")
	if !savTxn.Cleared || len(savAcct.Reconciliations) != 1 {
		t.Errorf("editing note on transfer changed Cleared=%v or reconciliations=%d", savTxn.Cleared, len(savAcct.Reconciliations))
	}
	e.assertCleanBooks("after editing transfer note")
}

func TestWriteInvariant_DocumentImportTransferClearsMoneyBack(t *testing.T) {
	now := time.Date(2026, time.March, 20, 12, 0, 0, 0, time.UTC)
	e := newWriteTestEnv(t, now)
	e.addAccount("a-chk", "Checking", domain.TypeChecking, 1000_00)
	e.addAccount("a-sav", "Savings", domain.TypeSavings, 1000_00)
	e.addCategory("c-shop", "Shopping", categories.Spending)

	e.addTxn(transactions.Draft{
		ID: "t-sav-in", AccountID: "a-sav", Day: time.Date(2026, time.March, 10, 0, 0, 0, 0, time.UTC),
		Payee: "Transfer", CategoryID: "c-shop", Amount: e.usd(250_00), ComesIn: true, MoneyBack: true,
	})
	csvData := []byte("Date,Description,Amount\n2026-03-10,To Savings,-250.00\n")
	out, err := e.host.Documents.Read(e.ctx, "imp-1", documents.File{
		Name: "checking.csv", MIME: "text/csv", Data: csvData, AccountID: "a-chk",
	})
	if err != nil {
		t.Fatalf("Documents.Read: %v", err)
	}
	rev, err := e.host.Documents.Review(e.ctx, out.ImportID)
	if err != nil {
		t.Fatalf("Documents.Review: %v", err)
	}
	allLines := slices.Concat(rev.Lines.Need, rev.Lines.New, rev.Lines.Here, rev.Lines.Left)
	if _, err := e.host.Documents.Decide(e.ctx, out.ImportID, documents.Decision{
		Kind: documents.Transfer, TransactionID: "t-sav-in",
	}, allLines[0].ID); err != nil {
		t.Fatalf("Documents.Decide: %v", err)
	}
	rev, err = e.host.Documents.Review(e.ctx, out.ImportID)
	if err != nil {
		t.Fatalf("Documents.Review 2: %v", err)
	}
	if _, err := e.host.Documents.Add(e.ctx, out.ImportID, rev.Stamp); err != nil {
		t.Fatalf("Documents.Add: %v", err)
	}
	got, _, _ := e.app.Store().GetTransaction("t-sav-in")
	if got.MoneyBack || got.CategoryID != "" {
		t.Errorf("Documents.Add transfer left MoneyBack=%v CategoryID=%q", got.MoneyBack, got.CategoryID)
	}
	e.assertCleanBooks("after document transfer join")

	if _, err := e.host.Transactions.EndTransfer(e.ctx, e.refOf("t-sav-in")); err != nil {
		t.Fatalf("EndTransfer: %v", err)
	}
	afterEnd, _, _ := e.app.Store().GetTransaction("t-sav-in")
	if afterEnd.IsMoneyBack() {
		t.Errorf("after EndTransfer, t-sav-in resurrected MoneyBack=true")
	}
	e.assertCleanBooks("after end transfer")
}

func TestWriteInvariant_ReceiptSplitClearsStaleCategoryID(t *testing.T) {
	now := time.Date(2026, time.March, 20, 12, 0, 0, 0, time.UTC)
	e := newWriteTestEnv(t, now)
	e.addAccount("a-chk", "Checking", domain.TypeChecking, 1000_00)
	e.addCategory("c-old", "Temporary", categories.Spending)
	e.addCategory("c-groc", "Groceries", categories.Spending)
	e.addCategory("c-home", "Household", categories.Spending)

	e.addTxn(transactions.Draft{
		ID: "t-shop", AccountID: "a-chk", Day: time.Date(2026, time.March, 10, 0, 0, 0, 0, time.UTC),
		Payee: "SuperMart", CategoryID: "c-old", Amount: e.usd(100_00),
	})
	receiptText := []byte("SuperMart\n2026-03-10\nApples 60.00\nSoap 40.00\nTotal 100.00\n")
	out, err := e.host.Documents.Read(e.ctx, "imp-rec", documents.File{
		Name: "receipt.txt", MIME: "text/plain", Data: receiptText, TransactionID: "t-shop",
	})
	if err != nil {
		t.Fatalf("Documents.Read: %v", err)
	}
	rev, err := e.host.Documents.Review(e.ctx, out.ImportID)
	if err != nil {
		t.Fatalf("Documents.Review: %v", err)
	}
	if _, err := e.host.Documents.Categorize(e.ctx, out.ImportID, "c-groc", rev.Receipt.Lines[0].ID); err != nil {
		t.Fatalf("Categorize 0: %v", err)
	}
	if _, err := e.host.Documents.Categorize(e.ctx, out.ImportID, "c-home", rev.Receipt.Lines[1].ID); err != nil {
		t.Fatalf("Categorize 1: %v", err)
	}
	rev, err = e.host.Documents.Review(e.ctx, out.ImportID)
	if err != nil {
		t.Fatalf("Documents.Review 2: %v", err)
	}
	if _, err := e.host.Documents.Add(e.ctx, out.ImportID, rev.Stamp); err != nil {
		t.Fatalf("Documents.Add: %v", err)
	}
	got, _, _ := e.app.Store().GetTransaction("t-shop")
	if !got.HasSplits() || got.CategoryID != "" {
		t.Errorf("receipt split left CategoryID=%q Splits=%+v", got.CategoryID, got.Splits)
	}
	e.assertCleanBooks("after receipt split")

	catForm, err := e.host.Categories.Form(e.ctx, "c-old", "")
	if err != nil {
		t.Fatalf("Categories.Form: %v", err)
	}
	if _, err := e.host.Categories.Remove(e.ctx, "c-old", catForm.Draft.Stamp); err != nil {
		t.Errorf("Categories.Remove(c-old) failed: %v", err)
	}
	e.assertCleanBooks("after removing old category")
}

func TestWriteInvariant_EditSplitIncomeToExpenseRefusesIncomeCategories(t *testing.T) {
	now := time.Date(2026, time.March, 20, 12, 0, 0, 0, time.UTC)
	e := newWriteTestEnv(t, now)
	e.addAccount("a-chk", "Checking", domain.TypeChecking, 1000_00)
	e.addCategory("c-sal", "Salary", categories.Income)
	e.addCategory("c-bon", "Bonus", categories.Income)

	e.addTxn(transactions.Draft{
		ID: "t-pay", AccountID: "a-chk", Day: time.Date(2026, time.March, 10, 0, 0, 0, 0, time.UTC),
		Payee: "Employer", CategoryID: "c-sal", Amount: e.usd(100_00), ComesIn: true,
	})
	if _, err := e.host.Transactions.Split(e.ctx, transactions.Split{
		Ref: e.refOf("t-pay"),
		Lines: []transactions.SplitLine{
			{CategoryID: "c-sal", Amount: e.usd(60_00)},
			{CategoryID: "c-bon", Amount: e.usd(40_00)},
		},
	}); err != nil {
		t.Fatalf("Split income: %v", err)
	}
	form, err := e.host.Transactions.Form(e.ctx, "t-pay", transactions.Seed{})
	if err != nil {
		t.Fatalf("Transactions.Form: %v", err)
	}
	form.ComesIn = false
	if _, err := e.host.Transactions.Edit(e.ctx, transactions.Edit{Draft: form.Draft, Stamp: form.Stamp}); err == nil {
		t.Errorf("expected Transactions.Edit flipping split income to expense to be refused")
	}
	e.assertCleanBooks("after refused split flip")
}
