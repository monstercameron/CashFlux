// SPDX-License-Identifier: MIT

package workflows

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/transfer"
	"github.com/monstercameron/CashFlux/internal/workflow"
)

// transferDescription is the text of the transactions a workflow books.
const transferDescription = "Automated transfer"

// apply does one effect of a run and notes on it how it went. An error means that the whole command
// has to be given up; a reason why this one effect is impossible is no error.
func (e *engine) apply(w workflow.Workflow, run workflow.Run, place int) error {
	effect := &run.Effects[place]
	if workflow.OncePerChange(effect.Kind) {
		if e.once[effect.Kind] {
			skip(effect, ProblemOncePerChange)
			return nil
		}
		e.once[effect.Kind] = true
	}
	switch effect.Kind {
	case workflow.ActionNotify:
		if strings.TrimSpace(effect.Message) == "" {
			fail(effect, ProblemMessage)
			return nil
		}
		e.tx.Notify(NoticeMessage, effect.Message)
		return nil
	case workflow.ActionCreateTask:
		return e.createTask(effect, idOf("task", run.ID, strconv.Itoa(place)))
	case workflow.ActionSetCategory, workflow.ActionAddTag, workflow.ActionFlagReview:
		return e.changeTransaction(effect)
	case workflow.ActionFlagBudgetOver:
		return e.flagBudgets(effect, run.ID)
	case workflow.ActionTransfer:
		return e.transfer(w, run, effect, place)
	case workflow.ActionApplyRules, workflow.ActionPostRecurring, workflow.ActionAgentRun:
		// Another part of the app does it once this command is saved. See errands.go.
		effect.State = workflow.EffectWaiting
		return nil
	default:
		fail(effect, ProblemUnknownAction)
		return nil
	}
}

// createTask adds a to-do, unless one with the same title is still open.
func (e *engine) createTask(effect *workflow.Effect, id string) error {
	if strings.TrimSpace(effect.Title) == "" {
		fail(effect, ProblemTaskTitle)
		return nil
	}
	tasks, err := kernel.List(e.tx, kernel.Tasks)
	if err != nil {
		return err
	}
	for _, task := range tasks {
		if task.Status == domain.StatusOpen && task.Title == effect.Title {
			skip(effect, ProblemTaskOpen)
			return nil
		}
	}
	task := domain.Task{ID: id, Title: effect.Title, Notes: effect.Notes,
		Status: domain.StatusOpen, Priority: domain.PriorityMedium, Source: domain.SourceManual}
	if effect.ResolveCondition != "" {
		task.Resolve = &domain.TaskResolve{Condition: effect.ResolveCondition}
	}
	return kernel.Put(e.tx, kernel.Tasks, task)
}

// changeTransaction sets the category or adds a tag to the transaction that started the workflow.
func (e *engine) changeTransaction(effect *workflow.Effect) error {
	txn, ok, err := kernel.Get(e.tx, kernel.Transactions, effect.TxnID)
	if err != nil {
		return err
	}
	if !ok {
		skip(effect, ProblemTransactionGone)
		return nil
	}
	if effect.Kind == workflow.ActionSetCategory {
		_, known, err := kernel.Get(e.tx, kernel.Categories, effect.CategoryID)
		if err != nil {
			return err
		}
		switch {
		case !known:
			fail(effect, ProblemCategoryGone)
			return nil
		case len(txn.Splits) > 0:
			skip(effect, ProblemSplit)
			return nil
		}
	}
	changed, ok := workflow.ChangeTransaction(txn, *effect)
	if !ok {
		skip(effect, ProblemAlreadySo)
		return nil
	}
	return kernel.Put(e.tx, kernel.Transactions, changed)
}

// flagBudgets adds a to-do for each budget that is over its limit and has none yet.
func (e *engine) flagBudgets(effect *workflow.Effect, runID string) error {
	in, err := kernelread.Budgets(e.tx, e.tx.Now())
	if err != nil {
		return err
	}
	budgets, err := kernel.List(e.tx, kernel.Budgets)
	if err != nil {
		return err
	}
	tasks, err := kernel.List(e.tx, kernel.Tasks)
	if err != nil {
		return err
	}
	added := false
	for _, budget := range budgets {
		view := budgeting.EvaluateViewBudget(budget, in)
		if !view.Valid || view.Status.State != budgeting.StateOver {
			continue
		}
		task := overBudgetTask(budget, view.Status.Percent)
		if task.ID = idOf("task", runID, budget.ID); flagged(tasks, task) {
			continue
		}
		added = true
		if err := kernel.Put(e.tx, kernel.Tasks, task); err != nil {
			return err
		}
	}
	if !added {
		skip(effect, ProblemNoneOver)
	}
	return nil
}

