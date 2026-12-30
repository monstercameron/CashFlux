// SPDX-License-Identifier: MIT

package workflows

import (
	"cmp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/transfer"
	"github.com/monstercameron/CashFlux/internal/workflow"
)

// view reads workflows and their runs for a page.
type view struct {
	r          kernel.Reader
	now, today time.Time
	home       household
	flows      []workflow.Workflow
	// runs are what really ran, newest first, also what Accounts did for the two monthly workflows.
	runs []workflow.Run
	// book is what a rehearsed run books bills with.
	book BookDue
}

func readView(r kernel.Reader, now, today time.Time) (view, error) {
	v := view{r: r, now: now, today: dateutil.CalendarDayUTC(today)}
	var err error
	if v.home, err = readHousehold(r); err != nil {
		return v, err
	}
	if v.flows, err = readFlows(r, v.today); err != nil {
		return v, err
	}
	stored, err := kernel.List(r, kernel.WorkflowRuns)
	if err != nil {
		return v, err
	}
	v.runs = slices.DeleteFunc(stored, func(run workflow.Run) bool { return run.DryRun })
	moves, err := monthlyMoves(r, v.today, v.runs)
	if err != nil {
		return v, err
	}
	v.runs = append(v.runs, moves...)
	slices.SortStableFunc(v.runs, func(a, b workflow.Run) int {
		at, _ := runTime(a)
		bt, _ := runTime(b)
		return cmp.Or(bt.Compare(at), cmp.Compare(b.ID, a.ID))
	})
	return v, nil
}

func (v view) flow(id string) (workflow.Workflow, bool) {
	i := slices.IndexFunc(v.flows, func(w workflow.Workflow) bool { return w.ID == id })
	if i < 0 {
		return workflow.Workflow{}, false
	}
	return v.flows[i], true
}

// whyNot says why a workflow cannot run as it is. A name that is missing stops nothing.
func (v view) whyNot(w workflow.Workflow, known names) []kernel.Problem {
	if isMonthly(w.ID) {
		if field, code := v.home.monthlyProblem(w.Actions[0]); code != "" {
			return []kernel.Problem{{Field: actionField(0, field), Code: code}}
		}
		return nil
	}
	return slices.DeleteFunc(known.whyNot(v.home, w), func(p kernel.Problem) bool { return p.Code == ProblemName })
}

func (v view) row(w workflow.Workflow, known names) Row {
	if w.Damaged() {
		return Row{ID: w.ID, Name: w.Name, Damaged: true}
	}
	row := Row{ID: w.ID, Name: w.Name, On: w.Enabled, Start: startOf(w, v.today)}
	if w.Enabled {
		row.NextDay = row.Start.FirstDay
	}
	for _, run := range v.runs {
		if run.WorkflowID == w.ID && did(run) {
			row.LastDay = v.day(run)
			break
		}
	}
	row.CanRun = w.Enabled && w.Trigger.Kind != workflow.TriggerTxnAdded && len(v.whyNot(w, known)) == 0
	return row
}

// did reports whether a run changed something or asked for work.
func did(run workflow.Run) bool {
	return slices.ContainsFunc(run.Effects, func(e workflow.Effect) bool {
		return e.State == workflow.EffectDone || e.State == workflow.EffectWaiting
	})
}

// troubled reports whether a run was stopped by something.
func troubled(run workflow.Run) bool {
	return run.Problem != "" || slices.ContainsFunc(run.Effects, isFailed)
}

// comparableNow reports a run that only lacked an exchange rate which there is by now.
func (v view) comparableNow(run workflow.Run) bool {
	if run.Problem != ProblemNotCompared || len(run.ProblemArgs) != 1 {
		return false
	}
	_, err := v.home.rates.Convert(money.New(0, run.ProblemArgs[0]), v.home.base)
	return err == nil
}

// day returns the calendar day of a run where the household is.
func (v view) day(run workflow.Run) time.Time {
	at, dayOnly := runTime(run)
	if dayOnly {
		return dateutil.CalendarDayUTC(at.UTC())
	}
	return dateutil.CalendarDayUTC(at.In(v.now.Location())) // moment: the time of a run
}

// failure says what is wrong with a workflow that is on: that it cannot run as it is, or that its
// latest run failed.
func (v view) failure(w workflow.Workflow, known names) (*Failure, error) {
	out := &Failure{ID: w.ID, Name: w.Name}
	if problems := v.whyNot(w, known); len(problems) > 0 {
		out.Reason, out.Args = problems[0].Code, texts(problems[0].Args)
		return out, nil
	}
	i := slices.IndexFunc(v.runs, func(run workflow.Run) bool { return run.WorkflowID == w.ID })
	if i < 0 || v.comparableNow(v.runs[i]) {
		return nil, nil
	}
	run, err := v.run(v.runs[i], false)
	if err != nil {
		return nil, err
	}
	if !run.Failed && run.Broken == 0 {
		return nil, nil
	}
	out.Day, out.Reason, out.Args = run.Day, run.Reason, run.Args
	for _, effect := range run.Effects {
		if out.Reason == "" && effect.State == Failed {
			out.Reason, out.Args = effect.Reason, effect.Args
		}
	}
	return out, nil
}

