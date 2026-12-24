// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/extract"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/uistate"
)

func TestOldImportSpendSummaryMatchesReviewTotals_618(t *testing.T) {
	f, current, _ := mountImportController(t)
	c := current()
	existing := domain.Transaction{
		ID: "dup-200", AccountID: "acct-1",
		Date:   time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC),
		Desc:   "Already Here",
		Amount: money.New(-20000, "USD"),
		Source: domain.TxnSourceImported,
	}
	if err := c.app.PutTransaction(existing); err != nil {
		t.Fatal(err)
	}
	c.chooseSource("stmt")
	c.appendRows([]extract.Row{
		{ID: "r1", Date: "2026-03-01", Description: "Already Here", Amount: "-200.00"},
		{ID: "r2", Date: "2026-03-02", Description: "New Spend", Amount: "-300.00"},
	})
	f.Stabilize()
	c = current()
	if c.summary.Expense != 30000 {
		t.Fatalf("review totals expense = %d, want 30000", c.summary.Expense)
	}
	text := f.Text()
	if strings.Contains(text, "out $500.00") || !strings.Contains(text, "out $300.00") {
		t.Fatalf("monthly spend summary disagreed with review totals ($300 new vs $200 duplicate): %s", text)
	}
}

func TestOldImportPastedStatementKeepsUnreadableLines_620(t *testing.T) {
	f, current, _ := mountImportController(t)
	c := current()
	c.chooseSource("stmt")
	c.stmtText.Set("date,description,amount\n2026-03-01,Coffee,-5.50\n2026-13-45,Rent,-1200.00\n2026-03-03,Bus,-2.50\n")
	f.Stabilize()
	forms := f.AllByTag("form")
	forms[len(forms)-1].Submit()
	f.Stabilize()
	c = current()
	if len(c.model.Rows) != 3 {
		t.Fatalf("expected all 3 lines (including unreadable Rent) in review, got %d: %+v", len(c.model.Rows), c.model.Rows)
	}
	text := f.Text()
	if !strings.Contains(text, "Rent") || !strings.Contains(text, "1200") && !strings.Contains(text, "1,200") {
		t.Fatalf("unreadable Rent line text was dropped from review: %s", text)
	}
	if len(c.model.Errors) == 0 && c.summary.Invalid == 0 {
		t.Fatalf("unreadable line must be flagged as invalid so import is blocked: summary=%+v errors=%+v", c.summary, c.model.Errors)
	}
}

func TestOldImportRunningBalanceGapIsChecked_620(t *testing.T) {
	f, current, _ := mountImportController(t)
	c := current()
	c.chooseSource("stmt")
	// Line 2 drops balance by 100.00 instead of 20.00 (missing $80 line).
	c.stmtText.Set("date,description,amount,balance\n2026-03-01,Coffee,-10.00,990.00\n2026-03-02,Groceries,-20.00,890.00\n")
	f.Stabilize()
	forms := f.AllByTag("form")
	forms[len(forms)-1].Submit()
	f.Stabilize()
	banner := findByTestID(f, "div", "import-running-balance-check")
	if banner == nil || !strings.Contains(banner.Text(), "balance") {
		t.Fatalf("expected running balance gap warning in review, got banner=%v text=%s", banner, f.Text())
	}
}

func TestOldImportCardPositivePurchasesAskSignAndFlip_618(t *testing.T) {
	f, current, _ := mountImportController(t)
	c := current()
	card := domain.Account{
		ID: "card-618", Name: "Visa Card", Class: domain.ClassLiability, Type: domain.TypeCreditCard,
		LiabilitySign: domain.LiabilityNegativeOwed, Currency: "USD",
		OpeningBalance: money.New(-50000, "USD"), OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
	}
	if err := c.app.PutAccount(card); err != nil {
		t.Fatal(err)
	}
	c.pickImportAccount("card-618")
	c.chooseSource("stmt")
	c.stmtText.Set("date,description,amount\n2026-03-01,Grocery Store,45.99\n2026-03-02,Coffee Shop,12.50\n2026-03-03,Gas Station,60.00\n")
	f.Stabilize()
	forms := f.AllByTag("form")
	forms[len(forms)-1].Submit()
	f.Stabilize()
	q := findByTestID(f, "div", "statement-sign-question")
	if q == nil {
		t.Fatalf("expected sign question for credit card statement with all positive purchases, got: %s", f.Text())
	}
	flip := findByTestID(f, "button", "statement-flip-signs")
	if flip == nil {
		t.Fatal("expected button to flip signs")
	}
	flip.Click()
	f.Stabilize()
	c = current()
	if c.summary.Expense != 11849 || c.summary.Income != 0 {
		t.Fatalf("after flipping signs, expected expense=11849 income=0, got %+v", c.summary)
	}
}

