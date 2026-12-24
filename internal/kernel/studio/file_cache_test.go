// SPDX-License-Identifier: MIT

package studio_test

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/studio"
)

func TestShowFileCacheInvalidationAndIsolation(t *testing.T) {
	ctx := t.Context()
	f := kerneltest.New(t)
	api := studio.New(f.Kernel, studio.Deeds{})
	kerneltest.Seed(t, f, kernel.Artifacts, domain.Artifact{
		ID:      "csv1",
		Name:    "Sheet One",
		Kind:    "sheet",
		Columns: []string{"Name", "Amount"},
		Rows:    [][]string{{"A", "10"}, {"B", "20"}},
	})
	draft := studio.Draft{ID: "t1", Title: "Table", Kind: studio.Table, File: studio.File{ID: "csv1"}}

	first, err := api.Preview(ctx, draft, studio.View{})
	if err != nil {
		t.Fatal(err)
	}
	if first.File.Name != "Sheet One" || len(first.File.Cells) != 2 || first.File.Cells[0][0] != "A" {
		t.Fatalf("unexpected first preview: %+v", first.File)
	}
	// Mutate returned slices and ensure the cached entry stays untouched.
	first.File.Columns[0] = "MUTATED"
	first.File.Cells[0][0] = "MUTATED"
	second, err := api.Preview(ctx, draft, studio.View{})
	if err != nil {
		t.Fatal(err)
	}
	if second.File.Columns[0] != "Name" || second.File.Cells[0][0] != "A" {
		t.Fatalf("mutation leaked into studio file cache: %+v", second.File)
	}

	// Updating the artifact invalidates the cached preview immediately.
	if _, err := f.Kernel.Do(ctx, kernel.Command{Name: "test.edit-artifact", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		return kernel.Put(tx, kernel.Artifacts, domain.Artifact{
			ID:      "csv1",
			Name:    "Sheet Two",
			Kind:    "sheet",
			Columns: []string{"Item", "Cost"},
			Rows:    [][]string{{"X", "99"}},
		})
	}}); err != nil {
		t.Fatal(err)
	}
	updated, err := api.Preview(ctx, draft, studio.View{})
	if err != nil {
		t.Fatal(err)
	}
	if updated.File.Name != "Sheet Two" || len(updated.File.Cells) != 1 || updated.File.Cells[0][0] != "X" {
		t.Fatalf("cache did not invalidate after artifact edit: %+v", updated.File)
	}

	// Deleting the artifact invalidates the cache and reports the file missing.
	if _, err := f.Kernel.Do(ctx, kernel.Command{Name: "test.del-artifact", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		_, err := kernel.Delete(tx, kernel.Artifacts, "csv1")
		return err
	}}); err != nil {
		t.Fatal(err)
	}
	gone, err := api.Preview(ctx, draft, studio.View{})
	if err != nil {
		t.Fatal(err)
	}
	if gone.Trouble == nil {
		t.Fatalf("expected Trouble after artifact deletion, got %+v", gone)
	}
}
