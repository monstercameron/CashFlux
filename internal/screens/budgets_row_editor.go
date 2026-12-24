// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"context"
	"syscall/js"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/kernel"
	budgetkernel "github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/uistate"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	"github.com/monstercameron/GoWebComponents/v8/ui"
)

// budgetRowLimitDraftResult carries the explicit results for useBudgetRowLimitDraft.
type budgetRowLimitDraftResult struct {
	limitEditing      ui.State[bool]
	limitRestoreFocus ui.State[bool]
	limitDraft        ui.State[string]
	opened            ui.State[budgetkernel.Form]
	limitInputRef     ui.DOMRef
	limitButtonRef    ui.DOMRef
	limitDec          int
	limitErrID        string
	limitErrMsg       string
	limitSaveTitle    string
	startLimitEdit    ui.Handler
	cancelLimitEdit   ui.Handler
}

// useBudgetRowLimitDraft owns the inline base-limit draft and edit/cancel state.
func useBudgetRowLimitDraft(s budgeting.Status) budgetRowLimitDraftResult {
	// G1: inline limit editing — clicking the limit figure swaps it for a compact
	// number input (Enter/✓ saves, ✕ cancels), so the single most frequent budget
	// edit never costs a modal round-trip. Edits the BASE limit; the effective-cap
	// line explains any carry/boost delta.
	limitEditing := ui.UseState(false)
	limitRestoreFocus := ui.UseState(false)
	limitDraft := ui.UseState("")
	opened := ui.UseState(budgetkernel.Form{})
	viewedPeriod := uistate.UsePeriod().Get()
	limitInputRef := ui.UseDOMRef()
	limitButtonRef := ui.UseDOMRef()
	limitDec := currency.Decimals(s.Budget.Limit.Currency)
	// C665: the field advertises min="0.01" and the browser's own validation does
	// nothing for it, because the value is read out of state on submit rather than
	// through form validity. Typing -1 left ✓ live, and pressing it silently threw
	// the edit away — a negative limit is refused, but so is any feedback that it
	// happened. The draft is now validated on every keystroke: ✓ goes dead, the
	// reason is stated inline, and the editor stays open with the text intact.
	_, limitProblem := budgeting.ParseLimitMajor(limitDraft.Get(), limitDec)
	limitErrID := "budget-limit-err-" + s.Budget.ID
	limitErrMsg := budgetLimitError(limitProblem, s.Budget.Limit.Currency)
	limitSaveTitle := uistate.T("action.save")
	if limitErrMsg != "" {
		limitSaveTitle = uistate.T("budgets.limitSaveBlocked")
	}
	ui.UseEffect(func() func() {
		if !limitEditing.Get() {
			return nil
		}
		limitInputRef.Focus()
		// The framework ref owns focus after the editor mounts. Selecting the
		// focused input preserves the existing quick-replace keyboard workflow.
		if doc := js.Global().Get("document"); doc.Truthy() {
			if active := doc.Get("activeElement"); active.Truthy() {
				active.Call("select")
			}
		}
		return nil
	}, limitEditing.Get())
	startLimitEdit := ui.UseEvent(Prevent(func() {
		// The displayed period can precede later edits to the standing plan.
		form, err := openBudget(s.Budget.ID, budgetViewAnchor(viewedPeriod, budgetNow()))
		if err != nil {
			uistate.PostNotice(uistate.KernelProblem(err), true)
			return
		}
		opened.Set(form)
		limitDraft.Set(money.FormatMinor(form.Amount.Amount, limitDec))
		limitEditing.Set(true)
	}))
	cancelLimitEdit := ui.UseEvent(Prevent(func() {
		limitRestoreFocus.Set(true)
		limitEditing.Set(false)
	}))
	return budgetRowLimitDraftResult{
		limitEditing: limitEditing, limitRestoreFocus: limitRestoreFocus, limitDraft: limitDraft, opened: opened, limitInputRef: limitInputRef, limitButtonRef: limitButtonRef, limitDec: limitDec,
		limitErrID: limitErrID, limitErrMsg: limitErrMsg, limitSaveTitle: limitSaveTitle, startLimitEdit: startLimitEdit,
		cancelLimitEdit: cancelLimitEdit,
	}
}

