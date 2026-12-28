// SPDX-License-Identifier: MIT

package workflows

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/formula"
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
		return workflow.Context{Vars: data.Vars, Amounts: data.Amounts}, nil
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
		settings, err := kernel.Settings(f.r)
		if err != nil {
			return nil, err
		}
		data.Rates = kernelread.Rates(settings)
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

// engine works out what workflows do and carries them out inside one command. Without a command it
// can only try them.
type engine struct {
	r     kernel.Reader
	tx    *kernel.Tx
	books BookDue
	now   time.Time
	today time.Time
	facts facts
	// home is what workflows refer to, once it was needed.
	home *household
	// once are the actions on the whole household that this command has already asked for.
	once map[workflow.ActionKind]bool
	runs []workflow.Run
	// refused are the runs that are only recorded to say why nothing happened.
	refused []workflow.Run
	// marks are what to remember, also when the work is taken back.
	marks []mark
	// titles are the to-dos, and changed the transaction, as earlier actions of the same run leave them.
	titles  map[string]bool
	changed map[string]domain.Transaction
}

func newEngine(tx *kernel.Tx, book BookDue) *engine {
	e := trial(tx, tx.Now(), tx.Today())
	e.tx, e.books = tx, book
	return e
}

// trial returns an engine that changes nothing.
func trial(r kernel.Reader, now, today time.Time) *engine {
	return &engine{r: r, now: now, today: today, facts: facts{r: r, now: now}, once: map[workflow.ActionKind]bool{}}
}

