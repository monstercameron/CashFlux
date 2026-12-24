// SPDX-License-Identifier: MIT

package appstate

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
)

// putGroupTestAccounts stores one shared checking account per id.
func putGroupTestAccounts(t *testing.T, a *App, ids ...string) {
	t.Helper()
	for _, accountID := range ids {
		acc := domain.Account{ID: accountID, Name: accountID, Currency: "USD", Class: domain.ClassAsset, Type: domain.TypeChecking, OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared}
		if err := a.PutAccount(acc); err != nil {
			t.Fatalf("put account %s: %v", accountID, err)
		}
	}
}
