// SPDX-License-Identifier: MIT

package apphost

import (
	"errors"
	"slices"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/studio"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/rules"
)

// TestButtonsInTiles checks that a button does for all records what it says, and only for somebody who
// may do it.
func TestButtonsInTiles(t *testing.T) {
	app, h := newHost(t, Options{})
	accounts := app.Accounts()
	account := accounts[slices.IndexFunc(accounts, func(a domain.Account) bool { return a.Type == domain.TypeChecking && !a.Archived })]
	category, today := app.Categories()[0], h.Kernel.Today()
	put(t, h, kernel.Rules, rules.Rule{ID: "tea", Match: "teahouse", SetCategoryID: category.ID})
	put(t, h, kernel.Transactions, domain.Transaction{ID: "cup", AccountID: account.ID, Date: today.AddDate(0, 0, -1), Payee: "Teahouse", Desc: "Teahouse", Amount: money.New(-300, account.Currency)})
	put(t, h, kernel.Recurring, domain.Recurring{ID: "paper", Label: "Paper", Amount: money.New(-900, account.Currency), Cadence: domain.CadenceMonthly, NextDue: today.AddDate(0, 0, -1), AccountID: account.ID, Autopost: true})
	draft := studio.Draft{ID: "us:do", Title: "Do", Kind: studio.Steps, Width: studio.Half, Steps: []studio.Step{
		{ID: "file", Kind: studio.Button, Press: studio.ApplyRules}, {ID: "book", Kind: studio.Button, Press: studio.BookDue}, {ID: "note", Kind: studio.Button, Press: studio.AddTask, Value: "Buy tea"},
		{ID: "all", Kind: studio.Join, From: []string{"file", "book", "note"}},
	}}
	if _, err := h.Studio.AddTile(t.Context(), draft); err != nil {
		t.Fatal(err)
	}
	booked := func() int {
		n := 0
		for _, one := range app.Transactions() {
			if one.Payee == "Paper" || one.Desc == "Paper" {
				n++
			}
		}
		return n
	}
	for range 2 { // The same press again does nothing.
		for _, step := range []string{"file", "book", "note"} {
			if _, err := h.Studio.Press(t.Context(), "us:do", step, "p"); err != nil {
				t.Fatalf("%s: %v", step, err)
			}
		}
	}
	at := slices.IndexFunc(app.Transactions(), func(one domain.Transaction) bool { return one.ID == "cup" })
	if got := app.Transactions()[at].CategoryID; got != category.ID {
		t.Errorf("the transaction is in %q", got)
	}
	if n := booked(); n != 1 {
		t.Errorf("the payment was booked %d times", n)
	}
	todo := 0
	for _, task := range app.Tasks() {
		if task.Title == "Buy tea" {
			todo++
		}
	}
	if todo != 1 {
		t.Errorf("there are %d to-dos", todo)
	}
	app.SetActiveRoleFunc(func() domain.MemberRole { return domain.RoleViewer })
	if _, err := h.Studio.Press(t.Context(), "us:do", "note", "q"); !errors.Is(err, kernel.ErrForbidden) {
		t.Errorf("somebody who may only look: %v", err)
	}
}

func put[T any](t *testing.T, h *Host, c kernel.Collection[T], value T) {
	t.Helper()
	if _, err := h.Kernel.Do(t.Context(), kernel.Command{Name: "test.put", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error { return kernel.Put(tx, c, value) }}); err != nil {
		t.Fatal(err)
	}
}
