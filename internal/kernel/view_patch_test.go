// SPDX-License-Identifier: MIT

package kernel_test

import (
	"context"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"reflect"
	"sync/atomic"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
)

type patchStorage struct {
	*kerneltest.Store
	lists   atomic.Int64
	changes atomic.Int64
	expired atomic.Bool
	log     []kernel.Change
	cursor  uint64
}

func (s *patchStorage) List(ctx context.Context, at kernel.Version, table string) ([]kernel.Record, error) {
	if table == kernel.Transactions.Table() { // a command reads the history once as well
		s.lists.Add(1)
	}
	return s.Store.List(ctx, at, table)
}

func (s *patchStorage) Commit(ctx context.Context, base kernel.Version, changes []kernel.Change) (kernel.Version, error) {
	next, err := s.Store.Commit(ctx, base, changes)
	if err == nil {
		s.log = append(s.log, changes...)
		s.cursor = uint64(next)
	}
	return next, err
}

func (s *patchStorage) Changes(_ context.Context, from, at kernel.Version, limit int) ([]kernel.Change, bool, error) {
	s.changes.Add(1)
	if s.expired.Load() || int(at-from) > limit {
		return nil, false, nil
	}
	// Return all changes recorded via Store writes is handled in the test by externalWrite.
	var out []kernel.Change
	for _, ch := range s.log {
		out = append(out, ch)
	}
	if len(out) > limit {
		return nil, false, nil
	}
	return out, true, nil
}

// TestIncrementalTablePatchMatchesFullLoad compares a kernel whose cache patches only changed
// records against a fresh uncached kernel across random sequences of inserts, edits and deletes.
func TestIncrementalTablePatchMatchesFullLoad(t *testing.T) {
	rng := rand.New(rand.NewPCG(746, 2026))
	f := kerneltest.New(t, func(c *kernel.Config) { c.VerifyReads = false })
	ps := &patchStorage{Store: f.Store}
	k, err := kernel.New(kernel.Config{Storage: ps, Clock: f.Clock, Identity: f.Identity})
	if err != nil {
		t.Fatal(err)
	}
	fresh, err := kernel.New(kernel.Config{Storage: f.Store, Clock: f.Clock, Identity: f.Identity})
	if err != nil {
		t.Fatal(err)
	}

	kerneltest.Seed(t, f, kernel.Accounts, domain.Account{ID: "a1", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD"})
	var seed []domain.Transaction
	for i := range 25 {
		seed = append(seed, domain.Transaction{
			ID:        fmt.Sprintf("t-%03d", i),
			AccountID: "a1",
			Desc:      fmt.Sprintf("initial %d", i),
			Amount:    money.New(int64(i+1)*-100, "USD"),
		})
	}
	kerneltest.Seed(t, f, kernel.Transactions, seed...)
	ps.lists.Store(0)

	// Warm both caches.
	queryAll := func(tgt *kernel.Kernel) []domain.Transaction {
		t.Helper()
		rows, err := kernel.Query(t.Context(), tgt, func(r kernel.Reader) ([]domain.Transaction, error) {
			return kernel.List(r, kernel.Transactions)
		})
		if err != nil {
			t.Fatal(err)
		}
		return rows
	}
	if !reflect.DeepEqual(queryAll(k), queryAll(fresh)) {
		t.Fatal("initial lists differ")
	}
	if got := ps.lists.Load(); got != 1 {
		t.Fatalf("warm load called List %d times, want 1", got)
	}

	for step := range 80 {
		id := fmt.Sprintf("t-%03d", rng.IntN(40))
		op := rng.IntN(3)
		_, err := k.Do(t.Context(), kernel.Command{
			Name:  "test.mut",
			Needs: kernel.EditRecords,
			Plan: func(tx *kernel.Tx) error {
				switch op {
				case 0, 1:
					return kernel.Put(tx, kernel.Transactions, domain.Transaction{
						ID:        id,
						AccountID: "a1",
						Desc:      fmt.Sprintf("step %d", step),
						Amount:    money.New(int64(step+1)*-50, "USD"),
					})
				default:
					_, err := kernel.Delete(tx, kernel.Transactions, id)
					return err
				}
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		// Compare patched cache against a brand-new kernel with an empty cache.
		uncached, err := kernel.New(kernel.Config{Storage: f.Store, Clock: f.Clock, Identity: f.Identity})
		if err != nil {
			t.Fatal(err)
		}
		got := queryAll(k)
		want := queryAll(uncached)
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("step %d: patched list diverged from full load (got %d rows, want %d rows)", step, len(got), len(want))
		}
	}
	if got := ps.lists.Load(); got != 1 {
		t.Fatalf("80 mutations reloaded the full transactions table %d times, want 1", got)
	}

	// Ensure expired change history falls back to full List cleanly.
	raw, _ := json.Marshal(domain.Transaction{ID: "t-099", AccountID: "a1", Desc: "ext", Amount: money.New(-500, "USD")})
	ps.expired.Store(true)
	f.Store.Write(t, kernel.Transactions.Table(), "t-099", json.RawMessage(raw))
	uncached, err := kernel.New(kernel.Config{Storage: f.Store, Clock: f.Clock, Identity: f.Identity})
	if err != nil {
		t.Fatal(err)
	}
	if got, want := queryAll(k), queryAll(uncached); !reflect.DeepEqual(got, want) {
		t.Fatalf("after expired capture fallback: lists differ (got %d, want %d)", len(got), len(want))
	}
	if got := ps.lists.Load(); got != 2 {
		t.Fatalf("expired capture should fall back to List once: got %d, want 2", got)
	}
}
