// SPDX-License-Identifier: MIT

package kernel

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"
	"unicode/utf8"
)

// Tx is what a command's plan reads from and stages records on. It sees its own staged records.
// Nothing staged reaches the dataset until the whole command commits. A Tx is only valid while
// the plan runs and must not be shared between goroutines.
type Tx struct {
	view      *View
	actor     Actor
	now       time.Time
	sealed    bool                  // invariants are running: nothing more may be staged
	reversing bool                  // the command is an undo: reactions stay out of it
	whole     bool                  // the command puts another household in place, or takes that back
	undoes    []string              // the entries that an undo takes back
	later     *Later                // what Since found
	from      map[recordKey]*staged // what was staged before what reactions look at, nil when they look at everything
	followed  []Hook                // while the work of a Follow runs: the reactions that look at it
	last      map[recordKey]*staged // what was staged when that work began, or when it settled last
	following bool                  // the reactions of a Follow run
	reacting  bool                  // the reactions of the household run
	attempts  int                   // how many Attempts are running
	journal   []restaged            // what was staged again since the first of them began, as it was
	byKey     map[recordKey]*staged
	order     []*staged
	notices   []Notice
	workedOut map[recordKey]bool // what WorkedOut named
	needs     Access             // the strictest of the commands of a Together, unset without one
}

type recordKey struct{ table, id string }

// restaged is a staged record that was staged again.
type restaged struct {
	record *staged
	was    json.RawMessage
}

type staged struct {
	recordKey
	before json.RawMessage
	after  json.RawMessage
}

// Notice tells the person about something a command decided for them, for example a fund that
// was not updated because an exchange rate is missing. Code and Args work as in Problem.
type Notice struct {
	Code string
	Args []any
}

func newTx(view *View, actor Actor, now time.Time) *Tx {
	view.noChunk = true // reads inside kernel.Do stay in one transaction and never yield
	return &Tx{view: view, actor: actor, now: now, byKey: make(map[recordKey]*staged)}
}

// Now returns the time the command started, in the household's time zone. It stays the same for
// the whole plan.
func (tx *Tx) Now() time.Time { return tx.now }

// Version returns the dataset version this command reads from before staging changes.
func (tx *Tx) Version() Version { return tx.view.base }

// Actor returns the member the command runs for.
func (tx *Tx) Actor() Actor { return tx.actor }

// Context returns the context the command was called with.
func (tx *Tx) Context() context.Context { return tx.view.ctx }

// WorkedOut says that a record is as it is only because a reaction worked it out from others, see
// auditlog.RecordChange. The reaction needs Mends, because an Undo leaves the record to it.
func (tx *Tx) WorkedOut(ref RecordRef) {
	if tx.workedOut == nil {
		tx.workedOut = make(map[recordKey]bool)
	}
	tx.workedOut[recordKey{ref.Table, ref.ID}] = true
}

// Notify adds a notice to the command's receipt.
func (tx *Tx) Notify(code string, args ...any) {
	tx.notices = append(tx.notices, Notice{Code: code, Args: args})
}

func (tx *Tx) table(name string) (*tableData, error) { return tx.view.table(name) }

func (tx *Tx) record(table, id string) (json.RawMessage, error) {
	if s, ok := tx.byKey[recordKey{table, id}]; ok {
		return s.after, nil
	}
	return tx.view.record(table, id)
}

func (tx *Tx) stagedIn(table string) []*staged {
	var out []*staged
	for _, s := range tx.order {
		if s.table == table {
			out = append(out, s)
		}
	}
	return out
}

func (tx *Tx) stage(table, id string, after json.RawMessage) error {
	if tx.sealed {
		return fmt.Errorf("%w: an invariant tried to change %s", ErrInternal, table)
	}
	if id == "" {
		return fmt.Errorf("%w: a %s record has no id", ErrInternal, table)
	}
	key := recordKey{table, id}
	if s, ok := tx.byKey[key]; ok {
		if tx.attempts > 0 {
			tx.journal = append(tx.journal, restaged{s, s.after})
		}
		s.after = after
		return nil
	}
	before, err := tx.view.record(table, id)
	if err != nil {
		return err
	}
	if before == nil && !utf8.ValidString(id) { // stored as JSON it would be another id, which Undo could not find
		return fmt.Errorf("%w: the id %q of a %s record is no text", ErrInternal, id, table)
	}
	s := &staged{recordKey: key, before: before, after: after}
	tx.byKey[key] = s
	tx.order = append(tx.order, s)
	return nil
}

