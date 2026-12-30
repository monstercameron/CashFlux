// SPDX-License-Identifier: MIT

package transactions_test

import (
	"slices"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
)

func TestReviewMerchantSetsForHouseholdAndSortsHouseholdAmongKnownOwners(t *testing.T) {
	f, api := household(t)
	kerneltest.Seed(t, f, kernel.Members, domain.Member{ID: "a", Name: "Sam"}, domain.Member{ID: "b", Name: "Alex"})
	kerneltest.Seed(t, f, kernel.Accounts, domain.Account{ID: "own", Name: "Own", OwnerID: "b", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD"})
	add := func(id, payee string, who []string) {
		tx := spent(id, payee, "", day(12), 10_00)
		tx.AccountID, tx.MemberIDs = "own", who
		kerneltest.Seed(t, f, kernel.Transactions, tx)
	}
	add("for-sam", "Sam Shop", []string{"a"})
	add("for-both", "Both Shop", []string{"a", domain.GroupOwnerID})
	add("for-house", "House Shop", []string{domain.GroupOwnerID})
	add("for-owner", "Owner Shop", nil)

	r, err := api.Review(t.Context(), transactions.View{Table: true, Sort: transactions.SortMember})
	if err != nil {
		t.Fatal(err)
	}
	byPayee := map[string]transactions.Merchant{}
	order := make([]string, 0, len(r.Rows))
	for _, row := range r.Rows {
		byPayee[row.Payee] = row.Merchant
		order = append(order, row.Payee)
	}
	for _, tc := range []struct {
		payee     string
		wantNames []string
		wantOther bool
		wantHouse bool
	}{
		{"Sam Shop", []string{"Sam"}, true, false},
		{"Both Shop", []string{"Sam"}, true, true},
		{"House Shop", nil, true, true},
		{"Owner Shop", nil, false, false},
	} {
		m, ok := byPayee[tc.payee]
		if !ok {
			t.Fatalf("missing %s in review rows", tc.payee)
		}
		if m.ForOthers != tc.wantOther || m.ForHousehold != tc.wantHouse {
			t.Errorf("%s: ForOthers=%v ForHousehold=%v, want %v %v", tc.payee, m.ForOthers, m.ForHousehold, tc.wantOther, tc.wantHouse)
		}
		if len(m.Members) != len(tc.wantNames) {
			t.Errorf("%s: Members=%q, want %q", tc.payee, m.Members, tc.wantNames)
		}
	}
	// Household-only must sort among known owners (first three), ahead of Owner Shop and other rows for nobody.
	wantFirst := []string{"House Shop", "Sam Shop", "Both Shop"}
	if len(order) < 4 || !slices.Equal(order[:3], wantFirst) {
		t.Errorf("review SortMember order = %q, want prefix %q", order, wantFirst)
	}
	if idx := slices.Index(order, "Owner Shop"); idx < 3 {
		t.Errorf("review SortMember placed Owner Shop at %d, want >= 3 (%q)", idx, order)
	}

	// Main table SortMember must keep the same order ascending and reverse cleanly descending,
	// with Owner Shop remaining after all known owners either way.
	for _, tc := range []struct {
		down bool
		want []string
	}{
		{false, []string{"House Shop", "Sam Shop", "Both Shop"}},
		{true, []string{"Both Shop", "Sam Shop", "House Shop"}},
	} {
		p, err := api.Page(t.Context(), transactions.View{Table: true, Sort: transactions.SortMember, Down: tc.down})
		if err != nil {
			t.Fatal(err)
		}
		var pageOrder []string
		for _, g := range p.Groups {
			for _, row := range g.Rows {
				pageOrder = append(pageOrder, row.Payee)
			}
		}
		if len(pageOrder) < 4 || !slices.Equal(pageOrder[:3], tc.want) {
			t.Errorf("page SortMember down=%v order = %q, want prefix %q", tc.down, pageOrder, tc.want)
		}
		if idx := slices.Index(pageOrder, "Owner Shop"); idx < 3 {
			t.Errorf("page SortMember down=%v placed Owner Shop at %d, want >= 3 (%q)", tc.down, idx, pageOrder)
		}
	}
}
