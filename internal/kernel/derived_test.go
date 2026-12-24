// SPDX-License-Identifier: MIT

package kernel_test

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

func TestCachedReusesAcrossUnrelatedWrite(t *testing.T) {
	f := kerneltest.New(t)
	ctx := t.Context()
	deps := []string{kernel.Transactions.Table(), kernel.Recurring.Table(), kernel.SettingsTable, kernel.SettingValues.Table()}

	builds := 0
	read := func(key string) int {
		t.Helper()
		got, err := kernel.Query(ctx, f.Kernel, func(r kernel.Reader) (int, error) {
			return kernel.Cached(r, "test.derived", key, deps, func() (int, error) {
				builds++
				return builds, nil
			})
		})
		if err != nil {
			t.Fatal(err)
		}
		return got
	}

	if got := read("2026-04-01"); got != 1 || builds != 1 {
		t.Fatalf("first read: got=%d builds=%d, want 1, 1", got, builds)
	}
	// Repeat at same version hits cache.
	if got := read("2026-04-01"); got != 1 || builds != 1 {
		t.Fatalf("same version: got=%d builds=%d, want 1, 1", got, builds)
	}
	// Writing an unrelated table (Tasks) through Kernel.Do preserves the cached entry.
	if _, err := f.Kernel.Do(ctx, kernel.Command{Name: "test.unrelated", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		return kernel.Put(tx, kernel.Tasks, domain.Task{ID: "t1", Title: "unrelated"})
	}}); err != nil {
		t.Fatal(err)
	}
	if got := read("2026-04-01"); got != 1 || builds != 1 {
		t.Fatalf("unrelated write: got=%d builds=%d, want 1, 1", got, builds)
	}
	// Writing a dependency table through Kernel.Do invalidates it.
	if _, err := f.Kernel.Do(ctx, kernel.Command{Name: "test.dep", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		return kernel.Put(tx, kernel.Recurring, domain.Recurring{ID: "r1", Label: "Rent"})
	}}); err != nil {
		t.Fatal(err)
	}
	if got := read("2026-04-01"); got != 2 || builds != 2 {
		t.Fatalf("dep write: got=%d builds=%d, want 2, 2", got, builds)
	}
	// Writing directly to Store (bypassing Kernel.Do) safely invalidates it.
	kerneltest.Seed(t, f, kernel.Tasks, domain.Task{ID: "t2", Title: "external"})
	if got := read("2026-04-01"); got != 3 || builds != 3 {
		t.Fatalf("external store write: got=%d builds=%d, want 3, 3", got, builds)
	}
	// Changing key (e.g. day) invalidates it.
	if got := read("2026-04-02"); got != 4 || builds != 4 {
		t.Fatalf("key change: got=%d builds=%d, want 4, 4", got, builds)
	}
	// Calls inside a write Tx always bypass the cache.
	var txGot int
	if _, err := f.Kernel.Do(ctx, kernel.Command{Name: "test.tx", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		var err error
		txGot, err = kernel.Cached(tx, "test.derived", "2026-04-02", deps, func() (int, error) {
			builds++
			return builds, nil
		})
		return err
	}}); err != nil {
		t.Fatal(err)
	}
	if txGot != 5 || builds != 5 {
		t.Fatalf("tx bypass: got=%d builds=%d, want 5, 5", txGot, builds)
	}
	// Prior cached view entry stays intact after no-op Tx.
	if got := read("2026-04-02"); got != 4 || builds != 5 {
		t.Fatalf("after noop tx: got=%d builds=%d, want 4, 5", got, builds)
	}
}
