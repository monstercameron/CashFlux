// SPDX-License-Identifier: MIT

package accounts_test

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/accountkind"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

// TestATypeThatIsNotKnownIsSaidAsOther is for a file from elsewhere, or a device with a newer version. The page has a word
// for every type that it gets, and the record keeps the type that it has.
func TestATypeThatIsNotKnownIsSaidAsOther(t *testing.T) {
	f, api := household(t)
	yacht := asset("yacht", "Yacht", "yacht")
	kerneltest.Seed(t, f, kernel.Accounts, yacht)
	now, err := api.Details(t.Context(), "yacht", 0)
	if err != nil {
		t.Fatal(err)
	}
	if now.Type != domain.TypeOther || now.Kind != accountkind.Other {
		t.Errorf("the type is %q and the kind %q", now.Type, now.Kind)
	}
	if now.Form.Type != "yacht" {
		t.Errorf("the form would save %q without a word", now.Form.Type)
	}
}
