// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package duplicates_test

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/duplicates"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
	page "github.com/monstercameron/CashFlux/internal/webui/pages/duplicates"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

// TestOnTheKernel merges two entries of a real household and takes that back with the one Undo.
func TestOnTheKernel(t *testing.T) {
	app := webuitest.New(t)
	march := func(d int) time.Time { return time.Date(2026, time.March, d, 0, 0, 0, 0, time.UTC) }
	usd := func(cents int64) money.Money { return money.New(cents, "USD") }
	kerneltest.Seed(t, app.Fixture, kernel.Accounts, domain.Account{
		ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OpeningBalance: usd(100_00),
		Reconciliations: []domain.Reconciliation{{At: march(14), StatementDate: march(11), StatementBalance: usd(88_00)}},
	})
	kerneltest.Seed(t, app.Fixture, kernel.Documents, domain.Document{ID: "march", Filename: "March.csv"})
	kerneltest.Seed(t, app.Fixture, kernel.Categories, domain.Category{ID: "food", Name: "Food", Kind: domain.KindExpense})
	bought := domain.Transaction{ID: "typed", AccountID: "chk", Payee: "Shop", Date: march(10), Amount: usd(-12_00), Source: domain.TxnSourceManual, CategoryID: "food", Tags: []string{"work"}, Note: "with Ben"}
	booked := bought
	booked.ID, booked.Source, booked.SourceDocID, booked.Note, booked.Cleared, booked.ClearedAt = "filed", domain.TxnSourceImported, "march", "", true, march(11)
	kerneltest.Seed(t, app.Fixture, kernel.Transactions, bought, booked)

	s := app.Open(t, "/duplicates", "/duplicates", page.Page(duplicates.New(app.Kernel)), page.Copy)
	card(s, "Shop, \u2212\u2060$12")
	// $100 less two times $12 is $76, and $88 with one of them.
	for _, text := range []string{
		"Shop was probably entered twice.", "Same account, amount and name, on the same day. One was typed in, the other came from March.csv.",
		"Category", "Food", "Tags", "work", "with Ben",
		"Checking holds $76 now, and $88 after merging.", "What only one of them has is kept as well: a note, ticked as cleared.", "What both have stays: tag work.",
		"It stays part of the match with your Mar 11 statement.",
	} {
		s.WaitFor(text, has(s, text))
	}
	decide(s, "merge")
	s.WaitFor("nothing to be left", has(s, "Nothing looks entered twice"))
	if n := len(kerneltest.All(t, app.Fixture, kernel.Transactions)); n != 1 {
		t.Fatalf("%d entries are left, want 1", n)
	}
	s.Press("button", "Undo")
	card(s, "Shop, \u2212\u2060$12")
	if n := len(kerneltest.All(t, app.Fixture, kernel.Transactions)); n != 2 {
		t.Errorf("%d entries after Undo, want 2", n)
	}
}