func TestOldImportReceiptDuplicateAsksBeforeBookingTwice_617(t *testing.T) {
	f, current, dialogAtom := mountImportController(t)
	c := current()
	// First import a receipt for $42.10 at Corner Market.
	r := extract.Receipt{
		Merchant: "Corner Market", Total: "42.10", Currency: "USD",
		Lines: []extract.ReceiptLine{{Description: "Groceries", Amount: "42.10"}},
	}
	if _, err := c.app.ImportReceipt(r, "acct-1", time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
	// Now try to commit the same receipt again through the import panel.
	c.chooseSource("receipt")
	c.appendRows([]extract.Row{{Date: "2026-03-01", Description: "Groceries", Amount: "42.10"}})
	c.receiptMode.Set(true)
	c.receiptTotal.Set("42.10")
	c.receiptMerchant.Set("Corner Market")
	f.Stabilize()
	c = current()
	c.app.SetDurableWriter(func(rev uint64, done func(appstate.DurableResult)) { done(appstate.DurableResult{Revision: rev}) })
	restore := uistate.SetCheckpointCommitForTest(func(_, _ map[string]string, done func(error)) { done(nil) })
	defer restore()
	c.commitReceipt("")
	f.Stabilize()
	if req := dialogAtom(); req == nil || req.Kind != uistate.DialogConfirm {
		t.Fatalf("expected confirm dialog before booking duplicate receipt, got req=%v txns=%d", req, len(c.app.Transactions()))
	}
	if len(c.app.Transactions()) != 1 {
		t.Fatalf("duplicate receipt was booked before confirmation: %d transactions", len(c.app.Transactions()))
	}
}

func TestOldImportCardCSVPositivePurchasesAskSignAndFlip_618(t *testing.T) {
	f, current, _ := mountImportController(t)
	c := current()
	card := domain.Account{
		ID: "card-csv-618", Name: "Visa CSV", Class: domain.ClassLiability, Type: domain.TypeCreditCard,
		LiabilitySign: domain.LiabilityNegativeOwed, Currency: "USD",
		OpeningBalance: money.New(-50000, "USD"), OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
	}
	if err := c.app.PutAccount(card); err != nil {
		t.Fatal(err)
	}
	c.pickImportAccount("card-csv-618")
	c.chooseSource("csv")
	c.buildCSVPreflight([]byte("date,desc,amount\n2026-03-01,Grocery Store,45.99\n2026-03-02,Coffee Shop,12.50\n"))
	f.Stabilize()
	q := findByTestID(f, "div", "csv-preflight-sign-question")
	if q == nil {
		t.Fatalf("expected sign question on card CSV preflight, got: %s", f.Text())
	}
	findByTestID(f, "button", "csv-preflight-flip-signs").Click()
	f.Stabilize()
	info := current().csvPreflightS.Get()
	if info == nil || info.SignExample != "" || info.NetMinor != -5849 {
		t.Fatalf("expected flipped CSV preflight net=-5849 and cleared sign prompt, got %+v", info)
	}
}

func TestOldImportReceiptBankLineShowsBookSeparately_617(t *testing.T) {
	f, current, _ := mountImportController(t)
	c := current()
	r := extract.Receipt{
		Merchant: "Corner Market", Total: "42.10", Currency: "USD",
		Lines: []extract.ReceiptLine{{Description: "Groceries", Amount: "42.10"}},
	}
	if _, err := c.app.ImportReceipt(r, "acct-1", time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
	c.chooseSource("stmt")
	c.appendRows([]extract.Row{{ID: "bank-1", Date: "2026-03-01", Description: "CORNER MKT 0231", Amount: "-42.10"}})
	f.Stabilize()
	c = current()
	if c.summary.Importable != 0 || c.summary.Duplicates != 1 {
		t.Fatalf("bank line matching receipt must not be Importable: %+v", c.summary)
	}
	if findByTestID(f, "div", "draft-receipt-match") == nil {
		t.Fatalf("expected receipt match notice on row, got: %s", f.Text())
	}
	findByTestID(f, "button", "draft-book-separately").Click()
	f.Stabilize()
	c = current()
	if c.summary.Importable != 1 || c.summary.Duplicates != 0 {
		t.Fatalf("after Book separately, expected Importable=1 Duplicates=0, got %+v", c.summary)
	}
}

func TestOldImportTransferTakeBackKeepsBothLegsIfOneEdited_617(t *testing.T) {
	f, current, dialogAtom := mountImportController(t)
	c := current()
	card := domain.Account{
		ID: "card-tb-617", Name: "Visa TB", Class: domain.ClassLiability, Type: domain.TypeCreditCard,
		LiabilitySign: domain.LiabilityNegativeOwed, Currency: "USD",
		OpeningBalance: money.New(-50000, "USD"), OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
	}
	if err := c.app.PutAccount(card); err != nil {
		t.Fatal(err)
	}
	rows := []extract.Row{
		{ID: "r-xfer", Date: "2026-03-10", Description: "Card Payment", Amount: "200.00", TransferAccountID: "acct-1"},
	}
	batch, err := c.app.Stage(domain.DocImage, rows, "card-tb-617")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.app.Commit(batch, "doc-xfer-tb-617", ""); err != nil {
		t.Fatal(err)
	}
	if len(c.app.Transactions()) != 2 {
		t.Fatalf("expected 2 transfer legs, got %d", len(c.app.Transactions()))
	}
	// Edit only the checking leg by hand.
	for _, tx := range c.app.Transactions() {
		if tx.AccountID == "acct-1" {
			edited := tx
			edited.Desc = "Edited checking leg"
			if err := c.app.PutTransaction(edited); err != nil {
				t.Fatal(err)
			}
		}
	}
	c.rev.Set(c.rev.Get() + 1)
	f.Stabilize()
	doc := c.app.Documents()[0]
	current().rollbackImport(doc)
	f.Stabilize()
	req := dialogAtom()
	if req == nil || req.Kind != uistate.DialogConfirm {
		t.Fatal("expected confirm dialog")
	}
	req.OnResult(true, "")
	f.Stabilize()
	if len(c.app.Transactions()) != 2 {
		t.Fatalf("taking back with one edited transfer leg must keep both legs (no orphan), got %d: %+v", len(c.app.Transactions()), c.app.Transactions())
	}
}

func TestOldImportTransferTakeBackRemovesBothLegsWhenUnchanged_617(t *testing.T) {
	f, current, dialogAtom := mountImportController(t)
	c := current()
	card := domain.Account{
		ID: "card-tbu-617", Name: "Visa TBU", Class: domain.ClassLiability, Type: domain.TypeCreditCard,
		LiabilitySign: domain.LiabilityNegativeOwed, Currency: "USD",
		OpeningBalance: money.New(-50000, "USD"), OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
	}
	if err := c.app.PutAccount(card); err != nil {
		t.Fatal(err)
	}
	rows := []extract.Row{
		{ID: "r-xfer", Date: "2026-03-10", Description: "Card Payment", Amount: "200.00", TransferAccountID: "acct-1"},
	}
	batch, err := c.app.Stage(domain.DocImage, rows, "card-tbu-617")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.app.Commit(batch, "doc-xfer-tbu-617", ""); err != nil {
		t.Fatal(err)
	}
	c.rev.Set(c.rev.Get() + 1)
	f.Stabilize()
	current().rollbackImport(c.app.Documents()[0])
	f.Stabilize()
	dialogAtom().OnResult(true, "")
	f.Stabilize()
	if len(c.app.Transactions()) != 0 {
		t.Fatalf("taking back unchanged transfer import must remove both legs, got %d: %+v", len(c.app.Transactions()), c.app.Transactions())
	}
}

