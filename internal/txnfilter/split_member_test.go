// SPDX-License-Identifier: MIT

package txnfilter

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestMemberFilterMatchesSplitLineOwners(t *testing.T) {
	splitOwned := domain.Transaction{
		ID:     "split-owned",
		Amount: money.New(-10_000, "USD"),
		Splits: []domain.CategorySplit{
			{CategoryID: "dining", MemberID: "marcus", Amount: money.New(-3_333, "USD")},
			{CategoryID: "groceries", MemberID: "priya", Amount: money.New(-6_667, "USD")},
		},
	}
	splitInherited := domain.Transaction{
		ID:       "split-inherited",
		MemberID: "marcus",
		Amount:   money.New(-5_000, "USD"),
		Splits: []domain.CategorySplit{
			{CategoryID: "dining", Amount: money.New(-2_000, "USD")},
			{CategoryID: "groceries", MemberID: "priya", Amount: money.New(-3_000, "USD")},
		},
	}
	all := []domain.Transaction{splitOwned, splitInherited}

	if got := Apply(all, Criteria{Member: "marcus"}); len(got) != 2 {
		t.Fatalf("Member=marcus matched %d rows, want 2: %+v", len(got), got)
	}
	if got := Apply(all, Criteria{Member: "priya"}); len(got) != 2 {
		t.Fatalf("Member=priya matched %d rows, want 2: %+v", len(got), got)
	}
	if got := Apply(all, Criteria{Member: UnassignedMemberID}); len(got) != 0 {
		t.Fatalf("Member=unassigned matched %d rows, want 0: %+v", len(got), got)
	}
	if got := (MultiCriteria{Members: []string{"marcus"}}).Filter(all); len(got) != 2 {
		t.Fatalf("MultiCriteria Members=marcus matched %d rows, want 2", len(got))
	}
}
