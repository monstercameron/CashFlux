// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package budgets_test

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

// Report R7-S8-6: when only January budgets exist and today is December, Budgets says
// when they start, keeps month arrows visible, links to January, and offers "Start them now".
func TestBudgetsPageShowsFutureStartWithLinkAndStartNow(t *testing.T) {
	app := webuitest.New(t)
	f := app.Fixture
	dec27 := time.Date(2026, time.December, 27, 12, 0, 0, 0, time.UTC)
	jan1 := time.Date(2027, time.January, 1, 0, 0, 0, 0, time.UTC)
	f.Clock.Set(dec27)

	kerneltest.Seed(t, f, kernel.Categories,
		domain.Category{ID: "groceries", Name: "Groceries", Kind: domain.KindExpense},
	)
	api := budgets.New(f.Kernel)
	if _, err := api.Add(t.Context(), budgets.Draft{
		ID: "b-groc", Name: "Groceries", CategoryIDs: []string{"groceries"},
		OwnerID: budgets.Shared, Period: budgets.Monthly, Amount: usd(40000), Day: jan1,
	}); err != nil {
		t.Fatal(err)
	}

	s := open(t, app, api, "/budgets")
	s.WaitFor("future start empty state", has(s, "Your budgets start on", "Open January 2027", "Start them now", "December 2026"))
	if href, _ := s.Find("link", "Open January 2027").Attr("href"); href != "/budgets?month=2027-01" {
		t.Errorf("Open January 2027 href = %q, want /budgets?month=2027-01", href)
	}

	s.Press("button", "Start them now")
	s.WaitFor("groceries active in December", has(s, "Groceries", "$400.00"))
}
