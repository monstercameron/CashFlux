// SPDX-License-Identifier: MIT

package accounts_test

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/money"
)

// An account that goes back to what it was gets its currency, kind and amounts from then, and the balance history that
// belongs to them. What only describes it stays as somebody has changed it since.
func TestKeepFormGivesBackAmountsAndLeavesDescriptions(t *testing.T) {
	f, _ := busy(t)
	was := kernelAccount(t, f.Kernel, "held")
	now := was
	now.Name, now.Notes, now.OwnerID, now.Archived = "Holidays", "for Spain", "ben", true
	now.Currency, now.OpeningBalance, now.Type, now.Class = "EUR", money.New(9, "EUR"), domain.TypeLoan, domain.ClassLiability
	day := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)
	then := []domain.BalanceSnapshot{{ID: "p1", AccountID: "held", BalanceMinor: 5, Currency: was.Currency, AsOf: day}, {ID: "other", AccountID: "savings", BalanceMinor: 7, Currency: "USD", AsOf: day}}
	_, err := f.Kernel.Do(t.Context(), kernel.Command{Name: "test.turn", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		if err := kernel.Put(tx, kernel.Accounts, now); err != nil {
			return err
		}
		for _, id := range []string{"p1", "p2"} {
			if err := kernel.Put(tx, kernel.BalanceSnapshots, domain.BalanceSnapshot{ID: id, AccountID: "held", BalanceMinor: 9, Currency: "EUR", AsOf: day}); err != nil {
				return err
			}
		}
		return accounts.KeepForm(tx, was, then)
	}})
	if err != nil {
		t.Fatal(err)
	}
	got := kernelAccount(t, f.Kernel, "held")
	if got.Currency != was.Currency || got.OpeningBalance != was.OpeningBalance || got.Type != was.Type || got.Class != was.Class {
		t.Errorf("the account is %s %s %v", got.Type, got.Currency, got.OpeningBalance)
	}
	if got.Name != "Holidays" || got.Notes != "for Spain" || got.OwnerID != "ben" || !got.Archived {
		t.Errorf("the description went back too: %q %q %q %v", got.Name, got.Notes, got.OwnerID, got.Archived)
	}
	points, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) ([]domain.BalanceSnapshot, error) {
		return kernel.List(r, kernel.BalanceSnapshots)
	})
	if err != nil {
		t.Fatal(err)
	}
	held := 0
	for _, p := range points {
		if p.AccountID == "held" {
			held++
			if p.ID != "p1" || p.BalanceMinor != 5 || p.Currency != was.Currency {
				t.Errorf("the balance history has %+v", p)
			}
		}
		if p.ID == "other" {
			t.Error("a point of another account was written")
		}
	}
	if held != 1 {
		t.Errorf("the balance history has %d points", held)
	}
}

func kernelAccount(t *testing.T, k *kernel.Kernel, id string) domain.Account {
	t.Helper()
	a, err := kernel.Query(t.Context(), k, func(r kernel.Reader) (domain.Account, error) { return kernel.Require(r, kernel.Accounts, id) })
	if err != nil {
		t.Fatal(err)
	}
	return a
}