func flagged(tasks []domain.Task, flag domain.Task) bool {
	for _, task := range tasks {
		same := task.RelatedType == flag.RelatedType && task.RelatedID == flag.RelatedID ||
			task.RelatedID == "" && task.Title == flag.Title
		if same && task.Status == domain.StatusOpen {
			return true
		}
	}
	return false
}

// overBudgetTask is the to-do for a budget over its limit. The copy keys in it let a page show it
// in the reader's language; the texts themselves are for exports and older versions.
func overBudgetTask(budget domain.Budget, percent int) domain.Task {
	title, key := "Budget over limit: "+budget.Name, "tasks.budgetOverLimit"
	if budget.IsSaving() {
		title, key = "Savings target needs funding: "+budget.Name, "tasks.budgetSavingShortfall"
	}
	return domain.Task{
		Title: title, Notes: fmt.Sprintf("Budget %q is at %d%% of its limit.", budget.Name, percent),
		Status: domain.StatusOpen, Priority: domain.PriorityMedium, Source: domain.SourceManual,
		RelatedType: domain.RelatedBudget, RelatedID: budget.ID,
		Custom: map[string]any{"titleKey": key, "titleArgs": []any{budget.Name},
			"notesKey": "tasks.budgetOverNotes", "notesArgs": []any{budget.Name, percent}},
	}
}

// transfer moves money. A scheduled transfer happens once a period, whether the schedule or a
// person starts it: its transactions get their ids from the period, so a second device that does
// the same makes the same records.
func (e *engine) transfer(w workflow.Workflow, run workflow.Run, effect *workflow.Effect, place int) error {
	h, err := readHousehold(e.tx)
	if err != nil {
		return err
	}
	from, to := h.accounts[effect.TransferFromAccountID], h.accounts[effect.TransferToAccountID]
	effect.Summary = fmt.Sprintf("Move %s %s from %s to %s",
		money.FormatMinor(effect.TransferAmount, currency.Decimals(from.Currency)), from.Currency, from.Name, to.Name)
	if problem := h.transferProblem(effect.TransferFromAccountID, effect.TransferToAccountID, effect.TransferAmount); problem != "" {
		fail(effect, problem)
		return nil
	}
	id := effect.DedupeKey
	if id == "" {
		id = run.ID + ":" + strconv.Itoa(place)
	} else if moved, err := e.moved(id); err != nil || moved {
		skip(effect, ProblemAlreadyMoved)
		return err
	}
	rows, err := transfer.Build(from, to, transfer.Details{ID: id, Amount: effect.TransferAmount, Date: e.tx.Today(),
		Description: transferDescription, Source: domain.TxnSourceRecurring}, h.rates)
	if errors.Is(err, transfer.ErrAmount) {
		fail(effect, ProblemAmount)
		return nil
	}
	if err != nil {
		return err
	}
	for _, row := range rows.All() {
		if err := kernel.Create(e.tx, kernel.Transactions, row); err != nil {
			return err
		}
	}
	return nil
}

// moved reports whether the transfer with a key has already happened: it is in the ledger, or an
// earlier run did it and somebody deleted the transactions since.
func (e *engine) moved(key string) (bool, error) {
	_, booked, err := kernel.Get(e.tx, kernel.Transactions, transfer.RowID(key, "out"))
	if err != nil || booked {
		return booked, err
	}
	runs, err := kernel.List(e.tx, kernel.WorkflowRuns)
	if err != nil {
		return false, err
	}
	for _, run := range runs {
		for _, effect := range run.Effects {
			if effect.Kind == workflow.ActionTransfer && effect.DedupeKey == key && effect.State == workflow.EffectDone && !run.DryRun {
				return true, nil
			}
		}
	}
	return false, nil
}
