// SPDX-License-Identifier: MIT

package reports

import (
	"sort"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/ledger"
)

// CategoryTrend is one category's spend across consecutive reporting buckets — the
// data behind a sparkline plus its headline change. Spend holds the absolute
// expense for each bucket in base-currency minor units, oldest first (length ==
// number of buckets); Total is their sum; DeltaPct is the percent change from the
// first bucket to the last, meaningful only when HasDelta is true. CategoryID is
// empty for uncategorized spend; the caller resolves names.
type CategoryTrend struct {
	CategoryID string
	Spend      []int64
	Total      int64
	DeltaPct   int64
	HasDelta   bool
}

// CategoryTrends builds a per-category spend sparkline across the consecutive
// buckets defined by bounds — bucket i is [bounds[i], bounds[i+1]) — oldest first,
// for the "category trends" report. Each category gets one Spend value per bucket
// (absolute expense in the base currency; income and transfers excluded), its
// Total over the window, and the percent change from the first bucket to the last
// so the biggest movers stand out. Categories are sorted by Total descending,
// ties broken by category id for determinism. Fewer than two bounds — and so no
// complete bucket — yields no trends.
func CategoryTrends(txns []domain.Transaction, bounds []time.Time, rates currency.Rates) ([]CategoryTrend, error) {
	n := len(bounds) - 1
	if n < 1 {
		return nil, nil
	}

	byID := map[string][]int64{}
	add := func(id string, i int, amount int64) {
		if byID[id] == nil {
			byID[id] = make([]int64, n)
		}
		byID[id][i] += amount
	}
	err := visitBuckets(txns, bounds, func(i int, t domain.Transaction) error {
		if (!t.IsExpense() && !t.IsMoneyBack()) || !t.CountsInReports() {
			return nil
		}
		if t.HasSplits() {
			for _, line := range t.Splits {
				conv, err := rates.Convert(line.Amount, rates.Base)
				if err != nil {
					return err
				}
				amount, err := conv.NegChecked()
				if err != nil {
					return err
				}
				add(line.CategoryID, i, amount.Amount)
			}
			return nil
		}
		conv, err := rates.Convert(t.Amount, rates.Base)
		if err != nil {
			return err
		}
		amount, err := conv.NegChecked()
		if err != nil {
			return err
		}
		add(t.CategoryID, i, amount.Amount)
		return nil
	})
	if err != nil {
		return nil, err
	}

	out := make([]CategoryTrend, 0, len(byID))
	for id, spend := range byID {
		trend := CategoryTrend{CategoryID: id, Spend: spend}
		for _, amt := range spend {
			trend.Total += amt
		}
		trend.DeltaPct, trend.HasDelta = ledger.PercentChange(trend.Spend[n-1], trend.Spend[0])
		out = append(out, trend)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Total != out[j].Total {
			return out[i].Total > out[j].Total
		}
		return out[i].CategoryID < out[j].CategoryID
	})
	return out, nil
}

// CategoryTrendsSkipping returns a copy of trends whose DeltaPct/HasDelta skip
// an unfinished final bucket at skipIdx. When skipIdx is the last bucket, the
// change compares the last completed bucket to the first; fewer than two
// completed buckets yields HasDelta=false. Inputs are never mutated.
func CategoryTrendsSkipping(trends []CategoryTrend, skipIdx int) []CategoryTrend {
	if len(trends) == 0 {
		return nil
	}
	out := make([]CategoryTrend, len(trends))
	copy(out, trends)
	for i := range out {
		n := len(out[i].Spend)
		if skipIdx == n-1 && n >= 1 {
			if n < 3 {
				out[i].DeltaPct, out[i].HasDelta = 0, false
				continue
			}
			out[i].DeltaPct, out[i].HasDelta = ledger.PercentChange(out[i].Spend[n-2], out[i].Spend[0])
		}
	}
	return out
}
