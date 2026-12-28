// SPDX-License-Identifier: MIT

package apphost

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/customfields"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
)

// Two accounts of an earlier version have one name in formulas, and two fields one name. The forms take every change
// that leaves that as it is, and refuse to make it so.
func TestOldTwinsCanBeEdited(t *testing.T) {
	u := newUndoing(t)
	first, found, err := u.app.Store().GetAccount("a")
	if u.ok(err); !found {
		t.Fatal("there is no account")
	}
	second, third := first, first
	first.VarName = "bank"
	second.ID, second.Name, second.VarName = "twin", "Second", "bank"
	third.ID, third.Name, third.VarName = "third", "Third", "other"
	u.ok(u.app.Store().PutAccount(first))
	u.ok(u.app.Store().PutAccount(second))
	u.ok(u.app.Store().PutAccount(third))
	for _, id := range []string{"f1", "f2"} {
		u.ok(u.app.Store().PutCustomFieldDef(customfields.Def{ID: id, EntityType: "account", Key: "branch", Label: "Branch", Type: customfields.TypeSelect, Options: []string{"North", "South"}}))
	}
	u.ok(u.app.AfterReversal())

	rename := func(id, varName string) error {
		form, err := u.h.Accounts.Form(u.ctx, id)
		u.ok(err)
		edit := accounts.Edit{Draft: form.Draft, Stamp: form.Stamp}
		edit.Name, edit.VarName = edit.Name+" renamed", varName
		_, err = u.h.Accounts.Edit(u.ctx, edit)
		return err
	}
	if err := rename("twin", "bank"); err != nil {
		t.Errorf("a new name for one of the accounts: %v", err)
	}
	if err := rename("third", "bank"); err == nil {
		t.Error("a third account may have the same name in formulas")
	}

	fields, err := u.h.Settings.Fields(u.ctx)
	u.ok(err)
	for _, group := range fields.Groups {
		for _, field := range group.Fields {
			if field.ID != "f1" {
				continue
			}
			field.Choices = append(field.Choices, "East")
			if _, err := u.h.Settings.EditField(u.ctx, settings.FieldEdit{FieldDraft: field.FieldDraft, Stamp: field.Stamp}); err != nil {
				t.Errorf("one more choice for one of the fields: %v", err)
			}
		}
	}
}