func (e *engine) household() (household, error) {
	if e.home == nil {
		h, err := readHousehold(e.r)
		if err != nil {
			return h, err
		}
		e.home = &h
	}
	return *e.home, nil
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
// evaluated does nothing: the page shows what is wrong with it. That an amount could not be compared is
// recorded, because nothing is wrong with such a workflow.
func (e *engine) happen(flows []workflow.Workflow, at func(workflow.Workflow) (occasion, error)) error {
	for _, w := range flows {
		what, err := at(w)
		if err != nil {
			return err
		}
		_, err = e.run(w, what)
		if unrated, ok := err.(unratedError); ok {
			err = e.notCompared(w, what, unrated.currency)
		}
		if err != nil && !isBroken(err) {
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

// unratedError means that a condition compares the amount of a transaction whose currency has no exchange
// rate.
type unratedError struct{ currency string }

func (e unratedError) Error() string { return "no exchange rate for " + e.currency }

// whyBroken says why the condition of a workflow could not be evaluated for a transaction.
func whyBroken(w workflow.Workflow, txn *domain.Transaction, ctx workflow.Context, cause error) error {
	names, err := formula.References(w.Condition)
	if err != nil || txn == nil {
		return brokenError{cause}
	}
	for _, name := range names {
		if _, known := ctx.Vars[name]; !known && slices.Contains(txncontext.AmountNames, name) {
			return unratedError{txn.Amount.Currency}
		}
	}
	return brokenError{cause}
}

// notCompared records that a workflow did not look at a transaction, and says so once for all of them.
func (e *engine) notCompared(w workflow.Workflow, at occasion, code string) error {
	if !slices.ContainsFunc(e.refused, func(run workflow.Run) bool { return run.WorkflowID == w.ID && run.Problem == ProblemNotCompared }) {
		e.tx.Notify(NoticeNotCompared, w.Name, code)
	}
	run := begin(w, at, e.now)
	run.Problem, run.ProblemArgs = ProblemNotCompared, []string{code}
	e.refused = append(e.refused, run)
	return kernel.Put(e.tx, kernel.WorkflowRuns, run)
}

// run carries out one workflow and records it. A run that is already recorded is not repeated. One
// whose condition does not hold is not recorded. One that failed is, with nothing else changed.
func (e *engine) run(w workflow.Workflow, at occasion) (workflow.Run, error) {
	earlier, done, err := kernel.Get(e.tx, kernel.WorkflowRuns, at.runID)
	if err != nil || done {
		if done && earlier.WorkflowID != w.ID {
			return workflow.Run{}, kernel.ErrExists
		}
		return earlier, err
	}
	run, steps, err := e.prepare(w, at)
	if err != nil || !run.Matched {
		return run, err
	}
	for _, step := range steps {
		if err := step(); err != nil {
			return workflow.Run{}, fmt.Errorf("workflow %q: %w", w.ID, err)
		}
	}
	if slices.ContainsFunc(run.Effects, isFailed) {
		e.tx.Notify(NoticeFailed, w.Name)
	}
	return run, e.keep(run)
}

func (e *engine) keep(run workflow.Run) error {
	e.runs = append(e.runs, run)
	return kernel.Put(e.tx, kernel.WorkflowRuns, run)
}

// step is the writing that one action comes to.
type step func() error

func isFailed(effect workflow.Effect) bool { return effect.State == workflow.EffectFailed }

// prepare works out what a workflow does on an occasion and returns the steps that do it. It writes
// nothing itself, so trying a workflow is the same calculation as running it. When one action cannot
// be done there are no steps at all.
func (e *engine) prepare(w workflow.Workflow, at occasion) (workflow.Run, []step, error) {
	run, err := plan(&e.facts, w, at)
	if err != nil || !run.Matched {
		return run, nil, err
	}
	e.titles, e.changed = map[string]bool{}, map[string]domain.Transaction{}
	before := maps.Clone(e.once)
	var steps []step
	for i := range run.Effects {
		if run.Effects[i].Problem != "" {
			continue
		}
		do, err := e.effect(run, i)
		if err != nil {
			return run, nil, fmt.Errorf("workflow %q, action %d: %w", w.ID, i, err)
		}
		if do != nil {
			steps = append(steps, do)
		}
	}
	if !slices.ContainsFunc(run.Effects, isFailed) {
		return run, steps, nil
	}
	e.once = before
	for i := range run.Effects {
		if effect := &run.Effects[i]; effect.State == workflow.EffectDone || effect.State == workflow.EffectWaiting {
			skip(effect, ProblemStopped)
		}
	}
	return run, nil, nil
}

// refuse records that a workflow could not run because its condition cannot be worked out, and why.
func (e *engine) refuse(w workflow.Workflow, at occasion) (workflow.Run, error) {
	run := begin(w, at, e.now)
	h, err := e.household()
	if err != nil {
		return run, err
	}
	known, err := readNames(e.r, e.now)
	if err != nil {
		return run, err
	}
	run.Problem, run.ProblemArgs = known.reason(h, w)
	e.tx.Notify(NoticeFailed, w.Name)
	e.refused = append(e.refused, run)
	return run, kernel.Put(e.tx, kernel.WorkflowRuns, run)
}

func begin(w workflow.Workflow, at occasion, now time.Time) workflow.Run {
	return workflow.Run{ID: at.runID, WorkflowID: w.ID, At: now.Format(time.RFC3339), Event: at.event, CauseIDs: at.causes}
}

// plan works out what a workflow does on an occasion, without doing it.
func plan(f *facts, w workflow.Workflow, at occasion) (workflow.Run, error) {
	run := begin(w, at, f.now)
	ctx, err := f.context(w, at.transaction)
	if err != nil {
		return run, err
	}
	effects, matched, err := workflow.Plan(w, ctx)
	if err != nil {
		return run, whyBroken(w, at.transaction, ctx, err)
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
		missing := workflow.Missing(w.Actions[i], ctx)
		switch {
		case workflow.NeedsAddition(effect.Kind) && at.transaction == nil:
			skip(effect, ProblemNeedsTransaction)
		case workflow.NotOnAdditions(effect.Kind) && at.transaction != nil:
			fail(effect, ProblemTransferTrigger)
		case missing != "":
			// The text would keep the braces, and nobody is helped by a to-do like that.
			fail(effect, ProblemNoFigure, missing)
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

func fail(effect *workflow.Effect, problem string, args ...string) {
	effect.State, effect.Problem, effect.ProblemArgs = workflow.EffectFailed, problem, args
}
