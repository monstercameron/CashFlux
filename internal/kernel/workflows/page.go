// SPDX-License-Identifier: MIT

package workflows

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/engineenv"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/txncontext"
	"github.com/monstercameron/CashFlux/internal/wfpreset"
	"github.com/monstercameron/CashFlux/internal/workflow"
)

// latestRuns is how many runs the page shows.
const latestRuns = 50

func (s service) Page(ctx context.Context) (OldPage, error) {
	page, err := kernel.Query(ctx, s.k, func(r kernel.Reader) (OldPage, error) { return readPage(r, s.k.Now()) })
	page.CanEdit = s.k.Allows(kernel.EditRecords)
	for i := range page.Workflows {
		row := &page.Workflows[i]
		row.CanRun = page.CanEdit && row.Draft.Enabled && row.Draft.Trigger != workflow.TriggerTxnAdded
	}
	return page, err
}

func readPage(r kernel.Reader, now time.Time) (OldPage, error) {
	h, err := readHousehold(r)
	if err != nil {
		return OldPage{}, err
	}
	known, err := readNames(r, now)
	if err != nil {
		return OldPage{}, err
	}
	flows, err := kernel.List(r, kernel.Workflows)
	if err != nil {
		return OldPage{}, err
	}
	stored, err := kernel.List(r, kernel.WorkflowRuns)
	if err != nil {
		return OldPage{}, err
	}
	slices.SortStableFunc(stored, func(a, b workflow.Run) int {
		at, _ := runTime(a)
		bt, _ := runTime(b)
		return cmp.Or(bt.Compare(at), cmp.Compare(b.ID, a.ID))
	})
	// The old screen cannot show a run that could not even start.
	stored = slices.DeleteFunc(stored, func(run workflow.Run) bool { return run.Problem != "" })
	page := OldPage{Currency: h.base, Variables: known.list(), Presets: h.presets(), Categories: []Category{}}
	if page.Runs, err = showRuns(r, stored[:min(len(stored), latestRuns)], now); err != nil {
		return OldPage{}, err
	}
	for _, w := range flows {
		row, err := h.row(r, w, known)
		if err != nil {
			return OldPage{}, err
		}
		if i := slices.IndexFunc(stored, func(run workflow.Run) bool { return run.WorkflowID == w.ID }); i >= 0 {
			last, err := h.showRun(r, stored[i], now)
			if err != nil {
				return OldPage{}, err
			}
			row.Last = &last
		}
		page.Workflows = append(page.Workflows, row)
	}
	if page.Savings, err = readSavings(r, h, flows); err != nil {
		return OldPage{}, err
	}
	for _, a := range h.accounts {
		if !a.Archived {
			page.Accounts = append(page.Accounts, Account{ID: a.ID, Name: a.Name, Type: a.Type, Currency: a.Currency})
		}
	}
	slices.SortFunc(page.Accounts, func(a, b Account) int { return cmp.Or(byName(a.Name, b.Name), cmp.Compare(a.ID, b.ID)) })
	for _, c := range h.categories {
		page.Categories = append(page.Categories, Category{ID: c.ID, Name: c.Name})
	}
	slices.SortFunc(page.Categories, func(a, b Category) int { return cmp.Or(byName(a.Name, b.Name), cmp.Compare(a.ID, b.ID)) })
	return page, nil
}

func byName(a, b string) int { return cmp.Compare(strings.ToLower(a), strings.ToLower(b)) }

func (h household) row(r kernel.Reader, w workflow.Workflow, known names) (OldRow, error) {
	stamp, err := kernel.StampOf(r, kernel.Workflows, w.ID)
	if err != nil {
		return OldRow{}, err
	}
	return OldRow{Draft: h.draft(w, stamp), NextRun: nextRun(w), Clause: clauseOf(w.Condition),
		Problems: known.whyNot(h, w), Saving: workflow.IsPayYourselfFirst(w)}, nil
}

// listed returns collected problems for a page to show, rather than to refuse something.
func listed(problems kernel.Problems) []kernel.Problem {
	if invalid, ok := problems.Err().(*kernel.InvalidError); ok {
		return invalid.Problems
	}
	return nil
}

func (h household) presets() []Preset {
	var out []Preset
	for _, p := range wfpreset.All() {
		preset := Preset{ID: p.ID, NameKey: p.NameKey, TextKey: p.DescKey, Trigger: p.Trigger.Kind,
			Cadence: p.Trigger.Cadence, Condition: p.Condition}
		for _, a := range p.Actions {
			preset.Actions = append(preset.Actions, h.action(a))
		}
		out = append(out, preset)
	}
	return out
}

func (s service) Check(ctx context.Context, draft OldDraft) (Check, error) {
	return kernel.Query(ctx, s.k, func(r kernel.Reader) (Check, error) {
		h, err := readHousehold(r)
		if err != nil {
			return Check{}, err
		}
		known, err := readNames(r, s.k.Now())
		if err != nil {
			return Check{}, err
		}
		before, _, err := kernel.Get(r, kernel.Workflows, draft.ID)
		if err != nil {
			return Check{}, err
		}
		w := draft.workflow(before)
		w.Trigger = fromToday(w.Trigger, s.k.Today())
		problems := h.problems(w, known)
		h.amounts(draft, &problems)
		return Check{Problems: listed(problems), Clause: clauseOf(w.Condition), FirstDay: nextRun(w)}, nil
	})
}

