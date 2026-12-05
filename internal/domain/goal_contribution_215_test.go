// SPDX-License-Identifier: MIT

package domain

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/money"
)

func TestPopLastContributionPreservesOpeningSavings(t *testing.T) {
	now := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	g := Goal{
		ID:            "g1",
		Name:          "Emergency Fund",
		TargetAmount:  money.New(100000, "USD"),
		CurrentAmount: money.New(25000, "USD"),
		Contributions: []GoalContribution{
			{At: now, Amount: money.New(25000, "USD"), Opening: true},
		},
	}

	if g.HasUndoableContribution() {
		t.Fatal("HasUndoableContribution() = true for opening-only goal, want false")
	}
	if _, _, ok := g.PopLastContribution(); ok {
		t.Fatal("PopLastContribution() succeeded on opening-only goal, want ok=false")
	}

	// Add a real $25 contribution after the $250 opening balance.
	g = g.RecordContribution(GoalContribution{At: now.AddDate(0, 0, 5), Amount: money.New(2500, "USD")})
	if !g.HasUndoableContribution() {
		t.Fatal("HasUndoableContribution() = false after real contribution, want true")
	}

	g2, last, ok := g.PopLastContribution()
	if !ok || last.Amount.Amount != 2500 || last.Opening {
		t.Fatalf("PopLastContribution() = (%+v, ok=%v), want $25 non-opening", last, ok)
	}
	if len(g2.Contributions) != 1 || !g2.Contributions[0].Opening || g2.Contributions[0].Amount.Amount != 25000 {
		t.Fatalf("remaining contributions = %+v, want single $250 opening entry", g2.Contributions)
	}
	if g2.HasUndoableContribution() {
		t.Fatal("HasUndoableContribution() = true after undoing only real contribution, want false")
	}
	if _, _, ok := g2.PopLastContribution(); ok {
		t.Fatal("second PopLastContribution() removed opening savings, want ok=false")
	}
}
