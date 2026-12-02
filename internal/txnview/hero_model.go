// SPDX-License-Identifier: MIT

package txnview

import (
	"math/big"

	"github.com/monstercameron/CashFlux/internal/money"
)

// HeroTone drives the semantic left-accent stripe and status pill on the
// Transactions Status Hero.
type HeroTone string

const (
	HeroTonePositive  HeroTone = "positive"
	HeroToneAttention HeroTone = "attention"
	HeroToneNegative  HeroTone = "negative"
	HeroToneNeutral   HeroTone = "neutral"
)

// CategorySegment is one positive spending category bucket sized as an integer
// percentage of total positive category spending (summing to 100%).
type CategorySegment struct {
	ID      string
	Minor   int64
	Percent int
}

// HeroSummary carries all pure-Go top-line metrics for the Transactions Status
// Hero, keeping view code free of financial arithmetic and tone branching.
type HeroSummary struct {
	Count            int
	Spent            int64
	Income           int64
	Net              int64
	Transferred      int64
	MovedRows        int
	UnpairedRows     int
	Excluded         int
	Unconverted      int
	ReviewCount      int
	SavingsRatePct   int
	HasSavingsRate   bool
	Tone             HeroTone
	CategorySegments []CategorySegment
	TotalSpendCats   int
}

// BuildHeroSummary computes the glanceable Transactions Status Hero model from
// an already-folded View and the household review count.
func BuildHeroSummary(v View, reviewCount int) HeroSummary {
	if reviewCount < 0 {
		reviewCount = 0
	}
	out := HeroSummary{
		Count:        v.Count,
		Spent:        v.Spent,
		Income:       v.Income,
		Net:          v.Net,
		Transferred:  v.Transferred,
		MovedRows:    v.MovedRows,
		UnpairedRows: v.UnpairedRows,
		Excluded:     v.Excluded,
		Unconverted:  v.Unconverted,
		ReviewCount:  reviewCount,
		Tone:         HeroToneNeutral,
	}

	if v.Income > 0 {
		if diff, err := money.Sub(v.Income, v.Spent); err == nil {
			out.HasSavingsRate = true
			out.SavingsRatePct = roundedPercent(diff, v.Income)
		}
	}

	out.CategorySegments, out.TotalSpendCats = buildCategorySegments(v.Categories)

	switch {
	case v.Count == 0:
		out.Tone = HeroToneNeutral
	case v.Net < 0:
		out.Tone = HeroToneNegative
	case v.Unconverted > 0 || v.UnpairedRows > 0:
		out.Tone = HeroToneAttention
	case v.Income > 0 || v.Spent > 0:
		out.Tone = HeroTonePositive
	default:
		out.Tone = HeroToneNeutral
	}
	return out
}

// roundedPercent computes round(num * 100 / denom) using exact integer math
// without int64 multiplication overflow (denom must be > 0).
func roundedPercent(num, denom int64) int {
	neg := num < 0
	n := new(big.Int).SetInt64(num)
	if neg {
		n.Neg(n)
	}
	d := new(big.Int).SetInt64(denom)
	hundred := big.NewInt(100)
	half := new(big.Int).Rsh(d, 1)
	scaled := new(big.Int).Mul(n, hundred)
	scaled.Add(scaled, half)
	q := new(big.Int).Quo(scaled, d)
	if !q.IsInt64() {
		if neg {
			return -999
		}
		return 999
	}
	v := int(q.Int64())
	if neg {
		return -v
	}
	return v
}

// buildCategorySegments converts positive category totals into integer
// percentages summing to 100%, assigning any rounding remainder to the largest
// category so the spending-mix bar fills edge-to-edge cleanly.
func buildCategorySegments(cats []CategoryTotal) ([]CategorySegment, int) {
	var positive []CategoryTotal
	total := new(big.Int)
	for _, c := range cats {
		if c.Minor > 0 {
			positive = append(positive, c)
			total.Add(total, big.NewInt(c.Minor))
		}
	}
	if len(positive) == 0 || total.Sign() <= 0 {
		return nil, 0
	}
	hundred := big.NewInt(100)
	segs := make([]CategorySegment, len(positive))
	sumPct := 0
	largestIdx := 0
	for i, c := range positive {
		scaled := new(big.Int).Mul(big.NewInt(c.Minor), hundred)
		pct := int(new(big.Int).Quo(scaled, total).Int64())
		if pct == 0 {
			pct = 1
		}
		segs[i] = CategorySegment{ID: c.ID, Minor: c.Minor, Percent: pct}
		sumPct += pct
		if c.Minor > positive[largestIdx].Minor {
			largestIdx = i
		}
	}
	if diff := 100 - sumPct; diff != 0 {
		if segs[largestIdx].Percent+diff >= 1 {
			segs[largestIdx].Percent += diff
		}
	}
	return segs, len(positive)
}
