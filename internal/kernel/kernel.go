// SPDX-License-Identifier: MIT

package kernel

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"runtime/debug"
	"slices"
	"sync"
	"time"
)

// Hook is a rule that runs as part of every command that changes one of its tables.
type Hook struct {
	// Name identifies the hook in logs, for example "goals.draw-down-fund".
	Name string
	// Tables are the tables whose changes it cares about.
	Tables []string
	// Run reads the staged changes with Deltas. An error abandons the whole command.
	Run func(tx *Tx) error
	// Mends makes a reaction run after an Undo and a Redo too, for what has to be true of the records that
	// come back together with those that stay. It writes nothing when an Undo just puts back what was there
	// before (Tx.Since). What it writes is part of the Undo, and putting that back takes it along.
	Mends bool
}

// Config is what a Kernel is made of. Storage, Clock and Identity are required.
type Config struct {
	Storage  Storage
	Clock    Clock
	Identity Identity
	Log      *slog.Logger
	// Reactions run in order after the plan and may stage more records. Each runs once. One that needs a saved
	// value that nobody can read does nothing.
	Reactions []Hook
	// Invariants run after the reactions and may only accept or refuse the result.
	Invariants []Hook
	Observers  []Observer
	// Files keeps the contents of files. Without it none can be kept.
	Files Files
	// Save writes what commands have changed so far to the disk, and returns when it is there. Without it
	// a commit counts as saved.
	Save func(ctx context.Context) error
	// GiveTurn returns after the browser had time to draw and to answer a tap. Long reads call it between
	// their pieces. Without it they stop for a moment, in which the browser may not get its turn, because
	// Go collects its garbage then.
	GiveTurn func(ctx context.Context) error
	// VerifyReads makes every command and query check that no record was changed in place. It is
	// meant for tests.
	VerifyReads bool
}

// Command is one thing a person or the app can do to the dataset.
type Command struct {
	// Name is "area.verb", for example "accounts.archive".
	Name  string
	Needs Access
	// Plan stages the command's records. It may run more than once.
	Plan func(tx *Tx) error
	// Final says that the command cannot be undone, not from its message either, because the way back
	// is another one. It is the copy key of the sentence that says so, and which way that is.
	Final string
	// Whole says that the command puts another household in place of the present one, such as the sample
	// or a backup. Reactions stay out, because nothing of what it writes has just happened: rules do not
	// sort it, bills are not matched and workflows do not start. Invariants run. Only the commands on the
	// list of TestOnlyWholeHouseholdsKeepReactionsOut set it.
	Whole bool

	// undoes are the entries that an undo takes back, or the undo that is reversed when putsBack.
	undoes   []string
	putsBack bool
}

// Receipt says what a command changed. The zero value means nothing.
type Receipt struct {
	Command string
	At      time.Time
	Changes []Change
	Notices []Notice
	// EntryID is the command's entry in the history. It is empty for a command that changed only how
	// somebody looks at things.
	EntryID string
	// Reverses says that the command undid something or put it back. Work outside the kernel that
	// follows from what happens, such as starting workflows, does not start again then.
	Reverses bool
	// Final is the command's Final: when it is set there is no undo.
	Final string
	// OnlyNow says that the command changed too much to keep the values. It can be undone with this
	// receipt and not from the history later, and its message has to say so.
	OnlyNow bool
	// Whole is the command's Whole, also in the receipt of its undo. Work outside the kernel that follows
	// from single records, such as starting workflows, stays out too.
	Whole bool

	needs Access
	// memberID is who ran the command.
	memberID string
	// takesBack says that the command was an undo, so that undoing it puts something back.
	takesBack bool
	// part says that the command was one of a Together, which is what can be undone.
	part bool
}

// Changed reports whether anything was written.
func (r Receipt) Changed() bool { return len(r.Changes) > 0 }

