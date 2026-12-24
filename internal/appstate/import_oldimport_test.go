// SPDX-License-Identifier: MIT

package appstate

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/extract"
	"github.com/monstercameron/CashFlux/internal/ledger"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestTransferFromCheckingBooksBothSidesAndTakesBackBoth_617(t *testing.T) {
	a := newApp(t, false)
	card := domain.Account{
		ID: "cc", Name: "Visa", Class: domain.ClassLiability, Type: domain.TypeCreditCard,
		LiabilitySign: domain.LiabilityNegativeOwed, Currency: "USD",
		OpeningBalance: money.New(-100000, "USD"), OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
	}
	chk := domain.Account{
		ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking,
		Currency: "USD", OpeningBalance: money.New(500000, "USD"), OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
	}
	if err := a.PutAccount(card); err != nil {
		t.Fatal(err)
	}
	if err := a.PutAccount(chk); err != nil {
		t.Fatal(err)
	}

	rows := []extract.Row{
		{ID: "r-xfer", Date: "2026-11-12", Description: "Online Payment - Thank You", Amount: "200.00", TransferAccountID: "chk"},
	}
	staged, err := a.Stage(domain.DocImage, rows, "cc")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.Commit(staged, "doc-xfer-1", ""); err != nil {
		t.Fatal(err)
	}

	cardBal, err := ledger.Balance(card, a.Transactions())
	if err != nil {
		t.Fatal(err)
	}
	chkBal, err := ledger.Balance(chk, a.Transactions())
	if err != nil {
		t.Fatal(err)
	}
	if cardBal.Amount != -80000 {
		t.Fatalf("card balance = %d, want -80000", cardBal.Amount)
	}
	if chkBal.Amount != 480000 {
		t.Fatalf("checking balance = %d, want 480000 (both sides of transfer must be booked)", chkBal.Amount)
	}
	txns := a.Transactions()
	if len(txns) != 2 {
		t.Fatalf("transactions = %d, want 2 (both legs of transfer)", len(txns))
	}
	if txns[0].TransferGroupID == "" || txns[0].TransferGroupID != txns[1].TransferGroupID {
		t.Fatalf("transfer legs do not share TransferGroupID: %+v", txns)
	}
	if txns[0].SourceDocID != "doc-xfer-1" || txns[1].SourceDocID != "doc-xfer-1" {
		t.Fatalf("both transfer legs must carry SourceDocID for exact take-back: %+v", txns)
	}
}

func TestTransferFromCheckingLinksExistingCheckingLine_617(t *testing.T) {
	a := newApp(t, false)
	card := domain.Account{
		ID: "cc", Name: "Visa", Class: domain.ClassLiability, Type: domain.TypeCreditCard,
		LiabilitySign: domain.LiabilityNegativeOwed, Currency: "USD",
		OpeningBalance: money.New(-100000, "USD"), OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
	}
	chk := domain.Account{
		ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking,
		Currency: "USD", OpeningBalance: money.New(500000, "USD"), OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
	}
	if err := a.PutAccount(card); err != nil {
		t.Fatal(err)
	}
	if err := a.PutAccount(chk); err != nil {
		t.Fatal(err)
	}
	existing := domain.Transaction{
		ID: "chk-pmt-1", AccountID: "chk", Date: time.Date(2026, 11, 12, 0, 0, 0, 0, time.UTC),
		Desc: "VISA AUTOPAY", Amount: money.New(-20000, "USD"), Source: domain.TxnSourceImported,
		CategoryID: "bills",
	}
	if err := a.PutTransaction(existing); err != nil {
		t.Fatal(err)
	}

	rows := []extract.Row{
		{ID: "r-xfer", Date: "2026-11-12", Description: "Online Payment - Thank You", Amount: "200.00", TransferAccountID: "chk"},
	}
	staged, err := a.Stage(domain.DocImage, rows, "cc")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.Commit(staged, "doc-xfer-2", ""); err != nil {
		t.Fatal(err)
	}

	chkBal, err := ledger.Balance(chk, a.Transactions())
	if err != nil {
		t.Fatal(err)
	}
	if chkBal.Amount != 480000 {
		t.Fatalf("checking balance = %d, want 480000 (must link existing line, not double-debit)", chkBal.Amount)
	}
	if len(a.Transactions()) != 2 {
		t.Fatalf("transactions = %d, want 2 (linked existing checking row + new card row)", len(a.Transactions()))
	}
	var linked domain.Transaction
	for _, tx := range a.Transactions() {
		if tx.ID == "chk-pmt-1" {
			linked = tx
		}
	}
	if linked.TransferAccountID != "cc" || linked.CategoryID != "" || linked.TransferGroupID == "" {
		t.Fatalf("existing checking payment was not linked as transfer: %+v", linked)
	}
}

