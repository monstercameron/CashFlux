// SPDX-License-Identifier: MIT

package workflows

import (
	"cmp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/figures"
	"github.com/monstercameron/CashFlux/internal/formula"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/workflow"
)

// longestName is how many characters the name of a workflow can have.
const longestName = 60

// desk is what turning forms into records and back needs.
type desk struct {
	home  household
	known names
	words vocabulary
	today time.Time
}

func readDesk(r kernel.Reader, now, today time.Time) (desk, error) {
	out := desk{today: dateutil.CalendarDayUTC(today)}
	var err error
	if out.home, err = readHousehold(r); err != nil {
		return out, err
	}
	if out.known, err = readNames(r, now); err != nil {
		return out, err
	}
	out.words, err = readVocabulary(r, now)
	return out, err
}

// draft shows a workflow in its form.
func (d desk) draft(w workflow.Workflow) Draft {
	out := Draft{ID: w.ID, Name: w.Name, On: w.Enabled, Start: startOf(w, d.today)}
	out.Only, out.Formula = d.words.split(d.home.calls.Shown(w.Condition))
	for _, a := range w.Actions {
		out.Actions = append(out.Actions, d.home.shown(a))
	}
	return out
}

// startOf says what starts a workflow.
func startOf(w workflow.Workflow, today time.Time) Start {
	out := Start{Kind: w.Trigger.Kind}
	if w.Trigger.Kind != workflow.TriggerScheduled {
		return out
	}
	out.Every, out.FirstDay = cmp.Or(w.Trigger.Cadence, domain.CadenceMonthly), planOf(w, today).NextRun
	return out
}

// planOf returns the schedule of a workflow with the day of its next turn. One that is late is
// carried out today. One that is off gets the day it would start on if it were turned on now.
func planOf(w workflow.Workflow, today time.Time) workflow.Trigger {
	out := w.Trigger
	out.NextRun = nextRun(w)
	if w.Enabled && !out.NextRun.IsZero() && out.NextRun.Before(today) {
		out.NextRun = today
	}
	return fromToday(out, today)
}

// shown turns a stored action into one that a page shows.
func (h household) shown(a workflow.Action) Action {
	a = h.read(a)
	out := Action{Kind: a.Kind}
	switch a.Kind {
	case workflow.ActionCreateTask:
		out.Title, out.Notes, out.DoneWhen = a.Title, a.Notes, a.ResolveCondition
	case workflow.ActionNotify:
		out.Text = a.Message
	case workflow.ActionAgentRun:
		out.Text = a.Prompt
	case workflow.ActionAddTag, workflow.ActionFlagReview:
		out.Tag = a.Tag
	case workflow.ActionSetCategory:
		out.CategoryID = a.CategoryID
	case workflow.ActionTransfer, ActionRoundUp, ActionSpareMoney:
		out.FromAccountID, out.ToAccountID = a.TransferFromAccountID, a.TransferToAccountID
		from, known := h.accounts[a.TransferFromAccountID]
		code := from.Currency
		if a.Kind == ActionSpareMoney {
			// The amount to keep is entered in the household's currency.
			code, known = h.base, true
		}
		if a.Kind == ActionRoundUp {
			out.Step = sizeOf(a.Step, code, h.rates.TwoDecimals)
		} else if known {
			amount := money.New(a.TransferAmount, code)
			out.Amount = &amount
		}
	}
	return out
}

// record turns a form into a workflow and says what is wrong with it. before is the workflow as it is
// saved, or the zero value.
func (d desk) record(draft Draft, before workflow.Workflow) (workflow.Workflow, kernel.Problems) {
	var problems kernel.Problems
	w := workflow.Workflow{ID: draft.ID, Name: strings.TrimSpace(draft.Name), Enabled: draft.On,
		Trigger: d.trigger(draft.Start, before, &problems), Condition: strings.TrimSpace(draft.Formula)}
	if utf8.RuneCountInString(w.Name) > longestName {
		problems.Add("name", ProblemNameLong)
	}
	if draft.Only != nil {
		w.Condition = d.words.condition(*draft.Only, &problems)
	}
	var from []int
	for i, a := range draft.Actions {
		action := a.record()
		switch a.Kind {
		case ActionRoundUp:
			problems.Add(actionField(i, "kind"), ProblemRoundUp)
		case ActionSpareMoney:
			problems.Add(actionField(i, "kind"), ProblemElsewhere)
		case workflow.ActionTransfer:
			fromAccount, known := d.home.accounts[a.FromAccountID]
			if known && a.Amount != nil && a.Amount.Amount > 0 && !a.Amount.ExceedsMax() && a.Amount.Currency != fromAccount.Currency {
				problems.Add(actionField(i, "amount"), ProblemTransferAmount)
			}
			if w.Trigger.Kind == workflow.TriggerScheduled {
				action.DedupeKey = transferMark(before, w.ID)
			}
		case workflow.ActionCreateTask:
			d.doneWhen(actionField(i, "doneWhen"), action.ResolveCondition, &problems)
		case workflow.ActionAddTag:
			for _, part := range splitTagActions(action.Tag) {
				w.Actions = append(w.Actions, part)
				from = append(from, i)
			}
			continue
		}
		w.Actions = append(w.Actions, action)
		from = append(from, i)
	}
	for _, problem := range listed(remapActions(inDraft(d.home.problems(w, d.known), draft.Only != nil), from)) {
		if problem.Code == ProblemUnknownAction && slices.ContainsFunc(draft.Actions, isMonthlyAction) {
			continue // It says why above.
		}
		problems.Add(problem.Field, problem.Code, problem.Args...)
	}
	return w, problems
}

