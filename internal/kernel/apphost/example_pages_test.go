// SPDX-License-Identifier: MIT

package apphost

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/pages"
	"github.com/monstercameron/CashFlux/internal/kernel/studio"
	"github.com/monstercameron/CashFlux/internal/store"
)

// TestPagesOfTheExampleShowTheirEntries opens the pages of the example household, which were made with
// the widgets of earlier versions. Everything on them has entries, so nothing may be empty or broken.
func TestPagesOfTheExampleShowTheirEntries(t *testing.T) {
	db, err := store.NewMemory()
	if err != nil {
		t.Fatal(err)
	}
	clock, owner := new(kerneltest.Clock), new(kerneltest.Identity)
	clock.Set(kerneltest.Now)
	owner.Become(domain.RoleOwner)
	k, err := kernel.New(kernel.Config{Storage: storage{db}, Clock: clock, Identity: owner, Reactions: reactions(), Invariants: invariants()})
	if err != nil {
		t.Fatal(err)
	}
	data := store.SampleDatasetAt(k.Today())
	if err := db.Load(data); err != nil {
		t.Fatal(err)
	}
	made, tiles := pages.New(k), studio.New(k, studio.Deeds{})
	if len(data.CustomPages) != 3 {
		t.Fatalf("the example has %d pages", len(data.CustomPages))
	}
	shown := map[string]studio.Shown{}
	for _, one := range data.CustomPages {
		page, err := made.Page(t.Context(), one.Slug)
		if err != nil {
			t.Fatal(err)
		}
		if len(page.Tiles) != len(one.Widgets) {
			t.Errorf("%s had %d widgets and has %d tiles", one.Name, len(one.Widgets), len(page.Tiles))
		}
		for _, tile := range page.Tiles {
			got, err := tiles.Tile(t.Context(), tile.ID, studio.View{})
			if err != nil {
				t.Fatal(err)
			}
			if got.Empty || got.Waiting || got.Trouble != nil {
				t.Errorf("%q on %s: empty %t, waiting %t, trouble %+v", tile.Title, one.Name, got.Empty, got.Waiting, got.Trouble)
			}
			shown[one.Name+", "+tile.Title] = got
		}
	}
	for name, says := range map[string]studio.MessageKind{
		"Priya's Business, Shop revenue (live, 12 months)": studio.Highest,
		"Priya's Business, Shop costs (live, 12 months)":   studio.Highest,
	} {
		if got, ok := shown[name]; !ok || got.Says.Kind != says || got.Says.Value.Money.Amount <= 0 {
			t.Errorf("%s says %+v", name, got.Says)
		}
	}
}
