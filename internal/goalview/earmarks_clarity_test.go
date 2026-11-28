// SPDX-License-Identifier: MIT

package goalview

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestBuildLiquidBreakdownExcludesHeldAssetsFromRatio(t *testing.T) {
	v := EarmarkView{
		TotalBalance:  money.New(38322590, "USD"),
		Held:          money.New(33549000, "USD"),
		TotalReserved: money.New(750000, "USD"),
		Free:          money.New(4023590, "USD"),
	}
	b := BuildLiquidBreakdown(v)
	if b.LiquidTotal.Amount != 4773590 {
		t.Fatalf("LiquidTotal = %d, want 4773590", b.LiquidTotal.Amount)
	}
	if b.Reserved.Amount+b.Free.Amount != b.LiquidTotal.Amount {
		t.Fatalf("Reserved (%d) + Free (%d) != LiquidTotal (%d)", b.Reserved.Amount, b.Free.Amount, b.LiquidTotal.Amount)
	}
	// 7500 / 47735.90 ≈ 15.7% → 15%
	if b.ReservedLiquidPct < 15 || b.ReservedLiquidPct > 16 {
		t.Fatalf("ReservedLiquidPct = %d, want 15 or 16", b.ReservedLiquidPct)
	}
}

func TestBuildLiquidBreakdownZeroAndOverbookedClamps(t *testing.T) {
	zero := BuildLiquidBreakdown(EarmarkView{TotalBalance: money.New(10000, "USD"), Free: money.New(10000, "USD")})
	if zero.ReservedLiquidPct != 0 || zero.LiquidTotal.Amount != 10000 {
		t.Fatalf("zero breakdown = %+v", zero)
	}
	over := BuildLiquidBreakdown(EarmarkView{
		TotalBalance:  money.New(5000, "USD"),
		TotalReserved: money.New(9000, "USD"),
		Free:          money.New(-4000, "USD"),
	})
	if over.ReservedLiquidPct != 100 {
		t.Fatalf("overbooked ReservedLiquidPct = %d, want 100", over.ReservedLiquidPct)
	}
}

func TestAccountClaimsByIDGroupsNonZeroAllocations(t *testing.T) {
	goals := []domain.Goal{
		{
			ID: "g1", Name: "Baby fund",
			Allocations: []domain.GoalAllocation{
				{AccountID: "chk", Amount: money.New(200000, "USD")},
				{AccountID: "sav", Amount: money.New(300000, "USD")},
			},
		},
		{
			ID: "g2", Name: "Emergency fund",
			Allocations: []domain.GoalAllocation{
				{AccountID: "sav", Amount: money.New(250000, "USD")},
				{AccountID: "sav", Amount: money.New(0, "USD")},
			},
		},
	}
	claims := AccountClaimsByID(goals)
	if len(claims["chk"]) != 1 || claims["chk"][0].GoalName != "Baby fund" {
		t.Fatalf("chk claims = %+v", claims["chk"])
	}
	if len(claims["sav"]) != 2 || claims["sav"][0].GoalName != "Baby fund" || claims["sav"][1].GoalName != "Emergency fund" {
		t.Fatalf("sav claims = %+v", claims["sav"])
	}
}
