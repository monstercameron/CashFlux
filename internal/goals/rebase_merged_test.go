// SPDX-License-Identifier: MIT

package goals

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestRebaseMergedSkipsPendingEmptyAndMismatchedBasis(t *testing.T) {
	day := time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)
	before := &domain.Transaction{
		ID: "tx1", AccountID: "chk", Date: day, Amount: money.New(-50_00, "USD"),
		Splits: []domain.CategorySplit{
			{CategoryID: "a", Amount: money.New(-20_00, "USD")},
			{CategoryID: "b", Amount: money.New(-30_00, "USD")},
		},
	}
	after := &domain.Transaction{
		ID: "tx1", AccountID: "chk", Date: day, Amount: money.New(-50_00, "USD"),
		Splits: []domain.CategorySplit{
			{CategoryID: "b", Amount: money.New(-20_00, "USD")},
			{CategoryID: "b", Amount: money.New(-30_00, "USD")},
		},
	}
	matchBasis, err := basisOf(before, "b")
	if err != nil {
		t.Fatal(err)
	}
	afterBasis, err := basisOf(after, "b")
	if err != nil {
		t.Fatal(err)
	}

	s := &spender{
		goals: []domain.Goal{
			{
				ID: "g1", CategoryID: "b", IsSinkingFund: true,
				TargetAmount: money.New(500_00, "USD"), CurrentAmount: money.New(200_00, "USD"),
				Spent: []domain.GoalSpending{
					{TransactionID: "tx1", Day: day, Amount: money.New(30_00, "USD"), Basis: matchBasis},
					{TransactionID: "tx1", Day: day, Amount: money.New(10_00, "USD"), Basis: matchBasis, Pending: true},
					{TransactionID: "tx1", Day: day, Amount: money.New(5_00, "USD"), Basis: ""},
					{TransactionID: "tx1", Day: day, Amount: money.New(9_00, "USD"), Basis: "stale-mismatch-basis"},
				},
			},
		},
		changed:    map[int]bool{},
		categories: map[string]string{"g1": "b"},
		merged:     map[string]string{"a": "b"},
		account:    func(string) bool { return true },
		rates:      currency.Rates{Base: "USD"},
		today:      day,
	}

	if err := s.rebaseMerged(before, after); err != nil {
		t.Fatal(err)
	}
	got := s.goals[0].Spent
	if got[0].Basis != afterBasis {
		t.Errorf("matching entry basis = %q, want %q", got[0].Basis, afterBasis)
	}
	if got[1].Basis != matchBasis {
		t.Errorf("pending entry basis was overwritten: %q, want %q", got[1].Basis, matchBasis)
	}
	if got[2].Basis != "" {
		t.Errorf("empty entry basis was overwritten: %q, want empty", got[2].Basis)
	}
	if got[3].Basis != "stale-mismatch-basis" {
		t.Errorf("mismatched entry basis was overwritten: %q, want %q", got[3].Basis, "stale-mismatch-basis")
	}
}
