// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package transactions_test

import (
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

func waitDialogForm(s *webuitest.Screen) {
	s.WaitFor("the form", func() bool { return len(s.QueryAll("[role=dialog] input")) > 1 })
	s.Rest()
}

func dialogText(s *webuitest.Screen) string {
	var out strings.Builder
	for _, e := range s.QueryAll("[role=dialog]") {
		out.WriteString(e.Text())
	}
	return out.String()
}

func archivedChecking(id, name, currency string) domain.Account {
	return domain.Account{ID: id, Name: name, Type: domain.TypeChecking, Class: domain.ClassAsset, Currency: currency, OpeningBalance: money.New(100_00, currency), Archived: true}
}

func TestEditAmountInArchivedAccount(t *testing.T) {
	app := household(t)
	kerneltest.Seed(t, app.Fixture, kernel.Accounts, archivedChecking("gone", "Closed Checking", "USD"))
	kerneltest.Seed(t, app.Fixture, kernel.Transactions, domain.Transaction{ID: "arch", AccountID: "gone", Date: march(9), Payee: "Old Shop", Desc: "Old Shop", Amount: usd(-5_00), CategoryID: "food", Reviewed: true})
	s := real(t, app, "/transactions?edit=arch")
	waitDialogForm(s)
	if text := dialogText(s); !strings.Contains(text, "Closed Checking") || !strings.Contains(text, "Only accounts in USD.") {
		t.Fatalf("archived account or currency help missing: %s", text)
	}
	s.Fill("Amount", "7.00")
	press(t, s, "Save changes")
	s.Rest()
	if got := stored(t, app, "arch").Amount; got != usd(-7_00) {
		t.Errorf("stored %v; the form says %s", got, dialogText(s))
	}
}

func TestEditTransferAmountFromArchivedAccount(t *testing.T) {
	app := household(t)
	kerneltest.Seed(t, app.Fixture, kernel.Accounts, archivedChecking("gone", "Closed Checking", "USD"))
	kerneltest.Seed(t, app.Fixture, kernel.Transactions,
		domain.Transaction{ID: "out", AccountID: "gone", TransferAccountID: "savings", Date: march(9), Payee: "Move", Desc: "Move", Amount: usd(-5_00), Reviewed: true},
		domain.Transaction{ID: "in", AccountID: "savings", TransferAccountID: "gone", Date: march(9), Payee: "Move", Desc: "Move", Amount: usd(5_00), Reviewed: true})
	s := real(t, app, "/transactions?edit=out")
	waitDialogForm(s)
	s.Fill("Amount", "7.00")
	press(t, s, "Save changes")
	s.Rest()
	if got := stored(t, app, "out").Amount; got != usd(-7_00) {
		t.Errorf("stored %v; the form says %s", got, dialogText(s))
	}
}

func TestEditNoteInArchivedAccount(t *testing.T) {
	app := household(t)
	kerneltest.Seed(t, app.Fixture, kernel.Accounts, archivedChecking("gone", "Closed Checking", "USD"))
	kerneltest.Seed(t, app.Fixture, kernel.Transactions, domain.Transaction{ID: "arch", AccountID: "gone", Date: march(9), Payee: "Old Shop", Desc: "Old Shop", Amount: usd(-5_00), CategoryID: "food", Reviewed: true})
	s := real(t, app, "/transactions?edit=arch")
	waitDialogForm(s)
	for _, e := range s.QueryAll("[role=dialog] button, [role=dialog] summary") {
		if strings.Contains(e.Text(), "More choices") {
			s.User.Click(e)
			break
		}
	}
	s.Fill("Note", "warranty")
	press(t, s, "Save changes")
	s.Rest()
	if got := stored(t, app, "arch").Note; got != "warranty" {
		t.Errorf("note %q; the form says %s", got, dialogText(s))
	}
}
