// SPDX-License-Identifier: MIT

package kernel

import (
	"encoding/json"
	"maps"
	"slices"
	"strings"
	"time"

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
type Touched struct {
	byTable map[string][]string
	was     map[recordKey]json.RawMessage
	now     time.Time
}

// Now returns the time of the command, for a rule that works something out for a day.
func (t Touched) Now() time.Time { return t.now }

// Was returns the touched records of a collection that were there before the command, as they were. A rule
// about what others need, such as the name of a field in a formula, learns from it what may be gone.
func Was[T any](t Touched, c Collection[T]) ([]T, error) {
	var out []T
	for _, id := range t.byTable[c.table] {
		raw := t.was[recordKey{c.table, id}]
		if raw == nil {
			continue
		}
		value, err := decode[T](c.table, id, raw)
		if err != nil {
			return nil, err
		}
		out = append(out, value)
	}
	return out, nil
}

// IDs returns the ids of the records of a table that were added, changed or removed.
func (t Touched) IDs(table string) []string { return t.byTable[table] }

// Any reports whether records of one of the tables were.
func (t Touched) Any(tables ...string) bool {
	return slices.ContainsFunc(tables, func(table string) bool { return len(t.byTable[table]) > 0 })
}

func (tx *Tx) touched() Touched {
	out := Touched{byTable: make(map[string][]string), was: make(map[recordKey]json.RawMessage), now: tx.now}
	for _, s := range tx.order {
		if !sameRecord(s.before, s.after) {
			out.was[recordKey{s.table, s.id}] = s.before
			out.byTable[s.table] = append(out.byTable[s.table], s.id)
		}
	}
	return out
}

// Keep makes an invariant of rules between records that the forms keep, so that no other way of writing
// can break them: above all an Undo of an older change, which leaves later ones as they are and starts
// no reaction. Each rule returns the breaches among what was touched and calls the function that the form
// asks. The error is an InvalidError.
//
// Books that break a rule already stay usable: a command is refused only for a breach that was not there
// before it. An Undo that puts back what stood together before the change, and that nothing touched since, is
// not refused either, so that the Undo right after a change always works. A command that puts another household in place is never refused.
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

// keep is the one function that decides whether a breach is in the way: not when it is there already, and not
// when an Undo only puts back what stood before the change that it takes back and nothing touched since
// (formal/activity/HistoryKeeps.tla).
func keep(tx *Tx, touched Touched, rule func(Reader, Touched) ([]Breach, error)) error {
	found, err := rule(tx, touched)
	if err != nil || len(found) == 0 {
		return err
	}
	found, _, err = apart(found, tx.view, touched, rule)
	if err != nil || len(found) == 0 {
		return err
	}
	if !tx.reversing {
		return Breaks(found[0].Problem)
	}
	stood, err := tx.stood()
	if err != nil {
		return err
	}
	added, back, err := apart(found, stood, touched, rule)
	if err != nil {
		return err
	}
	if len(added) > 0 {
		return Breaks(added[0].Problem)
	}
	return tx.Refuse(back...)
}

// apart splits breaches into those that a dataset does not have and those that it has.
func apart(found []Breach, r Reader, touched Touched, rule func(Reader, Touched) ([]Breach, error)) (added, there []Breach, err error) {
	before, err := rule(r, touched)
	if err != nil {
		return nil, nil, err
	}
	known := make(map[string]bool, len(before))
	for _, breach := range before {
		known[breach.key()] = true
	}
	for _, breach := range found {
		if known[breach.key()] {
			there = append(there, breach)
		} else {
			added = append(added, breach)
		}
	}
	return added, there, nil
}

// stood returns the dataset as it was just before the oldest change that an Undo takes back: what the Undo
// leaves, without what other changes did since. A record whose earlier values nobody knows stays as it is.
func (tx *Tx) stood() (*Tx, error) {
	since, err := tx.Since()
	if err != nil || len(since.records) == 0 {
		return tx, err
	}
	entries, err := List(tx, History)
	if err != nil {
		return nil, err
	}
	out := newTx(tx.view, tx.actor, tx.now)
	for _, s := range tx.order {
		if err := out.stage(s.table, s.id, s.after); err != nil {
			return nil, err
		}
	}
	oldest, _ := oldestOf(entries, tx.undoes)
	entries = slices.Clone(entries)
	auditlog.Sort(entries) // newest first
	lost := make(map[recordKey]bool)
	for _, e := range entries {
		if !e.Later(oldest) || slices.Contains(tx.undoes, e.ID) {
			continue
		}
		for _, change := range e.Changes {
			key := recordKey{change.Table, change.ID}
			if _, reversed := tx.byKey[key]; reversed || lost[key] || !since.records[key] {
				continue
			}
			raw, err := out.record(key.table, key.id)
			if err != nil {
				return nil, err
			}
			known := !e.Dropped && restorable([]auditlog.RecordChange{change})
			if known {
				raw, known = before(change, raw)
			}
			if lost[key] = !known; known {
				if err := out.stage(key.table, key.id, raw); err != nil {
					return nil, err
				}
			}
		}
	}
	out.sealed = true // it is only looked at
	return out, nil
}

// Twins is a rule for Keep: no two records of a collection are the same in what somebody or a formula tells
// them apart by. problem gets the two in the order of their ids. It compares every changed record with all
// others; for a collection with a record for each payment use Rivals.
func Twins[T any](c Collection[T], same func(a, b T) bool, problem func(a, b T) Problem) func(Reader, Touched) ([]Breach, error) {
	return Rivals(c, func(T) []string { return []string{""} }, same, problem)
}

// Rivals is Twins for records that can only be the same when they claim something in common, such as a payment.
// claims names what a record claims; one without a claim is the same as no other. Only records that share a
// claim are compared, so that a command may change thousands of them at once.
func Rivals[T any](c Collection[T], claims func(T) []string, same func(a, b T) bool, problem func(a, b T) Problem) func(Reader, Touched) ([]Breach, error) {
	return func(r Reader, touched Touched) ([]Breach, error) {
		ids := touched.IDs(c.table)
		if len(ids) == 0 {
			return nil, nil
		}
		all, err := List(r, c)
		if err != nil {
			return nil, err
		}
		changed := make(map[string]bool, len(ids))
		for _, id := range ids {
			changed[id] = true
		}
		by := map[string][]int{}
		for i, one := range all {
			for _, claim := range claims(one) {
				by[claim] = append(by[claim], i)
			}
		}
		pairs := map[[2]int]bool{} // by their places in all; one pair can share several claims
		for i, one := range all {
			if !changed[c.id(one)] {
				continue
			}
			for _, claim := range claims(one) {
				for _, j := range by[claim] {
					if i == j || j < i && changed[c.id(all[j])] {
						continue // itself, or a pair that was compared from its other side
					}
					if first, second := min(i, j), max(i, j); same(all[first], all[second]) {
						pairs[[2]int{first, second}] = true
					}
				}
			}
		}
		var out []Breach
		for _, pair := range slices.SortedFunc(maps.Keys(pairs), func(a, b [2]int) int { return slices.Compare(a[:], b[:]) }) {
			a, b := all[pair[0]], all[pair[1]]
			out = append(out, Breach{Problem: problem(a, b), Records: []RecordRef{RefOf(c, c.id(a)), RefOf(c, c.id(b))}})
		}
		return out, nil
	}
}

// Twin returns the first other record that is the same as next, for a form that keeps the rule of Twins. was
// is the record as it is stored, and empty for a new one: one that it is the same as already, in old books, is
// left out, so that everything else about it can be changed.
func Twin[T any](c Collection[T], was, next T, all []T, same func(a, b T) bool) (T, bool) {
	i := slices.IndexFunc(all, func(other T) bool {
		return c.id(other) != c.id(next) && same(next, other) && (c.id(was) == "" || !same(was, other))
	})
	if i < 0 {
		var none T
		return none, false
	}
	return all[i], true
}

// Refuse returns the error for the first breach that an Undo does not just put back, or nil.
func (tx *Tx) Refuse(found ...Breach) error {
	for _, breach := range found {
		restored, err := tx.PutsBack(breach.Records...)
		if err != nil {
			return err
		}
		if !restored {
			return Breaks(breach.Problem)
		}
	}
	return nil
}

// Breaks is the error of an invariant that a change would break. It is no ErrConflict: a form that reads
// the records again and saves once more would be refused once more.
func Breaks(problem Problem) error { return &InvalidError{Problems: []Problem{problem}} }

// Undoing reports whether the command is an Undo or a Redo, though not one that puts another household
// in place. For a rule that Keep can't say, because it is about what a record was before.
func (tx *Tx) Undoing() bool { return tx.reversing && !tx.whole }

// Before returns the dataset as the command found it.
func (tx *Tx) Before() Reader { return tx.view }

// Writes reports whether the command changes, adds or removes a record.
func (tx *Tx) Writes(ref RecordRef) bool {
	s, ok := tx.byKey[recordKey{ref.Table, ref.ID}]
	return ok && !sameRecord(s.before, s.after)
}

// Restores reports whether the command brings a record that is not there.
func (tx *Tx) Restores(ref RecordRef) bool {
	s, ok := tx.byKey[recordKey{ref.Table, ref.ID}]
	return ok && s.before == nil && s.after != nil
}

// PutsBack reports whether the command is an Undo after which the records stand together as they did
// before the change that it takes back: nothing else changed one of them since.
func (tx *Tx) PutsBack(records ...RecordRef) (bool, error) {
	if !tx.reversing {
		return false, nil
	}
	since, err := tx.Since()
	return err == nil && !slices.ContainsFunc(records, since.Changed), err
}

// Exact reports whether an Undo puts back what stood there before: nothing changed the record since, or a
// record of the table. What a reaction with Mends would work out anew is right already then.
func (tx *Tx) Exact(record RecordRef, table string) (bool, error) {
	if !tx.Undoing() {
		return false, nil
	}
	since, err := tx.Since()
	return err == nil && !since.Changed(record) && !since.ChangedAny(table), err
}

// TakesBack returns the ids of the records of a table that the changes had touched which an Undo takes back,
// also of those that it leaves as they are, because one of the changes added and another one removed them.
func (tx *Tx) TakesBack(table string) ([]string, error) {
	if !tx.reversing {
		return nil, nil
	}
	entries, err := List(tx, History)
	var out []string
	for _, e := range entries {
		if !slices.Contains(tx.undoes, e.ID) {
			continue
		}
		for _, c := range e.Changes {
			if c.Table == table && !slices.Contains(out, c.ID) {
				out = append(out, c.ID)
			}
		}
	}
	return out, err
}

// Later is what other changes did since the oldest one that an Undo takes back, which leaves them.
type Later struct {
	records map[recordKey]bool
	unknown bool // one of them does not say what it changed
}

// Changed reports whether one of them wrote a record.
func (l Later) Changed(ref RecordRef) bool {
	return l.unknown || l.records[recordKey{ref.Table, ref.ID}]
}

// ChangedAny reports whether one of them wrote a record of a table.
func (l Later) ChangedAny(table string) bool {
	if l.unknown {
		return true
	}
	for key := range l.records {
		if key.table == table {
			return true
		}
	}
	return false
}

// Since reads the history for what an Undo leaves of what came later. A change that was undone in the
// meantime counts as none. Without an Undo there is nothing.
func (tx *Tx) Since() (Later, error) {
	if !tx.reversing {
		return Later{}, nil
	}
	if tx.later != nil {
		return *tx.later, nil
	}
	entries, err := List(tx, History)
	if err != nil {
		return Later{}, err
	}
	out := Later{records: make(map[recordKey]bool)}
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
			out.records[key] = true
		}
	}
	tx.later = &out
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

// Keep returns why the reversal is refused by a rule that is only asked before an Undo from the history, as an
// invariant made with KeepOnUndo decides it. Call it after Settle.
func (r Reversal) Keep(rule func(r Reader, touched Touched) ([]Breach, error)) error {
	if r.after == nil {
		return nil
	}
	return keep(r.after, r.after.touched(), rule)
}

// Settle adds what the reactions with Mends write to what a reversal leaves (After), and returns why the
// invariants would refuse it, or nil. The page asks before anybody presses Undo.
func (k *Kernel) Settle(reversal Reversal) error {
	if reversal.after == nil {
		return nil
	}
	if err := k.react(reversal.after); err != nil {
		return err
	}
	return k.check(reversal.after)
}