func TestReceiptAndBankLineAreFlaggedAsReceiptMatch_617(t *testing.T) {
	a := receiptTestApp(t)
	r := extract.Receipt{
		Merchant: "Corner Market", Total: "42.10", Currency: "USD",
		Lines: []extract.ReceiptLine{{Description: "Groceries", Category: "Groceries", Amount: "42.10"}},
	}
	receiptDay := time.Date(2026, 11, 5, 0, 0, 0, 0, time.UTC)
	if _, err := a.ImportReceipt(r, "a1", receiptDay); err != nil {
		t.Fatal(err)
	}

	// Bank file arriving later with a different merchant spelling must NOT silently book as New.
	csvData := []byte("date,desc,amount\n2026-11-05,CORNER MKT 0231,-42.10\n")
	staged, err := a.StageCSV(csvData, "a1")
	if err != nil {
		t.Fatal(err)
	}
	if staged.Counts.New != 0 {
		t.Fatalf("bank line matching existing receipt must not be staged as unasked New (got New=%d, PossibleDuplicate=%v)", staged.Counts.New, staged.Rows[0].PossibleDuplicate)
	}
}

func TestScannedBankStatementImageFlagsReceiptMatch_617(t *testing.T) {
	a := receiptTestApp(t)
	r := extract.Receipt{
		Merchant: "Corner Market", Total: "42.10", Currency: "USD",
		Lines: []extract.ReceiptLine{{Description: "Groceries", Category: "Groceries", Amount: "42.10"}},
	}
	receiptDay := time.Date(2026, 11, 5, 0, 0, 0, 0, time.UTC)
	if _, err := a.ImportReceipt(r, "a1", receiptDay); err != nil {
		t.Fatal(err)
	}

	// A scanned bank statement image uses domain.DocImage and must STILL flag matching receipts.
	rows := []extract.Row{
		{ID: "img-line-1", Date: "2026-11-05", Description: "CORNER MKT 0231", Amount: "-42.10"},
	}
	staged, err := a.Stage(domain.DocImage, rows, "a1")
	if err != nil {
		t.Fatal(err)
	}
	if staged.Counts.New != 0 || staged.Rows[0].ReceiptMatchID == "" {
		t.Fatalf("scanned bank statement image must flag matching receipt (got Counts=%+v Row=%+v)", staged.Counts, staged.Rows[0])
	}

	// Receipt line-item preview explicitly skips receipt-vs-bank-line matching.
	receiptDraft, err := a.StageReceiptDraft([]extract.Row{
		{ID: "item-1", Date: "2026-11-05", Description: "Groceries", Amount: "42.10"},
	}, "a1")
	if err != nil {
		t.Fatal(err)
	}
	if receiptDraft.Counts.New != 1 {
		t.Fatalf("StageReceiptDraft must not flag receipt line items as duplicates: %+v", receiptDraft.Counts)
	}
}

func TestTransferTieRefusesToGuess_617(t *testing.T) {
	a := newApp(t, false)
	card := domain.Account{
		ID: "cc", Name: "Visa", Class: domain.ClassLiability, Type: domain.TypeCreditCard,
		LiabilitySign: domain.LiabilityNegativeOwed, Currency: "USD",
		OpeningBalance: money.New(-100000, "USD"), OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
	}
	chk := domain.Account{
		ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking,
		Currency: "USD", OpeningBalance: money.New(500000, "USD"), OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
	}
	if err := a.PutAccount(card); err != nil {
		t.Fatal(err)
	}
	if err := a.PutAccount(chk); err != nil {
		t.Fatal(err)
	}
	// Two equally close checking payments of -$200.00 on the same day.
	for _, id := range []string{"chk-tie-1", "chk-tie-2"} {
		if err := a.PutTransaction(domain.Transaction{
			ID: id, AccountID: "chk", Date: time.Date(2026, 11, 12, 0, 0, 0, 0, time.UTC),
			Desc: "CARD PAYMENT", Amount: money.New(-20000, "USD"), Source: domain.TxnSourceImported, CategoryID: "bills",
		}); err != nil {
			t.Fatal(err)
		}
	}

	rows := []extract.Row{
		{ID: "r-xfer", Date: "2026-11-12", Description: "Online Payment - Thank You", Amount: "200.00", TransferAccountID: "chk"},
	}
	staged, err := a.Stage(domain.DocImage, rows, "cc")
	if err != nil {
		t.Fatal(err)
	}
	if staged.Counts.New != 0 || staged.Counts.Unusable != 1 {
		t.Fatalf("tied transfer candidates must not be staged as New: Counts=%+v Row=%+v", staged.Counts, staged.Rows[0])
	}
	if got := staged.Rows[0].Reason; got == "" {
		t.Fatal("tied transfer row must explain why it cannot be linked automatically")
	}
	// Direct planImportTransfers guard must also refuse to choose on a tie.
	prepared := []domain.Transaction{{
		ID: "direct-xfer", AccountID: "cc", TransferAccountID: "chk",
		Date: time.Date(2026, 11, 12, 0, 0, 0, 0, time.UTC),
		Desc: "Online Payment - Thank You", Amount: money.New(20000, "USD"),
		Source: domain.TxnSourceImported,
	}}
	if _, _, _, err := a.planImportTransfers(prepared, "doc-tie"); err == nil {
		t.Fatal("planImportTransfers must refuse to guess between tied candidates")
	}
	// Neither existing payment was modified.
	for _, tx := range a.Transactions() {
		if tx.IsTransfer() {
			t.Fatalf("tied payment was modified: %+v", tx)
		}
	}
}
