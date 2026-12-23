// SPDX-License-Identifier: MIT

package workflows

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/formula"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/transfer"
	"github.com/monstercameron/CashFlux/internal/workflow"
)

// issueProblems gives each reason why a workflow cannot be saved its code and the field it is about.
// A field that is empty is the action's.
var issueProblems = map[workflow.IssueCode]struct{ code, field string }{
	workflow.IssueID:              {ProblemID, "id"},
	workflow.IssueName:            {ProblemName, "name"},
	workflow.IssueTrigger:         {ProblemTrigger, "trigger"},
	workflow.IssueUnknownSchedule: {ProblemSchedule, "cadence"},
	workflow.IssueNoActions:       {ProblemNoActions, "actions"},
	workflow.IssueTaskTitle:       {ProblemTaskTitle, ""},
	workflow.IssueMessage:         {ProblemMessage, ""},
	workflow.IssueCategory:        {ProblemCategory, ""},
	workflow.IssueTag:             {ProblemTag, ""},
	workflow.IssueQuestion:        {ProblemQuestion, ""},
	workflow.IssueTransferFrom:    {ProblemFrom, ""},
	workflow.IssueTransferTo:      {ProblemTo, ""},
	workflow.IssueTransferSame:    {ProblemSameAccount, ""},
	workflow.IssueTransferAmount:  {ProblemAmount, ""},
	workflow.IssueNeedsAddition:   {ProblemNeedsAddition, ""},
	workflow.IssueNotOnAdditions:  {ProblemNotOnAdditions, ""},
	workflow.IssueUnknownAction:   {ProblemUnknownAction, ""},
}

func actionField(place int) string { return fmt.Sprintf("actions.%d", place) }

// household is what workflows refer to.
type household struct {
	accounts   map[string]domain.Account
	categories map[string]domain.Category
	base       string
	rates      currency.Rates
}

func readHousehold(r kernel.Reader) (household, error) {
	var h household
	settings, err := kernel.Settings(r)
	if err != nil {
		return h, err
	}
	h.base, h.rates = settings.BaseCurrency, currency.Rates{Base: settings.BaseCurrency, Rates: settings.FXRates}
	if h.accounts, err = kernel.ByID(r, kernel.Accounts); err != nil {
		return h, err
	}
	h.categories, err = kernel.ByID(r, kernel.Categories)
	return h, err
}

// problems returns what is wrong with a workflow: with the form itself, with the records it refers
// to, and with the names its formulas use.
func (h household) problems(w workflow.Workflow, known names) kernel.Problems {
	var problems kernel.Problems
	for _, issue := range workflow.Issues(w) {
		p := issueProblems[issue.Code]
		if p.field == "" {
			p.field = actionField(issue.Action)
		}
		problems.Add(p.field, p.code)
	}
	for i, action := range w.Actions {
		switch action.Kind {
		case workflow.ActionSetCategory:
			if _, ok := h.categories[action.CategoryID]; !ok && action.CategoryID != "" {
				problems.Add(actionField(i), ProblemCategoryGone)
			}
		case workflow.ActionTransfer:
			if code := h.transferProblem(action.TransferFromAccountID, action.TransferToAccountID, action.TransferAmount); code != "" {
				problems.Add(actionField(i), code)
			}
		}
	}
	known.check(w, &problems)
	return problems
}

// transferProblem says why money cannot be moved between two accounts, or "".
func (h household) transferProblem(fromID, toID string, amount int64) string {
	if fromID == "" || toID == "" || fromID == toID || amount <= 0 {
		return "" // The form itself is not complete.
	}
	from, haveFrom := h.accounts[fromID]
	to, haveTo := h.accounts[toID]
	switch {
	case !haveFrom || !haveTo:
		return ProblemAccountGone
	case !transfer.CanReceive(from) || !transfer.CanReceive(to):
		return ProblemAccountUnusable
	}
	if _, _, err := transfer.Amounts(from, to, amount, 0, h.rates); errors.Is(err, transfer.ErrNoRate) {
		return ProblemNoRate
	}
	return ""
}

// workflow turns a draft into a record. The keys that let a transfer happen once a period are kept
// from before, so that editing a workflow does not make it move money a second time.
func (d OldDraft) workflow(before workflow.Workflow) workflow.Workflow {
	w := workflow.Workflow{
		ID: d.ID, Name: strings.TrimSpace(d.Name), Enabled: d.Enabled, Condition: strings.TrimSpace(d.Condition),
		Trigger: workflow.Trigger{Kind: d.Trigger},
	}
	if d.Trigger == workflow.TriggerScheduled {
		w.Trigger.Cadence = d.Cadence
		if w.Trigger.Cadence == "" {
			w.Trigger.Cadence = domain.CadenceMonthly
		}
		if !d.FirstDay.IsZero() {
			w.Trigger.NextRun = dateutil.DayStart(d.FirstDay)
		}
		if w.Trigger.NextRun.Equal(dateutil.CalendarDayUTC(before.Trigger.NextRun)) {
			w.Trigger.Day = before.Trigger.Day
		}
	}
	for _, a := range d.Actions {
		action := a.record()
		if action.Kind == workflow.ActionTransfer && d.Trigger == workflow.TriggerScheduled {
			action.DedupeKey = transferMark(before, d.ID)
		}
		w.Actions = append(w.Actions, action)
	}
	return w
}

