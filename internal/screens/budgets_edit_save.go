// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"context"
	"strconv"
	"strings"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/kernel"
	budgetkernel "github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/uistate"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	"github.com/monstercameron/GoWebComponents/v8/ui"
)

// budgetEditSaveProps carries the explicit inputs for useBudgetEditSave.
type budgetEditSaveProps struct {
	app            *appstate.App
	done           func()
	opened         budgetkernel.Form
	limitMajor     string
	nameS          ui.State[string]
	ev             entityVarState
	errS           ui.State[string]
	limitS         ui.State[string]
	dec            int
	cur            string
	periodS        ui.State[string]
	ownerS         ui.State[string]
	rolloverS      ui.State[bool]
	rolloverCapS   ui.State[string]
	methodologyS   ui.State[string]
	customEditVals ui.State[map[string]string]
	targetKindS    ui.State[string]
	targetAmtS     ui.State[string]
	targetDateS    ui.State[string]
	linkedGoalS    ui.State[string]
}

// draft reads the form, or returns the wording for something it cannot read.
func (p budgetEditSaveProps) draft() (budgetkernel.Draft, string) {
	d := p.opened.Draft
	d.Name, d.FormulaName = p.nameS.Get(), p.ev.VarName.Get()
	if p.limitS.Get() != p.limitMajor {
		amount, problem := budgeting.ParseLimitMajor(p.limitS.Get(), p.dec)
		if !problem.OK() {
			return d, budgetLimitError(problem, p.cur)
		}
		d.Amount = money.New(amount, p.cur)
	}
	d.Period, d.OwnerID = budgetkernel.Period(p.periodS.Get()), p.ownerS.Get()
	d.CarryOver, d.Method = p.rolloverS.Get(), budgetkernel.Method(p.methodologyS.Get())
	if n, err := strconv.Atoi(p.rolloverCapS.Get()); err == nil {
		d.CarryPeriods = n
	}
	custom, issues := customValuesToMap(p.app.CustomFieldDefsFor("budget"), p.customEditVals.Get())
	if len(issues) > 0 {
		return d, strings.Join(issues, " ")
	}
	d.Custom = custom
	return p.withTarget(d)
}

func (p budgetEditSaveProps) withTarget(d budgetkernel.Draft) (budgetkernel.Draft, string) {
	d.Target = budgetkernel.Target{Kind: budgetkernel.TargetKind(p.targetKindS.Get()), Amount: money.Zero(p.cur)}
	if d.Target.Kind == budgetkernel.NoTarget {
		return d, ""
	}
	if d.Target.Kind == budgetkernel.ByDate {
		d.Target.GoalID = strings.TrimSpace(p.linkedGoalS.Get())
		if text := strings.TrimSpace(p.targetDateS.Get()); text != "" {
			date, err := dateutil.ParseDate(text)
			if err != nil {
				return d, uistate.T(budgetkernel.ProblemTargetDate)
			}
			d.Target.Date = date
		}
	}
	if text := strings.TrimSpace(p.targetAmtS.Get()); text != "" {
		amount, err := money.ParseMinor(text, p.dec)
		if err != nil {
			return d, uistate.T(budgetkernel.ProblemTargetAmount)
		}
		d.Target.Amount = money.New(amount, p.cur)
	}
	return d, ""
}

// useBudgetEditSave registers full-edit persistence. What a budget counts is managed in its own
// editor (C1), so this save leaves it as it is.
func useBudgetEditSave(p budgetEditSaveProps) ui.Handler {
	return ui.UseEvent(Prevent(func() {
		if p.app == nil {
			p.done()
			return
		}
		draft, problem := p.draft()
		if problem != "" {
			p.errS.Set(problem)
			return
		}
		if _, err := runBudgets(func(ctx context.Context, api budgetkernel.API) (kernel.Receipt, error) {
			return api.Edit(ctx, budgetkernel.Edit{Draft: draft, Stamp: p.opened.Stamp})
		}); err != nil {
			p.errS.Set(uistate.KernelProblem(err))
			return
		}
		p.done()
	}))
}