// recordPrefixes start the names of figures about one budget, goal, account or plan.
var recordPrefixes = []string{"budget_", "goal_", "account_", "debt_", "plan_", "pool_"}

// readNames returns every name a formula can use, also of figures that cannot be worked out right
// now because an exchange rate is missing.
func readNames(r kernel.Reader, now time.Time) (names, error) {
	data, err := kernelread.Conditions(r, now)
	if err != nil {
		return names{}, err
	}
	budgets, err := kernel.List(r, kernel.Budgets)
	if err != nil {
		return names{}, err
	}
	n := names{general: map[string]bool{}, transaction: map[string]bool{}, figures: map[string]bool{}}
	for name := range data.Vars {
		n.general[name], n.figures[name] = true, true
	}
	for _, name := range engineenv.SortedNames() {
		n.general[name] = true
	}
	for _, base := range engineenv.BudgetVarBases(budgets) {
		for _, field := range engineenv.BudgetVarFields {
			n.general[base.Prefix+field] = true
		}
	}
	for _, field := range engineenv.BudgetVarFields {
		n.general[engineenv.EverydayVarPrefix+field] = true
	}
	for _, name := range workflow.TransactionVariableNames() {
		delete(n.general, name)
		n.transaction[name] = true
	}
	for _, def := range txncontext.TransactionFields(data.CustomFields) {
		n.transaction[txncontext.CustomPrefix+def.Key] = true
	}
	return n, nil
}

func (n names) list() []Variable {
	var out []Variable
	for name := range n.general {
		about := AboutHousehold
		if slices.ContainsFunc(recordPrefixes, func(prefix string) bool { return strings.HasPrefix(name, prefix) }) {
			about = AboutRecord
		}
		out = append(out, Variable{Name: name, About: about})
	}
	for name := range n.transaction {
		if !n.general[name] {
			out = append(out, Variable{Name: name, About: AboutTransaction})
		}
	}
	slices.SortFunc(out, func(a, b Variable) int { return cmp.Compare(a.Name, b.Name) })
	return out
}

// runTime returns when a run happened. One stamped with midnight UTC only knows the day.
func runTime(run workflow.Run) (at time.Time, dayOnly bool) {
	at, err := time.Parse(time.RFC3339, run.At)
	if err != nil {
		return time.Time{}, true
	}
	utc := at.UTC()
	return at, utc.Equal(dateutil.DayStart(utc))
}

// showRuns turns stored runs into what a page shows.
func showRuns(r kernel.Reader, runs []workflow.Run, now time.Time) ([]OldRun, error) {
	h, err := readHousehold(r)
	if err != nil {
		return nil, err
	}
	var out []OldRun
	for _, run := range runs {
		shown, err := h.showRun(r, run, now)
		if err != nil {
			return nil, err
		}
		out = append(out, shown)
	}
	return out, nil
}

func (h household) showRun(r kernel.Reader, run workflow.Run, now time.Time) (OldRun, error) {
	out := OldRun{ID: run.ID, WorkflowID: run.WorkflowID, Event: run.Event, Matched: run.Matched}
	out.At, out.DayOnly = runTime(run)
	if !out.DayOnly {
		out.At = out.At.In(now.Location()) // moment: a run has a time of day
	}
	w, _, err := kernel.Get(r, kernel.Workflows, run.WorkflowID)
	if err != nil {
		return OldRun{}, err
	}
	out.Workflow = w.Name
	if run.Event == workflow.TriggerTxnAdded && len(run.CauseIDs) == 1 {
		txn, ok, err := kernel.Get(r, kernel.Transactions, run.CauseIDs[0])
		if err != nil {
			return OldRun{}, err
		}
		if ok {
			out.Transaction = &OldTransaction{ID: txn.ID, Payee: cmp.Or(txn.Payee, txn.Desc), Day: txn.Date, Amount: txn.Amount}
		}
	}
	for place, effect := range run.Effects {
		shown := h.effect(effect)
		if isErrand(effect) {
			if shown.State, shown.Problem, err = errandState(r, run, place, now); err != nil {
				return OldRun{}, err
			}
		}
		out.Effects = append(out.Effects, shown)
	}
	return out, nil
}

func (h household) effect(e workflow.Effect) OldEffect {
	return OldEffect{State: e.State, Problem: e.Problem, OldAction: h.action(workflow.Action{
		Kind: e.Kind, Title: e.Title, Notes: e.Notes, ResolveCondition: e.ResolveCondition, Message: e.Message, Tag: e.Tag,
		Prompt: e.Prompt, CategoryID: e.CategoryID, TransferFromAccountID: e.TransferFromAccountID,
		TransferToAccountID: e.TransferToAccountID, TransferAmount: e.TransferAmount,
	})}
}

// latestTransaction returns the transaction a workflow is tried on.
func latestTransaction(r kernel.Reader) (domain.Transaction, bool, error) {
	all, err := kernel.List(r, kernel.Transactions)
	if err != nil {
		return domain.Transaction{}, false, err
	}
	var best domain.Transaction
	found := false
	for _, t := range all {
		if t.IsTransfer() || t.IsBalanceCheckpoint() || found && !t.Date.After(best.Date) {
			continue
		}
		best, found = t, true
	}
	return best, found, nil
}
