// SPDX-License-Identifier: MIT

package kernel

import (
	"fmt"
	"slices"
	"strings"

	"github.com/monstercameron/CashFlux/internal/auditlog"
)

// RecordRef names a record.
type RecordRef struct{ Table, ID string }

// RefOf names a record of a collection.
func RefOf[T any](c Collection[T], id string) RecordRef { return RecordRef{c.table, id} }

// Breach is a rule between records that does not hold.
type Breach struct {
	// Problem says what is wrong and names what stands in the way, in a sentence that is as true after an
	// Undo as after a form. Its code is a copy key.
	Problem Problem
	// Records are those that break the rule together.
	Records []RecordRef
	// Same tells a breach from others of the rule. When it is empty the Records do.
	Same string
}

func (b Breach) key() string {
	if b.Same != "" {
		return b.Problem.Code + " " + b.Same
	}
	names := make([]string, len(b.Records))
	for i, ref := range b.Records {
		names[i] = ref.Table + " " + ref.ID
	}
	slices.Sort(names)
	return b.Problem.Code + " " + strings.Join(names, "\x00")
}

// Touched are the records that a command changes.
type Touched struct{ byTable map[string][]string }

// IDs returns the ids of the records of a table that were added, changed or removed.
func (t Touched) IDs(table string) []string { return t.byTable[table] }

// Any reports whether records of one of the tables were.
func (t Touched) Any(tables ...string) bool {
	return slices.ContainsFunc(tables, func(table string) bool { return len(t.byTable[table]) > 0 })
}

func (tx *Tx) touched() Touched {
	out := Touched{make(map[string][]string)}
	for _, s := range tx.order {
		if !sameRecord(s.before, s.after) {
			out.byTable[s.table] = append(out.byTable[s.table], s.id)
		}
	}
	return out
}

// Keep makes an invariant of rules between records that the forms keep, so that no other way of writing
// can break them: above all an Undo of an older change, which leaves later ones as they are and starts
// no reaction. Each rule returns the breaches among what was touched and calls the function that the form
// asks. The error is a Problem, and also an ErrConflict.
//
// Books that break a rule already stay usable: a command is refused only for a breach that was not there
// before it. An Undo that puts back what stood together once is not refused either, so that the Undo right
// after a change always works. A command that puts another household in place is never refused.
func Keep(name string, tables []string, rules ...func(r Reader, touched Touched) ([]Breach, error)) Hook {
	return keeping(name, tables, func(tx *Tx) bool { return !tx.whole }, rules)
}

// KeepOnUndo is Keep for a rule that commands may break on purpose, such as an import that brings a name
// a second time. Only an Undo is refused.
func KeepOnUndo(name string, tables []string, rules ...func(r Reader, touched Touched) ([]Breach, error)) Hook {
	return keeping(name, tables, func(tx *Tx) bool { return !tx.whole && tx.reversing }, rules)
}

func keeping(name string, tables []string, concerns func(*Tx) bool, rules []func(Reader, Touched) ([]Breach, error)) Hook {
	return Hook{Name: name, Tables: tables, Run: func(tx *Tx) error {
		if !concerns(tx) {
			return nil
		}
		touched := tx.touched()
		for _, rule := range rules {
			if err := keep(tx, touched, rule); err != nil {
				return err
			}
		}
		return nil
	}}
}

func keep(tx *Tx, touched Touched, rule func(Reader, Touched) ([]Breach, error)) error {
	found, err := rule(tx, touched)
	if err != nil || len(found) == 0 {
		return err
	}
	before, err := rule(tx.view, touched)
	if err != nil {
		return err
	}
	known := make(map[string]bool, len(before))
	for _, breach := range before {
		known[breach.key()] = true
	}
	return tx.Refuse(slices.DeleteFunc(found, func(b Breach) bool { return known[b.key()] })...)
}

// Refuse returns the error for the first breach that an Undo does not just put back, or nil.
func (tx *Tx) Refuse(found ...Breach) error {
	for _, breach := range found {
		restored, err := tx.PutsBack(breach.Records...)
		if err != nil {
			return err
		}
		if !restored {
			return fmt.Errorf("%w: %w", ErrConflict, &InvalidError{Problems: []Problem{breach.Problem}})
		}
	}
	return nil
}

