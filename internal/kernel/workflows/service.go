// SPDX-License-Identifier: MIT

package workflows

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/wfpreset"
	"github.com/monstercameron/CashFlux/internal/workflow"
)

type service struct{ k *kernel.Kernel }

var _ OldAPI = service{}

// New returns the workflows area on k, or nil while its logic has not been moved here.
func New(*kernel.Kernel) API { return nil }

// NewOld returns what the old screen uses.
func NewOld(k *kernel.Kernel) OldAPI { return service{k} }

// do runs one of this area's own commands. It starts no other workflow.
func (s service) do(ctx context.Context, name string, needs kernel.Access, plan func(*kernel.Tx) error) (kernel.Receipt, error) {
	return s.k.Do(Quietly(ctx), kernel.Command{Name: "workflows." + name, Needs: needs, Plan: plan})
}

func (s service) Add(ctx context.Context, draft OldDraft) (kernel.Receipt, error) {
	return s.do(ctx, "add", kernel.EditRecords, func(tx *kernel.Tx) error {
		return create(tx, draft.workflow(workflow.Workflow{}), draft)
	})
}

func (s service) AddPreset(ctx context.Context, preset NewPreset) (kernel.Receipt, error) {
	return s.do(ctx, "add-preset", kernel.EditRecords, func(tx *kernel.Tx) error {
		found, ok := wfpreset.Find(preset.PresetID)
		if !ok {
			var problems kernel.Problems
			problems.Add("preset", ProblemPreset)
			return problems.Err()
		}
		return create(tx, found.Instantiate(preset.ID, preset.Name), OldDraft{})
	})
}

// create checks a new workflow, plans its first run and stores it.
func create(tx *kernel.Tx, w workflow.Workflow, draft OldDraft) error {
	w.Trigger = fromToday(w.Trigger, tx.Today())
	if err := verify(tx, w, draft); err != nil {
		return err
	}
	// The first run depends on the day, so a second submit after midnight is still the same.
	return kernel.Create(tx, kernel.Workflows, w, func(w *workflow.Workflow) { w.Trigger = workflow.Trigger{Kind: w.Trigger.Kind} })
}

// fromToday makes sure that a schedule does not start in the past, where it would run at once.
func fromToday(t workflow.Trigger, today time.Time) workflow.Trigger {
	if !t.NextRun.IsZero() && !dateutil.CalendarDayUTC(t.NextRun).Before(today) {
		return t
	}
	return t.Planned(today)
}

// verify refuses a workflow that cannot do what it says.
func verify(tx *kernel.Tx, w workflow.Workflow, draft OldDraft) error {
	h, err := readHousehold(tx)
	if err != nil {
		return err
	}
	known, err := readNames(tx, tx.Now())
	if err != nil {
		return err
	}
	problems := h.problems(w, known)
	h.amounts(draft, &problems)
	if err := checkSaving(tx, w, &problems); err != nil {
		return err
	}
	return problems.Err()
}

func (s service) Edit(ctx context.Context, draft OldDraft) (kernel.Receipt, error) {
	return s.do(ctx, "edit", kernel.EditRecords, func(tx *kernel.Tx) error {
		before, err := kernel.RequireStamp(tx, kernel.Workflows, draft.ID, draft.Stamp)
		if err != nil {
			return err
		}
		w := draft.workflow(before)
		w.Trigger = fromToday(w.Trigger, tx.Today())
		if err := verify(tx, w, draft); err != nil {
			return err
		}
		return kernel.Put(tx, kernel.Workflows, w)
	})
}

func (s service) SetEnabled(ctx context.Context, workflowID string, enabled bool) (kernel.Receipt, error) {
	name := "disable"
	if enabled {
		name = "enable"
	}
	return s.do(ctx, name, kernel.EditRecords, func(tx *kernel.Tx) error {
		w, err := kernel.Require(tx, kernel.Workflows, workflowID)
		if err != nil || w.Enabled == enabled {
			return err
		}
		if w.Enabled = enabled; enabled {
			w.Trigger = fromToday(w.Trigger, tx.Today())
			if err := verify(tx, w, OldDraft{}); err != nil {
				return err
			}
		}
		return kernel.Put(tx, kernel.Workflows, w)
	})
}

func (s service) Remove(ctx context.Context, workflowID string) (kernel.Receipt, error) {
	return s.do(ctx, "remove", kernel.EditRecords, func(tx *kernel.Tx) error {
		_, err := kernel.Delete(tx, kernel.Workflows, workflowID)
		return err
	})
}

func (s service) Preview(ctx context.Context, workflowID string) (OldRun, error) {
	return kernel.Query(ctx, s.k, func(r kernel.Reader) (OldRun, error) {
		w, err := kernel.Require(r, kernel.Workflows, workflowID)
		if err != nil {
			return OldRun{}, err
		}
		at := occasion{event: w.Trigger.Kind}
		if w.Trigger.Kind == workflow.TriggerTxnAdded {
			latest, ok, err := latestTransaction(r)
			if err != nil {
				return OldRun{}, err
			}
			if !ok {
				return OldRun{}, refused(ProblemNeedsATxn)
			}
			at.transaction, at.causes = &latest, []string{latest.ID}
		}
		run, err := plan(&facts{r: r, now: s.k.Now()}, w, at)
		if err != nil {
			return OldRun{}, wording(err)
		}
		return s.show(r, run)
	})
}

