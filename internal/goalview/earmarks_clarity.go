// SPDX-License-Identifier: MIT

package goalview

import (
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// LiquidBreakdown expresses the earmark money map over spendable liquid cash
// (TotalBalance minus Held property/investments), so the three headline numbers
// add up cleanly: LiquidTotal = Reserved + Free.
type LiquidBreakdown struct {
	LiquidTotal       money.Money
	Reserved          money.Money
	Free              money.Money
	Held              money.Money
	ReservedLiquidPct int
}

// BuildLiquidBreakdown computes the plain-English liquid cash split from an
// already-built EarmarkView without modifying its underlying accounting.
func BuildLiquidBreakdown(v EarmarkView) LiquidBreakdown {
	base := v.TotalBalance.Currency
	if base == "" {
		base = "USD"
	}
	liquidAmt := v.TotalBalance.Amount - v.Held.Amount
	if liquidAmt < 0 {
		liquidAmt = 0
	}
	pct := 0
	if v.TotalReserved.Amount > 0 && liquidAmt > 0 {
		pct = sharePercent(v.TotalReserved.Amount, liquidAmt)
		if pct == 0 {
			pct = 1
		}
		if pct > 100 {
			pct = 100
		}
	} else if v.TotalReserved.Amount > 0 && liquidAmt == 0 {
		pct = 100
	}
	return LiquidBreakdown{
		LiquidTotal:       money.New(liquidAmt, base),
		Reserved:          v.TotalReserved,
		Free:              v.Free,
		Held:              v.Held,
		ReservedLiquidPct: pct,
	}
}

// AccountGoalClaim names one goal's reservation against a specific account.
type AccountGoalClaim struct {
	GoalID   string
	GoalName string
	Amount   money.Money
}

// AccountClaimsByID groups each goal's earmarks by AccountID in goal order so
// each account card can show which goals reserved its cash.
func AccountClaimsByID(goals []domain.Goal) map[string][]AccountGoalClaim {
	out := make(map[string][]AccountGoalClaim)
	for _, g := range goals {
		for _, al := range g.Allocations {
			if al.Amount.Amount <= 0 || al.AccountID == "" {
				continue
			}
			out[al.AccountID] = append(out[al.AccountID], AccountGoalClaim{
				GoalID:   g.ID,
				GoalName: g.Name,
				Amount:   al.Amount,
			})
		}
	}
	return out
}
