// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"strings"

	"github.com/monstercameron/CashFlux/internal/chartspec"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/kernel/debt"
	uiw "github.com/monstercameron/CashFlux/internal/ui"
	"github.com/monstercameron/CashFlux/internal/ui/tw"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/GoWebComponents/v8/css"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	"github.com/monstercameron/GoWebComponents/v8/ui"
)

// debtStrategyPanel compares the two orders of paying the planned debts off, at the extra that is set
// in the tuner.
func debtStrategyPanel(v debtView) ui.Node {
	var body ui.Node
	switch {
	case v.Plan == nil:
		body = P(css.Class("empty"), uistate.T("planning.debtStrategyEmpty"))
	case !v.Rate.Ends && !v.Balance.Ends:
		body = P(css.Class("err"), Attr("role", "alert"), uistate.T("planning.strategyNotViable"))
	default:
		body = Div(
			Div(css.Class("strat-compare"),
				strategyCard(uistate.T("planning.snowball"), v.Balance, v.recommends(debt.ByBalance)),
				strategyCard(uistate.T("planning.avalanche"), v.Rate, v.recommends(debt.ByRate)),
			),
			strategyDifference(v),
			strategySequence(v),
			burnDown(v),
		)
	}
	return uiw.EntityListSection(uiw.EntityListSectionProps{
		Title: uistate.T("planning.debtStrategyTitle"),
		// Allocate owns where spare money goes each month, which is exactly what the extra
		// payment here feeds — link there.
		HeaderAction: debtOwnerLink("/allocate", uistate.T("debt.linkAllocate")),
		// C200: an HTML id anchor so the debt planner is directly linkable
		// (/planning#debt) and the dedicated /debt route can scroll to it.
		Attrs: []any{Attr("id", "debt")},
		Body: Fragment(
			P(css.Class("muted"), uistate.T("planning.debtStrategyHint")),
			P(css.Class("budget-sub"), Attr("data-testid", "strat-extra-note"), uistate.T("debt.compareAtNote", fmtMoney(v.Edit.Extra))),
			body,
			debtLeftOut(v),
			debtTrend(v),
		),
	})
}

// recommends reports whether an order is the better one: the one that is done first, and between
// equals the one that costs less.
func (v debtView) recommends(by debt.Order) bool {
	if v.Better.Sooner != "" {
		return v.Better.Sooner == by
	}
	return v.Better.Cheaper == by
}

// strategyDifference says in words what one order saves over the other.
func strategyDifference(v debtView) ui.Node {
	if v.Better.Sooner == "" && v.Better.Cheaper == "" {
		return P(css.Class("budget-sub"), uistate.T("debt.strategiesMatch"))
	}
	var lines []any
	if v.Better.Cheaper != "" {
		lines = append(lines, P(css.Class("muted"), uistate.T("debt.strategyCheaper", methodName(v.Better.Cheaper), fmtMoney(v.Better.Saves))))
	}
	if v.Better.Sooner != "" {
		lines = append(lines, P(css.Class("muted"), uistate.T("planning.strategyTimeSaved", methodName(v.Better.Sooner), fmtSpan(v.Better.By))))
	}
	return Fragment(lines...)
}

func methodName(by debt.Order) string {
	if by == debt.ByBalance {
		return uistate.T("planning.snowball")
	}
	return uistate.T("planning.avalanche")
}

// strategySequence names the debts in the order in which the saved plan clears them.
func strategySequence(v debtView) ui.Node {
	order := v.saved()
	if len(order.Cleared) == 0 {
		return Fragment()
	}
	parts := make([]string, len(order.Cleared))
	for i, d := range order.Cleared {
		parts[i] = d.Name + " (" + d.Day.Format("Jan 2006") + ")"
	}
	return Div(css.Class("strat-order"),
		Span(css.Class("strat-order-label", tw.TextDim), uistate.T("debt.payoffOrderLabel")),
		P(css.Class("strat-order-seq"), strings.Join(parts, "  →  ")),
	)
}

