// SPDX-License-Identifier: MIT

package kernel_test

import (
	"context"
	"encoding/json"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

type countingStorage struct {
	kernel.Storage
	table string
	gets  atomic.Int64
}

func (s *countingStorage) Get(ctx context.Context, at kernel.Version, table, id string) (json.RawMessage, error) {
	if table == s.table {
		s.gets.Add(1)
	}
	return s.Storage.Get(ctx, at, table, id)
}

func TestLoadedTableSkipsStorageGetForMissingIDs(t *testing.T) {
	f := kerneltest.New(t)
	counted := &countingStorage{Storage: f.Store, table: "categories"}
	k, err := kernel.New(kernel.Config{Storage: counted, Clock: f.Clock, Identity: f.Identity})
	if err != nil {
		t.Fatal(err)
	}

	// Empty table: loading it once avoids storage.Get for every missing id.
	if _, err := k.Do(t.Context(), kernel.Command{Name: "test.fill", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		if _, err := kernel.List(tx, kernel.Categories); err != nil {
			return err
		}
		if err := kernel.Put(tx, kernel.Categories, category("food", "Food")); err != nil {
			return err
		}
		return kernel.Put(tx, kernel.Categories, category("rent", "Rent"))
	}}); err != nil {
		t.Fatal(err)
	}
	if got := counted.gets.Load(); got != 0 {
		t.Fatalf("empty table called storage.Get %d times, want 0", got)
	}

	// Non-empty table: missing ids skip storage.Get, existing ids still read from storage.
	if _, err := kernel.Query(t.Context(), k, func(r kernel.Reader) (int, error) {
		if _, err := kernel.List(r, kernel.Categories); err != nil {
			return 0, err
		}
		if _, ok, err := kernel.Get(r, kernel.Categories, "missing"); err != nil || ok {
			t.Errorf("missing = %v, %v, want false, nil", ok, err)
		}
		if got := counted.gets.Load(); got != 0 {
			t.Errorf("missing id in loaded table called storage.Get %d times, want 0", got)
		}
		gotCat, ok, err := kernel.Get(r, kernel.Categories, "food")
		if err != nil || !ok || gotCat.Name != "Food" {
			t.Errorf("food = %+v, %v, %v", gotCat, ok, err)
		}
		return 0, nil
	}); err != nil {
		t.Fatal(err)
	}
	if got := counted.gets.Load(); got != 1 {
		t.Fatalf("existing id called storage.Get %d times, want 1", got)
	}

	// A new query at the same version uses the cached table and skips storage.Get for missing ids.
	var wg sync.WaitGroup
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := kernel.Query(t.Context(), k, func(r kernel.Reader) (int, error) {
				if _, ok, err := kernel.Get(r, kernel.Categories, "still-missing"); err != nil || ok {
					t.Errorf("cached missing = %v, %v, want false, nil", ok, err)
				}
				return 0, nil
			})
			if err != nil {
				t.Errorf("concurrent query: %v", err)
			}
		}()
	}
	wg.Wait()
	if got := counted.gets.Load(); got != 1 {
		t.Fatalf("cached missing ids called storage.Get: total %d, want 1", got)
	}

	// Writing a new record invalidates the table cache so the next query finds it.
	if _, err := k.Do(t.Context(), put("test.add", category("still-missing", "Now Here"))); err != nil {
		t.Fatal(err)
	}
	found, err := kernel.Query(t.Context(), k, func(r kernel.Reader) (bool, error) {
		gotCat, ok, err := kernel.Get(r, kernel.Categories, "still-missing")
		return ok && gotCat.Name == "Now Here", err
	})
	if err != nil || !found {
		t.Fatalf("after write: found = %v, err = %v", found, err)
	}
}