// transferMark is what a scheduled transfer is told apart by. It outlives an edit.
func transferMark(before workflow.Workflow, workflowID string) string {
	for _, action := range before.Actions {
		if action.Kind == workflow.ActionTransfer && action.DedupeKey != "" {
			return action.DedupeKey
		}
	}
	return "wf:" + workflowID + ":" + workflow.PeriodPlaceholder
}

func (a OldAction) record() workflow.Action {
	out := workflow.Action{Kind: a.Kind}
	switch a.Kind {
	case workflow.ActionCreateTask:
		out.Title, out.Notes = strings.TrimSpace(a.Title), strings.TrimSpace(a.Notes)
		out.ResolveCondition = strings.TrimSpace(a.ResolveCondition)
	case workflow.ActionNotify:
		out.Message = strings.TrimSpace(a.Message)
	case workflow.ActionAddTag:
		out.Tag = strings.TrimSpace(a.Tag)
	case workflow.ActionAgentRun:
		out.Prompt = strings.TrimSpace(a.Question)
	case workflow.ActionSetCategory:
		out.CategoryID = a.CategoryID
	case workflow.ActionTransfer:
		out.TransferFromAccountID, out.TransferToAccountID = a.FromAccountID, a.ToAccountID
		out.TransferAmount = a.Amount.Amount
	}
	return out
}

// action shows a stored action.
func (h household) action(a workflow.Action) OldAction {
	out := OldAction{Kind: a.Kind, Title: a.Title, Notes: a.Notes, ResolveCondition: a.ResolveCondition, Message: a.Message,
		Tag: a.Tag, Question: a.Prompt, CategoryID: a.CategoryID, Category: h.categories[a.CategoryID].Name}
	if a.Kind == workflow.ActionTransfer {
		from, to := h.accounts[a.TransferFromAccountID], h.accounts[a.TransferToAccountID]
		out.FromAccountID, out.From = a.TransferFromAccountID, from.Name
		out.ToAccountID, out.To = a.TransferToAccountID, to.Name
		out.Amount = money.New(a.TransferAmount, from.Currency)
		if from.ID == "" {
			out.Amount.Currency = h.base
		}
	}
	return out
}

// amounts checks that each transfer of a draft is in the currency of the account it leaves, because
// only the number is stored.
func (h household) amounts(d OldDraft, problems *kernel.Problems) {
	for i, a := range d.Actions {
		from, known := h.accounts[a.FromAccountID]
		if a.Kind == workflow.ActionTransfer && known && a.Amount.Amount > 0 && a.Amount.Currency != from.Currency {
			problems.Add(actionField(i), ProblemAmount)
		}
	}
}

func (h household) draft(w workflow.Workflow, stamp kernel.Stamp) OldDraft {
	d := OldDraft{ID: w.ID, Stamp: stamp, Name: w.Name, Enabled: w.Enabled, Trigger: w.Trigger.Kind,
		Cadence: w.Trigger.Cadence, Condition: w.Condition}
	if w.Trigger.Kind == workflow.TriggerScheduled {
		d.FirstDay = nextRun(w)
	}
	for _, a := range w.Actions {
		d.Actions = append(d.Actions, h.action(a))
	}
	return d
}

func nextRun(w workflow.Workflow) time.Time {
	if w.Trigger.Kind != workflow.TriggerScheduled || w.Trigger.NextRun.IsZero() {
		return time.Time{}
	}
	return dateutil.CalendarDayUTC(w.Trigger.NextRun)
}

func clauseOf(condition string) *OldClause {
	simple, ok := workflow.SimpleClause(condition)
	if !ok {
		return nil
	}
	return &OldClause{Variable: simple.Variable, Compare: simple.Compare, Value: simple.Value}
}

// names are the variables formulas can use.
type names struct {
	general     map[string]bool
	transaction map[string]bool
	// figures are the ones of general that can be worked out right now.
	figures map[string]bool
}

// missing reports the figures in a condition that cannot be worked out right now, for example
// because an exchange rate is missing. The workflow does not run until they can.
func (n names) missing(w workflow.Workflow, problems *kernel.Problems) {
	for _, name := range workflow.Variables(workflow.Workflow{Condition: w.Condition}) {
		if n.general[name] && !n.transaction[name] && !n.figures[name] {
			problems.Add("condition", ProblemNoFigure, name)
		}
	}
}

// check reports names that do not exist, names that need a transaction where there is none, and a
// condition that cannot be read.
func (n names) check(w workflow.Workflow, problems *kernel.Problems) {
	if w.Condition != "" {
		if _, err := formula.References(w.Condition); err != nil {
			problems.Add("condition", ProblemCondition)
		}
	}
	report := func(field string, used []string) {
		for _, name := range used {
			switch {
			case n.general[name], n.transaction[name] && w.Trigger.Kind == workflow.TriggerTxnAdded:
			case n.transaction[name]:
				problems.Add(field, ProblemTransactionName, name)
			default:
				problems.Add(field, ProblemUnknownName, name)
			}
		}
	}
	report("condition", workflow.Variables(workflow.Workflow{Condition: w.Condition}))
	for i, action := range w.Actions {
		report(actionField(i), workflow.Variables(workflow.Workflow{Actions: []workflow.Action{action}}))
	}
}