// splitTagActions cuts a comma-separated tag input into one ActionAddTag per distinct non-empty tag.
// An input with no non-empty tag keeps a single empty action so validation still reports it.
func splitTagActions(raw string) []workflow.Action {
	var out []workflow.Action
	var seen []string
	for part := range strings.SplitSeq(raw, ",") {
		if tag := strings.TrimSpace(part); tag != "" && !slices.Contains(seen, tag) {
			seen = append(seen, tag)
			out = append(out, workflow.Action{Kind: workflow.ActionAddTag, Tag: tag})
		}
	}
	if len(out) == 0 {
		return []workflow.Action{{Kind: workflow.ActionAddTag}}
	}
	return out
}

// remapActions maps problem field indices from expanded stored actions back to draft action indices.
func remapActions(found kernel.Problems, from []int) kernel.Problems {
	var out kernel.Problems
	for _, problem := range listed(found) {
		if rest, ok := strings.CutPrefix(problem.Field, "actions."); ok {
			if idxText, field, ok := strings.Cut(rest, "."); ok {
				for j, src := range from {
					if idxText == strconv.Itoa(j) {
						problem.Field = actionField(src, field)
						break
					}
				}
			}
		}
		out.Add(problem.Field, problem.Code, problem.Args...)
	}
	return out
}

// inDraft names the field of Draft for problems with the condition: the comparison or the formula.
func inDraft(found kernel.Problems, compares bool) kernel.Problems {
	var out kernel.Problems
	for _, problem := range listed(found) {
		if problem.Field == fieldCondition {
			if problem.Field = "formula"; compares {
				problem.Field = "only.name"
			}
		}
		out.Add(problem.Field, problem.Code, problem.Args...)
	}
	return out
}

func isMonthlyAction(a Action) bool { return a.Kind == ActionRoundUp || a.Kind == ActionSpareMoney }

// trigger turns the start of a form into a record. A schedule that was moved to the end of a short
// month keeps the day it is for, unless somebody chose another one.
func (d desk) trigger(start Start, before workflow.Workflow, problems *kernel.Problems) workflow.Trigger {
	out := workflow.Trigger{Kind: start.Kind}
	if start.Kind != workflow.TriggerScheduled {
		return out
	}
	if out.Cadence = start.Every; out.Cadence == "" {
		problems.Add("start.every", ProblemSchedule)
	}
	if start.FirstDay.IsZero() || dateutil.CalendarDayUTC(start.FirstDay).Before(d.today) {
		problems.Add("start.firstDay", ProblemFirstDay)
		return out
	}
	out.NextRun = dateutil.CalendarDayUTC(start.FirstDay)
	if was := startOf(before, d.today); was.Every == out.Cadence && was.FirstDay.Equal(out.NextRun) {
		out.Day = planOf(before, d.today).Day
	}
	return out
}

// doneWhen checks the formula that ticks a to-do.
func (d desk) doneWhen(field, condition string, problems *kernel.Problems) {
	if condition == "" {
		return
	}
	names, err := formula.References(condition)
	if err != nil {
		problems.Add(field, ProblemCondition)
	}
	for _, name := range names {
		switch {
		case d.known.general[name]:
		case d.known.transaction[name]:
			problems.Add(field, ProblemNeedsTransaction)
		default:
			problems.Add(field, ProblemUnknown, figures.Plain(name))
		}
	}
}

// record turns an action of a form into what is stored.
func (a Action) record() workflow.Action {
	out := workflow.Action{Kind: a.Kind}
	switch a.Kind {
	case workflow.ActionCreateTask:
		out.Title, out.Notes, out.ResolveCondition = strings.TrimSpace(a.Title), strings.TrimSpace(a.Notes), strings.TrimSpace(a.DoneWhen)
	case workflow.ActionNotify:
		out.Message = strings.TrimSpace(a.Text)
	case workflow.ActionAgentRun:
		out.Prompt = strings.TrimSpace(a.Text)
	case workflow.ActionAddTag:
		out.Tag = strings.TrimSpace(a.Tag)
	case workflow.ActionSetCategory:
		out.CategoryID = a.CategoryID
	case workflow.ActionTransfer, ActionRoundUp:
		out.TransferFromAccountID, out.TransferToAccountID = a.FromAccountID, a.ToAccountID
		if a.Amount != nil && a.Kind == workflow.ActionTransfer {
			out.TransferAmount = a.Amount.Amount
		}
	}
	return out
}
