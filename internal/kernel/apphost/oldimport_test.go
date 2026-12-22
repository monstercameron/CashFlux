// SPDX-License-Identifier: MIT

package apphost

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/domain"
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
