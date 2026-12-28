// SPDX-License-Identifier: MIT

package networth_test

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/networth"
	"github.com/monstercameron/CashFlux/internal/money"
)

// The page of one member counts the accounts in their view, each in full, for every figure on it.
func TestNetWorthOfOneMember(t *testing.T) {
	f, api := empty(t)
	of := func(a domain.Account, owner string, scope domain.Scope) domain.Account {
		a.OwnerID, a.Scope = owner, scope
		return a
	}
	parts := of(owned("parts", domain.TypeSavings, "USD", 4000), "ana", domain.ScopeIndividual)
	parts.OwnershipShares = map[string]int{"ana": 70, "cleo": 30}
	kerneltest.Seed(t, f, kernel.Members, domain.Member{ID: "ben", Name: "Ben"}, domain.Member{ID: "ana", Name: "Ana"}, domain.Member{ID: "cleo", Name: "Cleo"})
	kerneltest.Seed(t, f, kernel.Accounts, parts,
		of(owned("anas", domain.TypeChecking, "USD", 100000), "ana", domain.ScopeIndividual), of(owned("bens", domain.TypeChecking, "USD", 20000), "ben", domain.ScopeIndividual),
		of(owned("bens-yen", domain.TypeChecking, "JPY", 500), "ben", domain.ScopeIndividual), of(owned("joint", domain.TypeChecking, "USD", 7000), domain.GroupOwnerID, domain.ScopeShared),
		of(owed("bens-card", domain.TypeCreditCard, -3000), "ben", domain.ScopeIndividual))
	kerneltest.Seed(t, f, kernel.Transactions,
		entry("ana-first", "anas", on(1, 1), usd(-900)), entry("ben-first", "bens", on(1, 1), usd(-300)), entry("ben-feb", "bens", on(2, 5), usd(-600)),
		entry("joint-feb", "joint", on(2, 6), usd(-1000)), entry("ana-pay", "anas", on(3, 2), usd(5000)))
	for member, want := range map[string]struct {
		name                       string
		net, own, owe, start, cost int64
		accounts                   int
		missing                    []string
	}{
		"":     {"", 133200 - 3000, 133200, 3000, 125200, 1400, 6, []string{"JPY"}},
		"ana":  {"Ana", 114100, 114100, 0, 109100, 950, 3, nil},
		"ben":  {"Ben", 25100 - 3000, 25100, 3000, 22100, 950, 4, []string{"JPY"}},
		"cleo": {"Cleo", 10000, 10000, 0, 10000, 0, 2, nil},
		"gone": {"", 130200, 133200, 3000, 125200, 1400, 6, []string{"JPY"}},
	} {
		page, err := api.Page(t.Context(), networth.View{Months: 1, Adjustment: corrected, MemberID: member})
		if err != nil {
			t.Fatal(err)
		}
		if page.Member != want.name || len(page.Members) != 3 || page.Members[0].Name != "Ana" || page.InUse != want.accounts {
			t.Errorf("%q: %q of %v with %d accounts, want %q with %d", member, page.Member, page.Members, page.InUse, want.name, want.accounts)
		}
		if page.Net.Amount != usd(want.net) || page.Own.Total.Amount != usd(want.own) || page.Owe.Total.Amount != usd(want.owe) || len(page.Net.Missing) != len(want.missing) {
			t.Errorf("%q: %v of %v less %v, want %+v", member, page.Net, page.Own.Total, page.Owe.Total, want)
		}
		if page.Start != usd(want.start) {
			t.Errorf("%q began the month with %v, want %d", member, page.Start, want.start)
		}
		if page.Reserve.Spending.Amount != usd(want.cost) {
			t.Errorf("%q: an average month costs %v, want %d", member, page.Reserve.Spending, want.cost)
		}
		sum := page.Start
		for _, step := range page.Steps {
			sum = money.New(sum.Amount+step.Amount.Amount, "USD")
		}
		change, err := api.Between(t.Context(), networth.Stretch{From: on(3, 1), To: on(3, 18), Adjustment: corrected, MemberID: member})
		if err != nil || sum != page.Net.Amount || change.Start != page.Start || change.End != page.Net.Amount {
			t.Errorf("%q: the steps lead to %v, and the stretch from %v to %v (%v)", member, sum, change.Start, change.End, err)
		}
	}
}
