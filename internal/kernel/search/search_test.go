// SPDX-License-Identifier: MIT

package search_test

import (
	"reflect"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/search"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestNamesHasEveryKindInOrder(t *testing.T) {
	f, dollars := kerneltest.New(t), money.New(10000, "USD")
	kerneltest.Seed(t, f, kernel.Accounts,
		domain.Account{ID: "old", Name: "Aged savings", Currency: "USD", Archived: true},
		domain.Account{ID: "b", Name: "everyday", Currency: "USD"},
		domain.Account{ID: "c", Name: " Épargne ", Currency: "USD"},
		domain.Account{ID: "none", Name: "  ", Currency: "USD"},
	)
	kerneltest.Seed(t, f, kernel.Budgets, domain.Budget{ID: "food", Name: "Food", CategoryID: "groceries", Period: domain.PeriodMonthly, Limit: dollars})
	kerneltest.Seed(t, f, kernel.Goals,
		domain.Goal{ID: "won", Name: "Bike", TargetAmount: dollars, CurrentAmount: dollars, Archived: true},
		domain.Goal{ID: "car", Name: "Car", TargetAmount: dollars, CurrentAmount: money.Zero("USD")},
	)
	kerneltest.Seed(t, f, kernel.Recurring, domain.Recurring{ID: "rent", Label: "Rent"})
	kerneltest.Seed(t, f, kernel.Tasks,
		domain.Task{ID: "call", Title: "Call the bank", Status: domain.StatusOpen},
		domain.Task{ID: "done", Title: "Already done", Status: domain.StatusDone},
	)
	kerneltest.Seed(t, f, kernel.Events, domain.Event{ID: "trip", Name: "Portugal"})
	kerneltest.Seed(t, f, kernel.Categories, domain.Category{ID: "groceries", Name: "Groceries"})

	got, err := search.New(f.Kernel).Names(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	want := []search.Named{
		{Kind: search.Account, ID: "c", Name: "Épargne"},
		{Kind: search.Account, ID: "b", Name: "everyday"},
		{Kind: search.Account, ID: "old", Name: "Aged savings", Closed: true},
		{Kind: search.Budget, ID: "food", Name: "Food"},
		{Kind: search.Goal, ID: "car", Name: "Car"},
		{Kind: search.Goal, ID: "won", Name: "Bike", Closed: true},
		{Kind: search.Bill, ID: "rent", Name: "Rent"},
		{Kind: search.Task, ID: "call", Name: "Call the bank"},
		{Kind: search.Event, ID: "trip", Name: "Portugal"},
		{Kind: search.Category, ID: "groceries", Name: "Groceries"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Names() = %+v\nwant %+v", got, want)
	}
	seen := map[search.Kind]bool{}
	for _, n := range got {
		seen[n.Kind] = true
	}
	if len(seen) != len(search.Kinds()) {
		t.Errorf("%d kinds are found, Kinds has %d", len(seen), len(search.Kinds()))
	}
}

func TestMatch(t *testing.T) {
	for _, c := range []struct {
		name, others, query string
		want                bool
	}{
		{"Everyday account", "", "", true},
		{"Everyday account", "", "  ", true},
		{"Everyday account", "", "every", true},
		{"Everyday account", "", "ACC day", true},
		{"Everyday account", "", "every day", true},
		{"Everyday account", "", "savings", false},
		{"Everyday account", "", "every savings", false},
		{"Café de la Gare", "", "cafe", true},
		{"Cafe\u0301 de la Gare", "", "café", true},
		{"Cafe de la Gare", "", "Café", true},
		{"Straße", "", "strasse", true},
		{"食費", "", "食", true},
		{"Debt", "loans mortgage", "mort", true},
		{"Debt", "loans mortgage", "debt loan", true},
		{"Debt", "loans mortgage", "gage", false},
		{"Budgets", "Página límites", "limites pagina", true},
	} {
		if got := search.Match(c.name, c.others, c.query); got != c.want {
			t.Errorf("Match(%q, %q, %q) = %v", c.name, c.others, c.query, got)
		}
	}
}
