// SPDX-License-Identifier: MIT

package setup_test

import (
	"reflect"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/setup"
)

func TestSetupCountsCacheMatchesColdAndInvalidates(t *testing.T) {
	f := kerneltest.New(t)
	api := setup.New(f.Kernel, smallSample)

	warm1, err := api.Page(t.Context(), setup.View{})
	if err != nil {
		t.Fatal(err)
	}
	warm2, err := api.Page(t.Context(), setup.View{})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(warm1, warm2) {
		t.Fatal("warm setup.Page differs from first setup.Page")
	}

	// Adding a category and a transaction must invalidate cached counts.
	kerneltest.Seed(t, f, kernel.Categories, domain.Category{ID: "food", Name: "Food", Kind: domain.KindExpense})
	kerneltest.Seed(t, f, kernel.Accounts, account("chk", "Checking", domain.TypeChecking))
	kerneltest.Seed(t, f, kernel.Transactions, purchase("p1", "chk", f.Today()))

	after, err := api.Page(t.Context(), setup.View{})
	if err != nil {
		t.Fatal(err)
	}
	k2, err := kernel.New(kernel.Config{Storage: f.Store, Clock: f.Clock, Identity: f.Identity})
	if err != nil {
		t.Fatal(err)
	}
	cold, err := setup.New(k2, smallSample).Page(t.Context(), setup.View{})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(after, cold) {
		t.Fatalf("cached setup.Page differs from fresh kernel:\ngot:  %+v\nwant: %+v", after, cold)
	}
}