// changes returns the net effect of the plan. Records that end up as they began are left out.
func (tx *Tx) changes() []Change {
	var out []Change
	for _, s := range tx.order {
		if sameRecord(s.before, s.after) {
			continue
		}
		out = append(out, Change{Table: s.table, ID: s.id, Before: bytes.Clone(s.before), After: bytes.Clone(s.after)})
	}
	return out
}

func sameRecord(a, b json.RawMessage) bool {
	return (a == nil) == (b == nil) && bytes.Equal(a, b)
}

// Put stages a record, creating or replacing it.
func Put[T any](tx *Tx, c Collection[T], value T) error {
	id := c.id(value)
	before := func() (any, error) {
		before, _, err := Get(tx, c, id)
		return before, err
	}
	if err := cleanNames(&value, before); err != nil {
		return err
	}
	if err := checkRecord(c.table, value, before); err != nil {
		return err
	}
	id = c.id(value) // some are named by what they are called
	raw, err := encode(c.table, id, value)
	if err != nil {
		return err
	}
	return tx.stage(c.table, id, raw)
}

// checkRecord refuses a record for a day, a name or a text that it did not have before. before reads what is saved of it.
// It knows no type: the program has the code of a generic function once for every kind of record.
func checkRecord(table string, record any, before func() (any, error)) error {
	if err := checkDays(record, before); err != nil {
		return err
	}
	if err := checkNames(record, before); err != nil {
		return err
	}
	return checkTexts(table, record, before)
}

// Create stages a new record. The caller chooses the id when the form opens, which makes a
// repeated submit harmless: creating the same record again changes nothing, while using the id
// for a different record fails with ErrExists. Each function in ignoring clears a field that may
// differ between the two submits, such as a creation time.
func Create[T any](tx *Tx, c Collection[T], value T, ignoring ...func(*T)) error {
	id := c.id(value)
	if id == "" {
		return fmt.Errorf("%w: a %s record has no id", ErrInternal, c.table)
	}
	if err := cleanNames(&value, func() (any, error) { return *new(T), nil }); err != nil {
		return err
	}
	id = c.id(value)
	existing, ok, err := Get(tx, c, id)
	if err != nil {
		return err
	}
	if !ok {
		return Put(tx, c, value)
	}
	for _, clear := range ignoring {
		clear(&existing)
		clear(&value)
	}
	a, errA := encode(c.table, id, existing)
	b, errB := encode(c.table, id, value)
	if err := errors.Join(errA, errB); err != nil {
		return err
	}
	if !bytes.Equal(a, b) {
		return recordError(ErrExists, c.table, id)
	}
	return nil
}

// Delete stages a record's removal and reports whether it existed. The plan is responsible for
// every record that referred to it.
func Delete[T any](tx *Tx, c Collection[T], id string) (bool, error) {
	existing, err := tx.record(c.table, id)
	if err != nil || existing == nil {
		return false, err
	}
	return true, tx.stage(c.table, id, nil)
}

// SetValue stages a named text value.
func SetValue(tx *Tx, space Keyspace, name, value string) error {
	raw, err := json.Marshal(value)
	if err != nil {
		return fmt.Errorf("kernel: encode %s %q: %w", space.table, name, err)
	}
	return tx.stage(space.table, name, raw)
}

// ClearValue stages the removal of a named text value.
func ClearValue(tx *Tx, space Keyspace, name string) error {
	existing, err := tx.record(space.table, name)
	if err != nil || existing == nil {
		return err
	}
	return tx.stage(space.table, name, nil)
}

// Delta is one record's change within a command. A nil Before means it was created, a nil After
// that it was deleted.
type Delta[T any] struct {
	ID     string
	Before *T
	After  *T
}

// Deltas returns what a command has changed in a collection so far, in the order it was staged. Reactions that Follow
// runs get only what its function changed.
func Deltas[T any](tx *Tx, c Collection[T]) ([]Delta[T], error) {
	var out []Delta[T]
	for _, s := range tx.stagedIn(c.table) {
		before := s.beforeIn(tx.from)
		if sameRecord(before, s.after) {
			continue
		}
		delta := Delta[T]{ID: s.id}
		for _, side := range []struct {
			raw json.RawMessage
			to  **T
		}{{before, &delta.Before}, {s.after, &delta.After}} {
			if side.raw == nil {
				continue
			}
			value, err := decode[T](c.table, s.id, side.raw)
			if err != nil {
				return nil, err
			}
			*side.to = &value
		}
		out = append(out, delta)
	}
	return out, nil
}