// MayFollowUp reports whether post-commit follow-up work may write records in response to this
// commit. It is false for Undo, Redo, and whole-household replacements.
func (r Receipt) MayFollowUp() bool { return !r.Reverses && !r.Whole }

// AfterEdit wraps an Observer so it only receives ordinary commits where receipt.MayFollowUp() is
// true, never an Undo, a Redo, or a whole-household replacement.
func AfterEdit(observer Observer) Observer { return afterEdit{observer} }

type afterEdit struct{ observer Observer }

func (a afterEdit) Committed(ctx context.Context, receipt Receipt) {
	if a.observer != nil && receipt.MayFollowUp() {
		a.observer.Committed(ctx, receipt)
	}
}

// Kernel runs queries and commands. It is safe for concurrent use; commands run one at a time.
type Kernel struct {
	storage    Storage
	clock      Clock
	identity   Identity
	log        *slog.Logger
	reactions  []Hook
	invariants []Hook
	observers  []Observer
	verify     bool
	cache      cache
	files      Files
	save       func(ctx context.Context) error
	giveTurn   func(ctx context.Context) error

	// filesMu is held from the contents of a file until the record that names them is saved, and while
	// contents are deleted. It is taken before commands.
	filesMu  sync.Mutex
	commands sync.Mutex
	// entryAt is the time of the last command that has an entry. Two never have the same, so that the
	// history is in the order things happened. An entry can be later than that, see Tx.after.
	entryAt time.Time

	notifyMu  sync.Mutex
	pending   []Receipt
	notifying bool
}

// New returns a Kernel, or an error naming what the Config lacks.
func New(cfg Config) (*Kernel, error) {
	if cfg.Storage == nil || cfg.Clock == nil || cfg.Identity == nil {
		return nil, errors.New("kernel: storage, clock and identity are required")
	}
	for _, hook := range slices.Concat(cfg.Reactions, cfg.Invariants) {
		if hook.Name == "" || len(hook.Tables) == 0 || hook.Run == nil {
			return nil, fmt.Errorf("kernel: hook %q needs a name, tables and a function", hook.Name)
		}
	}
	log := cfg.Log
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	return &Kernel{
		storage:    cfg.Storage,
		clock:      cfg.Clock,
		identity:   cfg.Identity,
		log:        log,
		reactions:  slices.Clone(cfg.Reactions),
		invariants: slices.Clone(cfg.Invariants),
		observers:  slices.Clone(cfg.Observers),
		verify:     cfg.VerifyReads,
		cache:      cache{tables: make(map[string]cached), raw: make(map[string]cachedRaw)},
		files:      cfg.Files,
		save:       cfg.Save,
		giveTurn:   cfg.GiveTurn,
	}, nil
}

// Now returns the current time in the household's time zone.
func (k *Kernel) Now() time.Time { return k.clock.Now() }

// Actor returns the member using the app.
func (k *Kernel) Actor() Actor { return k.identity.Actor() }

// Allows reports whether the active member may run commands with the given needs, so a page can
// leave out actions that would be refused.
func (k *Kernel) Allows(needs Access) bool { return k.identity.Actor().may(needs) }

// insideKey marks the context of a running plan.
type insideKey struct{}

// noFollowUpKey marks the context delivered to observers of an Undo, a Redo, or a whole-household
// replacement so no observer can write records back to the kernel.
type noFollowUpKey struct{}

