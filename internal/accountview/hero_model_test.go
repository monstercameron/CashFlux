// SPDX-License-Identifier: MIT

package accountview

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/liquidity"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestBuildHeroSummary(t *testing.T) {
	accts := []domain.Account{
		{ID: "a1", Class: domain.ClassAsset, Type: domain.TypeChecking},
		{ID: "a2", Class: domain.ClassAsset, Type: domain.TypeInvestment},
		{ID: "a3", Class: domain.ClassLiability, Type: domain.TypeCreditCard},
		{ID: "a4", Class: domain.ClassAsset, Type: domain.TypeSavings, Archived: true},
	}
	liq := LiquidityView{
		Totals: map[liquidity.Class]int64{
			liquidity.Available:   4773590,
			liquidity.Restricted:  2330000,
			liquidity.Investments: 819000,
			liquidity.Held:        30400000,
		},
	}

	t.Run("positive and current", func(t *testing.T) {
		got := BuildHeroSummary(accts, 0, money.New(14318472, "USD"), money.New(38322590, "USD"), money.New(24004118, "USD"), true, liq)
		if got.Tone != HeroTonePositive || !got.AllUpToDate || got.TotalAccounts != 3 || got.AssetCount != 2 || got.LiabilityCount != 1 || got.UpToDateCount != 3 {
			t.Fatalf("got=%+v", got)
		}
		if got.AvailableCash != 4773590 || got.DebtToAssetPct != 63 {
			t.Fatalf("cash=%d debtPct=%d", got.AvailableCash, got.DebtToAssetPct)
		}
		sum := 0
		for _, s := range got.Segments {
			sum += s.Percent
		}
		if len(got.Segments) != 4 || sum != 100 {
			t.Fatalf("segments=%+v sum=%d", got.Segments, sum)
		}
	})

	t.Run("stale balances trigger attention tone", func(t *testing.T) {
		got := BuildHeroSummary(accts, 2, money.New(100000, "USD"), money.New(120000, "USD"), money.New(20000, "USD"), true, liq)
		if got.Tone != HeroToneAttention || got.AllUpToDate || got.StaleCount != 2 || got.UpToDateCount != 1 {
			t.Fatalf("got=%+v", got)
		}
	})

	t.Run("negative net worth triggers negative tone", func(t *testing.T) {
		got := BuildHeroSummary(accts, 0, money.New(-50000, "USD"), money.New(10000, "USD"), money.New(60000, "USD"), true, liq)
		if got.Tone != HeroToneNegative {
			t.Fatalf("tone=%q want negative", got.Tone)
		}
	})

	t.Run("empty or unknown net worth is neutral", func(t *testing.T) {
		got := BuildHeroSummary(nil, 0, money.Zero("USD"), money.Zero("USD"), money.Zero("USD"), false, LiquidityView{})
		if got.Tone != HeroToneNeutral || len(got.Segments) != 0 {
			t.Fatalf("got=%+v", got)
		}
	})
}
