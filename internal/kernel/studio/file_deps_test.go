// SPDX-License-Identifier: MIT

package studio

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

// TestCachedPageShowsAChangedFile checks that the page that is kept as a whole notices a file that was
// changed, brought back and deleted. A tile with a file has no cache of its own.
func TestCachedPageShowsAChangedFile(t *testing.T) {
	ctx := t.Context()
	f := kerneltest.New(t)
	sheet := func(name, cell string) domain.Artifact {
		return domain.Artifact{ID: "csv1", Name: name, Kind: "sheet", Columns: []string{"Name", "Amount"}, Rows: [][]string{{cell, "1,200.50"}, {"", ""}}}
	}
	kerneltest.Seed(t, f, kernel.Artifacts, sheet("First.csv", "A"))
	svc := New(f.Kernel, Deeds{})
	if _, err := svc.AddTile(ctx, Draft{ID: "us:table", Title: "Table", Kind: Table, Width: Half, File: File{ID: "csv1"}}); err != nil {
		t.Fatal(err)
	}
	shown := func() (Shown, []kernel.CheckedCall) {
		t.Helper()
		res, calls, err := kernel.CheckCachedDeps(ctx, f.Kernel, func(r kernel.Reader) (pageWithShownResult, error) {
			res, _, err := cachedPageWithShown(r, f.Kernel.Now())
			return res, err
		})
		if err != nil {
			t.Fatal(err)
		}
		return res.shown["us:table"], calls
	}
	change := func(plan func(tx *kernel.Tx) error) kernel.Receipt {
		t.Helper()
		receipt, err := f.Kernel.Do(ctx, kernel.Command{Name: "test.change-file", Needs: kernel.EditRecords, Plan: plan})
		if err != nil {
			t.Fatal(err)
		}
		return receipt
	}

	first, calls := shown()
	if first.File.Name != "First.csv" || first.File.Count != 2 || first.File.Cells[0][0] != "A" || first.File.Numbers[0] || !first.File.Numbers[1] {
		t.Fatalf("the tile shows %+v", first)
	}
	if len(calls) != 1 || calls[0].Hit {
		t.Errorf("the page was put together with %+v", calls)
	}
	first.File.Cells[0][0], first.File.Columns[0] = "spoiled", "spoiled"
	if again, calls := shown(); again.File.Cells[0][0] != "A" || again.File.Columns[0] != "Name" || len(calls) != 1 || !calls[0].Hit {
		t.Errorf("the page that was kept shows %+v after %+v", again.File, calls)
	}

	changed := change(func(tx *kernel.Tx) error { return kernel.Put(tx, kernel.Artifacts, sheet("Second.csv", "B")) })
	if now, _ := shown(); now.File.Name != "Second.csv" || now.File.Cells[0][0] != "B" {
		t.Errorf("after a change the tile shows %+v", now.File)
	}
	if _, err := f.Kernel.Undo(ctx, changed); err != nil {
		t.Fatal(err)
	}
	if now, _ := shown(); now.File.Name != "First.csv" || now.File.Cells[0][0] != "A" {
		t.Errorf("after undoing it the tile shows %+v", now.File)
	}
	change(func(tx *kernel.Tx) error {
		_, err := kernel.Delete(tx, kernel.Artifacts, "csv1")
		return err
	})
	if now, _ := shown(); now.Trouble == nil {
		t.Errorf("without its file the tile shows %+v", now)
	}
}
