// SPDX-License-Identifier: MIT

package apphost

import (
	"bytes"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/extract"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/documents"
	"github.com/monstercameron/CashFlux/internal/money"
)

const (
	bankFile  = "Date,Description,Amount\n2026-03-14,SHOP,-12.00\n2026-03-14,SHOP,-12.00\n2026-03-15,CAFE,-3.00\n"
	laterFile = bankFile + "2026-03-20,NEW,-1.00\n"
)

func importTheOldWay(t *testing.T, app *appstate.App, file string) int {
	t.Helper()
	batch, err := app.StageCSV([]byte(file), "import-test")
	if err != nil {
		t.Fatal(err)
	}
	result, err := app.Commit(batch, "old-"+file[len(file)-6:], "")
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Failed) > 0 {
		t.Fatalf("the old import could not read %+v", result.Failed)
	}
	return result.Imported
}

func readTheNewWay(t *testing.T, h *Host, file string) documents.Review {
	t.Helper()
	if _, err := h.Documents.Read(t.Context(), "new", documents.File{Name: "bank.csv", AccountID: "import-test", Data: []byte(file)}); err != nil {
		t.Fatal(err)
	}
	review, err := h.Documents.Review(t.Context(), "new")
	if err != nil {
		t.Fatal(err)
	}
	return review
}

func withAnAccount(t *testing.T) (*appstate.App, *Host) {
	t.Helper()
	app, h := newHost(t, Options{})
	account := domain.Account{ID: "import-test", Name: "Import test", OwnerID: app.Members()[0].ID, Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OpeningBalance: money.New(100_00, "USD")}
	if _, err := h.Kernel.Do(t.Context(), kernel.Command{Name: "test.account", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		return kernel.Put(tx, kernel.Accounts, account)
	}}); err != nil {
		t.Fatal(err)
	}
	return app, h
}

func rowsOnTestAccount(app *appstate.App) (n int) {
	for _, row := range app.Transactions() {
		if row.AccountID == "import-test" {
			n++
		}
	}
	return n
}

// The old screens for importing stay until the new page takes their place. A file that went through
// one of them must not be booked again by the other.
func TestTheNewImportKnowsWhatTheOldOneBooked(t *testing.T) { // #617
	app, h := withAnAccount(t)
	if n := importTheOldWay(t, app, bankFile); n != 3 {
		t.Fatalf("the old import booked %d of 3 lines", n)
	}
	r := readTheNewWay(t, h, laterFile)
	if r.Counts.Here != 3 || r.Counts.New != 1 || r.Counts.Need != 0 {
		t.Errorf("got %+v", r.Counts)
	}
	if _, err := h.Documents.Add(t.Context(), "new", r.Stamp); err != nil {
		t.Fatal(err)
	}
	if n := rowsOnTestAccount(app); n != 4 {
		t.Errorf("there are %d transactions, want 4", n)
	}
}

func TestTheOldImportKnowsWhatTheNewOneBooked(t *testing.T) { // #617
	app, h := withAnAccount(t)
	if _, err := h.Documents.Add(t.Context(), "new", readTheNewWay(t, h, bankFile).Stamp); err != nil {
		t.Fatal(err)
	}
	if n := importTheOldWay(t, app, laterFile); n != 1 {
		t.Errorf("the old import booked %d lines, want 1", n)
	}
	if n := rowsOnTestAccount(app); n != 4 {
		t.Errorf("there are %d transactions, want 4", n)
	}
}

