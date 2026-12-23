// SPDX-License-Identifier: MIT

//go:build js && wasm

package app

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
)

func TestAViewerDoesNotReplaceTheHousehold(t *testing.T) {
	fixture := solp22Journal(t)
	saved := copies(t, nil)
	role := domain.RoleViewer
	fixture.app.SetActiveRoleFunc(func() domain.MemberRole { return role })
	replacements := 0
	replaceHousehold("Before", func(bool) { replacements++ })
	if replacements != 0 || len(saved) != 0 {
		t.Errorf("%d replacements, %d copies", replacements, len(saved))
	}
	role = domain.RoleAdmin
	replaceHousehold("Before", func(bool) { replacements++ })
	if replacements != 1 {
		t.Errorf("%d replacements by an editor", replacements)
	}
}
