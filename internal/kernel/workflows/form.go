// SPDX-License-Identifier: MIT

package workflows

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/figures"
	"github.com/monstercameron/CashFlux/internal/formula"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/kernelread/rounding"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/tiles"
	"github.com/monstercameron/CashFlux/internal/transfer"
	"github.com/monstercameron/CashFlux/internal/workflow"
)

// fieldCondition is the field of the condition as a formula. Draft has two fields for it.
const fieldCondition = "condition"

// issueProblems gives each reason why a workflow cannot be saved its code and the field it is about.
// The field of an action stands behind the place of that action.
var issueProblems = map[workflow.IssueCode]struct{ code, field string }{
	workflow.IssueID:              {ProblemID, "id"},
	workflow.IssueName:            {ProblemName, "name"},
	workflow.IssueTrigger:         {ProblemTrigger, "start.kind"},
	workflow.IssueUnknownSchedule: {ProblemSchedule, "start.every"},
	workflow.IssueNoActions:       {ProblemActions, "actions"},
	workflow.IssueTaskTitle:       {ProblemTaskTitle, "title"},
	workflow.IssueMessage:         {ProblemMessage, "text"},
	workflow.IssueCategory:        {ProblemCategory, "categoryId"},
	workflow.IssueTag:             {ProblemTag, "tag"},
	workflow.IssueQuestion:        {ProblemQuestion, "text"},
	workflow.IssueTransferFrom:    {ProblemTransferFrom, "fromAccountId"},
	workflow.IssueTransferTo:      {ProblemTransferTo, "toAccountId"},
	workflow.IssueTransferSame:    {ProblemTransferSame, "toAccountId"},
	workflow.IssueTransferAmount:  {ProblemTransferAmount, "amount"},
	workflow.IssueNeedsAddition:   {ProblemNeedsTransaction, "kind"},
	workflow.IssueNotOnAdditions:  {ProblemTransferTrigger, "kind"},
	workflow.IssueUnknownAction:   {ProblemUnknownAction, "kind"},
}

func actionField(place int, field string) string { return fmt.Sprintf("actions.%d.%s", place, field) }

// texts are the arguments of a problem as a page and a record of a run hold them.
func texts(args []any) []string {
	var out []string
	for _, arg := range args {
		out = append(out, fmt.Sprint(arg))
	}
	return out
}

// household is what workflows refer to.
type household struct {
	accounts   map[string]domain.Account
	categories map[string]domain.Category
	base       string
	rates      currency.Rates
	// roundsInGoals says that rounding up is on in Goals, so the monthly round-up rests.
	roundsInGoals bool
	// calls has what formulas call the records of the household.
	calls figures.Calls
}

func readHousehold(r kernel.Reader) (household, error) {
	var h household
	settings, err := kernel.Settings(r)
	if err != nil {
		return h, err
	}
	h.base, h.rates = settings.BaseCurrency, settings.RatesIn(settings.BaseCurrency)
	if h.accounts, err = kernel.ByID(r, kernel.Accounts); err != nil {
		return h, err
	}
	if h.categories, err = kernel.ByID(r, kernel.Categories); err != nil {
		return h, err
	}
	if h.calls, err = kernelread.Calls(r); err != nil {
		return h, err
	}
	on, err := rounding.On(r)
	h.roundsInGoals = on.Goals
	return h, err
}

// asTyped returns a stored workflow with the names of today in its formulas, which are the ones that have values.
func (h household) asTyped(w workflow.Workflow) workflow.Workflow {
	w.Condition, w.Actions = h.calls.Shown(w.Condition), slices.Clone(w.Actions)
	for i, action := range w.Actions {
		w.Actions[i] = h.read(action)
	}
	return w
}

// read returns a stored action with the names of today in its formulas, as people read and type them.
func (h household) read(a workflow.Action) workflow.Action {
	a.ResolveCondition = h.calls.Shown(a.ResolveCondition)
	for _, text := range []*string{&a.Title, &a.Notes, &a.Message, &a.Prompt} {
		*text = tiles.RenameText(*text, h.calls.Today)
	}
	return a
}

