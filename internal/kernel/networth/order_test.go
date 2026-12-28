// SPDX-License-Identifier: MIT

package networth_test

import (
	"slices"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

// Three accounts that hold the same have 34, 33 and 33 percent. The first by name has the 34, whatever the ids are, as on
// the page of accounts.
func TestEqualAccountsShareTheRestByName(t *testing.T) {
	f, api := empty(t)
	for id, name := range map[string]string{"c": "Ada's", "b": "blue", "a": "Cash"} {
		account := owned(id, domain.TypeChecking, "USD", 1000)
		account.Name = name
		kerneltest.Seed(t, f, kernel.Accounts, account)
	}
	cash := show(t, api, 1).Own.Parts[0].Accounts
	if got := names(cash); !slices.Equal(got, []string{"c", "b", "a"}) || cash[0].Percent != 34 || cash[1].Percent != 33 || cash[2].Percent != 33 {
		t.Errorf("got %+v", cash)
	}
}
