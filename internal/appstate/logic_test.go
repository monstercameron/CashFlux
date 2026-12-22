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
