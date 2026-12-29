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
	"github.com/monstercameron/CashFlux/internal/figures"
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
	// day is the day a turn of a schedule was planned for, a bill was due, or a budget went over its limit. Zero means
	// today.
	day time.Time
	// causes are the records it is about.
	causes []string
	// transaction is the one that was added, if that is what happened.
	transaction *domain.Transaction
}

// timeOn returns a plain day at the time of day that the clock shows.
func timeOn(day, now time.Time) time.Time {
	y, m, d := day.Date()
	return time.Date(y, m, d, now.Hour(), now.Minute(), now.Second(), 0, now.Location())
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

// forget lets the next question look at the books again.
func (f *facts) forget() { f.names, f.figures = nil, nil }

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

// engine carries out workflows inside one command, or inside the rehearsal of one.
type engine struct {
	tx    *kernel.Tx
	books BookDue
	now   time.Time
	today time.Time
	facts facts
	// home is what workflows refer to, once it was needed.
	home *household
	// once are the actions on the whole household that this command has already asked for, since it last booked
	// something.
	once map[workflow.ActionKind]bool
	// booked says that a step has changed what the next one looks at. See settle.
	booked bool
	runs   []workflow.Run
	// refused are the runs that are only recorded to say why nothing happened.
	refused []workflow.Run
	// marks are what to remember, also when the work is taken back.
	marks []mark
}

func newEngine(tx *kernel.Tx, book BookDue) *engine {
	return &engine{tx: tx, books: book, now: tx.Now(), today: tx.Today(), facts: facts{r: tx, now: tx.Now()}, once: map[workflow.ActionKind]bool{}}
}

// settle makes the next step see what the ones before it booked, with all that follows a payment, as if somebody had
// booked it before the workflow began. What is due is booked once, because nothing more falls due in one command.
func (e *engine) settle() error {
	if !e.booked {
		return nil
	}
	e.forget()
	e.askAgain()
	return e.tx.Settle()
}

// askAgain lets the actions on the whole household look again, except for booking what is due.
func (e *engine) askAgain() {
	maps.DeleteFunc(e.once, func(kind workflow.ActionKind, _ bool) bool { return kind != workflow.ActionPostRecurring })
}

func (e *engine) forget() {
	e.booked, e.home = false, nil
	e.facts.forget()
}

func (e *engine) household() (household, error) {
	if e.home == nil {
		h, err := readHousehold(e.tx)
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
// evaluated, because of itself or of a saved value that nobody can read, does nothing: the page shows what is wrong
// with it, and what somebody just entered is saved all the same. That an amount could not be compared is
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
		if _, unread := err.(unreadError); err != nil && !unread && !isBroken(err) {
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

// unreadError means that a workflow needs a saved value that nobody can read. What it did was taken back.
type unreadError struct{ cause error }

func (e unreadError) Error() string { return e.cause.Error() }
func (e unreadError) Unwrap() error { return e.cause }

// unread makes an unreadError of an error that is one.
func unread(err error) error {
	if kernel.IsUnreadable(err) {
		return unreadError{err}
	}
	return err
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
	run, err := e.perform(w, at)
	if err != nil || !run.Matched {
		return run, err
	}
	if slices.ContainsFunc(run.Effects, isFailed) {
		e.tellFailed(w)
	}
	return run, e.keep(run)
}

// tellFailed says that a workflow failed by its name, or by what it does when it has none.
func (e *engine) tellFailed(w workflow.Workflow) {
	switch {
	case strings.TrimSpace(w.Name) != "":
		e.tx.Notify(NoticeFailed, w.Name)
	case w.ID == SpareMoneyID:
		e.tx.Notify(NoticeSpareMoneyFailed)
	case w.ID == RoundUpID:
		e.tx.Notify(NoticeRoundUpFailed)
	default:
		e.tx.Notify(NoticeUnnamedFailed)
	}
}

func (e *engine) keep(run workflow.Run) error {
	e.runs = append(e.runs, run)
	return kernel.Put(e.tx, kernel.WorkflowRuns, run)
}

func isFailed(effect workflow.Effect) bool { return effect.State == workflow.EffectFailed }

// perform does what a workflow does on an occasion, one action after the other, so that each sees what the ones before
// it did. The condition is judged once, before the first, and of a transaction that another workflow has changed by then
// as that one left it. When one action cannot be done, none of them is. Trying a workflow is the same work, rehearsed.
func (e *engine) perform(w workflow.Workflow, at occasion) (workflow.Run, error) {
	run := begin(w, at, e.now)
	if err := e.settle(); err != nil {
		return run, err
	}
	w, err := e.spoken(w)
	if err != nil {
		return run, unread(err)
	}
	txn, err := e.current(at.transaction)
	if err != nil {
		return run, unread(err)
	}
	ctx, err := e.facts.context(w, txn)
	if err != nil {
		return run, unread(err)
	}
	if run.Effects, run.Matched, err = workflow.Plan(w, ctx); err != nil {
		return run, whyBroken(w, txn, ctx, err)
	}
	if !run.Matched {
		return run, nil
	}
	before, moves := maps.Clone(e.once), map[string]bool{}
	err = e.tx.Attempt(func() (bool, error) {
		for i := range w.Actions {
			if err := e.act(w, at, &run, i, moves); err != nil {
				return false, fmt.Errorf("workflow %q, action %d: %w", w.ID, i, err)
			}
		}
		return !slices.ContainsFunc(run.Effects, isFailed), nil
	})
	if err != nil || !slices.ContainsFunc(run.Effects, isFailed) {
		return run, unread(err)
	}
	e.once = before
	e.forget()
	for i := range run.Effects {
		if effect := &run.Effects[i]; effect.State == workflow.EffectDone || effect.State == workflow.EffectWaiting {
			skip(effect, ProblemStopped)
		}
	}
	return run, nil
}

// spoken returns a workflow with the names that have values today. One without a name that belongs to a record does not
// wait for the household.
func (e *engine) spoken(w workflow.Workflow) (workflow.Workflow, error) {
	if !slices.ContainsFunc(workflow.Variables(w), figures.Marked) {
		return w, nil
	}
	h, err := e.household()
	if err != nil {
		return w, err
	}
	return h.asTyped(w), nil
}

// act does one action of a run. Its texts have the figures of this moment. moves are the marks of the transfers that
// this run has come to.
func (e *engine) act(w workflow.Workflow, at occasion, run *workflow.Run, place int, moves map[string]bool) error {
	if err := e.settle(); err != nil {
		return err
	}
	txn, err := e.current(at.transaction)
	if err != nil {
		return err
	}
	ctx, err := e.facts.context(w, txn)
	if err != nil {
		return err
	}
	effect := &run.Effects[place]
	*effect = workflow.PlanAction(w.Actions[place], ctx)
	missing := workflow.Missing(w.Actions[place], ctx)
	switch {
	case workflow.NeedsAddition(effect.Kind) && txn == nil:
		skip(effect, ProblemNeedsTransaction)
		return nil
	case workflow.NotOnAdditions(effect.Kind) && txn != nil:
		fail(effect, ProblemTransferTrigger)
		return nil
	case missing != "":
		// The text would keep the braces, and nobody is helped by a to-do like that.
		fail(effect, ProblemNoFigure, missing)
		return nil
	case effect.Kind == workflow.ActionTransfer && effect.DedupeKey != "":
		// A turn that comes late still belongs to the period it was planned for. Otherwise a month's end
		// that is caught up on the 2nd would use up the next month's transfer.
		day := at.day
		if day.IsZero() {
			day = e.now
		}
		key := workflow.KeyIn(effect.DedupeKey, w.Trigger.Cadence, day)
		if moves[key] {
			key += ":" + strconv.Itoa(place) // a second transfer of the same workflow
		}
		moves[key], effect.DedupeKey = true, key
	}
	return e.effect(*run, place, at)
}

// current returns a transaction as the steps before this one left it.
func (e *engine) current(txn *domain.Transaction) (*domain.Transaction, error) {
	if txn == nil {
		return nil, nil
	}
	now, there, err := kernel.Get(e.tx, kernel.Transactions, txn.ID)
	if err != nil || !there {
		return txn, err
	}
	return &now, nil
}

// refuse records that a workflow could not run because its condition cannot be worked out, and why.
func (e *engine) refuse(w workflow.Workflow, at occasion) (workflow.Run, error) {
	run := begin(w, at, e.now)
	h, err := e.household()
	if err != nil {
		return run, err
	}
	known, err := readNames(e.tx, e.now)
	if err != nil {
		return run, err
	}
	run.Problem, run.ProblemArgs = known.reason(h, w)
	e.tellFailed(w)
	e.refused = append(e.refused, run)
	return run, kernel.Put(e.tx, kernel.WorkflowRuns, run)
}

func begin(w workflow.Workflow, at occasion, now time.Time) workflow.Run {
	return workflow.Run{ID: at.runID, WorkflowID: w.ID, At: now.Format(time.RFC3339), Event: at.event, CauseIDs: at.causes}
}

func skip(effect *workflow.Effect, problem string) {
	effect.State, effect.Problem = workflow.EffectSkipped, problem
}

func fail(effect *workflow.Effect, problem string, args ...string) {
	effect.State, effect.Problem, effect.ProblemArgs = workflow.EffectFailed, problem, args
}