// PutsBack reports whether the command is an Undo after which the records stand together as they did
// before the change that it takes back: nothing else changed one of them since.
func (tx *Tx) PutsBack(records ...RecordRef) (bool, error) {
	if !tx.reversing {
		return false, nil
	}
	since, err := tx.laterChanges()
	if err != nil {
		return false, err
	}
	return !slices.ContainsFunc(records, since.touches), nil
}

// ChangedSince reports whether an Undo leaves later changes to records of a table as they are.
func (tx *Tx) ChangedSince(table string) (bool, error) {
	since, err := tx.laterChanges()
	return since.unknown || len(since.records[table]) > 0, err
}

// later is what other changes did since the oldest one that an Undo takes back.
type later struct {
	records map[string]map[string]bool
	unknown bool // one of them does not say what it changed
}

func (l later) touches(ref RecordRef) bool { return l.unknown || l.records[ref.Table][ref.ID] }

// laterChanges reads the history. A change that was undone in the meantime counts as none.
func (tx *Tx) laterChanges() (later, error) {
	out := later{records: make(map[string]map[string]bool)}
	if !tx.reversing {
		return out, nil
	}
	entries, err := List(tx, History)
	if err != nil {
		return out, err
	}
	oldest, ok := oldestOf(entries, tx.undoes)
	if !ok {
		return out, nil
	}
	trail := auditlog.NewTrail(entries)
	for _, e := range entries {
		if !e.Later(oldest) || slices.Contains(tx.undoes, e.ID) {
			continue
		}
		undo, undone := trail.UndoneBy(e.ID)
		out.unknown = out.unknown || e.Records > 0 && len(e.Changes) == 0
		for _, change := range e.Changes {
			key := recordKey{change.Table, change.ID}
			if undone && touches(undo, key) || e.IsUndo() && undoesLater(trail, e, oldest, key) {
				continue
			}
			if out.records[key.table] == nil {
				out.records[key.table] = make(map[string]bool)
			}
			out.records[key.table][key.id] = true
		}
	}
	return out, nil
}

// undoesLater reports whether an undo took a record back to how a change after oldest had found it.
func undoesLater(trail auditlog.Trail, undo, oldest auditlog.Entry, key recordKey) bool {
	return slices.ContainsFunc(undo.Undoes, func(id string) bool {
		e, ok := trail.Entry(id)
		return ok && e.Later(oldest) && touches(e, key)
	})
}

func touches(e auditlog.Entry, key recordKey) bool {
	return slices.ContainsFunc(e.Changes, func(c auditlog.RecordChange) bool { return recordKey{c.Table, c.ID} == key })
}

func oldestOf(entries []auditlog.Entry, ids []string) (auditlog.Entry, bool) {
	var oldest auditlog.Entry
	for _, e := range entries {
		if slices.Contains(ids, e.ID) && (oldest.ID == "" || oldest.Later(e)) {
			oldest = e
		}
	}
	return oldest, oldest.ID != ""
}

// Earlier returns a record as it was just before the oldest change that an Undo takes back. ok is false
// when the command is no Undo, when there was no such record, or when the history does not know.
func Earlier[T any](tx *Tx, c Collection[T], id string) (value T, ok bool, err error) {
	if !tx.reversing {
		return value, false, nil
	}
	entries, err := List(tx, History)
	if err != nil {
		return value, false, err
	}
	oldest, found := oldestOf(entries, tx.undoes)
	if !found {
		return value, false, nil
	}
	key := recordKey{c.table, id}
	entries = slices.DeleteFunc(slices.Clone(entries), func(e auditlog.Entry) bool {
		return e.ID != oldest.ID && !e.Later(oldest) || !touches(e, key)
	})
	auditlog.Sort(entries)
	raw, err := tx.view.record(c.table, id)
	if err != nil {
		return value, false, err
	}
	for _, e := range entries { // newest first
		change := changeOf(e, key)
		if e.Dropped || !restorable([]auditlog.RecordChange{change}) {
			return value, false, nil
		}
		if raw, found = before(change, raw); !found {
			return value, false, nil
		}
	}
	if raw == nil {
		return value, false, nil
	}
	value, err = decode[T](c.table, id, raw)
	return value, err == nil, err
}

// Refusal returns why the invariants would refuse a reversal, or nil. The page asks before anybody
// presses Undo.
func (k *Kernel) Refusal(reversal Reversal) error {
	if reversal.after == nil {
		return nil
	}
	return k.check(reversal.after)
}