// Do runs a command and returns what it changed. On any error nothing was written. A command that
// ends up changing nothing succeeds with an empty Receipt. With the context of a Together the command
// becomes a part of it.
func (k *Kernel) Do(ctx context.Context, cmd Command) (Receipt, error) {
	if after, ok := ctx.Value(noFollowUpKey{}).(string); ok {
		return Receipt{}, fmt.Errorf("%w: follow-up %s is refused after %s", ErrForbidden, cmd.Name, after)
	}
	if s := seriesOf(ctx, k); s != nil {
		return s.run(cmd)
	}
	if cmd.Name == "" || cmd.Plan == nil {
		return Receipt{}, fmt.Errorf("%w: command %q needs a name and a plan", ErrInternal, cmd.Name)
	}
	if ctx.Value(insideKey{}) != nil {
		return Receipt{}, fmt.Errorf("%w: %s was started inside another command", ErrInternal, cmd.Name)
	}
	actor := k.identity.Actor()
	if !actor.may(cmd.Needs) {
		k.log.WarnContext(ctx, "command refused", "command", cmd.Name, "role", actor.Role, "unread", actor.Unread)
		return Receipt{}, fmt.Errorf("%w (%s)", actor.Refusal(), cmd.Name)
	}
	receipt, err := k.run(ctx, cmd, actor)
	if err != nil {
		k.logFailure(ctx, cmd.Name, err)
		return Receipt{}, err
	}
	if receipt.Changed() {
		k.log.InfoContext(ctx, "command done", "command", cmd.Name, "changes", len(receipt.Changes))
	}
	k.notify(ctx)
	return receipt, nil
}

func (k *Kernel) logFailure(ctx context.Context, command string, err error) {
	level := slog.LevelError
	for _, expected := range []error{ErrInvalid, ErrNotFound, ErrExists, ErrConflict, context.Canceled} {
		if errors.Is(err, expected) {
			level = slog.LevelInfo
		}
	}
	k.log.Log(ctx, level, "command failed", "command", command, "err", err)
}

func (k *Kernel) run(ctx context.Context, cmd Command, actor Actor) (Receipt, error) {
	k.commands.Lock()
	defer k.commands.Unlock()
	now := k.clock.Now()
	draft := k.draft(cmd, now)
	inside := context.WithValue(ctx, insideKey{}, true)
	for range maxAttempts {
		receipt, err := k.attempt(inside, cmd, draft, actor, now)
		if errors.Is(err, ErrStale) {
			continue
		}
		if err == nil && receipt.Changed() && len(k.observers) > 0 {
			k.notifyMu.Lock()
			k.pending = append(k.pending, receipt)
			k.notifyMu.Unlock()
		}
		return receipt, err
	}
	return Receipt{}, fmt.Errorf("%w (%s)", ErrBusy, cmd.Name)
}

func (k *Kernel) attempt(ctx context.Context, cmd Command, draft entryDraft, actor Actor, now time.Time) (Receipt, error) {
	view, err := k.view(ctx)
	if err != nil {
		return Receipt{}, err
	}
	tx := newTx(view, actor, now)
	if err := view.outcome(k.plan(tx, cmd)); err != nil {
		return Receipt{}, err
	}
	if err := view.checkUnchanged(); err != nil {
		return Receipt{}, err
	}
	cmd.Needs = stricter(cmd.Needs, tx.needs)
	reversing := tx.reversing || len(cmd.undoes) > 0
	receipt := Receipt{
		Command: cmd.Name, At: now, Changes: tx.changes(), Notices: tx.notices,
		needs: cmd.Needs, memberID: actor.MemberID, Final: cmd.Final, Whole: cmd.Whole,
		Reverses:  reversing,
		takesBack: reversing && !cmd.putsBack,
	}
	if !receipt.Changed() {
		return receipt, nil
	}
	if err := ctx.Err(); err != nil {
		return Receipt{}, err
	}
	// The entry goes with the changes: without it they are not made.
	stored := receipt.Changes
	entry, ok, err := k.entry(tx, cmd, draft, stored)
	if err != nil {
		return Receipt{}, err
	}
	if ok {
		if entry.At, err = tx.after(entry, entry.At); err != nil {
			return Receipt{}, err
		}
		raw, err := json.Marshal(entry)
		if err != nil {
			return Receipt{}, fmt.Errorf("kernel: encode the history: %w", err)
		}
		receipt.EntryID, receipt.OnlyNow = entry.ID, entry.Dropped
		stored = append(slices.Clip(stored), Change{Table: historyTable, ID: entry.ID, After: raw})
	}
	next, err := k.storage.Commit(ctx, view.base, stored)
	if err != nil {
		return Receipt{}, err
	}
	if ok {
		k.entryAt = draft.at
	}
	k.cache.advance(view.base, next, stored)
	if cmd.Whole {
		k.cache.clearDerived()
	}
	return receipt, nil
}

