// SPDX-License-Identifier: MIT

package appstate

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/customfields"
	"github.com/monstercameron/CashFlux/internal/domain"
)

// TestPutCustomFieldDefRejectsInvalid covers the validation-rejection branch: a
// definition missing its key/label/type is refused with validate.Issues.
func TestPutCustomFieldDefRejectsInvalid(t *testing.T) {
	a := newApp(t, false)
	if err := a.PutCustomFieldDef(customfields.Def{ID: "d1", EntityType: "account"}); err == nil {
		t.Error("an incomplete custom-field definition should be rejected")
	}
	if len(a.CustomFieldDefs()) != 0 {
		t.Error("a rejected definition must not be stored")
	}
}

// TestPutCustomFieldDefRejectsDuplicateKey prevents two custom fields on the same
// kind of record from sharing a formula key (#635).
func TestPutCustomFieldDefRejectsDuplicateKey(t *testing.T) {
	a := newApp(t, false)
	first := customfields.Def{ID: "d1", EntityType: "transaction", Key: "project", Label: "Project", Type: customfields.TypeText}
	if err := a.PutCustomFieldDef(first); err != nil {
		t.Fatalf("save first field: %v", err)
	}
	dup := customfields.Def{ID: "d2", EntityType: "transaction", Key: "Project", Label: "Other", Type: customfields.TypeText}
	if err := a.PutCustomFieldDef(dup); err == nil {
		t.Error("a second field with the same key on the same record type should be rejected")
	}
	if len(a.CustomFieldDefs()) != 1 {
		t.Fatalf("stored %d fields, want 1", len(a.CustomFieldDefs()))
	}
	// Editing the same field keeps its own key.
	first.Label = "Client project"
	if err := a.PutCustomFieldDef(first); err != nil {
		t.Errorf("editing the same field should succeed: %v", err)
	}
	// Another record type may use the same key.
	other := customfields.Def{ID: "d3", EntityType: "account", Key: "project", Label: "Project", Type: customfields.TypeText}
	if err := a.PutCustomFieldDef(other); err != nil {
		t.Errorf("same key on another record type should succeed: %v", err)
	}
}

func TestMemberForNewTransaction(t *testing.T) {
	a := newApp(t, false)
	for _, m := range []domain.Member{{ID: "m1", Name: "Alex"}, {ID: "m2", Name: "Bo", IsDefault: true}} {
		if err := a.PutMember(m); err != nil {
			t.Fatal(err)
		}
	}
	if got := a.DefaultMemberID(); got != "m2" {
		t.Errorf("DefaultMemberID = %q, want m2", got)
	}
	if got := a.MemberForNewTransaction(domain.Account{OwnerID: "m1", Scope: domain.ScopeIndividual}); got != "m1" {
		t.Errorf("one person's account: %q, want m1", got)
	}
	if got := a.MemberForNewTransaction(domain.Account{OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared}); got != "m2" {
		t.Errorf("shared account: %q, want the default m2", got)
	}
}
