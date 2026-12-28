// SPDX-License-Identifier: MIT

package syncengine

import (
	"slices"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/store"
)

// Two pages can have the same tile. When whole copies are combined, each page keeps its own.
func TestATileOfTwoPagesStaysOnBoth(t *testing.T) {
	home := func(page string) []byte {
		ds := household()
		ds.Placements = []domain.Placement{{ID: "spent", Surface: "dashboard"}, {ID: "spent", Surface: page}}
		raw, err := store.Export(ds)
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	for _, prefer := range []MergePreference{PreferLocal, PreferServer} {
		raw, _, err := MergeDatasets(home("page:a"), home("page:b"), nil, nil, prefer)
		if err != nil {
			t.Fatal(err)
		}
		merged, err := store.Import(raw)
		if err != nil {
			t.Fatal(err)
		}
		var pages []string
		for _, p := range merged.Placements {
			pages = append(pages, p.Surface)
		}
		if slices.Sort(pages); !slices.Equal(pages, []string{"dashboard", "page:a", "page:b"}) {
			t.Errorf("%s: the tile is on %v", prefer, pages)
		}
	}
}
