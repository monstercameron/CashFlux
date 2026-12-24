// SPDX-License-Identifier: MIT

//go:build js && wasm

package app

import (
	"github.com/monstercameron/CashFlux/internal/screens"
	uiw "github.com/monstercameron/CashFlux/internal/ui"
	"github.com/monstercameron/CashFlux/internal/uistate"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	uic "github.com/monstercameron/GoWebComponents/v8/ui"
)

// AddHost is mounted at the shell root (beside QuickAddHost). It reads the
// AddTarget atom and renders the matching entity's add form inside a FlipPanel
// modal. When the atom is empty no overlay is shown.
//
// The FlipPanel is configured with CloseOnly: true so its footer is a single
// "Close" button — the add form owns its own submit button and errText.
// On a successful add the form calls OnDone (which sets AddTarget to ""),
// closing the modal. On a validation error the form stays open.
func AddHost() uic.Node {
	target := uistate.UseAddTarget()
	taskParent := uistate.UseTaskAddParent() // hook — must run every render, before the early return
	taskDue := uistate.UseTaskAddDue()       // hook — likewise (calendar day-click preset)
	taskSeed := uistate.UseTaskAddSeed()     // hook — the cross-surface pre-fill (e.g. txn → follow-up task)
	budgetSeed := uistate.UseBudgetAddSeed() // hook — pre-fill for "Budget this" / copy-an-existing-budget
	uistate.UseTodoFilterLink()              // hook — capture the to-do link filter so SetTodoFilterLink works app-wide (txn "N follow-ups" chip → filtered /todo)
	uistate.UseTodoFilterLinkID()            // hook — capture the specific-entity narrowing so a budget card's to-do panel can deep-link to just that budget's follow-ups

	if target.Get() == "" {
		return Fragment()
	}

	// Closing the add modal also clears any pending sub-task parent, calendar due preset,
	// and cross-surface seed so the next plain "Add task" starts clean.
	budgetDirty := uic.UseRef(false)
	uic.UseEffect(func() func() {
		budgetDirty.Set(false)
		setFormDirty("budget-add", false)
		return func() { setFormDirty("budget-add", false) }
	}, target.Get())
	close := func() {
		budgetDirty.Set(false)
		setFormDirty("budget-add", false)
		uistate.SetAddTarget("")
		uistate.SetTaskAddParent("")
		uistate.SetTaskAddDue("")
		uistate.SetTaskAddSeed(uistate.TaskAddSeed{})
		uistate.SetBudgetAddSeed(uistate.BudgetAddSeed{})
	}
	guardedBudgetClose := func() {
		if !budgetDirty.Get() {
			close()
			return
		}
		uistate.ConfirmModalLabeled(uistate.T("dialog.discardConfirm"), uistate.T("dialog.discardBtn"), true, func(ok bool) {
			if ok {
				close()
			}
		})
	}

	switch target.Get() {
	case "goal":
		// NoFooter + FlushBody: the form owns a pinned Cancel + Add goal bar.
		return uiw.FlipPanel(uiw.FlipPanelProps{
			Title:     uistate.T("goals.add"),
			Width:     "600px",
			Height:    "700px",
			NoFooter:  true,
			FlushBody: true,
			OnClose:   close,
			Back:      uic.CreateElement(screens.GoalAddForm, screens.GoalAddFormProps{OnDone: close}),
		})
	case "account":
		// Standard pinned Cancel + Add account footer (submits the body form by id).
		return uiw.FlipPanel(uiw.FlipPanelProps{
			Title:     uistate.T("accounts.addTitle"),
			Width:     uiw.FlipMediumW,
			Height:    uiw.FlipMediumH,
			FormID:    "account-add-form",
			SaveLabel: uistate.T("accounts.addTitle"),
			OnClose:   close,
			Back:      uic.CreateElement(screens.AccountAddForm, screens.AccountAddFormProps{OnDone: close}),
		})
	case "service":
		return uiw.FlipPanel(uiw.FlipPanelProps{
			Title:     uistate.T("services.add"),
			Width:     uiw.FlipMediumW,
			Height:    uiw.FlipMediumH,
			FormID:    "service-add-form",
			SaveLabel: uistate.T("services.add"),
			OnClose:   close,
			Back:      uic.CreateElement(screens.ServiceAddForm, screens.ServiceAddFormProps{OnDone: close}),
		})
	case "debt":
		// Add debt: the same account form, pre-set to a liability (credit card) so the
		// Debt page's "Add debt" never silently creates a checking asset — the APR /
		// limit / minimum / due-day fields show immediately. Debt-specific title.
		return uiw.FlipPanel(uiw.FlipPanelProps{
			Title:     uistate.T("debt.addDebt"),
			Width:     uiw.FlipMediumW,
			Height:    uiw.FlipMediumH,
			FormID:    "account-add-form",
			SaveLabel: uistate.T("debt.addDebt"),
			OnClose:   close,
			Back:      uic.CreateElement(screens.AccountAddForm, screens.AccountAddFormProps{OnDone: close, PrefillLiability: true}),
		})
	case "budget":
		// NoFooter + FlushBody: the form owns its own Cancel + Add budget bar, pinned to
		// the bottom so it never scrolls off; no separate Close footer, no dead space.
		return uiw.FlipPanel(uiw.FlipPanelProps{
			Title:     uistate.T("budgets.add"),
			Width:     uiw.FlipMediumW,
			Height:    uiw.FlipMediumH,
			NoFooter:  true,
			FlushBody: true,
			OnClose:   guardedBudgetClose,
			Back:      uic.CreateElement(screens.BudgetAddForm, screens.BudgetAddFormProps{OnDone: close, Seed: budgetSeed.Get(), OnDirtyChange: func(v bool) { budgetDirty.Set(v); setFormDirty("budget-add", v) }}),
		})
	case "task":
		// NoFooter: the form is a two-zone "compose slip" that bleeds to the panel edges
		// and owns its own footer (summary + Cancel + Add). When a parent is set the same
		// full form composes a sub-task (title reflects that).
		taskTitle := uistate.T("todo.addTitle")
		if taskParent.Get() != "" {
			taskTitle = uistate.T("todo.subtaskTitle")
		}
		return uiw.FlipPanel(uiw.FlipPanelProps{
			Title:     taskTitle,
			Width:     uiw.FlipLargeW,
			Height:    uiw.FlipLargeH,
			NoFooter:  true,
			FlushBody: true,
			OnClose:   close,
			Back: uic.CreateElement(screens.TaskAddForm, screens.TaskAddFormProps{
				OnDone: close, ParentID: taskParent.Get(), PresetDue: taskDue.Get(),
				PresetTitle: taskSeed.Get().Title, PresetNotes: taskSeed.Get().Notes, PresetLinkType: taskSeed.Get().LinkType, PresetLinkID: taskSeed.Get().LinkID,
				PresetPriority: taskSeed.Get().Priority,
			}),
		})
	case "category":
		return uiw.FlipPanel(uiw.FlipPanelProps{
			Title:     uistate.T("categories.add"),
			Width:     uiw.FlipSmallW,
			Height:    uiw.FlipSmallH,
			FormID:    "category-add-form",
			SaveLabel: uistate.T("categories.add"),
			OnClose:   close,
			Back:      uic.CreateElement(screens.CategoryAddForm, screens.CategoryAddFormProps{OnDone: close}),
		})
	case "member":
		return uiw.FlipPanel(uiw.FlipPanelProps{
			Title:     uistate.T("members.add"),
			Width:     uiw.FlipSmallW,
			Height:    uiw.FlipSmallH,
			FormID:    "member-add-form",
			SaveLabel: uistate.T("members.add"),
			OnClose:   close,
			Back:      uic.CreateElement(screens.MemberAddForm, screens.MemberAddFormProps{OnDone: close}),
		})
	case "rule":
		return uiw.FlipPanel(uiw.FlipPanelProps{
			Title:     uistate.T("rules.add"),
			Width:     uiw.FlipMediumW,
			Height:    uiw.FlipMediumH,
			FormID:    "rule-add-form",
			SaveLabel: uistate.T("rules.add"),
			OnClose:   close,
			Back:      uic.CreateElement(screens.RuleAddForm, screens.RuleAddFormProps{OnDone: close}),
		})
	default:
		return Fragment()
	}
}