// budgetRowLimitKeyboardProps carries the explicit inputs for useBudgetRowLimitKeyboard.
type budgetRowLimitKeyboardProps struct {
	limitRestoreFocus ui.State[bool]
	limitEditing      ui.State[bool]
	limitDraft        ui.State[string]
	limitDec          int
	opened            ui.State[budgetkernel.Form]
}

// useBudgetRowLimitKeyboard registers the inline editor keyboard and input handlers.
func useBudgetRowLimitKeyboard(p budgetRowLimitKeyboardProps) (ui.Handler, ui.Handler) {
	limitKeyDown := ui.UseEvent(func(e ui.KeyboardEvent) {
		switch e.GetKey() {
		case "Escape":
			e.PreventDefault()
			p.limitRestoreFocus.Set(true)
			p.limitEditing.Set(false)
		case "Enter":
			e.PreventDefault()
			// The form submit owns validation and persistence.
			amt, prob := budgeting.ParseLimitMajor(p.limitDraft.Get(), p.limitDec)
			if prob.OK() {
				saveBudgetLimit(p.opened.Get(), amt, p.limitEditing, p.limitRestoreFocus)
			}
		}
	})
	onLimitDraft := ui.UseEvent(func(v string) { p.limitDraft.Set(v) })

	return limitKeyDown, onLimitDraft
}

// budgetRowLimitSaveProps carries the explicit inputs for useBudgetRowLimitSave.
type budgetRowLimitSaveProps struct {
	limitDraft        ui.State[string]
	limitDec          int
	opened            ui.State[budgetkernel.Form]
	limitEditing      ui.State[bool]
	limitRestoreFocus ui.State[bool]
	limitButtonRef    ui.DOMRef
}

// useBudgetRowLimitSave registers the submit handler and focus-restoration effect.
func useBudgetRowLimitSave(p budgetRowLimitSaveProps) ui.Handler {
	saveLimitEdit := ui.UseEvent(Prevent(func() {
		amt, prob := budgeting.ParseLimitMajor(p.limitDraft.Get(), p.limitDec)
		if !prob.OK() {
			// Hold the editor open on a bad value. Closing it discarded the typed
			// text and left the old figure back on the card as though nothing had
			// been attempted — the failure mode that made a rejected negative
			// indistinguishable from a saved one.
			return
		}
		saveBudgetLimit(p.opened.Get(), amt, p.limitEditing, p.limitRestoreFocus)
	}))
	ui.UseEffect(func() func() {
		if !p.limitRestoreFocus.Get() {
			return nil
		}
		p.limitButtonRef.Focus()
		p.limitRestoreFocus.Set(false)
		return nil
	}, p.limitRestoreFocus.Get())

	return saveLimitEdit
}

// saveBudgetLimit closes the editor and saves after the browser has had a chance to paint that. A
// failed save opens the editor again with what was typed. Success is withheld until the change is
// durable.
func saveBudgetLimit(opened budgetkernel.Form, amount int64, editing, restoreFocus ui.State[bool]) {
	editing.Set(false)
	restoreFocus.Set(true)
	if opened.Amount.Amount == amount {
		return
	}
	edit := budgetkernel.Edit{Draft: opened.Draft, Stamp: opened.Stamp}
	edit.Amount = money.New(amount, opened.Amount.Currency)
	after(0, func() {
		receipt, done := runBudgetsNoticed(func(ctx context.Context, api budgetkernel.API) (kernel.Receipt, error) { return api.Edit(ctx, edit) })
		if !done {
			editing.Set(true)
			return
		}
		finished := false
		after(300, func() {
			if !finished {
				uistate.PostNotice(uistate.T("budgets.limitSaving"), false)
			}
		})
		appstate.Default.RequestDurable(func(result appstate.DurableResult) {
			finished = true
			if result.Err != nil {
				uistate.PostNotice(budgetErrorText(result.Err), true)
				return
			}
			uistate.PostKernelUndo(uistate.T("budgets.limitChangedToast", fmtMoney(edit.Amount)), receipt)
		})
	})
}

// after runs a function once, some milliseconds from now.
func after(milliseconds int, run func()) {
	var callback js.Func
	callback = js.FuncOf(func(js.Value, []js.Value) any {
		callback.Release()
		run()
		return nil
	})
	js.Global().Call("setTimeout", callback, milliseconds)
}
