// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/budgetview"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	budgetkernel "github.com/monstercameron/CashFlux/internal/kernel/budgets"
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
	vw := uistate.UsePeriod().Get()
	if !openAtom.Get() {
		return Fragment()
	}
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
		rates := currency.Rates{Base: base}
		var cats []domain.Category
		var ledger budgeting.NettedLedger
		if app != nil {
			rates = app.Settings().RatesIn(base)
			cats = app.Categories()
			ledger = budgetLedgerForApp(app)
		}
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
	// The plan was made with these versions of the budgets; a budget changed since is a conflict.
	seenStamps := func() map[string]kernel.Stamp {
		stamps, err := budgetStamps(destStart)
		if err != nil {
			slog.Error("plan next month: read budgets", "err", err)
		}
		return stamps
	}
	stampsS := ui.UseState(seenStamps())
	draftsS := ui.UseState(formatDrafts(initialPlan))
	rowErrsS := ui.UseState(map[string]string{})
	syncGen := ui.UseState(0)
	ceilingDraft := ui.UseState(money.FormatMinor(planS.Get().CeilingMinor, dec))
	ceilingErrS := ui.UseState("")
	confirmOverCeiling := ui.UseState(false)
	toggleConfirmOver := ui.UseEvent(func() { confirmOverCeiling.Set(!confirmOverCeiling.Get()) })

	// Re-seed if the viewed destination month changed while mounted (#178).
	destSeen := ui.UseRef(props.DestKey)
	if destSeen.Get() != props.DestKey {
		destSeen.Set(props.DestKey)
		fresh := seedPlan()
		planS.Set(fresh)
		stampsS.Set(seenStamps())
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
		amounts, err := curPlan.Amounts(app.Budgets(), app.Settings().RatesIn(base))
		if err != nil {
			uistate.PostNotice(uistate.T("budgets.incomplete"), true)
			return
		}
		// The amounts count from the month that is planned, so this month's plan stays (#222, #223, #225).
		save := budgetkernel.Plan{Day: curPlan.DestMonth}
		for id, amount := range amounts {
			save.Changes = append(save.Changes, budgetkernel.Change{ID: id, Stamp: stampsS.Get()[id], Amount: amount})
		}
		for _, b := range curPlan.NewBudgetsToCreate(kernel.NewID) {
			save.New = append(save.New, proposedBudget(b))
		}
		if _, done := runBudgetsNoticed(func(ctx context.Context, api budgetkernel.API) (kernel.Receipt, error) {
			return api.SavePlan(ctx, save)
		}); !done {
			return
		}
		uistate.PostNotice(uistate.T("budgetsGlance.planNextApplied", len(save.Changes)+len(save.New), dest.Label()), false)
		closeDialog()
	}

	plan := planS.Get()
	drafts := draftsS.Get()
	rowErrs := rowErrsS.Get()
	ceilingErr := ceilingErrS.Get()
	invalid := hasValidationErrors()
	gen := syncGen.Get()
	sum := plan.Summarize()

	now := budgetNow()
	srcLabel := vw.Label()
	isPartialSource := !now.Before(srcStart) && now.Before(srcEnd)
	actualPrefix := fmt.Sprintf("%s actual", srcLabel)
	vsActualHeading := fmt.Sprintf("Vs %s", srcLabel)
	vsActualText := fmt.Sprintf("Spending %s less than %s actual.", fmtMoney(money.New(-sum.VsLastActual, base)), srcLabel)
	if sum.VsLastActual > 0 {
		vsActualText = fmt.Sprintf("Spending %s more than %s actual.", fmtMoney(money.New(sum.VsLastActual, base)), srcLabel)
	} else if sum.VsLastActual == 0 {
		vsActualText = fmt.Sprintf("Matches %s actual.", srcLabel)
	}
	if isPartialSource {
		cutoffDate := now.Format("Jan 2")
		actualPrefix = fmt.Sprintf("Through %s", cutoffDate)
		vsActualHeading = fmt.Sprintf("%s (through %s)", srcLabel, cutoffDate)
		vsActualText = fmt.Sprintf("%s spending through %s: %s (month in progress).", srcLabel, cutoffDate, fmtMoney(money.New(sum.LastActualTotal, base)))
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
			Row: r, Base: base, Draft: d, Error: rowErrs[r.BudgetID], ActualPrefix: actualPrefix, OnToggleLock: onToggleLock, OnDraft: onRowDraft,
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
		summaryNode = Div(css.Class("pnm-summary-card"), Attr("data-testid", "plan-next-comparisons"), Attr("role", "alert"),
			P(css.Class(tw.FontSM, tw.TextDown), uistate.T("budgetsGlance.planNextFixInvalid")),
		)
	} else {
		ceilingHeading := "Under ceiling"
		leftTone := "pnm-kpi-val is-up"
		leftBig := fmtMoney(money.New(sum.LeftToAllocate, base))
		if sum.LeftToAllocate < 0 {
			ceilingHeading = "Over ceiling"
			leftTone = "pnm-kpi-val is-down"
			leftBig = "+" + fmtMoney(money.New(-sum.LeftToAllocate, base))
		}
		vsTone := "pnm-kpi-val"
		vsBig := fmtMoney(money.New(0, base))
		if isPartialSource {
			vsBig = fmtMoney(money.New(sum.LastActualTotal, base))
		} else if sum.VsLastActual < 0 {
			vsTone = "pnm-kpi-val is-up"
			vsBig = "-" + fmtMoney(money.New(-sum.VsLastActual, base))
		} else if sum.VsLastActual > 0 {
			vsTone = "pnm-kpi-val is-down"
			vsBig = "+" + fmtMoney(money.New(sum.VsLastActual, base))
		}
		summaryNode = Div(css.Class("pnm-summary-card"), Attr("data-testid", "plan-next-comparisons"),
			Div(css.Class("pnm-summary-grid"),
				Div(css.Class("pnm-kpi"),
					Span(css.Class("pnm-kpi-label"), uistate.T("budgetsGlance.planNextProjected")),
					Span(css.Class("pnm-kpi-val"), fmtMoney(money.New(sum.ProjectedMonthlyTotal, base))),
					Span(css.Class("pnm-kpi-sub"), Attr("data-testid", "plan-next-projected"),
						uistate.T("budgetsGlance.planNextProjectedSub", dest.Label(), fmtMoney(money.New(sum.ProjectedMonthlyTotal, base)))),
				),
				Div(css.Class("pnm-kpi"),
					Span(css.Class("pnm-kpi-label"), ceilingHeading),
					Span(ClassStr(leftTone), leftBig),
					Span(css.Class("pnm-kpi-sub"), Attr("data-testid", "plan-next-vs-ceiling"), vsCeilingText),
				),
				Div(css.Class("pnm-kpi"),
					Span(css.Class("pnm-kpi-label"), vsActualHeading),
					Span(ClassStr(vsTone), func() string {
						if isPartialSource {
							return fmtMoney(money.New(sum.LastActualTotal, base))
						}
						return vsBig
					}()),
					Span(css.Class("pnm-kpi-sub"), Attr("data-testid", "plan-next-vs-actual"), vsActualText),
				),
			),
			Div(css.Class("pnm-summary-meta"),
				Span(Attr("data-testid", "plan-next-locked-summary"),
					uistate.T("budgetsGlance.planNextLockedRoom", fmtMoney(money.New(sum.LockedTotal, base)), fmtMoney(money.New(sum.UnlockedRoom, base)))),
				If(uncoveredMinor > 0, Div(css.Class("pnm-uncovered-note"), Attr("data-testid", "plan-next-uncovered-summary"),
					uistate.T("budgetsGlance.planNextUncoveredNote", fmtMoney(money.New(uncoveredMinor, base))))),
			),
		)
	}

	overCeiling := !invalid && sum.LeftToAllocate < 0
	if !overCeiling && confirmOverCeiling.Get() {
		confirmOverCeiling.Set(false)
	}
	onConfirmOverChange := OnChange(toggleConfirmOver)
	applyDisabled := invalid || (overCeiling && !confirmOverCeiling.Get())
	applyLabel := uistate.T("budgetsGlance.planNextApply", dest.Label())
	if overCeiling && confirmOverCeiling.Get() {
		applyLabel = fmt.Sprintf("Apply %s over ceiling", fmtMoney(money.New(-sum.LeftToAllocate, base)))
	}
	footerDelta := fmt.Sprintf("%s left under %s ceiling",
		fmtMoney(money.New(sum.LeftToAllocate, base)),
		fmtMoney(money.New(plan.CeilingMinor, base)),
	)
	footerDeltaCls := "pnm-footer-delta is-up"
	if overCeiling {
		footerDelta = fmt.Sprintf("%s over %s ceiling",
			fmtMoney(money.New(-sum.LeftToAllocate, base)),
			fmtMoney(money.New(plan.CeilingMinor, base)),
		)
		footerDeltaCls = "pnm-footer-delta is-down"
	}

	return uiw.Overlay(uiw.OverlayProps{
		Open:    true,
		Kind:    uiw.OverlayModal,
		Title:   uistate.T("budgetsGlance.planNextTitle", dest.Label()),
		TestID:  "budget-plan-next-month-dialog",
		OnClose: closeDialog,
		Body: Div(css.Class("pnm-body"),
			Div(css.Class("pnm-ceiling-bar"),
				Div(css.Class("pnm-ceiling-field"),
					Label(css.Class("pnm-ceiling-label"), For("plan-next-ceiling"), uistate.T("budgetsGlance.planNextCeiling")),
					Div(css.Class("pnm-ceiling-input-wrap"),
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
			Div(css.Class("pnm-section"),
				Div(css.Class("pnm-section-head"),
					Span(css.Class("pnm-section-title"), uistate.T("budgetsGlance.planNextCategoryAllocations")),
					Span(css.Class("pnm-kpi-sub"), uistate.T("budgetsGlance.planNextLockHint")),
				),
				Div(css.Class("pnm-list"), Attr("data-testid", "plan-next-table"),
					rowNodes,
				),
			),
			If(len(plan.Unbudgeted) > 0, Div(css.Class("pnm-section"), Attr("data-testid", "plan-next-unbudgeted"),
				Div(css.Class("pnm-section-head"),
					Span(css.Class("pnm-section-title"), uistate.T("budgetsGlance.planNextUnbudgetedSection")),
					Span(css.Class("pnm-kpi-sub"), fmt.Sprintf("%d categories", len(plan.Unbudgeted))),
				),
				Div(css.Class("pnm-list"),
					unbudgetedNodes,
				),
			)),
		),
		Footer: Div(css.Class("pnm-footer-bar"),
			Div(css.Class("pnm-footer-status"), Attr("data-testid", "plan-next-footer-status"),
				IfElse(invalid,
					Span(css.Class("pnm-footer-delta is-down"), uistate.T("budgetsGlance.planNextFixInvalidShort")),
					Fragment(
						Div(css.Class("pnm-footer-figures"),
							Span(css.Class("pnm-footer-total"), uistate.T("budgetsGlance.planNextPlanTotal", fmtMoney(money.New(sum.ProjectedMonthlyTotal, base)))),
							Span(ClassStr(footerDeltaCls), footerDelta),
						),
						If(overCeiling, Label(css.Class("pnm-footer-confirm"),
							Input(Type("checkbox"), css.Class("cf-check"),
								Attr("data-testid", "plan-next-allow-over"),
								CheckedIf(confirmOverCeiling.Get()),
								onConfirmOverChange),
							Span(uistate.T("budgetsGlance.planNextAllowExceed")),
						)),
					),
				),
			),
			Div(css.Class("pnm-footer-actions"),
				uiw.ActionButton(uiw.ActionButtonProps{Label: uistate.T("action.cancel"), TestID: "plan-next-cancel", OnClick: closeDialog}),
				uiw.ActionButton(uiw.ActionButtonProps{Label: applyLabel, Kind: uiw.ActionPrimary, TestID: "plan-next-apply", Disabled: applyDisabled, OnClick: applyPlan}),
			),
		),
	})
}

type planNextMonthRowProps struct {
	Row          budgetview.NextMonthRow
	Base         string
	Draft        string
	Error        string
	ActualPrefix string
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
	rowCls := "pnm-row"
	lockPillCls := "pnm-lock-pill"
	lockLabel := "Lock"
	if r.Locked {
		rowCls += " is-locked"
		lockPillCls += " is-locked"
		lockLabel = "Locked"
	}
	actualLbl := p.ActualPrefix
	if actualLbl == "" {
		actualLbl = "Last actual"
	}
	return Div(ClassStr(rowCls), Attr("data-testid", "plan-next-row-"+r.BudgetID),
		Div(css.Class("pnm-row-main"),
			Div(css.Class("pnm-row-left"),
				Label(ClassStr(lockPillCls), Title(uistate.T("budgetsGlance.planNextLockTitle")),
					Input(append([]any{css.Class("cf-check"), Type("checkbox"), Attr("data-testid", "plan-next-lock-"+r.BudgetID), Attr("aria-label", uistate.T("budgetsGlance.planNextLockAria", r.Name)), OnChange(onLock)}, checkedAttr(r.Locked)...)...),
					Span(lockLabel),
				),
				Div(css.Class("pnm-row-text"),
					Div(css.Class("pnm-row-title-line"),
						Span(css.Class("pnm-row-name"), r.Name),
						If(cadenceTag != "", Span(css.Class("pnm-cadence-pill"), fmt.Sprintf("%s · %s/%s", cadenceTag, fmtMoney(money.New(r.NativeProposedMinor(), p.Base)), cadenceTag))),
					),
					Div(css.Class("pnm-row-meta"),
						Span(fmt.Sprintf("%s: %s", actualLbl, fmtMoney(money.New(r.LastActualMinor, p.Base)))),
						Span(uistate.T("budgetsGlance.planNextCurrentLimit", fmtMoney(money.New(r.CurrentLimitMinor, p.Base)))),
					),
				),
			),
			Div(css.Class("pnm-row-input-wrap"),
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
	return Div(css.Class("pnm-row"), Attr("data-testid", "plan-next-unb-"+c.CategoryID),
		Div(css.Class("pnm-row-main"),
			Div(css.Class("pnm-row-text"),
				Span(css.Class("pnm-row-name"), c.Name),
				Span(css.Class("pnm-kpi-sub"), uistate.T("budgetsGlance.planNextLastActual", fmtMoney(money.New(c.ActualMinor, p.Base)))),
			),
			Div(css.Class("pnm-unb-actions"),
				Attr("role", "group"),
				Attr("aria-label", c.Name+" — unbudgeted choice"),
				If(!c.Uncategorized, Button(ClassStr(btnCls(c.Action == "include")), Type("button"),
					Attr("data-testid", "plan-next-unb-include-"+c.CategoryID),
					Attr("aria-pressed", ariaBool(c.Action == "include")),
					OnClick(onInclude), uistate.T("budgetsGlance.planNextUnbInclude"))),
				Button(ClassStr(btnCls(c.Action == "" || c.Action == "leave")), Type("button"),
					Attr("data-testid", "plan-next-unb-leave-"+c.CategoryID),
					Attr("aria-pressed", ariaBool(c.Action == "" || c.Action == "leave")),
					OnClick(onLeave), uistate.T("budgetsGlance.planNextUnbLeave")),
				Button(ClassStr(btnCls(c.Action == "skip")), Type("button"),
					Attr("data-testid", "plan-next-unb-skip-"+c.CategoryID),
					Attr("aria-pressed", ariaBool(c.Action == "skip")),
					OnClick(onSkip), uistate.T("budgetsGlance.planNextUnbSkip")),
			),
		),
	)
}