// run turns a run into what a page shows. tried is true for one that never happened.
func (v view) run(run workflow.Run, tried bool) (Run, error) {
	out := Run{ID: run.ID, WorkflowID: run.WorkflowID, Day: v.day(run), Matched: run.Matched,
		Reason: run.Problem, Args: run.ProblemArgs, Failed: troubled(run) && !did(run)}
	w, ok := v.flow(run.WorkflowID)
	out.Name = w.Name
	out.Deleted = !tried && !ok
	if run.Event == workflow.TriggerTxnAdded && len(run.CauseIDs) == 1 {
		txn, ok, err := kernel.Get(v.r, kernel.Transactions, run.CauseIDs[0])
		if err != nil {
			return out, err
		}
		if ok {
			out.Transaction = &Transaction{ID: txn.ID, Payee: cmp.Or(txn.Payee, txn.Desc), Amount: txn.Amount}
		}
	}
	for place := range run.Effects {
		effect, err := v.effect(run, place, tried)
		if err != nil {
			return out, err
		}
		switch effect.State {
		case Skipped:
			out.Skipped++
		case Failed:
			out.Broken++
		default:
			out.Done++
		}
		out.Effects = append(out.Effects, effect)
	}
	return out, nil
}

func (v view) effect(run workflow.Run, place int, tried bool) (Effect, error) {
	e := run.Effects[place]
	out := Effect{Reason: e.Problem, Args: e.ProblemArgs, Action: v.home.shown(workflow.Action{
		Kind: e.Kind, Title: e.Title, Notes: e.Notes, ResolveCondition: e.ResolveCondition, Message: e.Message, Tag: e.Tag,
		Prompt: e.Prompt, CategoryID: e.CategoryID, TransferFromAccountID: e.TransferFromAccountID,
		TransferToAccountID: e.TransferToAccountID, TransferAmount: e.TransferAmount, Step: e.Step,
	})}
	state := e.State
	if isErrand(e) && !tried {
		var err error
		if state, out.Reason, err = errandState(v.r, run, place, v.now); err != nil {
			return out, err
		}
	}
	switch state {
	case workflow.EffectSkipped:
		out.State = Skipped
	case workflow.EffectFailed:
		out.State = Failed
	default:
		if out.State = Done; tried {
			out.State = Would
		}
	}
	out.Names = v.names(out.Action)
	switch e.Kind {
	case workflow.ActionApplyRules:
		out.Count = countIn(e.Summary, filedSummary)
	case workflow.ActionPostRecurring:
		out.Count = countIn(e.Summary, bookedSummary)
	}
	if isMove(e.Kind) {
		return out, v.moved(&out, run, place)
	}
	return out, nil
}

// countIn returns the number of payments in the summary of an action, 0 when it has none.
func countIn(summary, prefix string) int {
	rest, ok := strings.CutPrefix(summary, prefix)
	if !ok {
		return 0
	}
	num, _, _ := strings.Cut(rest, " ")
	n, err := strconv.Atoi(num)
	if err != nil || n < 0 {
		return 0
	}
	return n
}

func isMove(kind workflow.ActionKind) bool {
	return kind == workflow.ActionTransfer || kind == ActionRoundUp || kind == ActionSpareMoney
}

// names returns what the accounts and the category of an action are called. Those that are gone are
// missing.
func (v view) names(actions ...Action) map[string]string {
	out := map[string]string{}
	for _, a := range actions {
		for _, id := range []string{a.FromAccountID, a.ToAccountID} {
			if account, ok := v.home.accounts[id]; ok {
				out[id] = account.Name
			}
		}
		if category, ok := v.home.categories[a.CategoryID]; ok {
			out[a.CategoryID] = category.Name
		}
	}
	return out
}

// moved says what a transfer took from one account and what the other got: what was booked, or what
// it would come to.
func (v view) moved(out *Effect, run workflow.Run, place int) error {
	e := run.Effects[place]
	out.Action.Amount = nil
	from, known := v.home.accounts[e.TransferFromAccountID]
	if known && e.TransferAmount != 0 {
		amount := money.New(e.TransferAmount, from.Currency)
		out.Action.Amount = &amount
	}
	switch out.State {
	case Done:
		id := cmp.Or(e.DedupeKey, run.ID+":"+strconv.Itoa(place))
		var sides [2]domain.Transaction
		for i, side := range []string{"out", "in"} {
			row, _, err := kernel.Get(v.r, kernel.Transactions, transfer.RowID(id, side))
			if err != nil {
				return err
			}
			sides[i] = row
		}
		left, arrived := sides[0].Amount.Abs(), sides[1].Amount.Abs()
		if out.Action.Amount == nil && sides[0].ID != "" {
			out.Action.Amount = &left
		}
		if sides[1].ID != "" && out.Action.Amount != nil && arrived.Currency != out.Action.Amount.Currency {
			out.Arrives = &arrived
		}
	case Would:
		to := v.home.accounts[e.TransferToAccountID]
		if _, in, err := transfer.Amounts(from, to, e.TransferAmount, 0, v.home.rates); err == nil && from.Currency != to.Currency {
			arrives := in.Abs()
			out.Arrives = &arrives
		}
	}
	return nil
}
