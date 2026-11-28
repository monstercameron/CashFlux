// SPDX-License-Identifier: MIT

package accountview

import (
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/liquidity"
	"github.com/monstercameron/CashFlux/internal/money"
)

// HeroTone drives the semantic left-accent stripe and status pill on the
// Accounts page Status Hero.
type HeroTone string

const (
	HeroTonePositive  HeroTone = "positive"
	HeroToneAttention HeroTone = "attention"
	HeroToneNegative  HeroTone = "negative"
	HeroToneNeutral   HeroTone = "neutral"
)

// LiquiditySegment is one non-empty positive asset bucket sized as an integer
// percentage of total positive asset buckets (summing to 100%).
type LiquiditySegment struct {
	Class   liquidity.Class
	Amount  int64
	Percent int
}

// HeroSummary carries all pure-Go top-line metrics for the Accounts Status Hero.
type HeroSummary struct {
	TotalAccounts  int
	AssetCount     int
	LiabilityCount int
	StaleCount     int
	UpToDateCount  int
	AvailableCash  int64
	DebtToAssetPct int
	Segments       []LiquiditySegment
	Tone           HeroTone
	AllUpToDate    bool
}

// BuildHeroSummary computes the Accounts Status Hero counts, asset-mix segments,
// debt-to-asset ratio, and semantic tone purely from domain state.
func BuildHeroSummary(accounts []domain.Account, staleCount int, net, assets, liabilities money.Money, netKnown bool, liq LiquidityView) HeroSummary {
	var out HeroSummary
	for _, a := range accounts {
		if a.Archived {
			continue
		}
		out.TotalAccounts++
		if a.Class == domain.ClassLiability {
			out.LiabilityCount++
		} else {
			out.AssetCount++
		}
	}
	if staleCount < 0 {
		staleCount = 0
	}
	if staleCount > out.TotalAccounts {
		staleCount = out.TotalAccounts
	}
	out.StaleCount = staleCount
	out.UpToDateCount = out.TotalAccounts - staleCount
	out.AllUpToDate = out.TotalAccounts > 0 && out.StaleCount == 0
	out.AvailableCash = liq.Totals[liquidity.Available]

	if netKnown && assets.Amount > 0 && liabilities.Amount > 0 {
		out.DebtToAssetPct = int((liabilities.Amount*100 + assets.Amount/2) / assets.Amount)
	}

	out.Segments = buildLiquiditySegments(liq)

	switch {
	case out.TotalAccounts == 0 || !netKnown:
		out.Tone = HeroToneNeutral
	case net.Amount < 0:
		out.Tone = HeroToneNegative
	case out.StaleCount > 0 || liq.Incomplete:
		out.Tone = HeroToneAttention
	default:
		out.Tone = HeroTonePositive
	}
	return out
}

// buildLiquiditySegments turns positive liquidity buckets into integer
// percentages summing to 100% (largest-remainder style adjustment on the
// largest bucket so the bar always fills edge-to-edge cleanly).
func buildLiquiditySegments(liq LiquidityView) []LiquiditySegment {
	buckets := liq.Buckets()
	var positive []Bucket
	var total int64
	for _, b := range buckets {
		if b.Amount > 0 {
			positive = append(positive, b)
			total += b.Amount
		}
	}
	if total <= 0 || len(positive) == 0 {
		return nil
	}
	segs := make([]LiquiditySegment, len(positive))
	sumPct := 0
	maxIdx := 0
	for i, b := range positive {
		pct := int((b.Amount*100 + total/2) / total)
		if pct == 0 {
			pct = 1
		}
		segs[i] = LiquiditySegment{
			Class:   b.Class,
			Amount:  b.Amount,
			Percent: pct,
		}
		sumPct += pct
		if b.Amount > positive[maxIdx].Amount {
			maxIdx = i
		}
	}
	if sumPct != 100 {
		diff := 100 - sumPct
		if segs[maxIdx].Percent+diff >= 1 {
			segs[maxIdx].Percent += diff
		}
	}
	return segs
}
