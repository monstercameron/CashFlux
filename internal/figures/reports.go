// SPDX-License-Identifier: MIT

package figures

import (
	"slices"

	"github.com/monstercameron/CashFlux/internal/cashflow"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/engineenv"
	"github.com/monstercameron/CashFlux/internal/lookback"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/payeealias"
)

// reportNames are the report_* atoms derived directly from s.book (internal/lookback) so Studio
// matches Reports for both the whole household and each member, including missing FX currencies.
var reportNames = map[string]bool{
	"report_avg_expense":     true,
	"report_median_expense":  true,
	"report_no_spend_days":   true,
	"report_top_payee_spend": true,
}

// assistantFlowNames are the assistant_* spending/payee atoms derived directly from s.book so
// they match Reports and respect member payment ownership and missing FX currencies.
var assistantFlowNames = map[string]bool{
	"assistant_spend_mtd":        true,
	"assistant_spend_prev":       true,
	"assistant_spend_pace":       true,
	"assistant_spend_pace_delta": true,
	"assistant_top_merchant":     true,
}

func (s *Source) assistantFlowStats(w Window) map[string]Value {
	today := dateutil.CalendarDayUTC(w.Today)
	curStart := dateutil.MonthStart(today)
	prevStart := dateutil.AddMonths(curStart, -1)
	prevEnd := curStart.AddDate(0, 0, -1)

	mtdP := lookback.Period{From: curStart, To: today}
	prevP := lookback.Period{From: prevStart, To: prevEnd}
	paceTo := prevStart.AddDate(0, 0, mtdP.Days()-1)
	if paceTo.After(prevEnd) {
		paceTo = prevEnd
	}
	paceP := lookback.Period{From: prevStart, To: paceTo}
	topP := lookback.Period{From: today.AddDate(0, 0, -engineenv.AssistantMerchantWindowDays), To: today}

	book := s.book.Through(today)
	out := make(map[string]Value, 5)
	mtd, errM := book.Flow(mtdP)
	prev, errP := book.Flow(prevP)
	pace, errC := book.Flow(paceP)
	if errM == nil {
		out["assistant_spend_mtd"] = Money(mtd.Out.Amount.Amount, s.decimals, mtd.Out.NoRate...)
	}
	if errP == nil {
		out["assistant_spend_prev"] = Money(prev.Out.Amount.Amount, s.decimals, prev.Out.NoRate...)
	}
	if errC == nil {
		out["assistant_spend_pace"] = Money(pace.Out.Amount.Amount, s.decimals, pace.Out.NoRate...)
	}
	first, _ := cashflow.FirstDay(s.records.everything())
	if errM == nil && errC == nil && cashflow.HasWhole(prevStart, first) {
		if delta, err := money.Sub(mtd.Out.Amount.Amount, pace.Out.Amount.Amount); err == nil {
			missing := slices.Compact(slices.Sorted(slices.Values(slices.Concat(mtd.Out.NoRate, pace.Out.NoRate))))
			out["assistant_spend_pace_delta"] = Money(delta, s.decimals, missing...)
		}
	}
	resolver := payeealias.NewResolver(s.records.Data.PayeeAliases)
	if rows, err := book.Rows(topP, lookback.Out, lookback.ByShop(resolver.Resolve)); err == nil {
		var top int64
		for _, row := range rows {
			if row.NoRate != "" || row.Key == "" {
				continue
			}
			if row.Amount.IsPositive() {
				top = row.Amount.Amount
			}
			break
		}
		out["assistant_top_merchant"] = Money(top, s.decimals, lookback.Currencies(rows)...)
	}
	return out
}

func (s *Source) reportStats(w Window) map[string]Value {
	all := s.records.everything()
	if len(all) == 0 {
		return map[string]Value{
			"report_avg_expense":     Money(0, s.decimals),
			"report_median_expense":  Money(0, s.decimals),
			"report_no_spend_days":   Count(0),
			"report_top_payee_spend": Money(0, s.decimals),
		}
	}
	book := s.book.Through(w.Today)
	period := lookback.Period{From: dateutil.CalendarDayUTC(w.From), To: dateutil.CalendarDayUTC(w.To)}
	first := lookback.FirstDay(all, w.Today)
	out := make(map[string]Value, 4)
	if habits, err := book.Habits(period, first); err == nil {
		out["report_avg_expense"] = Money(habits.Average.Amount, s.decimals, habits.NoRate...)
		out["report_median_expense"] = Money(habits.Middle.Amount, s.decimals, habits.NoRate...)
		out["report_no_spend_days"] = Count(habits.Free)
	}
	resolver := payeealias.NewResolver(s.records.Data.PayeeAliases)
	if rows, err := book.Rows(period, lookback.Out, lookback.ByShop(resolver.Resolve)); err == nil {
		var top int64
		for _, row := range rows {
			if row.NoRate != "" || row.Key == "" {
				continue
			}
			if row.Amount.IsPositive() {
				top = row.Amount.Amount
			}
			break
		}
		out["report_top_payee_spend"] = Money(top, s.decimals, lookback.Currencies(rows)...)
	}
	return out
}
