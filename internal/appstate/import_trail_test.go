// SPDX-License-Identifier: MIT

package appstate

import (
	"io"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/extract"
	"github.com/monstercameron/CashFlux/internal/importtrail"
	"github.com/monstercameron/CashFlux/internal/ledger"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/staging"
)

// importers are the two kinds of file the app reads, and the two ways it saves them. Each imports a
// coffee of 5.50 and the bus for 2.50, both on December 3.
var importers = map[string]func(*testing.T, *App, string) CSVImportResult{
	"a CSV file": func(t *testing.T, a *App, id string) CSVImportResult {
		batch, err := a.StageCSV([]byte("date,desc,amount\n2026-12-03,SQ *BLUE BOTTLE 123,-5.50\n2026-12-03,Metro,-2.50\n"), "chk")
		return saved(t, batch, err, func(b StagedImport) (CSVImportResult, error) { return a.Commit(b, id, "") })
	},
	"a statement that was corrected in the review": func(t *testing.T, a *App, id string) CSVImportResult {
		coffee := extract.Row{ID: "1", Date: "2026-12-03", Description: "SQ *BLUE BOTTLE 123", Amount: "-5.50"}
		coffee.File = coffee.Line()
		coffee.Description = "Coffee"
		batch, err := a.Stage(domain.DocImage, []extract.Row{coffee, {ID: "2", Date: "2026-12-03", Description: "Metro", Amount: "-2.50"}}, "chk")
		return saved(t, batch, err, func(b StagedImport) (CSVImportResult, error) { return a.CommitImportBatch(b, id, "") })
	},
}

func saved(t *testing.T, batch StagedImport, err error, commit func(StagedImport) (CSVImportResult, error)) CSVImportResult {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
	result, err := commit(batch)
	if err != nil {
		t.Fatal(err)
	}
	return result
}

func spentOn(t *testing.T, a *App) int64 {
	t.Helper()
	var sum int64
	for _, account := range a.Accounts() {
		balance, err := ledger.Balance(account, a.Transactions())
		if err != nil {
			t.Fatal(err)
		}
		sum += balance.Amount - account.OpeningBalance.Amount
	}
	return -sum
}

// The next file with the same line does not book it again, whatever became of the payment. Before,
// a coffee whose payee had been tidied cost 11.00, and one that had been deleted came back (#617).
func TestAnImportedLineIsNotBookedAgain(t *testing.T) {
	coffee := func(t *testing.T, a *App) domain.Transaction {
		for _, row := range a.Transactions() {
			if row.Amount.Amount == -550 {
				return row
			}
		}
		t.Fatal("there is no coffee")
		return domain.Transaction{}
	}
	change := func(edit func(*domain.Transaction)) func(*testing.T, *App) {
		return func(t *testing.T, a *App) {
			row := coffee(t, a)
			edit(&row)
			if err := a.PutTransaction(row); err != nil {
				t.Fatal(err)
			}
		}
	}
	for file, read := range importers {
		for name, tt := range map[string]struct {
			then  func(*testing.T, *App)
			spent int64
			gone  bool
		}{
			"nothing":     {func(*testing.T, *App) {}, 800, false},
			"another day": {change(func(row *domain.Transaction) { row.Date = row.Date.AddDate(0, 0, -1) }), 800, false},
			"tidied":      {change(func(row *domain.Transaction) { row.Payee = "Blue Bottle" }), 800, false},
			"moved":       {change(func(row *domain.Transaction) { row.AccountID = "sav" }), 800, false},
			"corrected":   {change(func(row *domain.Transaction) { row.Amount = money.New(-600, "USD") }), 850, false},
			"merged into one that was typed": {func(t *testing.T, a *App) {
				was := coffee(t, a)
				typed := was
				typed.ID, typed.Payee, typed.Desc, typed.Source = "typed", "Blue Bottle", "Coffee with Kim", domain.TxnSourceManual
				if err := a.PutTransaction(typed); err != nil {
					t.Fatal(err)
				}
				if err := a.DeleteTransaction(was.ID); err != nil {
					t.Fatal(err)
				}
				text, err := importtrail.Gone{Into: "typed"}.Text()
				if err != nil {
					t.Fatal(err)
				}
				if err := a.SetKV(importtrail.Name(was.ID), text); err != nil {
					t.Fatal(err)
				}
			}, 800, false},
			"deleted": {func(t *testing.T, a *App) {
				if err := a.DeleteTransaction(coffee(t, a).ID); err != nil {
					t.Fatal(err)
				}
			}, 250, true},
		} {
			t.Run(file+"/"+name, func(t *testing.T) {
				a := newApp(t, false)
				seedAgreementAccount(t, a)
				if err := a.PutAccount(domain.Account{ID: "sav", Name: "Savings", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
					Class: domain.ClassAsset, Type: domain.TypeSavings, Currency: "USD", OpeningBalance: money.New(0, "USD")}); err != nil {
					t.Fatal(err)
				}
				if first := read(t, a, "one"); first.Imported != 2 {
					t.Fatalf("%+v", first)
				}
				tt.then(t, a)
				for _, id := range []string{"two", "three"} {
					again := read(t, a, id)
					if again.Imported != 0 || again.Duplicates != 2 || spentOn(t, a) != tt.spent {
						t.Fatalf("%s: %d lines were booked, %d cents spent, want 0 and %d", id, again.Imported, spentOn(t, a), tt.spent)
					}
					if deleted := again.Outcomes[0].Reason == "imported before and deleted since"; deleted != tt.gone {
						t.Errorf("the line is left out because it was %q", again.Outcomes[0].Reason)
					}
				}
			})
		}
	}
}