// problems returns what is wrong with a workflow: with the form itself, with the records it refers
// to, and with the names its formulas use.
func (h household) problems(w workflow.Workflow, known names) kernel.Problems {
	w = h.asTyped(w)
	var problems kernel.Problems
	for _, issue := range workflow.Issues(w) {
		p := issueProblems[issue.Code]
		if issue.Action >= 0 {
			p.field = actionField(issue.Action, p.field)
		}
		problems.Add(p.field, p.code)
	}
	for i, action := range w.Actions {
		switch action.Kind {
		case workflow.ActionSetCategory:
			if _, ok := h.categories[action.CategoryID]; !ok && action.CategoryID != "" {
				problems.Add(actionField(i, "categoryId"), ProblemCategoryGone)
			}
		case workflow.ActionTransfer:
			if action.TransferAmount > money.MaxMinor {
				problems.Add(actionField(i, "amount"), ProblemTransferAmount)
			}
			if code := h.transferProblem(action.TransferFromAccountID, action.TransferToAccountID, action.TransferAmount); code != "" {
				problems.Add(actionField(i, h.culprit(action.TransferFromAccountID, code)), code)
			}
		}
	}
	known.check(w, &problems)
	if formulaExceedsMax(w.Condition, h.rates.TwoDecimals.Decimals(h.base)) {
		problems.Add(fieldCondition, ProblemCondition)
	}
	return problems
}

// transferProblem says why money cannot be moved between two accounts, or "".
func (h household) transferProblem(fromID, toID string, amount int64) string {
	if fromID == "" || toID == "" || fromID == toID || amount <= 0 || amount > money.MaxMinor {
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

// culprit returns the field of the account a transfer fails for.
func (h household) culprit(fromID, code string) string {
	from, known := h.accounts[fromID]
	if code == ProblemAccountGone && !known || code == ProblemAccountUnusable && !transfer.CanReceive(from) {
		return "fromAccountId"
	}
	return "toAccountId"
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
		if action.Kind == workflow.ActionAddTag {
			w.Actions = append(w.Actions, splitTagActions(action.Tag)...)
			continue
		}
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
	a = h.read(a)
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
		if a.Kind == workflow.ActionTransfer && known && a.Amount.Amount > 0 && !a.Amount.ExceedsMax() && a.Amount.Currency != from.Currency {
			problems.Add(actionField(i, "amount"), ProblemTransferAmount)
		}
	}
}

func (h household) draft(w workflow.Workflow, stamp kernel.Stamp) OldDraft {
	d := OldDraft{ID: w.ID, Stamp: stamp, Name: w.Name, Enabled: w.Enabled, Trigger: w.Trigger.Kind,
		Cadence: w.Trigger.Cadence, Condition: h.calls.Shown(w.Condition)}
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

// whyNot returns why a workflow cannot run as it is: what is wrong with it, and the figures in its
// condition and texts that have no value right now, for example because an exchange rate is missing.
func (n names) whyNot(h household, w workflow.Workflow) []kernel.Problem {
	w = h.asTyped(w)
	problems := h.problems(w, n)
	report := func(field string, part workflow.Workflow) {
		for _, name := range workflow.Variables(part) {
			if n.general[name] && !n.transaction[name] && !n.figures[name] {
				problems.Add(field, ProblemNoFigure, name)
			}
		}
	}
	report(fieldCondition, workflow.Workflow{Condition: w.Condition})
	for i, action := range w.Actions {
		for _, text := range textsOf(action) {
			report(actionField(i, text.field), text.alone)
		}
	}
	return listed(problems)
}

// reason returns why the condition of a workflow cannot be worked out.
func (n names) reason(h household, w workflow.Workflow) (string, []string) {
	for _, problem := range n.whyNot(h, w) {
		if problem.Field == fieldCondition {
			return problem.Code, texts(problem.Args)
		}
	}
	return ProblemCondition, nil
}

// text is one text of an action, as an action without anything else.
type text struct {
	field string
	alone workflow.Workflow
}

func textsOf(a workflow.Action) []text {
	alone := func(a workflow.Action) workflow.Workflow { return workflow.Workflow{Actions: []workflow.Action{a}} }
	return []text{
		{"title", alone(workflow.Action{Title: a.Title})},
		{"notes", alone(workflow.Action{Notes: a.Notes})},
		{"text", alone(workflow.Action{Message: a.Message, Prompt: a.Prompt})},
	}
}

// check reports names that do not exist, names that need a transaction where there is none, and a
// condition that cannot be read.
func (n names) check(w workflow.Workflow, problems *kernel.Problems) {
	if w.Condition != "" {
		if _, err := formula.References(w.Condition); err != nil {
			problems.Add(fieldCondition, ProblemCondition)
		}
	}
	report := func(field string, part workflow.Workflow) {
		for _, name := range workflow.Variables(part) {
			switch {
			case n.general[name], n.transaction[name] && w.Trigger.Kind == workflow.TriggerTxnAdded:
			case n.transaction[name]:
				problems.Add(field, ProblemNeedsTransaction)
			default:
				problems.Add(field, ProblemUnknown, figures.Plain(name))
			}
		}
	}
	report(fieldCondition, workflow.Workflow{Condition: w.Condition})
	for i, action := range w.Actions {
		for _, text := range textsOf(action) {
			report(actionField(i, text.field), text.alone)
		}
	}
}
