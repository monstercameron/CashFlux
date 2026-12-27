// SPDX-License-Identifier: MIT

package figures

import (
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/lookback"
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
	book := s.book.AsOf(w.Today)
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
