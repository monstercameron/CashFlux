// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"fmt"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/domain"
	goalsvc "github.com/monstercameron/CashFlux/internal/goals"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/GoWebComponents/v8/css"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	"github.com/monstercameron/GoWebComponents/v8/ui"
)

// goals_interest.go renders the GL2 interest-aware ETA line on a financial goal
// card when a linked account carries an APY. The projection math is the tested
// internal/goalinterest package; this file only formats.

// goalInterestEtaLine renders the interest-aware ETA for a financial goal linked
// to an APY-bearing account, or Fragment() when there is no APY, no monthly
// contribution, or the goal is already complete. The line is explainable: it
// shows the contribution + rate, the projected months, and how much the interest
// itself adds (the contributions-vs-interest split).
func goalInterestEtaLine(g domain.Goal, evaluation goalsvc.Evaluation, accounts []domain.Account, now time.Time) ui.Node {
	if evaluation.Err != nil || evaluation.Complete {
		return Fragment()
	}
	apy, ok := goalsvc.LinkedYield(g, accounts)
	if !ok {
		return Fragment()
	}
	monthly, ok, err := evaluation.Assignment(g, goalRates(appstate.Default))
	if err != nil || !ok || monthly.Amount <= 0 {
		return Fragment()
	}
	cur := g.TargetAmount.Currency
	proj, date, reached, err := evaluation.ProjectWithYield(g, monthly, apy, now)
	if err != nil {
		return Fragment()
	}
	if !reached {
		return Span(css.Class("budget-sub"), Attr("data-testid", "goal-interest-eta-"+g.ID),
			uistate.T("goals.interestUnreached"))
	}
	months := monthsBetween(now, date)
	if months <= 0 {
		return Fragment() // this month's amount is enough
	}
	apyStr := fmt.Sprintf("%g%%", apy)
	eta := uistate.T("goals.interestEta",
		fmtMoney(monthly), apyStr, fmtMoney(g.TargetAmount), months)
	breakdown := uistate.T("goals.interestBreakdown", fmtMoney(money.New(proj.InterestMinor, cur)))
	return Span(css.Class("budget-sub"), Attr("data-testid", "goal-interest-eta-"+g.ID),
		Style(map[string]string{"color": "var(--up)"}),
		eta+" · "+breakdown)
}
