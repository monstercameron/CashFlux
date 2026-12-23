// SPDX-License-Identifier: MIT

package workflows

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/txncontext"
	"github.com/monstercameron/CashFlux/internal/workflow"
)

// occasion is what starts a run.
type occasion struct {
	event workflow.TriggerKind
	// runID names the run. An occasion that must only count once has an id that follows from it.
	runID string
	// day is the day a turn of a schedule was planned for. Zero means today.
	day time.Time
	// causes are the records it is about.
	causes []string
	// transaction is the one that was added, if that is what happened.
	transaction *domain.Transaction
}

// idOf returns an id that follows from parts, so that the same occasion gives the same records on
// every device.
func idOf(kind string, parts ...string) string {
	sum := sha256.Sum256([]byte(strings.Join(parts, "\x00")))
	return "workflow-" + kind + "-" + hex.EncodeToString(sum[:16])
}

// facts are what conditions and texts refer to. The figures of the household are only worked out
// when a workflow asks for one, because they take the whole dataset.
type facts struct {
	r       kernel.Reader
	now     time.Time
	names   *txncontext.Dataset
	figures *txncontext.Dataset
}

func (f *facts) context(w workflow.Workflow, txn *domain.Transaction) (workflow.Context, error) {
	data, err := f.data(w)
	if err != nil {
		return workflow.Context{}, err
	}
	if txn == nil {
		return workflow.Context{Vars: data.Vars}, nil
	}
	return txncontext.New(*txn, *data), nil
}

// aboutHistory are the names that compare a transaction with earlier ones.
var aboutHistory = []string{"txn_payee_typical", "txn_vs_typical"}

func (f *facts) data(w workflow.Workflow) (*txncontext.Dataset, error) {
	household := func(name string) bool {
		return slices.Contains(aboutHistory, name) || !strings.HasPrefix(name, txncontext.Prefix) && !strings.HasPrefix(name, txncontext.CustomPrefix)
	}
	if f.figures == nil && slices.ContainsFunc(workflow.Variables(w), household) {
		data, err := kernelread.Conditions(f.r, f.now)
		if err != nil {
			return nil, err
		}
		f.figures = &data
	}
	if f.figures != nil {
		return f.figures, nil
	}
	if f.names == nil {
		var data txncontext.Dataset
		var err error
		if data.Accounts, err = kernel.List(f.r, kernel.Accounts); err != nil {
			return nil, err
		}
		if data.Categories, err = kernel.List(f.r, kernel.Categories); err != nil {
			return nil, err
		}
		if data.CustomFields, err = kernel.List(f.r, kernel.CustomFields); err != nil {
			return nil, err
		}
		f.names = &data
	}
	return f.names, nil
}

// engine carries out workflows inside one command.
type engine struct {
	tx    *kernel.Tx
	facts facts
	// once are the actions on the whole household that this command has already asked for.
	once map[workflow.ActionKind]bool
	runs []workflow.Run
}

func newEngine(tx *kernel.Tx) *engine {
	return &engine{tx: tx, facts: facts{r: tx, now: tx.Now()}, once: map[workflow.ActionKind]bool{}}
}

// waiting returns the workflows that are on and wait for an event.
func waiting(r kernel.Reader, event workflow.TriggerKind) ([]workflow.Workflow, error) {
	all, err := kernel.List(r, kernel.Workflows)
	if err != nil {
		return nil, err
	}
	var out []workflow.Workflow
	for _, w := range all {
		if w.Enabled && w.Trigger.Kind == event {
			out = append(out, w)
		}
	}
	return out, nil
}

// happen carries out the workflows that wait for an occasion. One whose condition cannot be
// evaluated does nothing: the page shows what is wrong with it.
func (e *engine) happen(flows []workflow.Workflow, at func(workflow.Workflow) occasion) error {
	for _, w := range flows {
		if _, err := e.run(w, at(w)); err != nil && !isBroken(err) {
			return err
		}
	}
	return nil
}

// brokenError means that a condition could not be evaluated.
type brokenError struct{ cause error }

func (e brokenError) Error() string { return "evaluate condition: " + e.cause.Error() }

func isBroken(err error) bool {
	_, ok := err.(brokenError)
	return ok
}

// run carries out one workflow and records it. A run that is already recorded is not repeated. One
// whose condition does not hold is not recorded.
func (e *engine) run(w workflow.Workflow, at occasion) (workflow.Run, error) {
	earlier, done, err := kernel.Get(e.tx, kernel.WorkflowRuns, at.runID)
	if err != nil || done {
		if done && earlier.WorkflowID != w.ID {
			return workflow.Run{}, kernel.ErrExists
		}
		return earlier, err
	}
	run, err := plan(&e.facts, w, at)
	if err != nil || !run.Matched {
		return run, err
	}
	failed := false
	for i := range run.Effects {
		effect := &run.Effects[i]
		if effect.Problem == "" {
			if err := e.apply(w, run, i); err != nil {
				return workflow.Run{}, fmt.Errorf("workflow %q, action %d: %w", w.ID, i, err)
			}
		}
		failed = failed || effect.State == workflow.EffectFailed
	}
	if failed {
		e.tx.Notify(NoticeFailed, w.Name)
	}
	if err := kernel.Put(e.tx, kernel.WorkflowRuns, run); err != nil {
		return workflow.Run{}, err
	}
	e.runs = append(e.runs, run)
	return run, nil
}

// plan works out what a workflow does on an occasion, without doing it.
func plan(f *facts, w workflow.Workflow, at occasion) (workflow.Run, error) {
	run := workflow.Run{ID: at.runID, WorkflowID: w.ID, At: f.now.Format(time.RFC3339), Event: at.event, CauseIDs: at.causes}
	ctx, err := f.context(w, at.transaction)
	if err != nil {
		return run, err
	}
	effects, matched, err := workflow.Plan(w, ctx)
	if err != nil {
		return run, brokenError{err}
	}
	run.Matched, run.Effects = matched, effects
	// A turn that comes late still belongs to the period it was planned for. Otherwise a month's end
	// that is caught up on the 2nd would use up the next month's transfer.
	day := at.day
	if day.IsZero() {
		day = f.now
	}
	keys := map[string]bool{}
	for i := range run.Effects {
		effect := &run.Effects[i]
		switch {
		case workflow.NeedsAddition(effect.Kind) && at.transaction == nil:
			skip(effect, ProblemNoTransaction)
		case workflow.NotOnAdditions(effect.Kind) && at.transaction != nil:
			fail(effect, ProblemNotOnAdditions)
		case effect.Kind == workflow.ActionTransfer && effect.DedupeKey != "":
			key := workflow.KeyIn(effect.DedupeKey, w.Trigger.Cadence, day)
			if keys[key] {
				key += ":" + strconv.Itoa(i) // a second transfer of the same workflow
			}
			keys[key], effect.DedupeKey = true, key
		}
	}
	return run, nil
}

func skip(effect *workflow.Effect, problem string) {
	effect.State, effect.Problem = workflow.EffectSkipped, problem
}

func fail(effect *workflow.Effect, problem string) {
	effect.State, effect.Problem = workflow.EffectFailed, problem
}
