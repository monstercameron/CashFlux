// SPDX-License-Identifier: MIT

package budgeting

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// A payment of $100.00 with the tag "trip" is split: $20.00 are Ann's, $30.00 Ben's and $50.00 nobody's. Each counts their own in a
// budget for the tag, as in one for the category. It was all or nothing: $100.00 for whose account it was, and $0.00 for the other.
func TestATagTakesThePlaceOfTheCategoryAndNotOfThePerson(t *testing.T) {
	rates := currency.Rates{Base: "USD"}
	start, end := day(2026, 5, 1), day(2026, 6, 1)
	line := func(category, member string, amount int64) domain.CategorySplit {
		return domain.CategorySplit{CategoryID: category, MemberID: member, Amount: money.New(-amount, "USD")}
	}
	for owner, want := range map[string]map[string]int64{"ann": {"ann": 70_00, "ben": 30_00}, "": {"ann": 20_00, "ben": 30_00}} {
		paid := domain.Transaction{ID: "t", Date: day(2026, 5, 10), Amount: money.New(-100_00, "USD"), Tags: []string{"trip"},
			Splits: []domain.CategorySplit{line("food", "ann", 20_00), line("fun", "ben", 30_00), line("food", "", 50_00)}}
		if owner != "" {
			paid.MemberID = owner
		}
		ledger := NettedLedger{paid}
		var both []domain.Budget
		for _, member := range []string{"ann", "ben"} {
			b := domain.Budget{ID: member, OwnerID: member, Scope: domain.ScopeIndividual, TrackedTags: []string{"trip"}, Period: domain.PeriodMonthly, Limit: money.New(1, "USD")}
			both = append(both, b)
			spent, err := Spent(b, ledger, start, end, rates)
			if err != nil || spent.Amount != want[member] {
				t.Errorf("owner %q: %s spent %v (%v), want %d", owner, member, spent, err, want[member])
			}
			slices, err := CompositionSlices(b, ledger, start, end, rates, nil)
			sum := int64(0)
			for _, slice := range slices {
				if sum += slice.Amount.Amount; slice.CategoryID != "food" && slice.CategoryID != "fun" {
					t.Errorf("owner %q: %s has a part in %q", owner, member, slice.CategoryID)
				}
			}
			if err != nil || sum != want[member] {
				t.Errorf("owner %q: the parts of %s are %+v (%v), want %d", owner, member, slices, err, want[member])
			}
			counted := int64(0)
			for i := range paid.Splits {
				if CountsLine(b, paid, paid.Splits[i], domain.Account{}, nil) {
					counted -= paid.Splits[i].Amount.Amount
				}
			}
			if counted != want[member] {
				t.Errorf("owner %q: the lines of %s are %d, want %d", owner, member, counted, want[member])
			}
			if n := len(Contributing(b, ledger, start, end, nil)); n != 1 {
				t.Errorf("owner %q: %s has %d payments, want 1", owner, member, n)
			}
		}
		parts, _, issues := PrepareSpendUnion(nil, both).AttributedContribution(paid)
		if parts["ann"].Amount != want["ann"] || parts["ben"].Amount != want["ben"] || len(issues) > 0 {
			t.Errorf("owner %q: together %v (%v), want %v", owner, parts, issues, want)
		}
		// One for everybody still counts all of it, once.
		all := domain.Budget{ID: "all", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, TrackedTags: []string{"trip"}, Period: domain.PeriodMonthly, Limit: money.New(1, "USD")}
		if sum, _, _ := PrepareSpendUnion(nil, append(both, all)).Contribution(paid); sum.Amount != 100_00 {
			t.Errorf("owner %q: all budgets together count %v, want 100.00", owner, sum)
		}
		shares, err := AttributeByMember(all, ledger, start, end, rates, nil)
		got := map[string]int64{}
		for _, share := range shares {
			got[share.MemberID] = share.Spent.Amount
		}
		if err != nil || got["ann"] != want["ann"] || got["ben"] != 30_00 {
			t.Errorf("owner %q: by person %v (%v), want %v", owner, got, err, want)
		}
	}
}
