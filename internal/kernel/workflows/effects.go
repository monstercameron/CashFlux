// SPDX-License-Identifier: MIT

package workflows

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/moneyback"
	"github.com/monstercameron/CashFlux/internal/ruleapply"
	"github.com/monstercameron/CashFlux/internal/transfer"
	"github.com/monstercameron/CashFlux/internal/workflow"
)

// transferDescription is the text of the transactions a workflow books.
const transferDescription = "Automated transfer"

// How the summaries of the actions begin that say how many payments they concerned. A page reads the number back.
const (
	bookedSummary = "Book what is due: "
	filedSummary  = "Apply rules: "
)

// effect does one action of a run, or notes on the effect why there is nothing to do or why it is
// impossible. An error means that the whole command has to be given up.
func (e *engine) effect(run workflow.Run, place int, at occasion) error {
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
		return e.createTask(effect, taskID(run.ID, place))
	case workflow.ActionSetCategory, workflow.ActionAddTag, workflow.ActionFlagReview:
		return e.changeTransaction(effect)
	case workflow.ActionFlagBudgetOver:
		return e.flagBudgets(effect, run.ID, at)
	case workflow.ActionTransfer:
		return e.transfer(effect, run.ID+":"+strconv.Itoa(place))
	case ActionRoundUp, ActionSpareMoney:
		return e.monthly(effect)
	case workflow.ActionApplyRules:
		return e.applyRules(effect)
	case workflow.ActionPostRecurring:
		return e.bookDue(effect)
	case workflow.ActionAgentRun:
		// It is asked once this command is saved, because a question cannot be taken back. See errands.go.
		effect.State = workflow.EffectWaiting
		return nil
	default:
		fail(effect, ProblemUnknownAction)
		return nil
	}
}

// bookDue books the bills and income that are due and book themselves, in the same step as the run.
func (e *engine) bookDue(effect *workflow.Effect) error {
	count, err := e.books(e.tx)
	effect.Summary = fmt.Sprintf(bookedSummary+"%d booked", count)
	e.booked = e.booked || count > 0
	return err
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
	if slices.ContainsFunc(tasks, func(task domain.Task) bool {
		return task.Status == domain.StatusOpen && task.Title == effect.Title
	}) {
		skip(effect, ProblemTaskOpen)
		return nil
	}
	return kernel.Put(e.tx, kernel.Tasks, newTask(id, *effect))
}

func taskID(runID string, place int) string { return idOf("task", runID, strconv.Itoa(place)) }

// newTask is the to-do an action adds.
func newTask(id string, effect workflow.Effect) domain.Task {
	task := domain.Task{ID: id, Title: effect.Title, Notes: effect.Notes,
		Status: domain.StatusOpen, Priority: domain.PriorityMedium, Source: domain.SourceManual}
	if effect.ResolveCondition != "" {
		task.Resolve = &domain.TaskResolve{Condition: effect.ResolveCondition}
	}
	return task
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
	back := txn.MoneyBack
	if effect.Kind == workflow.ActionSetCategory {
		h, err := e.household()
		if err != nil {
			return err
		}
		switch category, known := h.categories[effect.CategoryID]; {
		case !known:
			fail(effect, ProblemCategoryGone)
			return nil
		case txn.IsTransfer() || txn.IsBalanceCheckpoint():
			skip(effect, ProblemAlreadySo)
			return nil
		case txn.IsMoneyBack() && category.Kind == domain.KindIncome:
			skip(effect, ProblemMoneyBack)
			return nil
		case !txn.CategoryFits(category.Kind):
			skip(effect, ProblemAlreadySo)
			return nil
		case len(txn.Splits) > 0:
			skip(effect, ProblemSplit)
			return nil
		}
		filed := txn
		moneyback.File(&filed, effect.CategoryID, h.accounts[txn.AccountID], func(id string) (income, exists bool) {
			category, exists := h.categories[id]
			return category.Kind == domain.KindIncome, exists
		})
		back = filed.MoneyBack
	}
	changed, ok := workflow.ChangeTransaction(txn, *effect)
	if !ok {
		skip(effect, ProblemAlreadySo)
		return nil
	}
	changed.MoneyBack = back
	e.booked = true
	return kernel.Put(e.tx, kernel.Transactions, changed)
}

// applyRules fills uncategorized transactions using ruleapply.FillIn inside the same kernel
// transaction as the workflow run, so existing categories are preserved and Undo reverts every change.
func (e *engine) applyRules(effect *workflow.Effect) error {
	in, err := kernelread.Rules(e.tx)
	if err != nil {
		return err
	}
	txns, err := kernel.List(e.tx, kernel.Transactions)
	if err != nil {
		return err
	}
	filer := ruleapply.New(in)
	changed := 0
	for _, txn := range txns {
		if !ruleapply.Concerns(txn) || dateutil.RecordedDay(txn.Date, e.now).After(e.today) {
			continue
		}
		filed, ok := filer.Refile(txn, ruleapply.FillIn, "")
		if !ok {
			continue
		}
		if err := kernel.Put(e.tx, kernel.Transactions, filed); err != nil {
			return err
		}
		changed++
	}
	if changed == 0 {
		skip(effect, ProblemAlreadySo)
		return nil
	}
	effect.Summary = fmt.Sprintf(filedSummary+"%d updated", changed)
	e.booked = true
	return nil
}

