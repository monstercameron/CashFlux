// SPDX-License-Identifier: MIT

package activity_test

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/customfields"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/activity"
)

func TestViewerSeesUndoneForGood(t *testing.T) {
	f := newFixture(t)
	id := write(f, "transactions.add", kernel.Transactions, shopping("coffee", "Coffee", -500))
	plan, err := f.area.Plan(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.area.Undo(t.Context(), id, plan.Stamp); err != nil {
		t.Fatal(err)
	}
	got, err := f.area.Change(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	if got.Change.State != activity.Undone {
		t.Fatalf("owner state = %q, want %q", got.Change.State, activity.Undone)
	}
	f.Identity.Become(domain.RoleViewer)
	got, err = f.area.Change(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	if got.Change.State != activity.UndoneForGood || got.Change.Undone == nil {
		t.Fatalf("viewer state = %q (undone=%v), want %q with undoing info", got.Change.State, got.Change.Undone != nil, activity.UndoneForGood)
	}
}

func TestActivityKindsForStudioMerchantsAndFields(t *testing.T) {
	f := newFixture(t)
	cases := []struct {
		name string
		id   string
		kind activity.Kind
		want string
	}{
		{"figure", write(f, "studio.addFigure", kernel.Molecules, domain.Molecule{Name: "spare", Title: "Spare cash", Formula: "1"}), activity.Figure, "Spare cash"},
		{"merchant", write(f, "rules.saveName", kernel.PayeeAliases, domain.PayeeAlias{ID: "m1", RawPayee: "SQ *CAFE", Display: "Cafe"}), activity.Merchant, "Cafe"},
		{"field", write(f, "settings.addField", kernel.CustomFields, customfields.Def{ID: "f1", EntityType: "account", Key: "k", Label: "Branch", Type: customfields.TypeText}), activity.CustomField, "Branch"},
		{"tile", write(f, "studio.addTile", kernel.Placements, domain.Placement{ID: "t1", Surface: "studio"}), activity.Tile, ""},
	}
	for _, tc := range cases {
		got, err := f.area.Change(t.Context(), tc.id)
		if err != nil {
			t.Fatalf("%s: Change: %v", tc.name, err)
		}
		if got.Change.Kind != tc.kind {
			t.Errorf("%s: Kind = %q, want %q", tc.name, got.Change.Kind, tc.kind)
		}
		if tc.want != "" && got.Change.Name != tc.want {
			t.Errorf("%s: Name = %q, want %q", tc.name, got.Change.Name, tc.want)
		}
	}
}
