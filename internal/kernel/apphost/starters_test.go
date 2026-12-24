// SPDX-License-Identifier: MIT

package apphost

import (
	"maps"
	"slices"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/categories"
	"github.com/monstercameron/CashFlux/internal/kernel/setup"
	"github.com/monstercameron/CashFlux/internal/store"
	"github.com/monstercameron/CashFlux/internal/syncengine"
)

// starting adds the set on a device of its own, as pick changes it, and returns what it changed.
func starting(t *testing.T, d *syncedDevice, pick func([]setup.Starter) []setup.Starter) []store.RecordChange {
	t.Helper()
	page, err := d.host.Setup.Page(t.Context(), setup.View{})
	if err != nil {
		t.Fatal(err)
	}
	receipt, err := d.host.Setup.AddCategories(t.Context(), pick(page.Starters))
	if err != nil {
		t.Fatal(err)
	}
	var out []store.RecordChange
	for _, c := range receipt.Changes {
		out = append(out, store.RecordChange{Table: c.Table, ID: c.ID, Before: c.Before, After: c.After})
	}
	return out
}

func deviceFile(t *testing.T, d *syncedDevice) []byte {
	t.Helper()
	raw, err := d.app.ExportJSONRedacted()
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func emptyExport(t *testing.T) []byte {
	t.Helper()
	raw, err := store.Export(store.EmptyDataset())
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

// Two devices that both add the set have one of each category afterwards, whichever side is preferred
// and also when one of them renamed or left out some.
func TestTheSetFromTwoDevicesIsThereOnce(t *testing.T) {
	for _, prefer := range []syncengine.MergePreference{syncengine.PreferLocal, syncengine.PreferServer} {
		here, there := newDevice(t, emptyExport(t)), newDevice(t, emptyExport(t))
		mine := starting(t, here, func(all []setup.Starter) []setup.Starter {
			all[4].Name = "Food shop"
			return all[:len(all)-1]
		})
		starting(t, there, func(all []setup.Starter) []setup.Starter { return all })
		var both []syncengine.RecordKey
		for _, c := range mine {
			if c.Table == kernel.Categories.Table() {
				both = append(both, syncengine.RecordKey{Table: c.Table, ID: c.ID})
			}
		}
		for name, pending := range map[string][]store.RecordChange{"change by change": mine, "as wholes": nil} {
			merged, _, err := syncengine.MergeDatasets(deviceFile(t, here), deviceFile(t, there), pending, both, prefer)
			if err != nil {
				t.Fatal(err)
			}
			names := categoryNames(t, newDevice(t, merged))
			want := "Groceries"
			if prefer == syncengine.PreferLocal {
				want = "Food shop"
			}
			if len(names) != 12 || len(slices.Compact(slices.Clone(names))) != 12 || !slices.Contains(names, want) || !slices.Contains(names, "Travel") {
				t.Errorf("%s, %v preferred: %q", name, prefer, names)
			}
		}
	}
}

// A category that somebody typed on one device and the one of the set with the same name are two
// records, so both are there after they are combined. Nothing is lost, and the page of the categories
// offers to merge the two.
func TestATypedCategoryAndTheSetAreOfferedToBeMerged(t *testing.T) {
	here, there := newDevice(t, emptyExport(t)), newDevice(t, emptyExport(t))
	if _, err := here.host.Categories.Add(t.Context(), categories.Draft{ID: "typed", Name: "Groceries", Kind: categories.Spending}); err != nil {
		t.Fatal(err)
	}
	starting(t, there, func(all []setup.Starter) []setup.Starter { return all })
	merged, _, err := syncengine.MergeDatasets(deviceFile(t, here), deviceFile(t, there), nil, nil, syncengine.PreferLocal)
	if err != nil {
		t.Fatal(err)
	}
	both := newDevice(t, merged)
	page, err := both.host.Categories.Page(t.Context(), categories.View{})
	if err != nil {
		t.Fatal(err)
	}
	if page.Count != 13 || len(page.Twins) != 1 || page.Twins[0].Name != "Groceries" {
		t.Errorf("%d categories, twins %+v", page.Count, page.Twins)
	}
}

func categoryNames(t *testing.T, d *syncedDevice) []string {
	t.Helper()
	names := map[string]bool{}
	var out []string
	all, err := d.app.Store().ListCategories()
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range all {
		names[c.Name] = true
		out = append(out, c.Name)
		if c.Kind != domain.KindIncome && c.Kind != domain.KindExpense {
			t.Errorf("%+v has no kind", c)
		}
	}
	if len(names) != len(out) {
		t.Errorf("a name is there twice: %q", slices.Sorted(maps.Keys(names)))
	}
	slices.Sort(out)
	return out
}
