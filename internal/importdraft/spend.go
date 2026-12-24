// SPDX-License-Identifier: MIT

package importdraft

import (
	"fmt"
	"strings"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/extract"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/spendsummary"
	"github.com/monstercameron/CashFlux/internal/staging"
)

// ApprovedSpendRows returns only the new (approved) rows of a staged batch,
// oriented to cash-flow sign matching Summarize so SpendSummaryCard and the
// totals above it always report the exact same figures (#618).
func ApprovedSpendRows(batch staging.Batch, cur string, units currency.Units) []extract.Row {
	if len(batch.Rows) == 0 {
		return nil
	}
	dec := units.Decimals(cur)
	out := make([]extract.Row, 0, batch.Counts.New)
	for _, row := range batch.Rows {
		if !row.Approved() {
			continue
		}
		flow := row.AmountMinor
		if row.InflowSign < 0 {
			neg, err := money.Neg(row.AmountMinor)
			if err != nil {
				return nil
			}
			flow = neg
		}
		out = append(out, extract.Row{
			ID:          row.ID,
			Date:        dateutil.FormatDate(row.Date),
			Description: row.RawDescription,
			Amount:      money.FormatMinor(flow, dec),
			Currency:    row.Currency,
		})
	}
	return out
}

// SpendSummary retains the monthly preview or a checked arithmetic/currency error.
type SpendSummary struct {
	Months []spendsummary.MonthSpend
	Err    error
}

// MonthlySpend preserves the established date and amount parsing rules, and
// verifies that each monthly accumulator can be represented before publishing it.
// An explicitly different currency requires FX and cannot be silently aggregated.
func MonthlySpend(rows []extract.Row, cur string, units currency.Units) SpendSummary {
	decimals := units.Decimals(cur)
	checked := map[string]spendsummary.MonthSpend{}
	for _, row := range rows {
		if row.Currency != "" && !strings.EqualFold(row.Currency, cur) {
			return SpendSummary{Err: fmt.Errorf("summarize import spending: %w", money.ErrCurrencyMismatch)}
		}
		// One-row summaries preserve the existing tolerant month/date parser.
		month := spendsummary.Summarize([]extract.Row{row}, decimals)[0]
		if month.In < 0 || month.Out < 0 {
			return SpendSummary{Err: fmt.Errorf("summarize import magnitude: %w", money.ErrOverflow)}
		}
		total := checked[month.Month]
		var err error
		total.In, err = money.Add(total.In, month.In)
		if err != nil {
			return SpendSummary{Err: fmt.Errorf("summarize import income: %w", err)}
		}
		total.Out, err = money.Add(total.Out, month.Out)
		if err != nil {
			return SpendSummary{Err: fmt.Errorf("summarize import expenses: %w", err)}
		}
		checked[month.Month] = total
	}
	return SpendSummary{Months: spendsummary.Summarize(rows, decimals)}
}
