// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"fmt"
	"strings"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/budgetview"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/money"
	uiw "github.com/monstercameron/CashFlux/internal/ui"
	"github.com/monstercameron/CashFlux/internal/ui/tw"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/GoWebComponents/v8/css"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	"github.com/monstercameron/GoWebComponents/v8/state"
	"github.com/monstercameron/GoWebComponents/v8/ui"
)

func useBudgetPlanNextMonthOpen() state.Atom[bool] {
	return state.UseAtom("cf.budgets.planNextMonthOpen", false)
}

func budgetPlanNextMonthBtn(_ struct{}) ui.Node {
	openAtom := useBudgetPlanNextMonthOpen()
	onClick := ui.UseEvent(Prevent(func() { openAtom.Set(true) }))
	return Button(css.Class("btn btn-sm"), Type("button"),
		Attr("data-testid", "budget-plan-next-month-btn"),
		OnClick(onClick),
		uistate.T("budgetsGlance.planNextBtn"))
}

type budgetPlanNextMonthProps struct {
	View budgetView
}

func budgetPlanNextMonthDialog(props budgetPlanNextMonthProps) ui.Node {
	openAtom := useBudgetPlanNextMonthOpen()
	openBudgetPlanNextMonthFn = func() { openAtom.Set(true) }
	if !openAtom.Get() {
		return Fragment()
	}
	app := appstate.Default
	vw := uistate.UsePeriod().Get()
	dest := vw.Shift(1)
	destStart, _ := dest.Range()
	base := props.View.Base
	if base == "" {
		base = "USD"
	}
	dec := currency.Decimals(base)

	seedPlan := func() budgetview.NextMonthPlan {
		var rows []budgetview.NextMonthRow
		var totalCurrent int64
		for _, s := range props.View.Statuses {
			if s.Error != nil || s.Budget.IsSaving() || s.Budget.TrackingOnly {
				continue
			}
			baseLim := s.Base.Amount
			if baseLim <= 0 {
				baseLim = s.Budget.Limit.Amount
			}
			rows = append(rows, budgetview.NextMonthRow{
				BudgetID:          s.Budget.ID,
				Name:              s.Budget.Name,
				Currency:          base,
				LastActualMinor:   s.Spent.Amount,
				CurrentLimitMinor: baseLim,
				ProposedMinor:     baseLim,
			})
			totalCurrent += baseLim
		}
		return budgetview.NextMonthPlan{
			DestMonth:    destStart,
			Currency:     base,
			CeilingMinor: totalCurrent,
			Rows:         rows,
		}
	}

	planS := ui.UseState(seedPlan())
	ceilingDraft := ui.UseState(money.FormatMinor(planS.Get().CeilingMinor, dec))
	onCeilingInput := ui.UseEvent(func(v string) {
		ceilingDraft.Set(v)
		if parsed, err := money.ParseMinor(strings.TrimSpace(v), dec); err == nil && parsed >= 0 {
			p := planS.Get()
			p.CeilingMinor = parsed
			planS.Set(p)
		}
	})
	fitUnlocked := ui.UseEvent(Prevent(func() {
		planS.Set(planS.Get().FitUnlockedToCeiling())
	}))
	closeDialog := func() { openAtom.Set(false) }
	applyPlan := func() {
		if app == nil {
			return
		}
		changed := planS.Get().ApplyToBudgets(app.Budgets())
		for _, b := range changed {
			if err := app.PutBudget(b); err != nil {
				uistate.PostNotice(budgetErrorText(err), true)
				return
			}
		}
		uistate.BumpDataRevision()
		uistate.RequestPersist()
		uistate.PostNotice(uistate.T("budgetsGlance.planNextApplied", len(changed), dest.Label()), false)
		openAtom.Set(false)
	}

	plan := planS.Get()
	sum := plan.Summarize()
	vsActualText := uistate.T("budgetsGlance.planNextVsActualLess", fmtMoney(money.New(-sum.VsLastActual, base)))
	if sum.VsLastActual > 0 {
		vsActualText = uistate.T("budgetsGlance.planNextVsActualMore", fmtMoney(money.New(sum.VsLastActual, base)))
	} else if sum.VsLastActual == 0 {
		vsActualText = uistate.T("budgetsGlance.planNextVsActualSame")
	}
	vsCeilingText := uistate.T("budgetsGlance.planNextLeftToAlloc", fmtMoney(money.New(sum.LeftToAllocate, base)))
	if sum.LeftToAllocate < 0 {
		vsCeilingText = uistate.T("budgetsGlance.planNextOverCeiling", fmtMoney(money.New(-sum.LeftToAllocate, base)))
	}

	onToggleLock := func(id string) { planS.Set(planS.Get().ToggleLock(id)) }
	onRowAmount := func(id string, minor int64) { planS.Set(planS.Get().SetProposed(id, minor)) }

	rowNodes := MapKeyed(plan.Rows, func(r budgetview.NextMonthRow) any { return r.BudgetID }, func(r budgetview.NextMonthRow) ui.Node {
		return ui.CreateElement(planNextMonthRowComp, planNextMonthRowProps{
			Row: r, Base: base, Dec: dec, OnToggleLock: onToggleLock, OnAmount: onRowAmount,
		})
	})

	return uiw.Overlay(uiw.OverlayProps{
		Open:    true,
		Kind:    uiw.OverlayModal,
		Title:   uistate.T("budgetsGlance.planNextTitle", dest.Label()),
		TestID:  "budget-plan-next-month-dialog",
		OnClose: closeDialog,
		Body: Div(css.Class(tw.FlexCol, tw.Gap4),
			Div(css.Class(tw.Flex, tw.FlexWrap, tw.ItemsCenter, tw.JustifyBetween, tw.Gap3),
				Div(css.Class(tw.Flex, tw.ItemsCenter, tw.Gap2),
					Label(For("plan-next-ceiling"), uistate.T("budgetsGlance.planNextCeiling")),
					uiw.TextInput(uiw.TextFieldProps{
						ID:        "plan-next-ceiling",
						TestID:    "plan-next-ceiling",
						Value:     ceilingDraft.Get(),
						OnInput:   onCeilingInput,
						AriaLabel: uistate.T("budgetsGlance.planNextCeiling"),
					}),
				),
				Button(css.Class("btn btn-sm"), Type("button"), Attr("data-testid", "plan-next-fit-btn"),
					OnClick(fitUnlocked), uistate.T("budgetsGlance.planNextFitUnlocked")),
			),
			Div(css.Class("card", tw.FlexCol, tw.Gap1), Attr("data-testid", "plan-next-comparisons"),
				P(css.Class(tw.FontSM), Attr("data-testid", "plan-next-vs-actual"), vsActualText),
				P(css.Class(tw.FontSM, tw.FontMedium), Attr("data-testid", "plan-next-vs-ceiling"), vsCeilingText),
				P(css.Class(tw.FontXS, tw.TextDim), Attr("data-testid", "plan-next-locked-summary"),
					uistate.T("budgetsGlance.planNextLockedRoom", fmtMoney(money.New(sum.LockedTotal, base)), fmtMoney(money.New(sum.UnlockedRoom, base)))),
			),
			Div(Style(map[string]string{"overflow-x": "auto"}),
				Table(css.Class("table"), Attr("data-testid", "plan-next-table"),
					Thead(Tr(
						Th(uistate.T("budgetsGlance.planNextColLock")),
						Th(uistate.T("budgetsGlance.planNextColBudget")),
						Th(uistate.T("budgetsGlance.planNextColActual")),
						Th(uistate.T("budgetsGlance.planNextColCurrent")),
						Th(uistate.T("budgetsGlance.planNextColProposed")),
					)),
					Tbody(rowNodes),
				),
			),
		),
		Footer: Div(css.Class(tw.Flex, tw.Gap2, tw.JustifyEnd),
			uiw.ActionButton(uiw.ActionButtonProps{Label: uistate.T("action.cancel"), TestID: "plan-next-cancel", OnClick: closeDialog}),
			uiw.ActionButton(uiw.ActionButtonProps{Label: uistate.T("budgetsGlance.planNextApply", dest.Label()), Kind: uiw.ActionPrimary, TestID: "plan-next-apply", OnClick: applyPlan}),
		),
	})
}

