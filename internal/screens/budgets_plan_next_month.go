// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"fmt"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/budgetview"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/id"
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

// budgetPlanNextMonthDialog mounts budgetPlanNextMonthInner ONLY while open so
// canceling or switching months always discards stale drafts and re-seeds for
// the currently viewed destination month (#178).
func budgetPlanNextMonthDialog(props budgetPlanNextMonthProps) ui.Node {
	openAtom := useBudgetPlanNextMonthOpen()
	openBudgetPlanNextMonthFn = func() { openAtom.Set(true) }
	if !openAtom.Get() {
		return Fragment()
	}
	vw := uistate.UsePeriod().Get()
	dest := vw.Shift(1)
	return ui.CreateElement(budgetPlanNextMonthInner, budgetPlanNextMonthInnerProps{
		View:    props.View,
		DestKey: dest.Label(),
		OnClose: func() { openAtom.Set(false) },
	})
}

type budgetPlanNextMonthInnerProps struct {
	View    budgetView
	DestKey string
	OnClose func()
}

func budgetPlanNextMonthInner(props budgetPlanNextMonthInnerProps) ui.Node {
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
		var unbudgetedChoices []budgetview.UnbudgetedChoice
		if app != nil {
			var spendBudgets []domain.Budget
			for _, s := range props.View.Statuses {
				if s.Error == nil && !s.Budget.IsSaving() {
					spendBudgets = append(spendBudgets, s.Budget)
				}
			}
			unbEnd := budgeting.UnbudgetedCutoffEnd(srcStart, srcEnd, budgetNow())
			if u, err := budgeting.ComputeUnbudgeted(spendBudgets, cats, ledger, srcStart, unbEnd, rates); err == nil {
				unbudgetedActual = u.Total.Amount
				for _, uc := range u.Categories {
					if uc.Amount.Amount <= 0 {
						continue
					}
					if uc.CategoryID == "" {
						unbudgetedChoices = append(unbudgetedChoices, budgetview.UnbudgetedChoice{
							CategoryID:    "__uncategorized__",
							Name:          uistate.T("transactions.uncategorized"),
							ActualMinor:   uc.Amount.Amount,
							Uncategorized: true,
							Action:        "leave",
						})
						continue
					}
					unbudgetedChoices = append(unbudgetedChoices, budgetview.UnbudgetedChoice{
						CategoryID:  uc.CategoryID,
						Name:        uc.Name,
						ActualMinor: uc.Amount.Amount,
						Action:      "leave",
					})
				}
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
			Unbudgeted:            unbudgetedChoices,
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
	rowErrsS := ui.UseState(map[string]string{})
	syncGen := ui.UseState(0)
	ceilingDraft := ui.UseState(money.FormatMinor(planS.Get().CeilingMinor, dec))
	ceilingErrS := ui.UseState("")

	// Re-seed if the viewed destination month changed while mounted (#178).
	destSeen := ui.UseRef(props.DestKey)
	if destSeen.Get() != props.DestKey {
		destSeen.Set(props.DestKey)
		fresh := seedPlan()
		planS.Set(fresh)
		draftsS.Set(formatDrafts(fresh))
		rowErrsS.Set(map[string]string{})
		ceilingDraft.Set(money.FormatMinor(fresh.CeilingMinor, dec))
		ceilingErrS.Set("")
		syncGen.Set(syncGen.Get() + 1)
	}

	hasValidationErrors := func() bool {
		if ceilingErrS.Get() != "" {
			return true
		}
		for _, msg := range rowErrsS.Get() {
			if msg != "" {
				return true
			}
		}
		return false
	}

	onCeilingInput := ui.UseEvent(func(v string) {
		ceilingDraft.Set(v)
		parsed, errMsg := budgetview.ParsePlannerAmount(v, dec)
		ceilingErrS.Set(errMsg)
		if errMsg == "" {
			p := planS.Get()
			p.CeilingMinor = parsed
			planS.Set(p)
		}
	})
	fitUnlocked := ui.UseEvent(Prevent(func() {
		if hasValidationErrors() {
			return
		}
		fitted := planS.Get().FitUnlockedToCeiling()
		planS.Set(fitted)
		draftsS.Set(formatDrafts(fitted))
		rowErrsS.Set(map[string]string{})
		syncGen.Set(syncGen.Get() + 1)
	}))
	closeDialog := func() {
		if props.OnClose != nil {
			props.OnClose()
		}
	}
	applyPlan := func() {
		if app == nil || hasValidationErrors() {
			return
		}
		curPlan := planS.Get()
		changed := curPlan.ApplyToBudgets(app.Budgets())
		newBudgets := curPlan.NewBudgetsToCreate(id.New)
		writes := make([]domain.Budget, 0, len(changed)+len(newBudgets))
		writes = append(writes, changed...)
		writes = append(writes, newBudgets...)
		if len(writes) > 0 {
			// Anchor all destination-month writes at curPlan.DestMonth so the
			// source month's historical plan is never overwritten (#222, #223, #225).
			if err := app.PutBudgetsAtomicAt(writes, curPlan.DestMonth); err != nil {
				uistate.PostNotice(budgetErrorText(err), true)
				return
			}
		}
		uistate.BumpDataRevision()
		uistate.RequestPersist()
		uistate.PostNotice(uistate.T("budgetsGlance.planNextApplied", len(changed)+len(newBudgets), dest.Label()), false)
		closeDialog()
	}

	plan := planS.Get()
	drafts := draftsS.Get()
	rowErrs := rowErrsS.Get()
	ceilingErr := ceilingErrS.Get()
	invalid := hasValidationErrors()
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

		parsed, errMsg := budgetview.ParsePlannerAmount(raw, dec)
		nextErrs := make(map[string]string, len(rowErrsS.Get())+1)
		for k, v := range rowErrsS.Get() {
			nextErrs[k] = v
		}
		if errMsg != "" {
			nextErrs[id] = errMsg
		} else {
			delete(nextErrs, id)
			planS.Set(planS.Get().SetProposed(id, parsed))
		}
		rowErrsS.Set(nextErrs)
	}

	rowNodes := MapKeyed(plan.Rows, func(r budgetview.NextMonthRow) any { return fmt.Sprintf("%s:%d", r.BudgetID, gen) }, func(r budgetview.NextMonthRow) ui.Node {
		d, ok := drafts[r.BudgetID]
		if !ok {
			d = money.FormatMinor(r.ProposedMinor, dec)
		}
		return ui.CreateElement(planNextMonthRowComp, planNextMonthRowProps{
			Row: r, Base: base, Draft: d, Error: rowErrs[r.BudgetID], OnToggleLock: onToggleLock, OnDraft: onRowDraft,
		})
	})

	onUnbudgetedAction := func(catID, action string) {
		next := planS.Get().SetUnbudgetedAction(catID, action)
		planS.Set(next)
		draftsS.Set(formatDrafts(next))
		syncGen.Set(syncGen.Get() + 1)
	}
	unbudgetedNodes := MapKeyed(plan.Unbudgeted, func(u budgetview.UnbudgetedChoice) any { return u.CategoryID }, func(u budgetview.UnbudgetedChoice) ui.Node {
		return ui.CreateElement(planNextUnbudgetedComp, planNextUnbudgetedProps{
			Choice: u, Base: base, OnAction: onUnbudgetedAction,
		})
	})
	uncoveredMinor := plan.UncoveredActualMinor()

	var summaryNode ui.Node
	if invalid {
		summaryNode = Div(css.Class("card", tw.FlexCol, tw.Gap1), Attr("data-testid", "plan-next-comparisons"), Attr("role", "alert"),
			P(css.Class(tw.FontSM, tw.TextDown), "Fix the invalid amount(s) below before applying this plan."),
		)
	} else {
		summaryNode = Div(css.Class("card", tw.FlexCol, tw.Gap1), Attr("data-testid", "plan-next-comparisons"),
			P(css.Class(tw.FontSM), Attr("data-testid", "plan-next-vs-actual"), vsActualText),
			P(css.Class(tw.FontSM, tw.FontMedium), Attr("data-testid", "plan-next-vs-ceiling"), vsCeilingText),
			P(css.Class(tw.FontXS, tw.TextDim), Attr("data-testid", "plan-next-projected"),
				fmt.Sprintf("Projected %s monthly plan: %s", dest.Label(), fmtMoney(money.New(sum.ProjectedMonthlyTotal, base)))),
			P(css.Class(tw.FontXS, tw.TextDim), Attr("data-testid", "plan-next-locked-summary"),
				uistate.T("budgetsGlance.planNextLockedRoom", fmtMoney(money.New(sum.LockedTotal, base)), fmtMoney(money.New(sum.UnlockedRoom, base)))),
			If(uncoveredMinor > 0, P(css.Class(tw.FontXS, tw.TextDim), Attr("data-testid", "plan-next-uncovered-summary"),
				fmt.Sprintf("Still unbudgeted from last month: %s (include any below to allocate under your ceiling)", fmtMoney(money.New(uncoveredMinor, base))))),
		)
	}

	return uiw.Overlay(uiw.OverlayProps{
		Open:    true,
		Kind:    uiw.OverlayModal,
		Title:   uistate.T("budgetsGlance.planNextTitle", dest.Label()),
		TestID:  "budget-plan-next-month-dialog",
		OnClose: closeDialog,
		Body: Div(css.Class(tw.FlexCol, tw.Gap4),
			Div(css.Class(tw.Flex, tw.FlexWrap, tw.ItemsCenter, tw.JustifyBetween, tw.Gap3),
				Div(css.Class(tw.FlexCol, tw.Gap1),
					Div(css.Class(tw.Flex, tw.ItemsCenter, tw.Gap2),
						Label(For("plan-next-ceiling"), uistate.T("budgetsGlance.planNextCeiling")),
						uiw.TextInput(uiw.TextFieldProps{
							ID:        "plan-next-ceiling",
							TestID:    "plan-next-ceiling",
							Value:     ceilingDraft.Get(),
							OnInput:   onCeilingInput,
							AriaLabel: uistate.T("budgetsGlance.planNextCeiling"),
							Extra:     invalidExtra(ceilingErr != ""),
						}),
					),
					If(ceilingErr != "", P(css.Class(tw.FontXS, tw.TextDown), Attr("role", "alert"), Attr("data-testid", "plan-next-ceiling-err"), ceilingErr)),
				),
				buttonWithDisabled(invalid, []any{css.Class("btn btn-sm"), Type("button"), Attr("data-testid", "plan-next-fit-btn"), OnClick(fitUnlocked)},
					Text(uistate.T("budgetsGlance.planNextFitUnlocked"))),
			),
			summaryNode,
			// Responsive stacked row list: keeps Lock, Name, and editable Proposed
			// input immediately visible on phones (320px / 390px) without sideways
			// scrolling, with supporting Actual & Current figures underneath (#175).
			Div(css.Class(tw.FlexCol, tw.Gap2), Attr("data-testid", "plan-next-table"),
				rowNodes,
			),
			If(len(plan.Unbudgeted) > 0, Div(css.Class(tw.FlexCol, tw.Gap2), Attr("data-testid", "plan-next-unbudgeted"),
				P(css.Class(tw.FontSM, tw.FontMedium), "Unbudgeted last month"),
				unbudgetedNodes,
			)),
		),
		Footer: Div(css.Class(tw.Flex, tw.Gap2, tw.JustifyEnd),
			uiw.ActionButton(uiw.ActionButtonProps{Label: uistate.T("action.cancel"), TestID: "plan-next-cancel", OnClick: closeDialog}),
			uiw.ActionButton(uiw.ActionButtonProps{Label: uistate.T("budgetsGlance.planNextApply", dest.Label()), Kind: uiw.ActionPrimary, TestID: "plan-next-apply", Disabled: invalid, OnClick: applyPlan}),
		),
	})
}

type planNextMonthRowProps struct {
	Row          budgetview.NextMonthRow
	Base         string
	Draft        string
	Error        string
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
	return Div(css.Class("card", tw.FlexCol, tw.Gap15), Attr("data-testid", "plan-next-row-"+r.BudgetID),
		Style(map[string]string{"padding": "var(--space-25) var(--space-3)"}),
		Div(css.Class(tw.Flex, tw.ItemsCenter, tw.JustifyBetween, tw.Gap2),
			Div(css.Class(tw.Flex, tw.ItemsCenter, tw.Gap2, tw.MinW0),
				Input(append([]any{Type("checkbox"), Attr("data-testid", "plan-next-lock-"+r.BudgetID), Attr("aria-label", fmt.Sprintf("Lock %s", r.Name)), OnChange(onLock)}, checkedAttr(r.Locked)...)...),
				Div(css.Class(tw.FlexCol, tw.MinW0),
					Span(css.Class(tw.FontMedium), r.Name),
					If(cadenceTag != "", Span(css.Class(tw.FontXS, tw.TextDim), fmt.Sprintf("%s · %s/%s", cadenceTag, fmtMoney(money.New(r.NativeProposedMinor(), p.Base)), cadenceTag))),
				),
			),
			Div(Style(map[string]string{"width": "7.5rem", "flex-shrink": "0"}),
				uiw.TextInput(uiw.TextFieldProps{
					TestID:    "plan-next-input-" + r.BudgetID,
					Value:     p.Draft,
					Disabled:  r.Locked,
					OnInput:   onInput,
					AriaLabel: fmt.Sprintf("Proposed monthly limit for %s", r.Name),
					Extra:     invalidExtra(p.Error != ""),
				}),
			),
		),
		Div(css.Class(tw.Flex, tw.FlexWrap, tw.Gap3, tw.FontXS, tw.TextDim),
			Span(fmt.Sprintf("Last actual: %s", fmtMoney(money.New(r.LastActualMinor, p.Base)))),
			Span(fmt.Sprintf("Current: %s/mo", fmtMoney(money.New(r.CurrentLimitMinor, p.Base)))),
		),
		If(p.Error != "", P(css.Class(tw.FontXS, tw.TextDown), Attr("role", "alert"), Attr("data-testid", "plan-next-err-"+r.BudgetID), p.Error)),
	)
}

func invalidExtra(bad bool) []any {
	if !bad {
		return nil
	}
	return []any{Attr("aria-invalid", "true")}
}

type planNextUnbudgetedProps struct {
	Choice   budgetview.UnbudgetedChoice
	Base     string
	OnAction func(categoryID, action string)
}

func planNextUnbudgetedComp(p planNextUnbudgetedProps) ui.Node {
	c := p.Choice
	onInclude := ui.UseEvent(Prevent(func() { p.OnAction(c.CategoryID, "include") }))
	onLeave := ui.UseEvent(Prevent(func() { p.OnAction(c.CategoryID, "leave") }))
	onSkip := ui.UseEvent(Prevent(func() { p.OnAction(c.CategoryID, "skip") }))
	btnCls := func(active bool) string {
		if active {
			return "btn btn-sm btn-primary"
		}
		return "btn btn-sm"
	}
	return Div(css.Class("card", tw.FlexCol, tw.Gap15), Attr("data-testid", "plan-next-unb-"+c.CategoryID),
		Style(map[string]string{"padding": "var(--space-25) var(--space-3)"}),
		Div(css.Class(tw.Flex, tw.ItemsCenter, tw.JustifyBetween, tw.Gap2),
			Span(css.Class(tw.FontMedium), c.Name),
			Span(css.Class(tw.FontXS, tw.TextDim), fmt.Sprintf("Last actual: %s", fmtMoney(money.New(c.ActualMinor, p.Base)))),
		),
		Div(css.Class(tw.Flex, tw.FlexWrap, tw.Gap15),
			If(!c.Uncategorized, Button(ClassStr(btnCls(c.Action == "include")), Type("button"), Attr("data-testid", "plan-next-unb-include-"+c.CategoryID), OnClick(onInclude), "Include in plan")),
			Button(ClassStr(btnCls(c.Action == "" || c.Action == "leave")), Type("button"), Attr("data-testid", "plan-next-unb-leave-"+c.CategoryID), OnClick(onLeave), "Leave unbudgeted"),
			Button(ClassStr(btnCls(c.Action == "skip")), Type("button"), Attr("data-testid", "plan-next-unb-skip-"+c.CategoryID), OnClick(onSkip), "Skip once"),
		),
	)
}
