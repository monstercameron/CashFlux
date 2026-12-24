// SPDX-License-Identifier: MIT

package reports

import (
	"fmt"
	"sort"

	"github.com/monstercameron/CashFlux/internal/money"
)

// This file holds the pure computations behind the Annual Review report: the
// year-level roll-ups (months in the red, seasonal extremes), the per-$100
// income breakdown that accompanies the money-flow diagram, and the trim-target
// suggestions the plan section turns into dollar-quantified actions. All logic
// is platform-independent and table-tested on native Go.

// MonthsNegative counts the periods whose net (income − expense) was negative —
// the "months in the red" figure the problem-spots section reports. Periods with
// zero activity (no income AND no expense) are skipped so an empty leading month
// doesn't read as overspending.
func MonthsNegative(flows []PeriodFlow) int {
	n := 0
	for _, f := range flows {
		if f.Income == 0 && f.Expense == 0 {
			continue
		}
		if f.Net() < 0 {
			n++
		}
	}
	return n
}

// SeasonalExtremes returns the indices of the highest- and lowest-spending
// periods in flows (by Expense), skipping zero-activity periods. ok is false
// when fewer than two periods carry any activity — a single month has no
// seasonality to report.
func SeasonalExtremes(flows []PeriodFlow) (hiIdx, loIdx int, ok bool) {
	return SeasonalExtremesSkipping(flows, -1)
}

// SeasonalExtremesSkipping is SeasonalExtremes with one period excluded from
// the ranking — the IN-PROGRESS month. Seventeen days of July always ranks as
// the year's "lightest month" against eleven complete months (QA CF-23), so
// the caller passes the partial period's index (or -1 for none) and it never
// competes.
func SeasonalExtremesSkipping(flows []PeriodFlow, skipIdx int) (hiIdx, loIdx int, ok bool) {
	hiIdx, loIdx = -1, -1
	active := 0
	for i, f := range flows {
		if i == skipIdx {
			continue
		}
		if f.Income == 0 && f.Expense == 0 {
			continue
		}
		active++
		if hiIdx == -1 || f.Expense > flows[hiIdx].Expense {
			hiIdx = i
		}
		if loIdx == -1 || f.Expense < flows[loIdx].Expense {
			loIdx = i
		}
	}
	if active < 2 || hiIdx == loIdx {
		return -1, -1, false
	}
	return hiIdx, loIdx, true
}

// Per100Row is one line of the "where each $100 of income went" table: a
// category's share of income expressed in whole dollars-per-hundred (Cents100
// carries the remainder ×100 for one-decimal display, e.g. 12.5 → Per100=12,
// Cents100=5).
type Per100Row struct {
	CategoryID  string
	AmountMinor int64
	Per100      int64 // whole units of each 100 income units
	Tenths      int64 // first decimal digit (0-9) for "12.5" style display
}

// Per100 expresses the top n spending categories (rows are SpendingByCategory
// output, absolute minor units) as shares of each 100 units of income. Rows
// beyond n are folded into a synthetic row with CategoryID "" appended LAST
// regardless of size (callers label it "everything else"). Income ≤ 0 or no
// spending yields nil.
func Per100(rows []CategorySpend, incomeMinor int64, n int) []Per100Row {
	out, err := Per100Checked(rows, incomeMinor, n)
	if err != nil {
		return nil
	}
	return out
}

// Per100Checked is Per100 with explicit overflow errors. It returns no partial
// rows when a magnitude, folded remainder, or displayed share is unrepresentable.
func Per100Checked(rows []CategorySpend, incomeMinor int64, n int) ([]Per100Row, error) {
	if incomeMinor <= 0 || len(rows) == 0 || n <= 0 {
		return nil, nil
	}
	share := func(amt int64) (int64, int64, error) {
		// per-100 with one decimal: amt/income × 100 → ×10 for the tenths digit.
		scaled, err := money.MulDiv(amt, 1000, incomeMinor, money.RoundTowardZero)
		if err != nil {
			return 0, 0, fmt.Errorf("reports: per-100 share: %w", err)
		}
		return scaled / 10, scaled % 10, nil
	}
	capacity := min(n, len(rows)) + 1
	out := make([]Per100Row, 0, capacity)
	var restMinor int64
	for i, r := range rows {
		a, err := money.Abs(r.Amount)
		if err != nil {
			return nil, fmt.Errorf("reports: per-100 category %q magnitude: %w", r.CategoryID, err)
		}
		if a == 0 {
			continue
		}
		if i < n {
			p, t, err := share(a)
			if err != nil {
				return nil, fmt.Errorf("reports: per-100 category %q: %w", r.CategoryID, err)
			}
			out = append(out, Per100Row{CategoryID: r.CategoryID, AmountMinor: a, Per100: p, Tenths: t})
		} else {
			restMinor, err = money.Add(restMinor, a)
			if err != nil {
				return nil, fmt.Errorf("reports: per-100 everything-else total: %w", err)
			}
		}
	}
	if restMinor > 0 {
		p, t, err := share(restMinor)
		if err != nil {
			return nil, fmt.Errorf("reports: per-100 everything-else share: %w", err)
		}
		out = append(out, Per100Row{CategoryID: "", AmountMinor: restMinor, Per100: p, Tenths: t})
	}
	if len(out) == 0 {
		return nil, nil
	}
	return out, nil
}

