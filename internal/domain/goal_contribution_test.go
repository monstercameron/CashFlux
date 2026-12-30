// SPDX-License-Identifier: MIT

package domain

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/money"
)

func contrib(minor int64, txn string) GoalContribution {
	return GoalContribution{Amount: money.New(minor, "USD"), TxnID: txn, At: time.Unix(minor, 0)}
}

func TestRecordAndPopContribution(t *testing.T) {
	var g Goal
	g = g.RecordContribution(contrib(100, ""))
	g = g.RecordContribution(contrib(200, "tx2"))
	if len(g.Contributions) != 2 {
		t.Fatalf("len = %d, want 2", len(g.Contributions))
	}

	g2, last, ok := g.PopLastContribution()
	if !ok {
		t.Fatal("expected a contribution to pop")
	}
	if last.Amount.Amount != 200 || last.TxnID != "tx2" {
		t.Errorf("popped %+v, want amount 200 / txn tx2", last)
	}
	if len(g2.Contributions) != 1 {
		t.Errorf("after pop len = %d, want 1", len(g2.Contributions))
	}
	// Original is not mutated (value semantics / copy-on-write).
	if len(g.Contributions) != 2 {
		t.Errorf("original mutated: len = %d, want 2", len(g.Contributions))
	}

	// Popping down to empty then once more is a safe no-op.
	g3, _, _ := g2.PopLastContribution()
	if _, _, ok := g3.PopLastContribution(); ok {
		t.Error("popping an empty log should return ok=false")
	}
}

// The latest month keeps all its entries, and earlier ones are added up as soon as there are many.
func TestRecordContributionCap(t *testing.T) {
	var g Goal
	entry := func(month time.Month, amount int64) GoalContribution {
		c := contrib(amount, "")
		c.At = time.Date(2026, month, 3, 0, 0, 0, 0, time.UTC)
		return c
	}
	for i := range MaxGoalContributions {
		g = g.RecordContribution(entry(5, int64(i)))
	}
	for i := range MaxGoalContributions + 10 {
		g = g.RecordContribution(entry(6, int64(1000+i)))
	}
	if len(g.Contributions) != MaxGoalContributions+10 || g.Contributions[0].Amount.Amount != 1000 {
		t.Errorf("%d entries, the first is %v", len(g.Contributions), g.Contributions[0].Amount)
	}
	if len(g.ContributionHistory) != 1 || g.ContributionHistory[0].Count != MaxGoalContributions || g.ContributionHistory[0].Amount.Amount != 49*25 {
		t.Errorf("May is %+v", g.ContributionHistory)
	}
	if g = g.RecordContribution(entry(7, 1)); len(g.Contributions) != MaxGoalContributions || len(g.ContributionHistory) != 2 {
		t.Errorf("in July %d entries and %+v", len(g.Contributions), g.ContributionHistory)
	}
}