// Restoring the data from before an import takes its trail along, and so does deleting everything it
// brought. The trail is in a backup.
func TestAnImportThatWasTakenBackCanBeRepeated(t *testing.T) {
	read := importers["a CSV file"]
	a := newApp(t, false)
	seedAgreementAccount(t, a)
	before, err := a.ExportJSON()
	if err != nil {
		t.Fatal(err)
	}
	read(t, a, "one")
	after, err := a.ExportJSON()
	if err != nil {
		t.Fatal(err)
	}
	if err := a.ImportJSON(before); err != nil {
		t.Fatal(err)
	}
	if again := read(t, a, "two"); again.Imported != 2 {
		t.Errorf("after restoring: %+v", again)
	}
	for _, row := range a.Transactions() {
		if err := a.DeleteTransaction(row.ID); err != nil {
			t.Fatal(err)
		}
	}
	if again := read(t, a, "three"); again.Imported != 2 {
		t.Errorf("after deleting all of it: %+v", again)
	}

	other, err := New(io.Discard, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := other.ImportJSON(after); err != nil {
		t.Fatal(err)
	}
	row := other.Transactions()[0]
	row.Payee = "Tidied"
	if err := other.PutTransaction(row); err != nil {
		t.Fatal(err)
	}
	if again := read(t, other, "two"); again.Imported != 0 {
		t.Errorf("from a backup: %+v", again)
	}
}

// A trail that arrives while a review is open changes what is new, so the review is made again.
func TestAReviewKnowsTheTrails(t *testing.T) {
	a := newApp(t, false)
	seedAgreementAccount(t, a)
	batch, err := a.StageCSV([]byte("date,desc,amount\n2026-12-03,Metro,-2.50\n"), "chk")
	if err != nil {
		t.Fatal(err)
	}
	if err := a.SetKV(staging.TrailPrefix+"elsewhere", `[]`); err != nil {
		t.Fatal(err)
	}
	for _, commit := range []func(StagedImport, string, string) (CSVImportResult, error){a.Commit, a.CommitImportBatch} {
		if _, err := commit(batch, "one", ""); err != ErrStaleImport {
			t.Errorf("got %v", err)
		}
	}
	if err := a.SetKV(staging.TrailPrefix+"elsewhere", "{"); err != nil {
		t.Fatal(err)
	}
	if got := importers["a CSV file"](t, a, "one"); got.Imported != 2 {
		t.Errorf("a trail that cannot be read stopped an import: %+v", got)
	}
}
