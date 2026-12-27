// SPDX-License-Identifier: MIT

package engineenv

// This file exposes the reports-page figures as engine variables: period-over-period
// deltas, spending habits, payee concentration, and cash burn/runway — derived via
// internal/lookback, the SAME package internal/kernel/reports renders, so every
// report_* figure agrees with Reports for the same window.

import (
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/lookback"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/payeealias"
)

// ReportsVarNames are the fixed report variables addReportsVars exposes, in a
// stable order. Money figures are major units of the base currency; deltas are
// percents; report_runway_months is fractional months.
var ReportsVarNames = []string{
	"report_prev_income",      // income over the immediately preceding window of the same length
	"report_prev_spend",       // spending over the preceding window (positive)
	"report_prev_net",         // net cash flow over the preceding window
	"report_income_delta_pct", // income change vs the preceding window (%)
	"report_spend_delta_pct",  // spending change vs the preceding window (%; up = spending more)
	"report_avg_expense",      // average expense transaction this period
	"report_median_expense",   // median expense transaction this period
	"report_no_spend_days",    // elapsed days this period with zero spending
	"report_top_payee_spend",  // the single biggest payee's spending this period
	"report_top_payee_pct",    // that payee's share of total spending (%)
	"report_burn",             // average monthly spending over the last 6 full months
	"report_runway_months",    // months liquid cash lasts at that burn (0 = sustainable)
}

// reportsBurnMonths is the trailing full-month window the burn average spans —
// the current partial month is excluded so it doesn't understate spending.
const reportsBurnMonths = 6

func init() { Names = append(Names, ReportsVarNames...) }

// addReportsVars derives the report_* variables from internal/lookback so
// Studio and formula conditions match internal/kernel/reports.
func addReportsVars(out map[string]float64, d Data, major func(int64) float64, liquidMinor int64, liquidErr error) {
	start, end := d.PeriodStart, d.PeriodEnd
	if start.IsZero() || end.IsZero() {
		start, end = dateutil.MonthRange(d.Now)
	}
	today := dateutil.CalendarDayUTC(d.Now)
	curP := periodOf(start, end)
	prevP := periodOf(start.Add(-end.Sub(start)), start)

	paid := d.budgetLedger()
	first := lookback.FirstDay(paid, today)

	curBook, curBookErr := lookback.New(paid, nil, d.Rates, today, lookback.Asked{From: curP.From, To: curP.To})
	var curFlow lookback.Flow
	curFlowOK := false
	if curBookErr == nil {
		if f, err := curBook.Flow(curP); err == nil {
			curFlow, curFlowOK = f, true
		}
	}

	prevBook, prevBookErr := lookback.New(paid, nil, d.Rates, today, lookback.Asked{From: prevP.From, To: prevP.To})
	var prevFlow lookback.Flow
	prevFlowOK := false
	if prevBookErr == nil {
		if f, err := prevBook.Flow(prevP); err == nil && len(f.In.NoRate) == 0 && len(f.Out.NoRate) == 0 {
			prevFlow, prevFlowOK = f, true
			out["report_prev_income"] = major(f.In.Amount.Amount)
			out["report_prev_spend"] = major(f.Out.Amount.Amount)
			out["report_prev_net"] = major(f.Kept.Amount.Amount)
		}
	}
	if curFlowOK && prevFlowOK {
		if len(curFlow.In.NoRate) == 0 {
			if pct, ok := reportDeltaPct(curFlow.In.Amount.Amount, prevFlow.In.Amount.Amount); ok {
				out["report_income_delta_pct"] = pct
			}
		}
		if len(curFlow.Out.NoRate) == 0 {
			if pct, ok := reportDeltaPct(curFlow.Out.Amount.Amount, prevFlow.Out.Amount.Amount); ok {
				out["report_spend_delta_pct"] = pct
			}
		}
	}

	addReportHabits(out, d, paid, curBook, curBookErr, curFlow, curFlowOK, curP, today, first, major)
	addReportBurn(out, d, paid, today, major, liquidMinor, liquidErr)
}

