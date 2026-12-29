// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package transactions_test

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

const startSet = `a[href="/setup?view=categories"]`

// imported is a household whose payments came from a file before it had these categories.
func imported(t *testing.T, categories ...domain.Category) *webuitest.App {
	t.Helper()
	app := webuitest.New(t)
	kerneltest.Seed(t, app.Fixture, kernel.Accounts,
		domain.Account{ID: "checking", Name: "Everyday Checking", Type: domain.TypeChecking, Class: domain.ClassAsset, Currency: "USD", OpeningBalance: usd(1_000_00)})
	kerneltest.Seed(t, app.Fixture, kernel.Categories, categories...)
	kerneltest.Seed(t, app.Fixture, kernel.Transactions,
		domain.Transaction{ID: "paint", AccountID: "checking", Date: march(12), Payee: "Paint Barn", Desc: "Paint Barn", Amount: usd(-25_50)},
		domain.Transaction{ID: "wage", AccountID: "checking", Date: march(13), Payee: "Employer", Desc: "Employer", Amount: usd(2_000_00)})
	return app
}

// Wherever a category is asked for and there is none, the set of the setup is one press away.
func TestWithoutCategoriesTheSetIsOffered(t *testing.T) {
	app := imported(t)
	s := real(t, app, "/transactions?review=waiting")
	s.WaitFor("the review", has(s, "Paint Barn", "Employer", "Start with a ready set of categories"))
	if len(s.QueryAll(startSet)) != 1 || !without(s, "One at a time")() {
		t.Errorf("the review says %s", s.Text())
	}
	for _, address := range []string{"/transactions?categorize=paint", "/transactions?categorize=wage", "/transactions?open=new"} {
		s := real(t, app, address)
		s.WaitFor("the set at "+address, func() bool { return len(s.QueryAll("[role=dialog] "+startSet)) == 1 })
	}
}

// The setup has no set for a household with a category, also when that is none for money that came in.
func TestWithACategoryTheSetIsNotOffered(t *testing.T) {
	app := imported(t, domain.Category{ID: "food", Name: "Groceries", Kind: domain.KindExpense})
	for address, text := range map[string]string{
		"/transactions?review=waiting": "One at a time", "/transactions?categorize=wage": "Save category", "/transactions?open=new": "New category",
	} {
		s := real(t, app, address)
		s.WaitFor(text+" at "+address, has(s, text))
		if len(s.QueryAll(startSet)) > 0 {
			t.Errorf("%s offers the set", address)
		}
	}
}

func TestAViewerIsNotOfferedTheSet(t *testing.T) {
	app := imported(t)
	app.Identity.Become(domain.RoleViewer)
	for _, address := range []string{"/transactions?review=waiting", "/transactions?categorize=paint", "/transactions?open=new"} {
		s := real(t, app, address)
		s.WaitFor("the page at "+address, has(s, "Paint Barn"))
		if len(s.QueryAll(startSet)) > 0 {
			t.Errorf("%s offers a viewer the set", address)
		}
	}
}