type planNextMonthRowProps struct {
	Row          budgetview.NextMonthRow
	Base         string
	Dec          int
	OnToggleLock func(string)
	OnAmount     func(string, int64)
}

func planNextMonthRowComp(p planNextMonthRowProps) ui.Node {
	r := p.Row
	draft := ui.UseState(money.FormatMinor(r.ProposedMinor, p.Dec))
	ui.UseEffect(func() func() {
		draft.Set(money.FormatMinor(r.ProposedMinor, p.Dec))
		return nil
	}, r.ProposedMinor)
	onLock := ui.UseEvent(func() { p.OnToggleLock(r.BudgetID) })
	onInput := ui.UseEvent(func(v string) {
		draft.Set(v)
		if parsed, err := money.ParseMinor(strings.TrimSpace(v), p.Dec); err == nil && parsed >= 0 {
			p.OnAmount(r.BudgetID, parsed)
		}
	})
	return Tr(Attr("data-testid", "plan-next-row-"+r.BudgetID),
		Td(Input(append([]any{Type("checkbox"), Attr("data-testid", "plan-next-lock-"+r.BudgetID), Attr("aria-label", fmt.Sprintf("Lock %s", r.Name)), OnChange(onLock)}, checkedAttr(r.Locked)...)...)),
		Td(r.Name),
		Td(css.Class("fig"), fmtMoney(money.New(r.LastActualMinor, p.Base))),
		Td(css.Class("fig"), fmtMoney(money.New(r.CurrentLimitMinor, p.Base))),
		Td(uiw.TextInput(uiw.TextFieldProps{
			TestID:    "plan-next-input-" + r.BudgetID,
			Value:     draft.Get(),
			Disabled:  r.Locked,
			OnInput:   onInput,
			AriaLabel: r.Name,
		})),
	)
}