// PositiveSavingsPer100 reports positive net savings as whole units and tenths
// out of each 100 units of positive income. ok is false when there is no
// positive income or savings. Arithmetic overflow is returned as an error.
func PositiveSavingsPer100(incomeMinor, expenseMinor int64) (whole, tenths int64, ok bool, err error) {
	if incomeMinor <= 0 {
		return 0, 0, false, nil
	}
	saved, err := money.Sub(incomeMinor, expenseMinor)
	if err != nil {
		return 0, 0, false, fmt.Errorf("reports: positive savings: %w", err)
	}
	if saved <= 0 {
		return 0, 0, false, nil
	}
	scaled, err := money.MulDiv(saved, 1000, incomeMinor, money.RoundTowardZero)
	if err != nil {
		return 0, 0, false, fmt.Errorf("reports: positive savings share: %w", err)
	}
	return scaled / 10, scaled % 10, true, nil
}

// AllocatePer100Checked apportions 100 units of income across the top n
// spending categories (rows beyond n fold into CategoryID "") and positive net
// savings using largest remainders (Hamilton's method). When decimals > 0 the
// shares are apportioned in tenths (1000 tenths = 100.0) so displayed rows sum
// exactly to 100.0; when decimals == 0 they are apportioned in whole units so
// displayed rows sum to 100. When spending exceeds income (or incomeMinor <= 0),
// no savings row is returned and each spending row is rounded half-away-from-zero
// against income so overspent periods can exceed 100.
func AllocatePer100Checked(rows []CategorySpend, incomeMinor, expenseMinor int64, n, decimals int) (cats []Per100Row, savings Per100Row, hasSavings bool, err error) {
	if incomeMinor <= 0 || n < 0 {
		return nil, Per100Row{}, false, nil
	}
	totalUnits := int64(1000)
	if decimals == 0 {
		totalUnits = 100
	}
	splitShare := func(units int64) (whole, tenths int64) {
		if decimals == 0 {
			return units, 0
		}
		return units / 10, units % 10
	}
	saved, err := money.Sub(incomeMinor, expenseMinor)
	if err != nil {
		return nil, Per100Row{}, false, fmt.Errorf("reports: per-100 savings: %w", err)
	}
	capacity := min(n, len(rows)) + 1
	cats = make([]Per100Row, 0, capacity)
	var restMinor, totalSpend int64
	for i, r := range rows {
		a, absErr := money.Abs(r.Amount)
		if absErr != nil {
			return nil, Per100Row{}, false, fmt.Errorf("reports: per-100 category %q magnitude: %w", r.CategoryID, absErr)
		}
		if a == 0 {
			continue
		}
		totalSpend, err = money.Add(totalSpend, a)
		if err != nil {
			return nil, Per100Row{}, false, fmt.Errorf("reports: per-100 total spend: %w", err)
		}
		if i < n {
			cats = append(cats, Per100Row{CategoryID: r.CategoryID, AmountMinor: a})
		} else {
			restMinor, err = money.Add(restMinor, a)
			if err != nil {
				return nil, Per100Row{}, false, fmt.Errorf("reports: per-100 everything-else total: %w", err)
			}
		}
	}
	if restMinor > 0 {
		cats = append(cats, Per100Row{CategoryID: "", AmountMinor: restMinor})
	}
	if saved > 0 {
		hasSavings = true
		savings = Per100Row{AmountMinor: saved}
	}
	// When spending does not exceed income, allocate exact units via Hamilton's
	// method so categories + rest + savings add up to 100 (or 100.0).
	if totalSpend <= incomeMinor {
		weights := make([]int64, 0, len(cats)+2)
		for _, c := range cats {
			weights = append(weights, c.AmountMinor)
		}
		savIdx := -1
		if hasSavings {
			savIdx = len(weights)
			weights = append(weights, saved)
		}
		// Keep unattributed income/expense gap in the denominator without emitting
		// a synthetic row (e.g. when a caller supplies partial category rows).
		used := totalSpend
		if hasSavings {
			if used, err = money.Add(used, saved); err != nil {
				return nil, Per100Row{}, false, fmt.Errorf("reports: per-100 weight sum: %w", err)
			}
		}
		if used < incomeMinor {
			weights = append(weights, incomeMinor-used)
		}
		if len(weights) > 0 && used <= incomeMinor {
			parts, allocErr := money.Allocate(totalUnits, weights)
			if allocErr != nil {
				return nil, Per100Row{}, false, fmt.Errorf("reports: per-100 allocate: %w", allocErr)
			}
			for i := range cats {
				cats[i].Per100, cats[i].Tenths = splitShare(parts[i])
			}
			if savIdx >= 0 {
				savings.Per100, savings.Tenths = splitShare(parts[savIdx])
			}
			if len(cats) == 0 && !hasSavings {
				return nil, Per100Row{}, false, nil
			}
			return cats, savings, hasSavings, nil
		}
	}
	// Overspent period (or inconsistent category total > income): round each row
	// independently against income so shares accurately exceed 100.
	roundShare := func(amt int64) (whole, tenths int64, rErr error) {
		scaled, mErr := money.MulDiv(amt, totalUnits, incomeMinor, money.RoundHalfAwayFromZero)
		if mErr != nil {
			return 0, 0, mErr
		}
		whole, tenths = splitShare(scaled)
		return whole, tenths, nil
	}
	for i := range cats {
		cats[i].Per100, cats[i].Tenths, err = roundShare(cats[i].AmountMinor)
		if err != nil {
			return nil, Per100Row{}, false, fmt.Errorf("reports: per-100 category %q: %w", cats[i].CategoryID, err)
		}
	}
	if hasSavings {
		savings.Per100, savings.Tenths, err = roundShare(savings.AmountMinor)
		if err != nil {
			return nil, Per100Row{}, false, fmt.Errorf("reports: per-100 savings: %w", err)
		}
	}
	if len(cats) == 0 && !hasSavings {
		return nil, Per100Row{}, false, nil
	}
	return cats, savings, hasSavings, nil
}

