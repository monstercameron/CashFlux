// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"fmt"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/budgetview"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/txnfilter"
	uiw "github.com/monstercameron/CashFlux/internal/ui"
	"github.com/monstercameron/CashFlux/internal/ui/tw"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/GoWebComponents/v8/css"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	"github.com/monstercameron/GoWebComponents/v8/router"
	"github.com/monstercameron/GoWebComponents/v8/state"
	"github.com/monstercameron/GoWebComponents/v8/ui"
)

func useBudgetOverageExplainOpen() state.Atom[bool] {
	return state.UseAtom("cf.budgets.overageExplainOpen", false)
}

func budgetExplainOverageBtn(_ struct{}) ui.Node {
	openAtom := useBudgetOverageExplainOpen()
	onClick := ui.UseEvent(Prevent(func() { openAtom.Set(true) }))
	return Button(css.Class("btn-link", tw.FontXS), Type("button"),
		Attr("data-testid", "budget-explain-overage-btn"),
		OnClick(onClick),
		uistate.T("budgetsGlance.explainOverage"))
}

type budgetOverageExplainProps struct {
	View budgetView
}

func budgetOverageExplainPanel(props budgetOverageExplainProps) ui.Node {
	openAtom := useBudgetOverageExplainOpen()
	openBudgetOverageExplainFn = func() { openAtom.Set(true) }
	if !openAtom.Get() {
		return Fragment()
	}
	nav := router.UseNavigate()
	vw := uistate.UsePeriod().Get()
	from, to := vw.Range()
	fromISO := dateutil.FormatDate(from)
	toISO := dateutil.FormatDate(to.AddDate(0, 0, -1))
	var breakdown budgetview.OverageBreakdown
	if app := appstate.Default; app != nil {
		rates := currency.Rates{Base: props.View.Base, Rates: app.Settings().FXRates}
		breakdown = budgetview.BuildMonthlyOverageBreakdown(budgetview.MonthlyOverageInput{
			Ledger:     budgetLedgerForApp(app),
			Categories: app.Categories(),
			Statuses:   props.View.Statuses,
			Start:      from,
			End:        to,
			Now:        budgetNow(),
			Rates:      rates,
			Base:       props.View.Base,
			CatNames:   props.View.CatName,
		})
	} else {
		breakdown = budgetview.BuildOverageBreakdown(props.View.Statuses, budgeting.Unbudgeted{}, props.View.CatName, props.View.Base)
	}
	closePanel := func() { openAtom.Set(false) }

	txFilter := uistate.UseTxFilter()
	drillItem := func(item budgetview.OverageContributor) {
		f := txnfilter.Criteria{
			From: fromISO,
			To:   toISO,
			Flow: "out",
		}
		if item.Kind == "uncategorized" {
			f.Uncategorized = true
		} else if item.CategoryID != "" {
			f.Category = item.CategoryID
		}
		txFilter.Set(f)
		uistate.PersistTxFilter(f)
		nav.Navigate(uistate.RoutePath("/transactions"))
	}

	section := func(titleKey, testID, sign string, items []budgetview.OverageContributor) ui.Node {
		if len(items) == 0 {
			return Fragment()
		}
		rows := MapKeyed(items, func(it budgetview.OverageContributor) any { return it.Kind + ":" + it.BudgetID + ":" + it.CategoryID }, func(it budgetview.OverageContributor) ui.Node {
			return ui.CreateElement(overageContributorRow, overageContributorRowProps{
				Item:       it,
				Currency:   breakdown.Currency,
				MonthLabel: vw.Label(),
				Sign:       sign,
				OnDrill:    drillItem,
			})
		})
		return Div(css.Class(tw.FlexCol, tw.Gap2), Attr("data-testid", testID),
			H4(css.Class(tw.FontSM, tw.FontSemibold), uistate.T(titleKey)),
			Div(css.Class(tw.FlexCol, tw.Gap15), rows),
		)
	}

	return uiw.Overlay(uiw.OverlayProps{
		Open:    true,
		Kind:    uiw.OverlaySheet,
		Title:   uistate.T("budgetsGlance.explainTitle", vw.Label()),
		TestID:  "budget-overage-explain-panel",
		OnClose: closePanel,
		Body: Div(css.Class(tw.FlexCol, tw.Gap4),
			P(css.Class(tw.FontSM, tw.TextDim), Attr("data-testid", "budget-overage-explain-summary"),
				uistate.T("budgetsGlance.explainNetOver",
					fmtMoney(money.New(breakdown.TotalSpentMinor, breakdown.Currency)),
					fmtMoney(money.New(breakdown.TotalPlanMinor, breakdown.Currency)),
					fmtMoney(money.New(breakdown.NetOverageMinor, breakdown.Currency)),
				)),
			section("budgetsGlance.explainOverSection", "budget-overage-over", "+", breakdown.OverItems),
			section("budgetsGlance.explainUnbudgetedSection", "budget-overage-unbudgeted", "+", breakdown.UnbudgetedItems),
			section("budgetsGlance.explainUnderSection", "budget-overage-under", "−", breakdown.UnderItems),
		),
		Footer: uiw.ActionButton(uiw.ActionButtonProps{
			Label:   uistate.T("action.close"),
			TestID:  "budget-overage-explain-close",
			OnClick: closePanel,
		}),
	})
}

type overageContributorRowProps struct {
	Item       budgetview.OverageContributor
	Currency   string
	MonthLabel string
	Sign       string
	OnDrill    func(budgetview.OverageContributor)
}

func overageContributorRow(props overageContributorRowProps) ui.Node {
	onClick := ui.UseEvent(Prevent(func() { props.OnDrill(props.Item) }))
	it := props.Item
	sub := ""
	if it.Kind == "over" || it.Kind == "under" {
		sub = fmt.Sprintf("%s · %s of %s/mo",
			props.MonthLabel,
			fmtMoney(money.New(it.SpentMinor, props.Currency)),
			fmtMoney(money.New(it.PlanMinor, props.Currency)),
		)
		if it.Period != "" && it.Period != domain.PeriodMonthly && it.NativePlanMinor > 0 {
			sub += fmt.Sprintf(" · %s: %s of %s",
				string(it.Period),
				fmtMoney(money.New(it.NativeSpentMinor, props.Currency)),
				fmtMoney(money.New(it.NativePlanMinor, props.Currency)),
			)
		}
	}
	return Button(css.Class("btn btn-ghost", tw.Flex, tw.JustifyBetween, tw.ItemsCenter, tw.TextLeft), Type("button"),
		Attr("data-testid", "overage-item-"+it.Kind+"-"+it.CategoryID),
		OnClick(onClick),
		Div(css.Class(tw.Flex, tw.FlexCol),
			Span(it.Label),
			If(sub != "", Span(css.Class(tw.FontXS, tw.TextDim), sub)),
		),
		Span(css.Class("fig"), props.Sign+fmtMoney(money.New(it.DeltaMinor, props.Currency))),
	)
}

// suppress unused import if budgeting is only referenced via View.Statuses
var _ budgeting.Status
