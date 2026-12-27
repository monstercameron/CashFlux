// SPDX-License-Identifier: MIT

package kernel_test

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestEachProtectsCacheAndSeesStagedChanges(t *testing.T) {
	f := kerneltest.New(t)
	acct := domain.Account{ID: "chk", Name: "Checking", Type: domain.TypeChecking, Class: domain.ClassAsset, Currency: "USD"}
	tx1 := domain.Transaction{
		ID: "t1", AccountID: "chk", Date: time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC),
		Payee: "Coffee", Desc: "Latte", Amount: money.New(-500, "USD"), Tags: []string{"daily"},
	}
	tx2 := domain.Transaction{
		ID: "t2", AccountID: "chk", Date: time.Date(2026, 6, 2, 0, 0, 0, 0, time.UTC),
		Payee: "Market", Desc: "Groceries", Amount: money.New(-4200, "USD"),
	}
	kerneltest.Seed(t, f, kernel.Accounts, acct)
	kerneltest.Seed(t, f, kernel.Transactions, tx1, tx2)

	// 1. Overwriting scalar fields or reassigning slice headers on the value passed to Each
	// cannot mutate the cached record because Each passes each element by value.
	var ids []string
	_, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (struct{}, error) {
		return struct{}{}, kernel.Each(r, kernel.Transactions, func(tx domain.Transaction) error {
			ids = append(ids, tx.ID)
			tx.Payee = "MUTATED"
			tx.Tags = []string{"replaced"}
			return nil
		})
	})
	if err != nil {
		t.Fatalf("Each scalar mutation test: %v", err)
	}
	if got := strings.Join(ids, ","); got != "t1,t2" {
		t.Fatalf("ids = %q, want t1,t2", got)
	}
	after, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) ([]domain.Transaction, error) {
		return kernel.List(r, kernel.Transactions)
	})
	if err != nil {
		t.Fatal(err)
	}
	if after[0].Payee != "Coffee" || len(after[0].Tags) != 1 || after[0].Tags[0] != "daily" {
		t.Fatalf("cache mutated by Each callback: %+v", after[0])
	}

	// 2. With VerifyReads enabled (as in kerneltest), mutating a shared slice element
	// inside Each is detected and fails with ErrInternal, matching kernel.List.
	_, err = kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (struct{}, error) {
		return struct{}{}, kernel.Each(r, kernel.Transactions, func(tx domain.Transaction) error {
			if tx.ID == "t1" {
				tx.Tags[0] = "corrupted"
			}
			return nil
		})
	})
	if !errors.Is(err, kernel.ErrInternal) {
		t.Fatalf("VerifyReads did not catch reference mutation in Each: got %v, want ErrInternal", err)
	}
	// Restore clean record for the staged test below.
	kerneltest.Seed(t, f, kernel.Transactions, tx1, tx2)

	// 3. Inside kernel.Do, Each observes staged creates/updates/deletes in id order.
	var seen []string
	_, err = f.Kernel.Do(t.Context(), kernel.Command{
		Name:  "test.each-staged",
		Needs: kernel.EditRecords,
		Plan: func(tx *kernel.Tx) error {
			if _, err := kernel.Delete(tx, kernel.Transactions, "t2"); err != nil {
				return err
			}
			tx3 := tx1
			tx3.ID = "t3"
			if err := kernel.Create(tx, kernel.Transactions, tx3); err != nil {
				return err
			}
			return kernel.Each(tx, kernel.Transactions, func(v domain.Transaction) error {
				seen = append(seen, v.ID)
				return nil
			})
		},
	})
	if err != nil {
		t.Fatalf("Each inside Do: %v", err)
	}
	if got := strings.Join(seen, ","); got != "t1,t3" {
		t.Fatalf("staged ids = %q, want t1,t3", got)
	}
}

