// SPDX-License-Identifier: MIT

package appstate

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
)

func seedDefaultsFixture(t *testing.T) *App {
	t.Helper()
	app := newApp(t, false)
	for _, account := range []domain.Account{
		{ID: "chk", Name: "Checking", Currency: "USD", Type: domain.TypeChecking, Class: domain.ClassAsset, OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared},
		{ID: "old", Name: "Old", Currency: "USD", Type: domain.TypeChecking, Class: domain.ClassAsset, OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, Archived: true},
	} {
		if err := app.PutAccount(account); err != nil {
			t.Fatalf("PutAccount %s: %v", account.ID, err)
		}
	}
	if err := app.PutMember(domain.Member{ID: "m1", Name: "Priya"}); err != nil {
		t.Fatalf("PutMember: %v", err)
	}
	return app
}

func memberDefault(t *testing.T, app *App, id string) string {
	t.Helper()
	for _, m := range app.Members() {
		if m.ID == id {
			return m.Prefs.DefaultAccountID
		}
	}
	t.Fatalf("member %q missing", id)
	return ""
}
