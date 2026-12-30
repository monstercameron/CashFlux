// SPDX-License-Identifier: MIT

package accounts

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/accountkind"
	"github.com/monstercameron/CashFlux/internal/domain"
)

// Every type and every kind has a name, and the words the page shares with the kernel are still the same.
func TestTypesAndKindsHaveNames(t *testing.T) {
	for _, one := range domain.AllAccountTypes {
		if _, ok := Copy.Messages["web.accounts.type."+string(one)]; !ok {
			t.Errorf("%s has no name", one)
		}
	}
	for _, kind := range accountkind.All() {
		if _, ok := Copy.Messages["web.accounts.kind."+string(kind)]; !ok {
			t.Errorf("the kind %s has no name", kind)
		}
	}
}
