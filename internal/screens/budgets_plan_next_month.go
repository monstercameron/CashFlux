// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"fmt"
	"strings"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/budgetview"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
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
	srcStart, srcEnd := vw.Range()
	dest := vw.Shift(1)
	destStart, _ := dest.Range()
	base := props.View.Base
	if base == "" {
		base = "USD"
	}
	dec := currency.Decimals(base)

	seedPlan := func() budgetview.NextMonthPlan {
		var fx map[string]float64
		var cats []domain.Category
		var ledger budgeting.NettedLedger
		if app != nil {
			fx = app.Settings().FXRates
			cats = app.Categories()
			ledger = budgetLedgerForApp(app)
		}
		rates := currency.Rates{Base: base, Rates: fx}
		monthlyPlans := budgetview.WindowMonthlyPlanByBudget(props.View.Statuses, srcStart, srcEnd, rates)
		monthlyActuals := budgetview.WindowAttributedSpendByBudget(ledger, cats, props.View.Statuses, srcStart, srcEnd, budgetNow(), rates, base)
		var unbudgetedActual int64
		if app != nil {
			var spendBudgets []domain.Budget
			for _, s := range props.View.Statuses {
				if s.Error == nil && !s.Budget.IsSaving() {
					spendBudgets = append(spendBudgets, s.Budget)
				}
			}
			if u, err := budgeting.ComputeUnbudgeted(spendBudgets, cats, ledger, srcStart, srcEnd, rates); err == nil {
				unbudgetedActual = u.Total.Amount
			}
		}
		var rows []budgetview.NextMonthRow
		var totalCurrent int64
		for _, s := range props.View.Statuses {
			if s.Error != nil || s.Budget.IsSaving() || s.Budget.TrackingOnly {
				continue
			}
			monthlyLim := monthlyPlans[s.Budget.ID]
			if monthlyLim <= 0 {
				monthlyLim = s.Base.Amount
				if monthlyLim <= 0 {
					monthlyLim = s.Budget.Limit.Amount
				}
			}
			nativeLim := s.Base.Amount
			if nativeLim <= 0 {
				nativeLim = s.Budget.Limit.Amount
			}
			rows = append(rows, budgetview.NextMonthRow{
				BudgetID:           s.Budget.ID,
				Name:               s.Budget.Name,
				Currency:           base,
				Period:             s.Budget.Period,
				NativeCurrentMinor: nativeLim,
				LastActualMinor:    monthlyActuals[s.Budget.ID],
				CurrentLimitMinor:  monthlyLim,
				ProposedMinor:      monthlyLim,
			})
			totalCurrent += monthlyLim
		}
		return budgetview.NextMonthPlan{
			SourceMonth:           srcStart,
			DestMonth:             destStart,
			Currency:              base,
			CeilingMinor:          totalCurrent,
			UnbudgetedActualMinor: unbudgetedActual,
			Rows:                  rows,
		}
	}

	formatDrafts := func(p budgetview.NextMonthPlan) map[string]string {
		m := make(map[string]string, len(p.Rows))
		for _, r := range p.Rows {
			m[r.BudgetID] = money.FormatMinor(r.ProposedMinor, dec)
		}
		return m
	}

	initialPlan := seedPlan()
	planS := ui.UseState(initialPlan)
	draftsS := ui.UseState(formatDrafts(initialPlan))
	syncGen := ui.UseState(0)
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
		fitted := planS.Get().FitUnlockedToCeiling()
		planS.Set(fitted)
		draftsS.Set(formatDrafts(fitted))
		syncGen.Set(syncGen.Get() + 1)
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
	drafts := draftsS.Get()
	gen := syncGen.Get()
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
	onRowDraft := func(id, raw string) {
		nextDrafts := make(map[string]string, len(draftsS.Get())+1)
		for k, v := range draftsS.Get() {
			nextDrafts[k] = v
		}
		nextDrafts[id] = raw
		draftsS.Set(nextDrafts)
		if parsed, err := money.ParseMinor(strings.TrimSpace(raw), dec); err == nil && parsed >= 0 {
			planS.Set(planS.Get().SetProposed(id, parsed))
		}
	}

	rowNodes := MapKeyed(plan.Rows, func(r budgetview.NextMonthRow) any { return fmt.Sprintf("%s:%d", r.BudgetID, gen) }, func(r budgetview.NextMonthRow) ui.Node {
		d, ok := drafts[r.BudgetID]
		if !ok {
			d = money.FormatMinor(r.ProposedMinor, dec)
		}
		return ui.CreateElement(planNextMonthRowComp, planNextMonthRowProps{
			Row: r, Base: base, Draft: d, OnToggleLock: onToggleLock, OnDraft: onRowDraft,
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
				P(css.Class(tw.FontXS, tw.TextDim), Attr("data-testid", "plan-next-projected"),
					fmt.Sprintf("Projected %s monthly plan: %s", dest.Label(), fmtMoney(money.New(sum.ProjectedMonthlyTotal, base)))),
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
	Draft        string
	OnToggleLock func(string)
	OnDraft      func(string, string)
}

func planNextMonthRowComp(p planNextMonthRowProps) ui.Node {
	r := p.Row
	onLock := ui.UseEvent(func() { p.OnToggleLock(r.BudgetID) })
	onInput := ui.UseEvent(func(v string) { p.OnDraft(r.BudgetID, v) })
	cadenceTag := ""
	if r.Period != "" && r.Period != domain.PeriodMonthly {
		cadenceTag = string(r.Period)
	}
	return Tr(Attr("data-testid", "plan-next-row-"+r.BudgetID),
		Td(Input(append([]any{Type("checkbox"), Attr("data-testid", "plan-next-lock-"+r.BudgetID), Attr("aria-label", fmt.Sprintf("Lock %s", r.Name)), OnChange(onLock)}, checkedAttr(r.Locked)...)...)),
		Td(
			Span(r.Name),
			If(cadenceTag != "", Span(css.Class(tw.FontXS, tw.TextDim), fmt.Sprintf(" (%s · %s/%s)", cadenceTag, fmtMoney(money.New(r.NativeProposedMinor(), p.Base)), cadenceTag))),
		),
		Td(css.Class("fig"), fmtMoney(money.New(r.LastActualMinor, p.Base))),
		Td(css.Class("fig"), fmtMoney(money.New(r.CurrentLimitMinor, p.Base))),
		Td(uiw.TextInput(uiw.TextFieldProps{
			TestID:    "plan-next-input-" + r.BudgetID,
			Value:     p.Draft,
			Disabled:  r.Locked,
			OnInput:   onInput,
			AriaLabel: r.Name,
		})),
	)
}
