// SPDX-License-Identifier: MIT

package budgeting

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
)

var whoseAccounts = []domain.Account{
	{ID: "anas", OwnerID: "ana", Scope: domain.ScopeIndividual},
	{ID: "bens", OwnerID: "ben", Scope: domain.ScopeIndividual},
	{ID: "parts", OwnerID: "ben", OwnershipShares: map[string]int{"ana": 40, "ben": 60}},
	{ID: "added", OwnerID: "ben", Scope: domain.ScopeShared},
	{ID: "joint", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared},
	{ID: "bens-card", Name: "Ben Card", Class: domain.ClassLiability, Type: domain.TypeCreditCard, OwnerID: "ben", Scope: domain.ScopeIndividual},
}

func TestABudgetOfOnePersonCountsOnlyTheirBills(t *testing.T) {
	bens := domain.Budget{ID: "bens", CategoryID: "fun", Scope: domain.ScopeIndividual, OwnerID: "ben"}
	shared := domain.Budget{ID: "shared", CategoryID: "fun", Scope: domain.ScopeShared, OwnerID: domain.GroupOwnerID}
	for name, c := range map[string]struct {
		from, pays string
		isBens     bool
	}{
		"from Ben's account":                      {"bens", "", true},
		"from Ana's account":                      {"anas", "", false},
		"from an account they own together":       {"parts", "", false},
		"from one that Ben shares":                {"added", "", false},
		"from the household's":                    {"joint", "", false},
		"from nowhere":                            {"", "", false},
		"from an account that is gone":            {"gone", "", false},
		"from nowhere, for Ben's card":            {"", "bens-card", true},
		"from Ana's account, for the card of Ben": {"anas", "bens-card", false},
	} {
		bill := domain.Recurring{ID: "b", CategoryID: "fun", Amount: usd(-1799), AccountID: c.from, PaysAccountID: c.pays}
		if got := CountsBill(bens, bill, whoseAccounts, nil); got != c.isBens {
			t.Errorf("%s: Ben's budget counts it: %v, want %v", name, got, c.isBens)
		}
		if !CountsBill(shared, bill, whoseAccounts, nil) {
			t.Errorf("%s: the shared budget does not count it", name)
		}
		bill.CategoryID = "other"
		if CountsBill(shared, bill, whoseAccounts, nil) || !CountsBill(shared, bill, whoseAccounts, map[string]bool{"other": true}) {
			t.Errorf("%s: a category below the one of the budget counts, and no other", name)
		}
		bill.CategoryID, bill.Amount = "fun", usd(1799)
		if CountsBill(shared, bill, whoseAccounts, nil) {
			t.Errorf("%s: money that comes in is no bill", name)
		}
	}
}

// Every bill counts once for all budgets together, and only when one of them counts it.
func TestAllBudgetsTogetherCountWhatOneOfThemCounts(t *testing.T) {
	start, end := mustDate("2026-06-01"), mustDate("2026-07-01")
	bill := func(id, from string, cents int64) domain.Recurring {
		return domain.Recurring{ID: id, Label: id, CategoryID: "fun", AccountID: from, Amount: usd(-cents), Cadence: domain.CadenceMonthly, NextDue: mustDate("2026-06-20")}
	}
	recurring := []domain.Recurring{bill("gym", "bens", 3719), bill("streamly", "anas", 1799), bill("club", "joint", 500)}
	yearly := bill("yearly", "anas", 12000)
	yearly.Cadence, yearly.SmoothIntoBudgets = domain.CadenceYearly, true
	recurring = append(recurring, yearly)
	budget := func(id, owner string) domain.Budget {
		b := domain.Budget{ID: id, CategoryID: "fun", Scope: domain.ScopeIndividual, OwnerID: owner, Period: domain.PeriodMonthly, Limit: usd(9700)}
		if owner == domain.GroupOwnerID {
			b.Scope = domain.ScopeShared
		}
		return b
	}
	bens, anas, shared := budget("bens", "ben"), budget("anas", "ana"), budget("all", domain.GroupOwnerID)
	for name, c := range map[string]struct {
		budgets []domain.Budget
		want    int64
	}{
		"Ben's": {[]domain.Budget{bens}, 3719}, "Ana's": {[]domain.Budget{anas}, 2799}, "both": {[]domain.Budget{bens, anas}, 6518},
		"with a shared one": {[]domain.Budget{bens, shared}, 7018}, "the shared one": {[]domain.Budget{shared}, 7018},
	} {
		got, err := CommittedTogether(c.budgets, recurring, nil, whoseAccounts, usd(100000), start, end, currency.Rates{Base: "USD"}, nil)
		if err != nil || got.Required != usd(c.want) {
			t.Errorf("%s: %v, %v; want %v", name, got.Required, err, usd(c.want))
		}
	}
	// What Ana's yearly bill took is off what is spent only where it was put aside.
	paid := domain.Transaction{ID: "paid", CategoryID: "fun", AccountID: "anas", MemberIDs: []string{"ana"}, Amount: usd(-12000), Date: mustDate("2026-06-20")}
	for name, c := range map[string]struct {
		budgets []domain.Budget
		want    int64
	}{"Ben's": {[]domain.Budget{bens}, 0}, "Ana's": {[]domain.Budget{anas}, 12000}, "both": {[]domain.Budget{bens, anas}, 12000}} {
		got, err := SmoothingLandingTogether(c.budgets, recurring, []domain.Transaction{paid}, whoseAccounts, start, end, "USD", currency.Rates{Base: "USD"})
		if err != nil || got != c.want {
			t.Errorf("%s: %d off, %v; want %d", name, got, err, c.want)
		}
	}
}
