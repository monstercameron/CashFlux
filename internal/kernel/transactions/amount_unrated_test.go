// SPDX-License-Identifier: MIT

package transactions_test

import (
	"slices"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/money"
)

// TestAmountFilterReportsUnratedEntries checks that entries hidden by Min or Max because they lack
// an exchange rate are reported as ConcernUncompared (including when nothing else matches, and
// deduplicated across transfer legs).
func TestAmountFilterReportsUnratedEntries(t *testing.T) {
	f, api := household(t)
	kerneltest.Seed(t, f, kernel.Accounts,
		domain.Account{ID: "chf", Name: "Swiss", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "CHF"},
		domain.Account{ID: "chf2", Name: "Swiss Savings", Class: domain.ClassAsset, Type: domain.TypeSavings, Currency: "CHF"},
	)
	out := domain.Transaction{ID: "chf-t-out", AccountID: "chf", TransferAccountID: "chf2", TransferGroupID: "g1", Date: day(5), Amount: money.New(-20_00, "CHF")}
	in := out
	in.ID, in.AccountID, in.TransferAccountID, in.Amount = "chf-t-in", "chf2", "chf", money.New(20_00, "CHF")
	kerneltest.Seed(t, f, kernel.Transactions,
		domain.Transaction{ID: "chf-1", AccountID: "chf", Date: day(4), Payee: "Alps", CategoryID: "fun", Amount: money.New(-50_00, "CHF")},
		out, in,
	)
	one := usd(1_00)
	p := page(t, api, transactions.View{AccountIDs: []string{"chf"}, Min: &one})
	if p.Count != 0 {
		t.Errorf("Count = %d, want 0", p.Count)
	}
	found := false
	for _, c := range p.Concerns {
		if c.Kind == transactions.ConcernUncompared {
			found = true
			if c.Count != 2 || !slices.Equal(c.Missing, []string{"CHF"}) {
				t.Errorf("ConcernUncompared = %+v, want Count=2 Missing=[CHF]", c)
			}
		}
	}
	if !found {
		t.Fatalf("Concerns = %+v, want ConcernUncompared", p.Concerns)
	}
	// Without an account filter, household's own CHF entry ("ski") plus chf-1 plus the deduplicated
	// CHF transfer totals 3, not 4.
	allChf := page(t, api, transactions.View{Min: &one})
	if !slices.ContainsFunc(allChf.Concerns, func(c transactions.Concern) bool { return c.Kind == transactions.ConcernUncompared && c.Count == 3 }) {
		t.Errorf("unfiltered Concerns = %+v, want ConcernUncompared Count=3 (transfer deduplicated)", allChf.Concerns)
	}
	// Searching with Min also reports ConcernUncompared.
	ps := page(t, api, transactions.View{AccountIDs: []string{"chf"}, Search: "Alps", Min: &one})
	if !slices.ContainsFunc(ps.Concerns, func(c transactions.Concern) bool { return c.Kind == transactions.ConcernUncompared && c.Count == 1 }) {
		t.Errorf("search Concerns = %+v, want ConcernUncompared Count=1", ps.Concerns)
	}
}
