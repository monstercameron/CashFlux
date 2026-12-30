// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package accounts_test

import (
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

// putAway is an account that was archived.
func putAway(id, name string) domain.Account {
	out := asset(id, name, domain.TypeSavings, 75_00)
	out.Archived = true
	return out
}

func TestTheSearchFindsAnArchivedAccount(t *testing.T) {
	app, api := household(t, checking(), savings(), putAway("old", "Student Savings"))
	s := open(t, app, api, "/accounts?q=student")
	s.WaitFor("the archived account", has(s, "Archived", "Student Savings"))
	if !lacks(s, "No account is called")() {
		t.Error("the page says that there is no such account above the account")
	}
	s = open(t, app, api, "/accounts?q=rainy&archived=1")
	s.WaitFor("the account in use", has(s, "Rainy Day Savings"))
	if !lacks(s, "Student Savings")() {
		t.Error("an archived account of another name is listed too")
	}
	s = open(t, app, api, "/accounts?q=nowhere&archived=1")
	s.WaitFor("no match", has(s, "No account is called “nowhere”"))
}

// entries are what the menu of the page offers.
func entries(s *webuitest.Screen) string {
	s.Press("button", "More")
	s.WaitFor("the menu", func() bool { return len(s.QueryAll(`[role^="menuitem"]`)) > 0 })
	var out []string
	for _, entry := range s.QueryAll(`[role^="menuitem"]`) {
		out = append(out, entry.Text())
	}
	return strings.Join(out, ", ")
}

func TestArchivedAccountsAreOfferedWhenThereAreAny(t *testing.T) {
	app, api := household(t, checking(), savings())
	s := open(t, app, api, "/accounts")
	s.WaitFor("the answer", has(s, "in cash and savings"))
	if got := entries(s); strings.Contains(got, "archived") {
		t.Errorf("nothing is archived, and the menu has %s", got)
	}
	app, api = household(t, checking(), putAway("old", "Student Savings"))
	s = open(t, app, api, "/accounts")
	s.WaitFor("the answer", has(s, "in cash and savings"))
	if got := entries(s); !strings.Contains(got, "Show archived accounts") {
		t.Fatalf("one account is archived, and the menu has %s", got)
	}
	s.Press("menuitemcheckbox", "Show archived accounts")
	s.WaitFor("the archived account", has(s, "Student Savings"))
}

func TestAHouseholdWithOnlyArchivedAccounts(t *testing.T) {
	app, api := household(t, putAway("old", "Student Savings"))
	s := open(t, app, api, "/accounts")
	s.WaitFor("what there is", has(s, "All accounts are archived"))
	s.Press("button", "Show archived accounts")
	s.WaitFor("the archived account", has(s, "Student Savings"))
}

// A group that holds nothing, or only archived accounts, was saved and then missing from the list of groups, so
// nobody could rename or remove it.
func TestEveryGroupIsListed(t *testing.T) {
	app, api := household(t, checking(), putAway("old", "Old Savings"))
	kerneltest.Seed(t, app.Fixture, kernel.AccountGroups,
		domain.AccountGroup{ID: "past", Name: "Past", Order: 1, AccountIDs: []string{"old"}},
		domain.AccountGroup{ID: "daily", Name: "Daily", Order: 2, AccountIDs: []string{"checking"}})
	s := open(t, app, api, "/accounts?view=group&open=groups")
	s.WaitFor("the groups", has(s, "Past1 account1 archived", "Daily1 account"))
	s.Press("button", "Add group")
	enter(s, "Name", "Later")
	inDrawer(s, "Add group")
	s.WaitFor("the empty group", has(s, "LaterNo accounts"))
	inDrawer(s, "Edit") // the first one, which has only an archived account
	s.Press("button", "Delete group")
	s.WaitFor("the message", has(s, "Group deleted. Its accounts are still here."))
	s.WaitFor("it to be gone", lacks(s, "Past1 account"))
}

// The drawer of an archived account looked like any other, with the way back hidden in a menu.
func TestAnArchivedAccountSaysSo(t *testing.T) {
	app, api := household(t, checking(), putAway("old", "Old Savings"))
	s := open(t, app, api, "/accounts?open=old")
	s.WaitFor("what it is", has(s, "Old Savings holds $75. It is archived"))
	inDrawer(s, "Restore")
	s.WaitFor("the message", has(s, "Account restored"))
	s.WaitFor("the account in use", lacks(s, "It is archived"))
	if stored(t, app, "old").Archived {
		t.Error("it is still archived")
	}
}

// Investments leaves out archived accounts, so an archived investment, retirement or crypto account
// must not offer a Holdings link that leads to "This no longer exists". Restoring it brings the link back.
func TestArchivedInvestmentDoesNotOfferHoldings(t *testing.T) {
	for _, kind := range []domain.AccountType{domain.TypeInvestment, domain.TypeRetirement, domain.TypeCrypto} {
		t.Run(string(kind), func(t *testing.T) {
			archived := asset("inv", "Old Portfolio", kind, 1_000_00)
			archived.Archived = true
			app, api := household(t, checking(), archived)
			s := open(t, app, api, "/accounts?open=inv")
			s.WaitFor("the archived drawer", has(s, "It is archived"))
			if has(s, "Holdings")() {
				t.Errorf("archived %s drawer still offers Holdings link", kind)
			}
			inDrawer(s, "Restore")
			s.WaitFor("restored with Holdings", has(s, "Holdings"))
		})
	}
}

// Debt leaves out archived accounts, so an archived credit card, loan or other debt must not offer
// "See how to pay it off" (which opens Debt to "This no longer exists"). Restoring it brings the link back.
func TestArchivedDebtDoesNotOfferPayoffLink(t *testing.T) {
	for _, kind := range []domain.AccountType{domain.TypeCreditCard, domain.TypeLineOfCredit, domain.TypeLoan, domain.TypePersonalLoan, domain.TypeMortgage, domain.TypeOther} {
		t.Run(string(kind), func(t *testing.T) {
			archived := card("debt", "Old Debt", 500_00)
			archived.Type, archived.Archived = kind, true
			app, api := household(t, checking(), archived)
			s := open(t, app, api, "/accounts?open=debt")
			s.WaitFor("the archived drawer", has(s, "It is archived"))
			if has(s, "See how to pay it off")() {
				t.Errorf("archived %s drawer still offers See how to pay it off", kind)
			}
			inDrawer(s, "Restore")
			s.WaitFor("restored with payoff link", has(s, "See how to pay it off"))
		})
	}
}
