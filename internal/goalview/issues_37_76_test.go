// SPDX-License-Identifier: MIT

package goalview

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestOverallPctIncludesEarmarkedFunds(t *testing.T) {
	now := time.Date(2026, time.November, 29, 0, 0, 0, 0, time.UTC)
	in := Input{
		Goals: []domain.Goal{{
			ID:            "g1",
			Name:          "Baby fund",
			TargetAmount:  money.New(100_000, "USD"),
			CurrentAmount: money.New(25_000, "USD"),
			Allocations:   []domain.GoalAllocation{{AccountID: "a1", Amount: money.New(15_000, "USD")}},
		}},
		Accounts: []domain.Account{{ID: "a1", Name: "Savings", Class: domain.ClassAsset, Currency: "USD", OpeningBalance: money.New(50_000, "USD")}},
		Base:     "USD",
		Rates:    currency.Rates{Base: "USD"},
		Now:      now,
	}
	v := Build(in)
	if v.FundedTotal.Amount != 40_000 || v.OverallPct != 40 {
		t.Fatalf("FundedTotal=%+v OverallPct=%d, want 40000 and 40%%", v.FundedTotal, v.OverallPct)
	}
}

func TestAllocationDraftPrefillsExistingEarmarksAndDetectsMismatch(t *testing.T) {
	acc := domain.Account{ID: "a1", Name: "Savings", Class: domain.ClassAsset, Currency: "USD", OpeningBalance: money.New(200_000, "USD")}
	g := domain.Goal{
		ID:            "g1",
		TargetAmount:  money.New(100_000, "USD"),
		CurrentAmount: money.New(12_000, "USD"),
		Allocations:   []domain.GoalAllocation{{AccountID: "a1", Amount: money.New(50_000, "USD")}},
	}
	d := BuildAllocationDraft(g, []domain.Goal{g}, []domain.Account{acc}, map[string]money.Money{"a1": money.New(200_000, "USD")}, currency.Rates{Base: "USD"})
	if !d.PrefillKnown || d.Prefill.Amount != 50_000 {
		t.Fatalf("Prefill = %+v (known=%v), want $500.00 existing earmark", d.Prefill, d.PrefillKnown)
	}
	desired, current, mismatch := d.PendingTotalMismatch("600.00", true, nil)
	if !mismatch || desired.Amount != 60_000 || current.Amount != 50_000 {
		t.Fatalf("PendingTotalMismatch = (%+v, %+v, %v), want mismatch 60000 vs 50000", desired, current, mismatch)
	}
}
