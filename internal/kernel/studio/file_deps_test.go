// SPDX-License-Identifier: MIT

package studio

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/artifacts"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

func TestShowFileCacheDeps(t *testing.T) {
	ctx := t.Context()
	f := kerneltest.New(t)
	kerneltest.Seed(t, f, kernel.Artifacts,
		domain.Artifact{ID: "csv1", Name: "Sheet.csv", Kind: "sheet", Columns: []string{"Name", "Amount"}, Rows: [][]string{{"A", "10"}}},
		domain.Artifact{ID: "img1", Name: "Pic.png", Kind: artifacts.KindImage, MIME: "image/png", Bytes: []byte("png")},
	)

	for _, draft := range []Draft{
		{ID: "t-table", Title: "Table", Kind: Table, File: File{ID: "csv1"}},
		{ID: "t-pic", Title: "Pic", Kind: Picture, File: File{ID: "img1", Describe: "A pic"}},
	} {
		_, calls, err := kernel.CheckCachedDeps(ctx, f.Kernel, func(r kernel.Reader) (Shown, error) {
			m, err := read(r, f.Kernel.Now(), "")
			if err != nil {
				return Shown{}, err
			}
			return m.show(draft, View{})
		})
		if err != nil {
			t.Fatalf("%s: CheckCachedDeps failed: %v (calls=%+v)", draft.Kind, err, calls)
		}
		if len(calls) != 1 || calls[0].Hit {
			t.Fatalf("%s: expected 1 cold studio.file call, got %+v", draft.Kind, calls)
		}
		t.Logf("%s read tables: %v", calls[0].Name, calls[0].Read)
	}
}
