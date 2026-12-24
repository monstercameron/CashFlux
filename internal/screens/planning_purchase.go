// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"time"

	planningkernel "github.com/monstercameron/CashFlux/internal/kernel/planning"
	uiw "github.com/monstercameron/CashFlux/internal/ui"
	"github.com/monstercameron/CashFlux/internal/ui/tw"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/GoWebComponents/v8/css"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	"github.com/monstercameron/GoWebComponents/v8/ui"
)

// planPurchaseTile says whether something can be paid for, now or in a later month.
func planPurchaseTile(base string) ui.Node {
	_ = uistate.UseDataRevision().Get()
	price, month := ui.UseState(""), ui.UseState("")
	onPrice := ui.UseEvent(func(text string) { price.Set(text) })
	onMonth := ui.UseEvent(func(e ui.Event) { month.Set(e.GetValue()) })

	when, _ := time.Parse(time.DateOnly, month.Get()) // nothing chosen is now
	answer, err := readPurchase(price.Get(), when)
	if err != nil {
		return planTile("plan-afford", planSection("sec-afford", uistate.T("planning.affordTitle"), Fragment(),
			planText("planning-afford-unavailable", uistate.KernelProblem(err))))
	}
	months := []ui.Node{Option(Value(""), SelectedIf(answer.Month.IsZero()), uistate.T("planning.affordNow"))}
	for _, m := range answer.Months {
		months = append(months, Option(Value(m.Format(time.DateOnly)), SelectedIf(m.Equal(answer.Month)), planMonth(m)))
	}
	return planTile("plan-afford", planSection("sec-afford", uistate.T("planning.affordTitle"), Fragment(),
		Fragment(
			P(css.Class("muted"), uistate.T("planning.affordHint")),
			Form(css.Class("form-grid"),
				labeledField(uistate.T("planning.affordAmountPlaceholder", base), Input(css.Class("field"), Type("number"), Attr("min", "0"), Step("0.01"), OnInput(onPrice), uiw.FieldValue(price.Get()))),
				labeledField(uistate.T("planning.affordMonth"), Select(css.Class("field"), Attr("data-testid", "plan-afford-month"), OnChange(onMonth), months)),
			),
			planPurchaseBody(answer),
			planLeftOut(answer.Missing),
		)))
}

func planPurchaseBody(answer planningkernel.Purchase) ui.Node {
	switch answer.State {
	case planningkernel.PurchaseNoAccount:
		return planText("planning-afford-unavailable", uistate.T("planning.noCashAccount"))
	case planningkernel.PurchaseNoPrice:
		return P(css.Class("muted"), uistate.T("planning.affordEnter"))
	case planningkernel.PurchaseNoPace:
		return planText("planning-afford-unavailable", uistate.T("planning.affordNoPace", planDay(answer.Ready)))
	case planningkernel.PurchaseFits:
		return Div(
			Div(css.Class("stat-grid"),
				stat(uistate.T("planning.affordAvailableLabel"), fmtMoney(answer.Free.Amount), ""),
				stat(uistate.T("planning.affordLeft"), fmtMoney(answer.Left), "")),
			P(css.Class("budget-sub", tw.FontDisplay), Attr("data-testid", "planning-afford-yes"), uistate.T("planning.affordYes")),
		)
	}
	then := uistate.T("planning.affordNever")
	switch {
	case answer.State == planningkernel.PurchaseLater:
		then = uistate.T("planning.affordBy", planMonth(answer.By))
	case answer.State == planningkernel.PurchaseNotNow:
		then = uistate.T("planning.affordNoPace", planDay(answer.Ready))
	case answer.Stuck == planningkernel.StuckGoals:
		then = uistate.T("planning.affordGoals")
	}
	return Div(
		Div(css.Class("stat-grid"), stat(uistate.T("planning.affordAvailableLabel"), fmtMoney(answer.Free.Amount), "")),
		P(css.Class("err"), Attr("role", "alert"), Attr("data-testid", "planning-afford-short"), uistate.T("planning.affordShort", fmtMoney(answer.Short))),
		P(css.Class("muted"), then),
	)
}