// TrimTarget is one plan suggestion: a category whose recent spending runs above
// its own yearly norm, with the concrete monthly trim that returning to the
// median would free up.
type TrimTarget struct {
	CategoryID       string
	MedianMinor      int64 // the category's median monthly spend across the window
	RecentAvgMinor   int64 // average of the most recent 3 buckets
	MonthlySaveMinor int64 // RecentAvg − Median (always > 0 for a returned target)
}

// TrimTargets scans per-category monthly series (CategoryTrends output) for
// categories whose recent 3-month average runs above their own median month —
// the "creep" a plan can reverse without inventing an arbitrary budget. Only
// categories whose recent average is at least minMonthlyMinor are considered
// (trimming a $6/mo category isn't a plan), and only the top n by monthly
// saving are returned, largest first. Series shorter than 4 buckets are skipped
// (a median needs history the recent window doesn't dominate).
func TrimTargets(trends []CategoryTrend, minMonthlyMinor int64, n int) []TrimTarget {
	var out []TrimTarget
	for _, tr := range trends {
		if len(tr.Spend) < 4 {
			continue
		}
		med := medianInt64(tr.Spend)
		if med <= 0 {
			// A mostly-zero category has no "norm" to return to — "hold X at $0/mo"
			// is not a plan, it's a scold. Skip; the watch list still surfaces it.
			continue
		}
		recent := tr.Spend[len(tr.Spend)-3:]
		var sum int64
		for _, v := range recent {
			sum += v
		}
		avg := sum / int64(len(recent))
		if avg < minMonthlyMinor {
			continue
		}
		if save := avg - med; save > 0 {
			out = append(out, TrimTarget{CategoryID: tr.CategoryID, MedianMinor: med, RecentAvgMinor: avg, MonthlySaveMinor: save})
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].MonthlySaveMinor > out[j].MonthlySaveMinor })
	if len(out) > n {
		out = out[:n]
	}
	return out
}

// medianInt64 returns the median of vs (mean of the two middle values for an
// even count). vs is not modified.
func medianInt64(vs []int64) int64 {
	cp := append([]int64(nil), vs...)
	sort.Slice(cp, func(i, j int) bool { return cp[i] < cp[j] })
	mid := len(cp) / 2
	if len(cp)%2 == 1 {
		return cp[mid]
	}
	return (cp[mid-1] + cp[mid]) / 2
}