func (s service) show(r kernel.Reader, run workflow.Run) (OldRun, error) {
	h, err := readHousehold(r)
	if err != nil {
		return OldRun{}, err
	}
	return h.showRun(r, run, s.k.Now())
}

func refused(code string, args ...any) error {
	var problems kernel.Problems
	problems.Add("condition", code, args...)
	return problems.Err()
}

// wording turns a condition that could not be evaluated into a problem a person can be told about.
func wording(err error) error {
	if isBroken(err) {
		return refused(ProblemCondition)
	}
	return err
}

func (s service) Run(ctx context.Context, runID, workflowID string) (OldRan, error) {
	return s.ran(ctx, "run", kernel.EditRecords, func(tx *kernel.Tx, e *engine) error {
		w, err := kernel.Require(tx, kernel.Workflows, workflowID)
		if err != nil {
			return err
		}
		switch {
		case runID == "":
			return refused(ProblemID)
		case !w.Enabled:
			return refused(ProblemOff)
		case w.Trigger.Kind == workflow.TriggerTxnAdded:
			return refused(ProblemNeedsATxn)
		}
		run, err := e.run(w, occasion{event: workflow.TriggerManual, runID: runID})
		if err != nil {
			return wording(err)
		}
		e.runs = []workflow.Run{run}
		return nil
	})
}

// ran carries out workflows with an engine and shows what they did.
func (s service) ran(ctx context.Context, name string, needs kernel.Access, plan func(*kernel.Tx, *engine) error) (OldRan, error) {
	var out OldRan
	receipt, err := s.do(ctx, name, needs, func(tx *kernel.Tx) error {
		out.Runs = nil
		e := newEngine(tx)
		if err := plan(tx, e); err != nil {
			return err
		}
		runs, err := showRuns(tx, e.runs, tx.Now())
		out.Runs = runs
		return err
	})
	if err != nil {
		return OldRan{}, err
	}
	out.Receipt = receipt
	return out, nil
}

func (s service) RunDue(ctx context.Context) (OldRan, error) {
	return s.ran(ctx, "run-due", kernel.Automatic, func(tx *kernel.Tx, e *engine) error {
		schedules, err := waiting(tx, workflow.TriggerScheduled)
		if err != nil {
			return err
		}
		for _, w := range schedules {
			if err := e.turn(w); err != nil {
				return err
			}
		}
		flows, err := waiting(tx, workflow.TriggerBillDue)
		if err != nil || len(flows) == 0 {
			return err
		}
		return e.bills(flows)
	})
}

// turn carries out a schedule whose day has come and plans the next one in the same step. A
// schedule without a day gets its first one.
func (e *engine) turn(w workflow.Workflow) error {
	today := e.tx.Today()
	if w.Trigger.DueOn(today) {
		day := dateutil.CalendarDayUTC(w.Trigger.NextRun)
		_, err := e.run(w, occasion{event: workflow.TriggerScheduled, runID: idOf("run", w.ID, "turn", dateutil.FormatDate(day)), day: day})
		if err := e.tell(w, err); err != nil {
			return err
		}
	} else if !w.Trigger.NextRun.IsZero() {
		return nil
	}
	w.Trigger = w.Trigger.Planned(today)
	return kernel.Put(e.tx, kernel.Workflows, w)
}

// bills carries out the workflows that wait for a bill to be due, once for each due date.
func (e *engine) bills(flows []workflow.Workflow) error {
	due, err := dueBills(e.tx, e.tx.Today())
	if err != nil || len(due) == 0 {
		return err
	}
	runs, err := kernel.List(e.tx, kernel.WorkflowRuns)
	if err != nil {
		return err
	}
	seen := map[[2]string]bool{}
	for _, run := range runs {
		for _, cause := range run.CauseIDs {
			seen[[2]string{run.WorkflowID, cause}] = true
		}
	}
	for _, w := range flows {
		var fresh []string
		for _, cause := range due {
			if !seen[[2]string{w.ID, cause}] {
				fresh = append(fresh, cause)
			}
		}
		if len(fresh) == 0 {
			continue
		}
		at := occasion{event: workflow.TriggerBillDue, runID: idOf("run", append([]string{w.ID}, fresh...)...), causes: fresh}
		_, err := e.run(w, at)
		if err := e.tell(w, err); err != nil {
			return err
		}
	}
	return nil
}

// tell says that a workflow could not run because its condition cannot be evaluated, and returns
// any other error.
func (e *engine) tell(w workflow.Workflow, err error) error {
	if isBroken(err) {
		e.tx.Notify(NoticeFailed, w.Name)
		return nil
	}
	return err
}

func (s service) Follow(ctx context.Context, change Change) (OldRan, error) {
	return s.ran(ctx, "follow", kernel.Automatic, func(tx *kernel.Tx, e *engine) error {
		flows, err := waiting(tx, change.Event)
		if err != nil || len(flows) == 0 {
			return err
		}
		switch change.Event {
		case workflow.TriggerTxnAdded:
			for _, id := range change.TransactionIDs {
				txn, ok, err := kernel.Get(tx, kernel.Transactions, id)
				if err != nil {
					return err
				}
				if ok {
					if err := e.added(flows, txn); err != nil {
						return err
					}
				}
			}
			return nil
		case workflow.TriggerBudgetExceeded, workflow.TriggerGoalReached:
			return e.happen(flows, about(change.Event, nil))
		default:
			return fmt.Errorf("%w: nothing outside the kernel can cause %q", kernel.ErrInternal, change.Event)
		}
	})
}

var errErrand = errors.New("workflows: that is not an errand")
