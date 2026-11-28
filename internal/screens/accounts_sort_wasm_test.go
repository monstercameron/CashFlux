// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/accountview"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/GoWebComponents/v8/ui"
)

func TestAccountsToolbarSortReordersList(t *testing.T) {
	now := time.Now()
	fresh := now.AddDate(0, 0, -1)
	stale := now.AddDate(0, 0, -60)
	aprCard := 24.99
	aprLoan := 5.5

	app := s4App(t,
		domain.Account{ID: "a-chk", Name: "Zeta Checking", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OpeningBalance: money.New(500000, "USD"), BalanceAsOf: stale},
		domain.Account{ID: "a-card", Name: "Alpha Card", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, Class: domain.ClassLiability, Type: domain.TypeCreditCard, Currency: "USD", OpeningBalance: money.New(-100000, "USD"), InterestRateAPR: &aprCard, DueDayOfMonth: 20, BalanceAsOf: fresh},
		domain.Account{ID: "a-loan", Name: "Bravo Loan", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, Class: domain.ClassLiability, Type: domain.TypeLoan, Currency: "USD", OpeningBalance: money.New(-2000000, "USD"), InterestRateAPR: &aprLoan, DueDayOfMonth: 5, BalanceAsOf: fresh},
		domain.Account{ID: "a-prop", Name: "Condo", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, Class: domain.ClassAsset, Type: domain.TypeProperty, Currency: "USD", OpeningBalance: money.New(30000000, "USD"), BalanceAsOf: fresh},
	)

	uistate.PersistAcctSort(string(accountview.SortAttention))
	t.Cleanup(func() { uistate.PersistAcctSort(string(accountview.SortAttention)) })

	rates := currency.Rates{Base: "USD"}
	f := s4Fixture(t)
	f.Render(ui.CreateElement(func() ui.Node {
		return ui.Fragment(
			ui.CreateElement(acctToolbarWidget, acctToolbarProps{App: app}),
			ui.CreateElement(acctListWidget, acctListProps{App: app, Base: "USD", Rates: rates}),
		)
	}))
	f.Stabilize()

	assertOrder := func(label string, want []string) {
		t.Helper()
		text := f.Text()
		prev := -1
		for _, name := range want {
			idx := strings.Index(text, name)
			if idx < 0 {
				t.Fatalf("%s: missing %q in rendered text:\n%s", label, name, text)
			}
			if idx <= prev {
				t.Fatalf("%s: expected order %v, but %q appeared out of order in:\n%s", label, want, name, text)
			}
			prev = idx
		}
	}

	picker := byTestID(f, "select", "acct-sort")
	if picker == nil {
		t.Fatalf("missing accounts sort selector [data-testid=acct-sort]")
	}
	// Reset to attention in case an earlier test mutated the atom.
	picker.Change(string(accountview.SortAttention))
	f.Stabilize()
	assertOrder("default attention", []string{"Zeta Checking", "Condo", "Alpha Card", "Bravo Loan"})

	cases := []struct {
		mode accountview.SortMode
		want []string
	}{
		{accountview.SortName, []string{"Alpha Card", "Bravo Loan", "Condo", "Zeta Checking"}},
		{accountview.SortBalanceDesc, []string{"Condo", "Zeta Checking", "Alpha Card", "Bravo Loan"}},
		{accountview.SortBalanceAsc, []string{"Bravo Loan", "Alpha Card", "Zeta Checking", "Condo"}},
		{accountview.SortType, []string{"Zeta Checking", "Condo", "Alpha Card", "Bravo Loan"}},
		{accountview.SortDueDate, []string{"Bravo Loan", "Alpha Card", "Zeta Checking", "Condo"}},
		{accountview.SortAPRDesc, []string{"Alpha Card", "Bravo Loan", "Zeta Checking", "Condo"}},
	}
	for _, tc := range cases {
		byTestID(f, "select", "acct-sort").Change(string(tc.mode))
		f.Stabilize()
		assertOrder(string(tc.mode), tc.want)
	}
	// Restore default sort on the atom so subsequent tests start clean.
	byTestID(f, "select", "acct-sort").Change(string(accountview.SortAttention))
	f.Stabilize()
}
