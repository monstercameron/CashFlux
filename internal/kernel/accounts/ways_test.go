// SPDX-License-Identifier: MIT

package accounts_test

import (
	"slices"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

// "Bank" was offered to households that had named no bank, and put all of their accounts under "No bank named".
func TestOnlyAWayWithTwoGroupsIsOffered(t *testing.T) {
	at := func(id, bank string) domain.Account {
		a := asset(id, id, domain.TypeChecking)
		a.Institution = bank
		return a
	}
	of := func(ids ...string) []domain.AccountGroup {
		return []domain.AccountGroup{{ID: "ours", Name: "Ours", AccountIDs: ids}}
	}
	const kind, bank, group = accounts.ByKind, accounts.ByBank, accounts.ByGroup
	for _, tt := range []struct {
		name     string
		accounts []domain.Account
		groups   []domain.AccountGroup
		ways     []accounts.Grouping
	}{
		{"no account", nil, nil, []accounts.Grouping{kind}},
		{"no bank named", []domain.Account{at("a", ""), at("b", "")}, nil, []accounts.Grouping{kind}},
		{"one bank for all", []domain.Account{at("a", "North"), at("b", "north")}, nil, []accounts.Grouping{kind}},
		{"a bank and none", []domain.Account{at("a", "North"), at("b", "")}, nil, []accounts.Grouping{kind, bank}},
		{"two banks", []domain.Account{at("a", "North"), at("b", "South")}, nil, []accounts.Grouping{kind, bank}},
		{"a group of all", []domain.Account{at("a", ""), at("b", "")}, of("a", "b"), []accounts.Grouping{kind}},
		{"an empty group", []domain.Account{at("a", ""), at("b", "")}, of(), []accounts.Grouping{kind}},
		{"a group of some", []domain.Account{at("a", "North"), at("b", "")}, of("a"), []accounts.Grouping{kind, bank, group}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			f := kerneltest.New(t)
			kerneltest.Seed(t, f, kernel.Accounts, tt.accounts...)
			kerneltest.Seed(t, f, kernel.AccountGroups, tt.groups...)
			api := accounts.New(f.Kernel)
			for _, by := range []accounts.Grouping{kind, bank, group, "colour"} {
				got := page(t, api, accounts.View{By: by})
				if !slices.Equal(got.Ways, tt.ways) {
					t.Errorf("offered are %q, want %q", got.Ways, tt.ways)
				}
				want := by
				if !slices.Contains(tt.ways, by) {
					want = kind
				}
				if got.By != want {
					t.Errorf("asked for %q the page is by %q, want %q", by, got.By, want)
				}
			}
		})
	}
}

// Nobody holds a house: the sum with one in it is what people own.
func TestThePageKnowsWhenAHouseIsInTheSum(t *testing.T) {
	left := asset("left", "Left out", domain.TypeProperty)
	left.ExcludeFromNetWorth = true
	for name, tt := range map[string]struct {
		add  domain.Account
		want bool
	}{
		"a fund":                 {asset("more", "More", domain.TypeInvestment), false},
		"a house":                {asset("more", "House", domain.TypeProperty), true},
		"a car":                  {asset("more", "Car", domain.TypeVehicle), true},
		"a house left out":       {left, false},
		"a house without a rate": {in("ISK", asset("more", "House", domain.TypeProperty), 5), false},
	} {
		f := kerneltest.New(t)
		kerneltest.Seed(t, f, kernel.Accounts, asset("fund", "Fund", domain.TypeInvestment), tt.add)
		if got := page(t, accounts.New(f.Kernel), accounts.View{}).Opening; got.Case != accounts.OnlyOwned || got.HasThings != tt.want {
			t.Errorf("%s: %+v, want %v", name, got, tt.want)
		}
	}
}
