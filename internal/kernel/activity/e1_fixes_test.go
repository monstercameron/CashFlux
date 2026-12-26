// SPDX-License-Identifier: MIT

package activity_test

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/customfields"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/activity"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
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

func TestTileRenameActivityNameAndUndoEffect(t *testing.T) {
	f := newFixture(t)
	id := write(f, "studio.editTile", kernel.Placements, domain.Placement{
		ID:      "w-surplus",
		Surface: "studio",
		Spec:    domain.WidgetSpec{ID: "w-surplus", Title: "Monthly surplus renamed"},
	})
	got, err := f.area.Change(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	if got.Change.Name != "Monthly surplus renamed" {
		t.Errorf("Change.Name = %q, want %q", got.Change.Name, "Monthly surplus renamed")
	}
	plan, err := f.area.Plan(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	if plan.Effect != activity.Changed {
		t.Errorf("Plan.Effect = %q, want %q", plan.Effect, activity.Changed)
	}
	if plan.Change.Name != "Monthly surplus renamed" {
		t.Errorf("Plan.Change.Name = %q, want %q", plan.Change.Name, "Monthly surplus renamed")
	}
}

func TestMemberDefaultRoleShowsAdmin(t *testing.T) {
	f := newFixture(t)
	kerneltest.Seed(t, f.Fixture, kernel.Members, domain.Member{ID: "priya-default", Name: "Priya"})
	id := write(f, "members.set-role", kernel.Members, domain.Member{ID: "priya-default", Name: "Priya", Role: domain.RoleViewer})
	got, err := f.area.Change(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	var role *activity.Field
	for i := range got.Fields {
		if got.Fields[i].Key == activity.FieldRole {
			role = &got.Fields[i]
			break
		}
	}
	if role == nil {
		t.Fatalf("expected FieldRole in %+v", got.Fields)
	}
	if role.Before != string(domain.RoleAdmin) || role.Now != string(domain.RoleViewer) {
		t.Errorf("FieldRole = {Before: %v, Now: %v}, want {Before: %q, Now: %q}", role.Before, role.Now, domain.RoleAdmin, domain.RoleViewer)
	}
}

func TestMoleculeUsesDistinctFormulaNameField(t *testing.T) {
	f := newFixture(t)
	id := write(f, "studio.addFigure", kernel.Molecules, domain.Molecule{
		Name:    "monthly_surplus",
		Title:   "Monthly surplus",
		Formula: "income - expense",
	})
	got, err := f.area.Change(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	keys := map[activity.FieldKey]any{}
	for _, field := range got.Fields {
		if _, dup := keys[field.Key]; dup {
			t.Errorf("duplicate field key %q in %+v", field.Key, got.Fields)
		}
		keys[field.Key] = field.Now
	}
	if keys[activity.FieldName] != "Monthly surplus" {
		t.Errorf("FieldName = %v, want %q", keys[activity.FieldName], "Monthly surplus")
	}
	if keys[activity.FieldFormulaName] != "monthly_surplus" {
		t.Errorf("FieldFormulaName = %v, want %q", keys[activity.FieldFormulaName], "monthly_surplus")
	}
}

func TestTaskTitleResolvesLegacyCopyKey(t *testing.T) {
	f := newFixture(t)
	id := write(f, "recurring.questionPrice", kernel.Tasks, domain.Task{
		ID:    "t-legacy",
		Title: "pricecreep.taskTitle",
		Custom: map[string]any{
			"titleKey":  "pricecreep.taskTitle",
			"titleArgs": []any{"Netflix"},
		},
	})
	got, err := f.area.Change(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	if got.Change.Name != "Review the price of Netflix" {
		t.Errorf("Change.Name = %q, want %q", got.Change.Name, "Review the price of Netflix")
	}
}
