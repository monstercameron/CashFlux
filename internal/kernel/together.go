// SPDX-License-Identifier: MIT

package kernel

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sync"
)

// seriesKey marks the context that Together gives to its function.
type seriesKey struct{}

// series is a Together while its function runs. Its commands stage on one Tx.
type series struct {
	k  *Kernel
	tx *Tx

	mu     sync.Mutex
	closed bool
	busy   bool // one of its commands is running
	failed error
}

// Together runs several commands as one. Every command that do starts with the context it gets stages
// its records on tx instead of committing them, and sees what the ones before it staged. When do has
// returned, all of it is committed at once, or nothing: one entry in the history and one receipt, both
// named after cmd, and one Undo.
//
// Each command still needs its own Access, and undoing needs the strictest of them all. When one
// fails, Together fails with its error, whatever do makes of it. Reactions and invariants run once,
// after do. Commands that cannot be undone or that are Whole, undoing, and Together itself are refused
// inside do.
//
// cmd has no Plan. Like a plan, do may run more than once and has to start from nothing each time. A
// Query with its context reads the staged records of tx, so sequential steps see each other's
// changes; a Query inside a command's Plan is refused with ErrInternal.
func (k *Kernel) Together(ctx context.Context, cmd Command, do func(ctx context.Context, tx *Tx) error) (Receipt, error) {
	if cmd.Plan != nil || do == nil {
		return Receipt{}, fmt.Errorf("%w: %s needs a function and no plan", ErrInternal, cmd.Name)
	}
	if s := seriesOf(ctx, k); s != nil {
		return Receipt{}, s.fail(fmt.Errorf("%w: %s was started inside another series", ErrInternal, cmd.Name))
	}
	cmd.Plan = func(tx *Tx) error {
		s := &series{k: k, tx: tx}
		// Whoever kept the context finds it closed, also when do panics.
		defer s.close()
		err := do(context.WithValue(tx.Context(), seriesKey{}, s), tx)
		return s.outcome(err)
	}
	return k.Do(ctx, cmd)
}

// seriesOf returns the series of k that ctx belongs to, or nil when there is none or it is over.
func seriesOf(ctx context.Context, k *Kernel) *series {
	s, _ := ctx.Value(seriesKey{}).(*series)
	if s == nil || s.k != k {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil
	}
	return s
}

func (s *series) close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closed = true
}

// outcome is the error of the whole series. That of a command comes first: it may have staged records
// before it failed, so nothing may be committed even if do ignored it.
func (s *series) outcome(err error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.failed == nil && s.busy {
		return fmt.Errorf("%w: a command was still running when its series ended", ErrInternal)
	}
	if s.failed != nil {
		return s.failed
	}
	return err
}

// querySeries runs a Query against the staged records of an active Together series.
func querySeries[T any](s *series, read func(Reader) (T, error)) (T, error) {
	var zero T
	s.mu.Lock()
	failed, closed, busy := s.failed, s.closed, s.busy
	s.mu.Unlock()
	switch {
	case failed != nil:
		return zero, failed
	case closed:
		return zero, fmt.Errorf("%w: query was started after its series", ErrInternal)
	case busy:
		return zero, fmt.Errorf("%w: query was started inside another command", ErrInternal)
	}
	result, err := guard(s.k, "query", func() (T, error) { return read(s.tx) })
	if err = s.tx.view.outcome(err); errors.Is(err, ErrStale) {
		return zero, s.fail(err)
	}
	return result, err
}

// fail records that nothing of the series may be committed, and returns the first reason.
func (s *series) fail(err error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.failed == nil {
		s.failed = err
	}
	return s.failed
}

// begin claims the Tx for one command.
func (s *series) begin(cmd Command) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	switch {
	case s.failed != nil:
	case s.closed:
		return fmt.Errorf("%w: %s was started after its series", ErrInternal, cmd.Name)
	case s.busy:
		s.failed = fmt.Errorf("%w: %s was started inside another command", ErrInternal, cmd.Name)
	case cmd.Name == "" || cmd.Plan == nil:
		s.failed = fmt.Errorf("%w: command %q needs a name and a plan", ErrInternal, cmd.Name)
	case cmd.Final != "" || cmd.Whole || len(cmd.undoes) > 0:
		s.failed = fmt.Errorf("%w: %s cannot be part of a series", ErrInternal, cmd.Name)
	case !s.tx.actor.may(cmd.Needs):
		s.failed = fmt.Errorf("%w (%s)", s.tx.actor.Refusal(), cmd.Name)
	default:
		s.busy = true
	}
	return s.failed
}

// run runs one command of the series. Its receipt says what it changed, and cannot be undone alone.
func (s *series) run(cmd Command) (Receipt, error) {
	if err := s.begin(cmd); err != nil {
		return Receipt{}, err
	}
	defer func() {
		s.mu.Lock()
		s.busy = false
		s.mu.Unlock()
	}()
	tx := s.tx
	before, notices := tx.staged(), len(tx.notices)
	err := s.k.runStep(tx, cmd.Name, cmd.Plan)
	if err == nil && tx.reversing {
		err = fmt.Errorf("%w: %s cannot be part of a series", ErrInternal, cmd.Name)
	}
	if err != nil {
		return Receipt{}, s.fail(err)
	}
	tx.needs = stricter(tx.needs, cmd.Needs)
	return Receipt{
		Command: cmd.Name, At: tx.now, Changes: tx.since(before), Notices: slices.Clone(tx.notices[notices:]), part: true,
	}, nil
}

// stricter returns the access that fewer members have.
func stricter(a, b Access) Access {
	if b == accessUnset || a == ManageMembers {
		return a
	}
	if a == accessUnset || a == EditOwn || b == ManageMembers {
		return b
	}
	return a
}

// staged returns the records as they are staged now.
func (tx *Tx) staged() map[recordKey]*staged {
	out := make(map[recordKey]*staged, len(tx.order))
	for _, s := range tx.order {
		out[s.recordKey] = &staged{recordKey: s.recordKey, before: s.before, after: s.after}
	}
	return out
}

// beforeIn returns the record as it was when staged gave earlier, or before the command when it was not staged then.
func (s *staged) beforeIn(earlier map[recordKey]*staged) json.RawMessage {
	if e, ok := earlier[s.recordKey]; ok {
		return e.after
	}
	return s.before
}

// since returns what was changed after staged gave earlier.
func (tx *Tx) since(earlier map[recordKey]*staged) []Change {
	var out []Change
	for _, s := range tx.order {
		if before := s.beforeIn(earlier); !sameRecord(before, s.after) {
			out = append(out, Change{Table: s.table, ID: s.id, Before: before, After: s.after})
		}
	}
	return out
}
