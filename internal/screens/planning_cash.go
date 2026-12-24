// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"context"
	"time"

	planningkernel "github.com/monstercameron/CashFlux/internal/kernel/planning"
	recurringkernel "github.com/monstercameron/CashFlux/internal/kernel/recurring"
	"github.com/monstercameron/CashFlux/internal/kernelread/saving"
	"github.com/monstercameron/CashFlux/internal/money"
	uiw "github.com/monstercameron/CashFlux/internal/ui"
	"github.com/monstercameron/CashFlux/internal/ui/tw"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/GoWebComponents/v8/css"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	"github.com/monstercameron/GoWebComponents/v8/ui"
)

var (
	planCashAnswers     = newViewCache[planningAnswer[planningkernel.Cash]](1)
	planPurchaseAnswers = newViewCache[planningAnswer[planningkernel.Purchase]]()
)

func readPurchase(price string, month time.Time) (planningkernel.Purchase, error) {
	return askPlanning(planPurchaseAnswers, price+"|"+month.Format(time.DateOnly), func(ctx context.Context, api planningkernel.API) (planningkernel.Purchase, error) {
		return api.Purchase(ctx, planningkernel.PurchaseTry{Price: price, Month: month})
	})
}

// planCashTile says how long the cash lasts and what can be spent until money comes in.
func planCashTile(base string) ui.Node {
	_ = uistate.UseDataRevision().Get()
	onKeep := ui.UseEvent(func(text string) {
		amount, ok := planMoney(text, base)
		if !ok {
			return // half typed
		}
		if amount == nil {
			amount = &money.Money{Currency: base}
		}
		doRecurring(func(ctx context.Context, api recurringkernel.API) error {
			_, err := api.SetKeep(ctx, *amount)
			return err
		})
	})
	cash, err := askPlanning(planCashAnswers, "", func(ctx context.Context, api planningkernel.API) (planningkernel.Cash, error) {
		return api.Cash(ctx, saving.DaysAhead)
	})
	var body ui.Node
	if err != nil {
		body = planText("planning-runway-unavailable", uistate.KernelProblem(err))
	} else {
		body = planCashBody(cash, base)
	}
	return planTile("plan-runway", planSection("sec-runway", uistate.T("planning.runwayTitle"), Fragment(),
		Fragment(
			P(css.Class("muted"), uistate.T("planning.runwayHint")),
			body,
			planLeftOut(cash.Missing),
			Div(css.Class("plan-inline-field"),
				labeledField(uistate.T("planning.keepLabel", base),
					Input(css.Class("field"), Type("number"), Attr("min", "0"), Attr("data-testid", "plan-keep"), Placeholder("500"), Step("0.01"),
						DisabledIf(!cash.CanEdit), OnChange(onKeep), uiw.FieldValue(planAmountText(cash.Keep))))),
		)))
}

func planCashBody(cash planningkernel.Cash, base string) ui.Node {
	switch cash.State {
	case planningkernel.CashNoAccount:
		return planText("planning-runway-unavailable", uistate.T("planning.noCashAccount"))
	case planningkernel.CashNothingDue:
		return Fragment(planFree(cash),
			ui.CreateElement(EmptyStateCTA, emptyCTAProps{Message: uistate.T("planning.runwayEmpty"), CTALabel: uistate.T("recurring.add"), FocusID: "recurring-add"}))
	}
	payday := ui.Node(Fragment())
	if cash.Payday != nil {
		payday = stat(uistate.T("planning.paydayBalance", planDay(cash.Payday.Day)), fmtMoney(cash.Payday.Amount), planBelowZero(cash.Payday.Amount))
	}
	lines := planSeries(uistate.T("planning.runwayBalanceSeries"), chartLineColor(uistate.CurrentAccent()), cash.Days, planDay)
	chart := planChart(base, lines)
	if cash.Keep != nil {
		keep := make([]planningkernel.DayAmount, len(cash.Days))
		for i, day := range cash.Days {
			keep[i] = planningkernel.DayAmount{Day: day.Day, Amount: *cash.Keep}
		}
		chart = planChart(base, lines, planSeries(uistate.T("planning.runwayBufferSeries"), "#e0a93b", keep, planDay))
	}
	return Div(
		planFree(cash),
		Div(css.Class("stat-grid"),
			stat(uistate.T("planning.runwayStart"), fmtMoney(cash.Start.Amount), ""),
			stat(uistate.T("planning.runwayLowLabel"), fmtMoney(cash.Low.Amount), planBelowZero(cash.Low.Amount)),
			payday,
		),
		planCashVerdict(cash),
		uiw.Chart(uiw.ChartProps{Spec: chart, Height: "160px", Label: uistate.T("planning.runwayChartLabel")}),
	)
}

// planFree leads with what can be spent this month, which is what Home says, and with what that is a day.
func planFree(cash planningkernel.Cash) ui.Node {
	free, err := readPurchase("", time.Time{})
	if err != nil {
		return planText("planning-safe-to-spend-unavailable", uistate.KernelProblem(err))
	}
	daily := ui.Node(Fragment())
	if cash.Daily != nil && cash.Daily.State == planningkernel.DailyFree {
		days := int(cash.Payday.Day.Sub(cash.Today).Hours() / 24)
		daily = Div(css.Class("stat-sub", tw.TextDim), Attr("data-testid", "runway-perday"),
			uistate.T("planning.safeToSpendPerDay", fmtMoney(cash.Daily.Amount), days))
	}
	return Div(css.Class("stat plan-runway-hero"),
		Div(css.Class("stat-label", tw.TextDim), uistate.T("planning.safeToSpend")),
		Div(ClassStr("stat-value is-hero "+tw.Fold(tw.FontDisplay)+" "+accentFor(free.Free.Amount)), Attr("data-testid", "planning-free"), fmtMoney(free.Free.Amount)),
		daily,
	)
}

func planCashVerdict(cash planningkernel.Cash) ui.Node {
	key := ""
	switch cash.State {
	case planningkernel.CashRunsOut:
		key = "planning.cashRunsOut"
	case planningkernel.CashBelowKeep:
		key = "planning.cashBelowKeep"
	default:
		return P(css.Class("budget-sub", tw.FontDisplay), uistate.T("planning.runwaySafe", saving.DaysAhead))
	}
	return P(css.Class("err"), Attr("role", "alert"), Attr("data-testid", "runway-breach"),
		uistate.T(key, planDay(cash.Trouble.Day), fmtMoney(cash.Trouble.Amount)))
}

func planBelowZero(amount money.Money) string {
	if amount.IsNegative() {
		return "neg"
	}
	return ""
}