// burnDown draws what is owed after each month with both orders.
func burnDown(v debtView) ui.Node {
	base := v.Currency()
	points := func(order debt.OldOrder) []chartspec.Point {
		all := append([]debt.DayAmount{{Day: v.Today, Amount: v.Planned.Amount}}, order.Left...)
		out := make([]chartspec.Point, len(all))
		for i, at := range all {
			// Two debts have their own payment days, so months are counted by the calendar.
			months := (at.Day.Year()-v.Today.Year())*12 + int(at.Day.Month()-v.Today.Month())
			out[i] = chartspec.Point{X: float64(months), Y: currency.MajorFromMinor(at.Amount.Amount, base), Label: at.Day.Format("Jan 2006")}
		}
		return out
	}
	format := ".3~s"
	if currency.Symbol(base) == "$" {
		format = "$.3~s"
	}
	var series []chartspec.Series
	for _, order := range []debt.OldOrder{v.Rate, v.Balance} {
		if order.Ends {
			series = append(series, chartspec.Series{Name: methodName(order.By), Points: points(order)})
		}
	}
	return Div(Style(map[string]string{"margin-top": "var(--space-3)"}),
		P(css.Class("budget-sub"), uistate.T("debt.burnDownHeading")),
		uiw.Chart(uiw.ChartProps{
			Spec:   chartspec.Spec{Kind: chartspec.Line, Series: series, Y: chartspec.Axis{Format: format}},
			Height: "150px",
			Label:  uistate.T("debt.burnDownChartLabel", max(v.Rate.Months, v.Balance.Months)),
		}),
	)
}

// debtLeftOut names the debts that nobody took out of the plan and that are missing from it anyway,
// each with what it lacks.
func debtLeftOut(v debtView) ui.Node {
	keys := map[debt.Reason]string{debt.RateMissing: "debt.leftOut.rate", debt.MinimumMissing: "debt.leftOut.minimum",
		debt.BothMissing: "debt.leftOut.both", debt.ExchangeMissing: "debt.leftOut.exchange", debt.Damaged: "debt.leftOut.damaged"}
	var lines []any
	for _, d := range v.Debts {
		if key, waits := keys[d.Reason]; waits {
			lines = append(lines, P(css.Class("budget-sub"), Attr("data-testid", "debt-left-out-"+d.Account.ID), uistate.T(key, d.Account.Name)))
		}
	}
	return Fragment(lines...)
}

// debtTrend compares what is owed on the planned debts with an earlier day.
func debtTrend(v debtView) ui.Node {
	if v.Plan == nil || v.Trend.Since.IsZero() {
		return Fragment()
	}
	since := v.Trend.Since.Format("Jan 2, 2006")
	text := uistate.T("debt.trend.equal", since)
	switch v.Trend.Way {
	case debt.Less:
		text = uistate.T("debt.trend.less", fmtMoney(v.Trend.Amount), since)
	case debt.More:
		text = uistate.T("debt.trend.more", fmtMoney(v.Trend.Amount), since)
	}
	return P(css.Class("budget-sub", tw.FontDisplay), Attr("data-testid", "debt-trend"), Style(map[string]string{"margin-top": "var(--space-3)"}), text)
}

// strategyCard renders one side of the snowball-vs-avalanche comparison: the method name
// (with a "Recommended" badge on the winner), the months-to-clear headline in the display
// serif, and the total interest + debt-free date beneath. The winner card is accent-tinted
// so the better method is obvious at a glance.
func strategyCard(name string, order debt.OldOrder, winner bool) ui.Node {
	cls := "strat-card"
	if winner {
		cls += " is-winner"
	}
	if !order.Ends {
		return Div(ClassStr(cls),
			Div(css.Class("strat-card-head"), Span(css.Class("strat-card-name"), name)),
			Div(css.Class("strat-card-months", tw.FontDisplay), uistate.T("debt.neverPaidOff")))
	}
	return Div(ClassStr(cls),
		Div(css.Class("strat-card-head"),
			Span(css.Class("strat-card-name"), name),
			If(winner, Span(css.Class("strat-badge"), uistate.T("debt.recommended"))),
		),
		Div(css.Class("strat-card-months", tw.FontDisplay), uistate.T("planning.strategyMonths", order.Months)),
		Div(css.Class("strat-card-stats"),
			strategyStat(uistate.T("debt.totalInterestLabel"), fmtMoney(order.Interest)),
			strategyStat(uistate.T("debt.debtFreeLabel"), order.Done.Format("Jan 2006")),
		),
	)
}

func strategyStat(label, value string) ui.Node {
	return Div(css.Class("strat-card-stat"),
		Span(css.Class("strat-card-stat-label", tw.TextDim), label),
		Span(css.Class("strat-card-stat-value", tw.FontDisplay), value),
	)
}

// fmtSpan writes a length of time: "1 yr 4 mo".
func fmtSpan(s debt.Span) string { return fmtMonthsHuman(s.Years*12 + s.Months) }