func householdSnapshot(t *testing.T, app *appstate.App) []byte {
	t.Helper()
	raw, err := json.Marshal(struct {
		Accounts     []domain.Account
		Categories   []domain.Category
		Budgets      []domain.Budget
		Transactions []domain.Transaction
		Settings     any
	}{
		Accounts:     app.Accounts(),
		Categories:   app.Categories(),
		Budgets:      app.Budgets(),
		Transactions: app.Transactions(),
		Settings:     app.Settings(),
	})
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func setupLinkedCardTransfer(t *testing.T) (*appstate.App, *Host, domain.Transaction, []byte) {
	t.Helper()
	app, h := newHost(t, Options{})
	ownerID := app.Members()[0].ID
	card := domain.Account{
		ID: "cc-617", Name: "Visa 617", OwnerID: ownerID, Class: domain.ClassLiability, Type: domain.TypeCreditCard,
		LiabilitySign: domain.LiabilityNegativeOwed, Currency: "USD", OpeningBalance: money.New(-100000, "USD"),
	}
	chk := domain.Account{
		ID: "chk-617", Name: "Checking 617", OwnerID: ownerID, Class: domain.ClassAsset, Type: domain.TypeChecking,
		Currency: "USD", OpeningBalance: money.New(500000, "USD"),
	}
	orig := domain.Transaction{
		ID: "chk-pmt-617", AccountID: "chk-617", Date: time.Date(2026, 11, 12, 0, 0, 0, 0, time.UTC),
		Desc: "VISA AUTOPAY", Payee: "Visa Bank", Note: "Monthly payoff", CategoryID: "cat-bills-617",
		Tags: []string{"autopay", "card"}, Cleared: true, Reviewed: true,
		Custom: map[string]any{"ref": "autopay-11"},
		Amount: money.New(-20000, "USD"), Source: domain.TxnSourceImported,
	}
	if _, err := h.Kernel.Do(t.Context(), kernel.Command{Name: "test.setup617", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		if err := kernel.Put(tx, kernel.Accounts, card); err != nil {
			return err
		}
		if err := kernel.Put(tx, kernel.Accounts, chk); err != nil {
			return err
		}
		return kernel.Put(tx, kernel.Transactions, orig)
	}}); err != nil {
		t.Fatal(err)
	}
	before := householdSnapshot(t, app)
	staged, err := app.Stage(domain.DocImage, []extract.Row{
		{ID: "r-xfer", Date: "2026-11-12", Description: "Online Payment - Thank You", Amount: "200.00", TransferAccountID: "chk-617"},
	}, "cc-617")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := app.Commit(staged, "doc-xfer-link-617", ""); err != nil {
		t.Fatal(err)
	}
	return app, h, orig, before
}

func TestTransferLinkTakeBackRestoresHouseholdByteForByte_617(t *testing.T) {
	app, h, orig, before := setupLinkedCardTransfer(t)
	var linked domain.Transaction
	for _, tx := range app.Transactions() {
		if tx.ID == orig.ID {
			linked = tx
		}
	}
	if linked.TransferAccountID != "cc-617" || linked.CategoryID != "" || linked.TransferGroupID == "" {
		t.Fatalf("existing payment was not linked: %+v", linked)
	}
	if _, err := h.Documents.TakeBack(t.Context(), "doc-xfer-link-617", documents.ChangedAsk); err != nil {
		t.Fatalf("TakeBack failed: %v", err)
	}
	after := householdSnapshot(t, app)
	if !bytes.Equal(before, after) {
		t.Fatalf("household did not restore byte for byte:\nbefore: %s\nafter:  %s", before, after)
	}
}

func TestTransferLinkTakeBackKeepsEditedLinkedPayment_617(t *testing.T) {
	app, h, orig, _ := setupLinkedCardTransfer(t)
	// Edit the linked checking payment after import.
	var edited domain.Transaction
	for _, tx := range app.Transactions() {
		if tx.ID == orig.ID {
			edited = tx
		}
	}
	edited.Note = "Edited by person"
	if err := app.PutTransaction(edited); err != nil {
		t.Fatal(err)
	}
	details, err := h.Documents.Details(t.Context(), "doc-xfer-link-617")
	if err != nil {
		t.Fatal(err)
	}
	if details.Changed != 1 {
		t.Fatalf("expected Changed=1 for edited linked payment, got %+v", details)
	}
	if _, err := h.Documents.TakeBack(t.Context(), "doc-xfer-link-617", documents.ChangedAsk); err == nil {
		t.Fatal("TakeBack(ChangedAsk) must refuse when linked payment was edited")
	} else {
		var invalid *kernel.InvalidError
		if !errors.As(err, &invalid) || len(invalid.Problems) == 0 || invalid.Problems[0].Code != documents.ProblemChanged {
			t.Fatalf("expected ProblemChanged, got %v", err)
		}
	}
	receipt, err := h.Documents.TakeBack(t.Context(), "doc-xfer-link-617", documents.ChangedKeep)
	if err != nil {
		t.Fatalf("TakeBack(ChangedKeep) failed: %v", err)
	}
	hasKeptNotice := false
	for _, n := range receipt.Notices {
		if n.Code == "documents.notice.kept" {
			hasKeptNotice = true
		}
	}
	if !hasKeptNotice {
		t.Fatalf("expected documents.notice.kept notice, got %+v", receipt.Notices)
	}
	var ours []domain.Transaction
	for _, tx := range app.Transactions() {
		if tx.AccountID == "cc-617" || tx.AccountID == "chk-617" {
			ours = append(ours, tx)
		}
	}
	if len(ours) != 2 {
		t.Fatalf("both legs must stay when linked payment was edited (no orphan leg), got %d: %+v", len(ours), ours)
	}
	for _, tx := range ours {
		if tx.ID == orig.ID && tx.Note != "Edited by person" {
			t.Fatalf("person's edit on linked payment was overwritten: %+v", tx)
		}
		if tx.ID != orig.ID && tx.SourceDocID != "" {
			t.Fatalf("kept card leg must have SourceDocID cleared: %+v", tx)
		}
	}
}
