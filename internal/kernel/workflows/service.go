// SPDX-License-Identifier: MIT

package workflows

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/wfpreset"
	"github.com/monstercameron/CashFlux/internal/workflow"
)

type service struct {
	k    *kernel.Kernel
	book BookDue
}

var _ OldAPI = service{}

// NewOld returns what the old screen uses.
func NewOld(k *kernel.Kernel, book BookDue) OldAPI { return service{k, book} }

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
			return refused("preset", ProblemReady)
		}
		return create(tx, found.Instantiate(preset.ID, preset.Name), OldDraft{})
	})
}

// create checks a new workflow, plans its first run and stores it.
func create(tx *kernel.Tx, w workflow.Workflow, draft OldDraft) error {
	w.Trigger = fromToday(w.Trigger, tx.Today())
	w = workflow.Begun(w, workflow.Workflow{}, tx.Today())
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
		if err := cmp.Or(readable(before), err); err != nil {
			return err
		}
		w := draft.workflow(before)
		w.Trigger = fromToday(w.Trigger, tx.Today())
		w = workflow.Begun(w, before, tx.Today())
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
		if err := cmp.Or(err, readable(w)); err != nil || w.Enabled == enabled {
			return err
		}
		before := w
		w.Enabled = enabled
		if w = workflow.Begun(w, before, tx.Today()); enabled {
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
	return kernel.Query(Quietly(ctx), s.k, func(r kernel.Reader) (OldRun, error) {
		w, err := kernel.Require(r, kernel.Workflows, workflowID)
		if err := cmp.Or(err, readable(w)); err != nil {
			return OldRun{}, err
		}
		at := occasion{event: w.Trigger.Kind}
		if w.Trigger.Kind == workflow.TriggerTxnAdded {
			latest, ok, err := latestTransaction(r)
			if err != nil {
				return OldRun{}, err
			}
			if !ok {
				return OldRun{}, refused(fieldCondition, ProblemNoTransactions)
			}
			at.transaction, at.causes = &latest, []string{latest.ID}
		}
		run, err := rehearse(r, s.k.Now(), s.book, w, at)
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

// readable refuses a workflow whose record cannot be read.
func readable(w workflow.Workflow) error {
	if w.Damaged() {
		return refused("id", ProblemDamaged)
	}
	return nil
}

func refused(field, code string) error {
	var problems kernel.Problems
	problems.Add(field, code)
	return problems.Err()
}

// wording turns a condition that could not be evaluated into a problem a person can be told about.
func wording(err error) error {
	if isBroken(err) {
		return refused(fieldCondition, ProblemCondition)
	}
	return err
}

func (s service) Run(ctx context.Context, runID, workflowID string) (OldRan, error) {
	return s.ran(ctx, "run", kernel.EditRecords, func(tx *kernel.Tx, e *engine) error {
		w, err := kernel.Require(tx, kernel.Workflows, workflowID)
		if err := cmp.Or(err, readable(w)); err != nil {
			return err
		}
		switch {
		case runID == "":
			return refused(fieldCondition, ProblemID)
		case !w.Enabled:
			return refused(fieldCondition, ProblemOff)
		case w.Trigger.Kind == workflow.TriggerTxnAdded:
			return refused(fieldCondition, ProblemNeedsTransaction)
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
		e := newEngine(tx, s.book)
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
	var out OldRan
	receipt, err := s.runDue(ctx, func(tx *kernel.Tx, e *engine) error {
		runs, err := showRuns(tx, e.runs, tx.Now())
		out.Runs = runs
		return err
	})
	if !receipt.Changed() {
		out.Runs = nil
	}
	out.Receipt = receipt
	return out, err
}

// happens carries out a workflow on an occasion that comes once. When its condition cannot be worked
// out, that is recorded, so that the page can say why nothing happened.
func (e *engine) happens(w workflow.Workflow, at occasion) error {
	_, err := e.run(w, at)
	if isBroken(err) {
		_, err = e.refuse(w, at)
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
			return e.happenAbout(flows, change.Event, nil, time.Time{})
		default:
			return fmt.Errorf("%w: nothing outside the kernel can cause %q", kernel.ErrInternal, change.Event)
		}
	})
}

var errErrand = errors.New("workflows: that is not an errand")