// plan runs the command's plan, the reactions and the invariants on tx.
func (k *Kernel) plan(tx *Tx, cmd Command) error {
	tx.whole, tx.undoes = cmd.Whole, cmd.undoes
	if err := k.runStep(tx, cmd.Name, cmd.Plan); err != nil {
		return err
	}
	if err := k.react(tx); err != nil {
		return err
	}
	return k.check(tx)
}

// react runs the reactions on what tx has staged.
func (k *Kernel) react(tx *Tx) error {
	if tx.whole {
		return nil
	}
	tx.reacting = true
	defer func() { tx.reacting = false }()
	for _, hook := range k.reactions {
		if tx.reversing && !hook.Mends {
			continue
		}
		if err := k.runHook(tx, hook.waiting()); err != nil {
			return err
		}
	}
	if tx.reversing {
		return nil
	}
	return k.runHook(tx, lettingGo)
}

// check runs the invariants on what tx has staged.
func (k *Kernel) check(tx *Tx) error {
	tx.sealed, tx.from = true, nil
	for _, hook := range k.invariants {
		if err := k.runHook(tx, hook); err != nil {
			return err
		}
	}
	return nil
}

// waiting is a reaction that does nothing while it needs a saved value that nobody can read. What somebody enters does
// not depend on that value, and must not be refused because of it. The invariants still look at the result.
func (h Hook) waiting() Hook {
	run := h.Run
	h.Run = func(tx *Tx) error {
		return tx.Attempt(func() (bool, error) {
			err := run(tx)
			if IsUnreadable(err) {
				return false, nil
			}
			return true, err
		})
	}
	return h
}

func (k *Kernel) runHook(tx *Tx, hook Hook) error {
	if !tx.concerns(hook) {
		return nil
	}
	if err := k.runStep(tx, hook.Name, hook.Run); err != nil {
		return fmt.Errorf("%s: %w", hook.Name, err)
	}
	return nil
}

func (k *Kernel) runStep(tx *Tx, name string, step func(*Tx) error) error {
	_, err := guard(k, name, func() (struct{}, error) { return struct{}{}, step(tx) })
	return err
}

// guard turns a panic in area code into ErrInternal, so one faulty calculation cannot take the
// whole app down. Nothing has been written at that point.
func guard[T any](k *Kernel, name string, run func() (T, error)) (result T, err error) {
	defer func() {
		if cause := recover(); cause != nil {
			k.log.Error("recovered from a panic", "step", name, "cause", cause, "stack", string(debug.Stack()))
			err = fmt.Errorf("%w: %s panicked: %v", ErrInternal, name, cause)
		}
	}()
	return run()
}

// notify delivers pending receipts in commit order. If an observer issues a command, its receipt
// is delivered by the call already running.
func (k *Kernel) notify(ctx context.Context) {
	k.notifyMu.Lock()
	defer k.notifyMu.Unlock()
	if k.notifying {
		return
	}
	k.notifying = true
	defer func() { k.notifying = false }()
	for len(k.pending) > 0 {
		receipt := k.pending[0]
		k.pending = k.pending[1:]
		k.notifyMu.Unlock()
		obsCtx := ctx
		if !receipt.MayFollowUp() {
			obsCtx = context.WithValue(ctx, noFollowUpKey{}, receipt.Command)
		}
		for _, observer := range k.observers {
			_, _ = guard(k, "observer of "+receipt.Command, func() (struct{}, error) {
				observer.Committed(obsCtx, receipt)
				return struct{}{}, nil
			})
		}
		k.notifyMu.Lock()
	}
}
