// SPDX-License-Identifier: MIT

package engineenv

// This file exposes the /assistant Insights surface's briefing figures as
// engine variables: the month-to-date spending story (spent so far, last
// month's total, last month at the same point — the "pace" baseline), the
// count of notable category shifts, and the top payee's trailing-90-day spend
// — as assistant_* variables usable in any formula or dashboard widget. All
// spending and payee derivations go through internal/lookback so they agree
// with Reports, Home, and Studio.

import (
	"time"

	"github.com/monstercameron/CashFlux/internal/cashflow"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/insights"
	"github.com/monstercameron/CashFlux/internal/ledger"
	"github.com/monstercameron/CashFlux/internal/lookback"
	"github.com/monstercameron/CashFlux/internal/payeealias"
)

// AssistantVarNames are the fixed assistant variables addAssistantVars exposes,
// in a stable order. Money figures are major units of the base currency.
var AssistantVarNames = []string{
	"assistant_spend_mtd",        // total spending this month so far
	"assistant_spend_prev",       // last month's total spending
	"assistant_spend_pace",       // last month's spending through the same day count
	"assistant_spend_pace_delta", // spend_mtd − spend_pace (signed; positive = ahead of pace)
	"assistant_highlights",       // count of notable category shifts this month
	"assistant_top_merchant",     // the top payee's spend over the trailing 90 days
}

func init() { Names = append(Names, AssistantVarNames...) }

// AssistantMerchantWindowDays is the trailing window the assistant surface (and
// the assistant_top_merchant variable) rank payees over.
const AssistantMerchantWindowDays = 90

// AssistantSpendStory computes the briefing's three spending figures in minor
// units of the base currency: spending this month so far (mtd), last month's
// total (prev), and last month's spending through the same number of elapsed
// days (pace) — the honest like-for-like baseline for "am I ahead or behind".
func AssistantSpendStory(txns []domain.Transaction, rates currency.Rates, now time.Time) (mtd, prev, pace int64, err error) {
	today := dateutil.CalendarDayUTC(now)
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

	book, err := lookback.New(txns, nil, rates, today, lookback.Asked{From: prevStart, To: today})
	if err != nil {
		return 0, 0, 0, err
	}
	mtdFlow, err := book.Flow(mtdP)
	if err != nil {
		return 0, 0, 0, err
	}
	prevFlow, err := book.Flow(prevP)
	if err != nil {
		return 0, 0, 0, err
	}
	paceFlow, err := book.Flow(paceP)
	if err != nil {
		return 0, 0, 0, err
	}
	if len(mtdFlow.Out.NoRate) > 0 || len(prevFlow.Out.NoRate) > 0 || len(paceFlow.Out.NoRate) > 0 {
		return 0, 0, 0, currency.ErrUnknownRate
	}
	return mtdFlow.Out.Amount.Amount, prevFlow.Out.Amount.Amount, paceFlow.Out.Amount.Amount, nil
}

// AssistantHighlights detects the notable per-category spending shifts the
// briefing surfaces: this month per category beside the last three whole months
// that the records have, decreases
// suppressed until the month is ~90% elapsed (an unspent category mid-month is
// not a real "down 100%"). uncategorized names the empty-category series for
// display. Shared by the /assistant highlights tile and addAssistantVars.
func AssistantHighlights(txns []domain.Transaction, categories []domain.Category, rates currency.Rates, now time.Time, uncategorized string) []insights.Anomaly {
	first, _ := cashflow.FirstDay(txns)
	from, curStart, months := cashflow.WholeMonths(first, now, 3)
	if months == 0 {
		return nil
	}
	var bounds []time.Time
	for k := range months + 1 {
		bounds = append(bounds, dateutil.AddMonths(from, k))
	}
	bounds = append(bounds, dateutil.CalendarDayUTC(now).AddDate(0, 0, 1)) // what is entered for later has not been spent yet
	spendByCat, err := ledger.CategorySpendSeries(txns, bounds, rates)
	if err != nil || len(spendByCat) == 0 {
		return nil
	}
	names := make(map[string]string, len(categories))
	for _, c := range categories {
		names[c.ID] = c.Name
	}
	series := make([]insights.CategorySeries, 0, len(spendByCat))
	for catID, spend := range spendByCat {
		name := names[catID]
		if name == "" {
			name = uncategorized
		}
		series = append(series, insights.CategorySeries{Category: name, Spend: spend})
	}
	opts := insights.DefaultOptions()
	monthEnd := dateutil.AddMonths(curStart, 1)
	if monthDays := monthEnd.Sub(curStart).Hours() / 24; monthDays > 0 {
		if elapsed := now.Sub(curStart).Hours() / 24; elapsed/monthDays < 0.9 {
			opts.SuppressDecrease = true
		}
	}
	return insights.Detect(series, opts)
}

// addAssistantVars derives the assistant_* variables from the shared briefing
// helpers over the fundamental Data fields, so a formula figure always matches
// what the /assistant Insights surface renders.
func addAssistantVars(out map[string]float64, d Data, major func(int64) float64) {
	for _, name := range AssistantVarNames {
		out[name] = 0
	}

	paid := d.budgetLedger() // each refund counts where its purchase was made
	if mtd, prev, pace, err := AssistantSpendStory(paid, d.Rates, d.Now); err == nil {
		out["assistant_spend_mtd"] = major(mtd)
		out["assistant_spend_prev"] = major(prev)
		out["assistant_spend_pace"] = major(pace)
		out["assistant_spend_pace_delta"] = major(mtd - pace)
	}

	out["assistant_highlights"] = float64(len(AssistantHighlights(paid, d.Categories, d.Rates, d.Now, "")))

	today := dateutil.CalendarDayUTC(d.Now)
	topP := lookback.Period{From: today.AddDate(0, 0, -AssistantMerchantWindowDays), To: today}
	if book, err := lookback.New(paid, nil, d.Rates, today, lookback.Asked{From: topP.From, To: topP.To}); err == nil {
		resolver := payeealias.NewResolver(d.PayeeAliases)
		if rows, err := book.Rows(topP, lookback.Out, lookback.ByShop(resolver.Resolve)); err == nil && len(lookback.Currencies(rows)) == 0 {
			out["assistant_top_merchant"] = major(topPayeeMinor(rows))
		}
	}
}

// AssistantSpendStoryRange is AssistantSpendStory over an arbitrary window and its
// comparison window (G2-C8). It returns what was spent in the window and what was
// spent in the window before it, so a briefing can be shown for any period rather
// than only for the current month.
func AssistantSpendStoryRange(txns []domain.Transaction, rates currency.Rates, start, end, priorStart, priorEnd time.Time) (spent, prior int64, err error) {
	curP := periodOf(start, end)
	prevP := periodOf(priorStart, priorEnd)
	from, to := curP.From, curP.To
	if prevP.From.Before(from) {
		from = prevP.From
	}
	if prevP.To.After(to) {
		to = prevP.To
	}
	book, err := lookback.New(txns, nil, rates, to, lookback.Asked{From: from, To: to})
	if err != nil {
		return 0, 0, err
	}
	cur, err := book.Flow(curP)
	if err != nil {
		return 0, 0, err
	}
	before, err := book.Flow(prevP)
	if err != nil {
		return 0, 0, err
	}
	if len(cur.Out.NoRate) > 0 || len(before.Out.NoRate) > 0 {
		return 0, 0, currency.ErrUnknownRate
	}
	return cur.Out.Amount.Amount, before.Out.Amount.Amount, nil
}