// TestStagedRecordsAreMerged compares what a command reads after random changes with the plain way to work
// it out, and counts what one saved payment costs while a household has thousands of them.
func TestStagedRecordsAreMerged(t *testing.T) {
	payment := func(id string, amount int64) domain.Transaction {
		return domain.Transaction{ID: id, AccountID: "chk", Date: time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC), Payee: "Shop", Amount: money.New(amount, "USD")}
	}
	random := rand.New(rand.NewPCG(7, 11))
	for round := range 60 {
		f := kerneltest.New(t)
		kerneltest.Seed(t, f, kernel.Accounts, domain.Account{ID: "chk", Name: "Checking", Type: domain.TypeChecking, Class: domain.ClassAsset, Currency: "USD"})
		want := map[string]int64{}
		var first []domain.Transaction
		for range random.IntN(12) {
			id := fmt.Sprint("t", random.IntN(20))
			if _, there := want[id]; !there {
				want[id] = -100
				first = append(first, payment(id, -100))
			}
		}
		kerneltest.Seed(t, f, kernel.Transactions, first...)
		_, err := f.Kernel.Do(t.Context(), kernel.Command{Name: "test.merge", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
			for step := range random.IntN(15) {
				id := fmt.Sprint("t", random.IntN(24))
				_, there := want[id]
				if there && random.IntN(2) == 0 {
					if _, err := kernel.Delete(tx, kernel.Transactions, id); err != nil {
						return err
					}
					delete(want, id)
					continue
				}
				if err := kernel.Put(tx, kernel.Transactions, payment(id, int64(-1000-step))); err != nil {
					return err
				}
				want[id] = int64(-1000 - step)
			}
			list, err := kernel.List(tx, kernel.Transactions)
			if err != nil {
				return err
			}
			var visited []domain.Transaction
			if err := kernel.Each(tx, kernel.Transactions, func(v domain.Transaction) error { visited = append(visited, v); return nil }); err != nil {
				return err
			}
			var seen []domain.Transaction
			if err := kernel.EachRef(tx, kernel.Transactions, func(v *domain.Transaction) error { seen = append(seen, *v); return nil }); err != nil {
				return err
			}
			for name, got := range map[string][]domain.Transaction{"List": list, "Each": visited, "EachRef": seen} {
				if len(got) != len(want) || !slices.IsSortedFunc(got, func(a, b domain.Transaction) int { return strings.Compare(a.ID, b.ID) }) {
					t.Fatalf("round %d: %s has %d records or another order, want %d", round, name, len(got), len(want))
				}
				for _, v := range got {
					if amount, there := want[v.ID]; !there || v.Amount.Amount != amount {
						t.Fatalf("round %d: %s has %s with %d, want %d (there: %t)", round, name, v.ID, v.Amount.Amount, amount, there)
					}
				}
			}
			return nil
		}})
		if err != nil {
			t.Fatal(err)
		}
	}

	f := kerneltest.New(t, func(c *kernel.Config) { c.VerifyReads = false })
	kerneltest.Seed(t, f, kernel.Accounts, domain.Account{ID: "chk", Name: "Checking", Type: domain.TypeChecking, Class: domain.ClassAsset, Currency: "USD"})
	many := make([]domain.Transaction, 3000)
	for i := range many {
		many[i] = payment(fmt.Sprintf("t%05d", i), -100)
	}
	kerneltest.Seed(t, f, kernel.Transactions, many...)
	var spent uint64
	_, err := f.Kernel.Do(t.Context(), kernel.Command{Name: "test.merge", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		if err := kernel.Put(tx, kernel.Transactions, payment("t01500x", -5)); err != nil {
			return err
		}
		visited := 0
		visit := func(domain.Transaction) error { visited++; return nil }
		if err := kernel.Each(tx, kernel.Transactions, visit); err != nil { // decodes the table
			return err
		}
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		if err := kernel.Each(tx, kernel.Transactions, visit); err != nil {
			return err
		}
		runtime.ReadMemStats(&after)
		if spent = after.TotalAlloc - before.TotalAlloc; visited != 2*3001 {
			t.Errorf("visited %d records, want %d", visited, 2*3001)
		}
		return nil
	}})
	if err != nil {
		t.Fatal(err)
	}
	if spent > 64<<10 {
		t.Errorf("one staged payment made a walk over 3,000 take %d KB, want under 64", spent>>10)
	}
}

// TestAWalkStopsAtTheFirstError stops a walk over staged and stored records wherever the visitor fails,
// and a question whose turn fails.
func TestAWalkStopsAtTheFirstError(t *testing.T) {
	wrong := errors.New("enough")
	turns := 0
	f := kerneltest.New(t, func(c *kernel.Config) {
		c.GiveTurn = func(context.Context) error {
			if turns++; turns > 1 {
				return wrong
			}
			return nil
		}
	})
	kerneltest.Seed(t, f, kernel.Accounts, domain.Account{ID: "chk", Name: "Checking", Type: domain.TypeChecking, Class: domain.ClassAsset, Currency: "USD"})
	payment := func(id string) domain.Transaction {
		return domain.Transaction{ID: id, AccountID: "chk", Date: time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC), Payee: "Shop", Amount: money.New(-100, "USD")}
	}
	kerneltest.Seed(t, f, kernel.Transactions, payment("b"), payment("d"))
	_, err := f.Kernel.Do(t.Context(), kernel.Command{Name: "test.stop", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		for _, id := range []string{"a", "c", "d", "e"} {
			if err := kernel.Put(tx, kernel.Transactions, payment(id)); err != nil {
				return err
			}
		}
		for at, last := range []string{"a", "b", "c", "d", "e"} {
			seen := ""
			err := kernel.Each(tx, kernel.Transactions, func(v domain.Transaction) error {
				if seen += v.ID; v.ID == last {
					return wrong
				}
				return nil
			})
			if !errors.Is(err, wrong) || seen != "abcde"[:at+1] {
				t.Errorf("a walk that ends at %s saw %q: %v", last, seen, err)
			}
		}
		return kernel.Turn(tx) // in a command nobody else gets a turn
	}})
	if err != nil || turns != 0 {
		t.Fatalf("the command: %v, and it gave %d turns", err, turns)
	}
	_, err = kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (int, error) {
		if err := kernel.Turn(r); err != nil {
			t.Errorf("the first turn: %v", err)
		}
		return 0, kernel.Turn(r)
	})
	if !errors.Is(err, wrong) || turns != 2 {
		t.Errorf("a question went on after a turn that failed: %v after %d turns", err, turns)
	}
}