func addReportHabits(
	out map[string]float64, d Data, paid []domain.Transaction,
	curBook *lookback.Book, curBookErr error, curFlow lookback.Flow, curFlowOK bool,
	curP lookback.Period, today, first time.Time, major func(int64) float64,
) {
	if len(paid) == 0 {
		out["report_no_spend_days"] = 0
		out["report_avg_expense"] = 0
		out["report_median_expense"] = 0
		out["report_top_payee_spend"] = 0
		out["report_top_payee_pct"] = 0
		return
	}
	if curBookErr == nil {
		if habits, err := curBook.Habits(curP, first); err == nil {
			out["report_no_spend_days"] = float64(habits.Free)
			if len(habits.NoRate) == 0 {
				out["report_avg_expense"] = major(habits.Average.Amount)
				out["report_median_expense"] = major(habits.Middle.Amount)
			}
		} else {
			out["report_no_spend_days"] = float64(noSpendDaysFallback(paid, curP, today, first))
		}
		resolver := payeealias.NewResolver(d.PayeeAliases)
		if rows, err := curBook.Rows(curP, lookback.Out, lookback.ByShop(resolver.Resolve)); err == nil && len(lookback.Currencies(rows)) == 0 {
			top := topPayeeMinor(rows)
			out["report_top_payee_spend"] = major(top)
			if curFlowOK && len(curFlow.Out.NoRate) == 0 {
				out["report_top_payee_pct"] = 0
				if curFlow.Out.Amount.Amount > 0 {
					out["report_top_payee_pct"] = float64(top) / float64(curFlow.Out.Amount.Amount) * 100
				}
			}
		}
		return
	}
	out["report_no_spend_days"] = float64(noSpendDaysFallback(paid, curP, today, first))
}

func addReportBurn(out map[string]float64, d Data, paid []domain.Transaction, today time.Time, major func(int64) float64, liquidMinor int64, liquidErr error) {
	curMonth := dateutil.MonthStart(today)
	from := dateutil.AddMonths(curMonth, -reportsBurnMonths)
	to := curMonth.AddDate(0, 0, -1)
	book, err := lookback.New(paid, nil, d.Rates, today, lookback.Asked{From: from, To: to})
	if err != nil {
		return
	}
	var sum int64
	active := 0
	for k := range reportsBurnMonths {
		m := lookback.Month(dateutil.AddMonths(from, k))
		f, err := book.Flow(m)
		if err != nil || len(f.In.NoRate) > 0 || len(f.Out.NoRate) > 0 {
			return
		}
		if f.In.Amount.Amount == 0 && f.Out.Amount.Amount == 0 {
			continue
		}
		if sum, err = money.Add(sum, f.Out.Amount.Amount); err != nil {
			return
		}
		active++
	}
	var burn int64
	if active > 0 {
		if burn, err = money.MulDiv(sum, 1, int64(active), money.RoundHalfAwayFromZero); err != nil {
			return
		}
	}
	out["report_burn"] = major(burn)
	if burn <= 0 {
		out["report_runway_months"] = 0
		return
	}
	if liquidErr != nil {
		return
	}
	out["report_runway_months"] = runwayMonths(liquidMinor, burn)
}

func periodOf(start, end time.Time) lookback.Period {
	from := dateutil.CalendarDayUTC(start)
	to := dateutil.CalendarDayUTC(end).AddDate(0, 0, -1)
	if to.Before(from) {
		to = from
	}
	return lookback.Period{From: from, To: to}
}

func topPayeeMinor(rows []lookback.Row) int64 {
	for _, row := range rows {
		if row.NoRate != "" || row.Key == "" {
			continue
		}
		if row.Amount.IsPositive() {
			return row.Amount.Amount
		}
		return 0
	}
	return 0
}

func noSpendDaysFallback(paid []domain.Transaction, p lookback.Period, today, first time.Time) int {
	seen := p.Until(today)
	if first = dateutil.CalendarDayUTC(first); seen.From.Before(first) {
		seen.From = first
	}
	spent := map[time.Time]bool{}
	for _, t := range paid {
		if !t.CountsInReports() || t.IsTransfer() || t.IsBalanceCheckpoint() || !t.Amount.IsNegative() {
			continue
		}
		day := dateutil.CalendarDayUTC(t.Date)
		if seen.Has(day) {
			spent[day] = true
		}
	}
	return max(seen.Days(), 0) - len(spent)
}

func runwayMonths(balanceMinor, burnMinor int64) float64 {
	if burnMinor <= 0 || balanceMinor <= 0 {
		return 0
	}
	months := balanceMinor / burnMinor
	rem := balanceMinor % burnMinor
	days, _ := money.MulDiv(rem, 30, burnMinor, money.RoundTowardZero)
	return float64(months) + float64(days)/30
}

// reportDeltaPct retains whole-percent truncation and the existing no-baseline
// zero convention without overflowing the intermediate scaled difference.
func reportDeltaPct(current, prior int64) (float64, bool) {
	if prior == 0 {
		return 0, true
	}
	delta, err := money.Sub(current, prior)
	if err != nil {
		return 0, false
	}
	percent, err := money.MulDiv(delta, 100, prior, money.RoundTowardZero)
	if err != nil {
		return 0, false
	}
	return float64(percent), true
}