// flagBudgets adds a to-do for each budget that is over its limit and has none yet. When that is what started the run,
// it is about the day on which it happened.
func (e *engine) flagBudgets(effect *workflow.Effect, runID string, at occasion) error {
	when := e.now
	if at.event == workflow.TriggerBudgetExceeded && !at.day.IsZero() {
		when = timeOn(at.day, e.now)
	}
	in, err := kernelread.Budgets(e.tx, when)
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
	var added []domain.Task
	if everyday, ok := in.EverydayBudget(); ok && everyday.Valid && everyday.Status.State == budgeting.StateOver {
		task := overEverydayTask(everyday.Status.Percent)
		if task.ID = idOf("task", runID, budgeting.EverydayID); !flagged(tasks, task) {
			added = append(added, task)
		}
	}
	for _, budget := range budgeting.OneByOne(budgets, in.HouseholdMethod) {
		if !in.Period.Begun(budget) {
			continue
		}
		view := budgeting.EvaluateViewBudget(budget, in)
		status := view.Status.Stands()
		if !view.Valid || status.State != budgeting.StateOver {
			continue
		}
		task := overBudgetTask(budget, status.Percent)
		if task.ID = idOf("task", runID, budget.ID); !flagged(tasks, task) {
			added = append(added, task)
		}
	}
	if len(added) == 0 {
		skip(effect, ProblemNoneOver)
		return nil
	}
	for _, task := range added {
		if err := kernel.Put(e.tx, kernel.Tasks, task); err != nil {
			return err
		}
	}
	return nil
}

func flagged(tasks []domain.Task, flag domain.Task) bool {
	for _, task := range tasks {
		same := flag.RelatedID != "" && task.RelatedType == flag.RelatedType && task.RelatedID == flag.RelatedID ||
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

// overEverydayTask is the to-do when more than the everyday amount of the flex method was spent.
func overEverydayTask(percent int) domain.Task {
	return domain.Task{
		Title: "More than the everyday amount was spent", Notes: fmt.Sprintf("Everyday spending is at %d%% of its amount.", percent),
		Status: domain.StatusOpen, Priority: domain.PriorityMedium, Source: domain.SourceManual,
		RelatedType: domain.RelatedNone, // it is the amount of a method and no record that a to-do can lead to
		Custom: map[string]any{"titleKey": "tasks.everydayOverLimit", "titleArgs": []any{},
			"notesKey": "tasks.everydayOverNotes", "notesArgs": []any{percent}},
	}
}

// transfer moves money. A scheduled transfer happens once a period, whether the schedule or a
// person starts it: its transactions get their ids from the period, so a second device that does
// the same makes the same records. id stands in for the period when there is none.
func (e *engine) transfer(effect *workflow.Effect, id string) error {
	h, err := e.household()
	if err != nil {
		return err
	}
	if problem := incomplete(*effect); problem != "" {
		fail(effect, problem)
		return nil
	}
	if problem := h.transferProblem(effect.TransferFromAccountID, effect.TransferToAccountID, effect.TransferAmount); problem != "" {
		fail(effect, problem)
		return nil
	}
	if effect.DedupeKey != "" {
		id = effect.DedupeKey
		if moved, err := e.moved(id); err != nil || moved {
			skip(effect, ProblemAlreadyMoved)
			return err
		}
	}
	return e.book(h, effect, id, transferDescription)
}

// incomplete says what a transfer lacks that was saved before anything checked it, or "".
func incomplete(effect workflow.Effect) string {
	switch {
	case effect.TransferFromAccountID == "":
		return ProblemTransferFrom
	case effect.TransferToAccountID == "":
		return ProblemTransferTo
	case effect.TransferFromAccountID == effect.TransferToAccountID:
		return ProblemTransferSame
	case effect.TransferAmount <= 0 || effect.TransferAmount > money.MaxMinor:
		return ProblemTransferAmount
	}
	return ""
}

// book makes the transactions of a transfer, or says why that is impossible.
func (e *engine) book(h household, effect *workflow.Effect, id, description string) error {
	from, to := h.accounts[effect.TransferFromAccountID], h.accounts[effect.TransferToAccountID]
	effect.Summary = fmt.Sprintf("Move %s %s from %s to %s",
		money.FormatMinor(effect.TransferAmount, h.rates.TwoDecimals.Decimals(from.Currency)), from.Currency, from.Name, to.Name)
	rows, err := transfer.Build(from, to, transfer.Details{ID: id, Amount: effect.TransferAmount, Date: e.today,
		Description: description, Source: domain.TxnSourceRecurring}, h.rates)
	switch {
	case errors.Is(err, transfer.ErrAmount):
		fail(effect, ProblemTransferAmount)
		return nil
	case errors.Is(err, transfer.ErrNoRate):
		fail(effect, ProblemNoRate)
		return nil
	case err != nil:
		return err
	}
	for _, row := range rows.All() {
		if err := kernel.Create(e.tx, kernel.Transactions, row); err != nil {
			return err
		}
	}
	e.booked = true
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
	return slices.ContainsFunc(runs, func(run workflow.Run) bool {
		return !run.DryRun && slices.ContainsFunc(run.Effects, func(effect workflow.Effect) bool {
			return effect.DedupeKey == key && effect.State == workflow.EffectDone
		})
	}), err
}
