// SPDX-License-Identifier: MIT

package accounts_test

import (
	"reflect"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

// matched returns a checking account that was matched with a statement of the third and one of the
// fourth of the month, and one entry that was ticked for a later statement.
func matched(t *testing.T) (*kerneltest.Fixture, accounts.API) {
	t.Helper()
	f, api := household(t, func(cfg *kernel.Config) { cfg.Reactions = accounts.Reactions() })
	kerneltest.Seed(t, f, kernel.Transactions,
		domain.Transaction{ID: "check", AccountID: "checking", Date: day(2), Amount: usd(-7_00), Desc: "Check"},
		domain.Transaction{ID: "open", AccountID: "checking", Date: day(3), Amount: usd(-1_00), Desc: "Not on a statement"})
	for _, step := range []struct {
		id string
		s  accounts.Statement
	}{{"coffee", statement(96_00, 3)}, {"out", statement(86_00, 4)}} {
		if _, err := api.SetCleared(t.Context(), "checking", true, step.id); err != nil {
			t.Fatal(err)
		}
		if _, err := api.FinishReconciliation(t.Context(), "checking", accounts.Finish{Statement: step.s}); err != nil {
			t.Fatal(err)
		}
		f.Clock.Set(f.Clock.Now().Add(time.Hour))
	}
	return f, api
}

func TestChangingAMatchedEntryOpensItsStatementsAgain(t *testing.T) {
	change := func(id string, edit func(*domain.Transaction)) func(*kernel.Tx) error {
		return func(tx *kernel.Tx) error {
			row, err := kernel.Require(tx, kernel.Transactions, id)
			if err != nil {
				return err
			}
			edit(&row)
			return kernel.Put(tx, kernel.Transactions, row)
		}
	}
	remove := func(id string) func(*kernel.Tx) error {
		return func(tx *kernel.Tx) error { _, err := kernel.Delete(tx, kernel.Transactions, id); return err }
	}
	for _, tt := range []struct {
		name string
		plan func(*kernel.Tx) error
		left int // matches that still hold
		day  int // the statement to match again
	}{
		{"another amount", change("coffee", func(r *domain.Transaction) { r.Amount = usd(-5_00) }), 0, 4},
		{"deleting", remove("coffee"), 0, 4},
		{"deleting an entry of the later statement", remove("out"), 1, 4},
		{"a later day", change("coffee", func(r *domain.Transaction) { r.Date = day(4) }), 1, 3},
		{"another account", change("coffee", func(r *domain.Transaction) { r.AccountID = "spare" }), 0, 4},
		{"no longer ticked", change("coffee", func(r *domain.Transaction) { r.Cleared = false }), 0, 4},
		{"another category", change("coffee", func(r *domain.Transaction) { r.CategoryID = "food" }), 2, 0},
		{"a check that is cashed later", change("check", func(r *domain.Transaction) { *r = r.MarkCleared(true, kerneltest.Now.AddDate(0, 0, 9)) }), 2, 0},
		{"an entry on no statement", remove("open"), 2, 0},
	} {
		t.Run(tt.name, func(t *testing.T) {
			f, api := matched(t)
			before := f.Store.Dump()
			receipt, err := f.Kernel.Do(t.Context(), kernel.Command{Name: "test.change", Needs: kernel.EditRecords, Plan: tt.plan})
			if err != nil {
				t.Fatal(err)
			}
			account := record(t, f, kernel.Accounts, "checking")
			if len(account.Reconciliations) != tt.left {
				t.Fatalf("%d matches are left, want %d", len(account.Reconciliations), tt.left)
			}
			if tt.day == 0 {
				if len(receipt.Notices) != 0 {
					t.Fatalf("notices = %+v", receipt.Notices)
				}
				return
			}
			if want := []kernel.Notice{{Code: accounts.NoticeReopened, Args: []any{"Checking", day(tt.day)}}}; !reflect.DeepEqual(receipt.Notices, want) {
				t.Fatalf("notices = %+v, want %+v", receipt.Notices, want)
			}
			again, err := api.Reconciliation(t.Context(), "checking", nil)
			if err != nil {
				t.Fatal(err)
			}
			if !again.Resumed || !again.Statement.Day.Equal(day(tt.day)) || again.Matches {
				t.Fatalf("the statement to match again: %+v", again)
			}
			if _, err := f.Kernel.Undo(t.Context(), receipt); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(f.Store.Dump(), before) {
				t.Fatal("undo did not bring the matches back")
			}
		})
	}
}

func TestAStatementInHandStaysWhenAnOlderOneOpens(t *testing.T) {
	f, api := matched(t)
	if _, err := api.KeepStatement(t.Context(), "checking", statement(80_00, 6)); err != nil {
		t.Fatal(err)
	}
	if _, err := api.SetCleared(t.Context(), "checking", false, "coffee"); err != nil {
		t.Fatal(err)
	}
	if left := record(t, f, kernel.Accounts, "checking").Reconciliations; len(left) != 0 {
		t.Fatalf("%d matches are left", len(left))
	}
	got, err := api.Reconciliation(t.Context(), "checking", nil)
	if err != nil || !got.Statement.Day.Equal(day(6)) {
		t.Fatalf("the statement in hand is %+v, %v", got.Statement, err)
	}
}
