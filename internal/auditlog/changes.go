// SPDX-License-Identifier: MIT

package auditlog

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"slices"
	"strings"
)

// RecordChange is one record within an entry: enough to say what changed, to notice when the record
// is not what the entry left behind, and to undo it.
type RecordChange struct {
	Table string `json:"t,omitempty"`
	ID    string `json:"i"`
	Name  string `json:"n,omitempty"`
	// Before and After are checks of the record's contents. Before is empty when the record was
	// added, After when it was removed.
	Before string `json:"b,omitempty"`
	After  string `json:"a,omitempty"`
	// Fields are the parts of a record that changed. The value of a named setting has no key.
	Fields []FieldValues `json:"f,omitempty"`
	// Record is all of a record that was removed.
	Record json.RawMessage `json:"r,omitempty"`
	// Hidden names parts that changed and whose values are never recorded, such as a password.
	Hidden []string `json:"h,omitempty"`
	// WorkedOut says that the app worked the record out from others that the command changed. Nobody decided it,
	// so an Undo of another change is not about it, and two devices may each have worked it out.
	WorkedOut bool `json:"w,omitempty"`
}

// FieldValues are the stored values of one part of a record. Nil means it was not there.
type FieldValues struct {
	Key    string          `json:"k,omitempty"`
	Before json.RawMessage `json:"b,omitempty"`
	After  json.RawMessage `json:"a,omitempty"`
}

// Added reports whether the change made the record.
func (c RecordChange) Added() bool { return c.Before == "" }

// Removed reports whether the change removed the record.
func (c RecordChange) Removed() bool { return c.After == "" }

// Changes are the records of an entry. An import can have thousands, so each names its table only
// when it is another one than before.
type Changes []RecordChange

// MarshalJSON implements json.Marshaler.
func (c Changes) MarshalJSON() ([]byte, error) {
	short := slices.Clone([]RecordChange(c))
	for i := len(short) - 1; i > 0; i-- {
		if short[i].Table == short[i-1].Table {
			short[i].Table = ""
		}
	}
	return json.Marshal(short)
}

// UnmarshalJSON implements json.Unmarshaler.
func (c *Changes) UnmarshalJSON(raw []byte) error {
	var short []RecordChange
	if err := json.Unmarshal(raw, &short); err != nil {
		return err
	}
	for i := 1; i < len(short); i++ {
		if short[i].Table == "" {
			short[i].Table = short[i-1].Table
		}
	}
	*c = short
	return nil
}

// WithoutValues returns the entry as it is kept once its values are too old to undo it: what
// changed, and no longer from what to what. It is the same on every device.
func (e Entry) WithoutValues() Entry {
	e.Size = e.ValuesSize()
	e.Changes = slices.Clone(e.Changes)
	for i := range e.Changes {
		change := &e.Changes[i]
		change.Record = nil
		change.Fields = slices.Clone(change.Fields)
		for j := range change.Fields {
			change.Fields[j].Before, change.Fields[j].After = nil, nil
		}
	}
	e.Dropped = true
	return e
}

// ValuesSize returns how large the values are that the undo of the entry needs, whether or not they are
// still kept.
func (e Entry) ValuesSize() int {
	if e.Dropped {
		return max(0, e.Size) // an entry from elsewhere can say anything
	}
	size := 0
	for _, change := range e.Changes {
		size += len(change.Record)
		for _, field := range change.Fields {
			size += len(field.Before) + len(field.After)
		}
	}
	return size
}

// IsUndo reports whether the entry took others back. Putting something back is a change of its own.
func (e Entry) IsUndo() bool { return e.Action == ActionUndone }

// Later reports whether e comes after f. Entries of the same instant go by id, so that every device
// has the same order.
func (e Entry) Later(f Entry) bool {
	if !e.At.Equal(f.At) {
		return e.At.After(f.At)
	}
	return strings.Compare(e.ID, f.ID) > 0
}

// Trail answers questions about a whole history.
type Trail struct {
	entries  map[string]Entry
	undoneBy map[string]Entry
	backBy   map[string]Entry
}

// NewTrail reads a history, in any order.
func NewTrail(entries []Entry) Trail {
	t := Trail{entries: make(map[string]Entry, len(entries)), undoneBy: map[string]Entry{}, backBy: map[string]Entry{}}
	for _, e := range entries {
		t.entries[e.ID] = e
		by := t.undoneBy
		switch e.Action {
		case ActionUndone:
		case ActionRedone:
			by = t.backBy
		default:
			continue
		}
		for _, id := range e.Undoes {
			// Two devices can each undo a change in another company. The first one counts.
			if other, ok := by[id]; !ok || other.Later(e) {
				by[id] = e
			}
		}
	}
	return t
}

// Entry returns an entry by its id.
func (t Trail) Entry(id string) (Entry, bool) {
	e, ok := t.entries[id]
	return e, ok
}

// UndoneBy returns the entry that took back id, whether or not it was put back since.
func (t Trail) UndoneBy(id string) (Entry, bool) {
	e, ok := t.undoneBy[id]
	return e, ok
}

// InForce reports whether an entry is a change that nobody took back.
func (t Trail) InForce(e Entry) bool {
	_, undone := t.undoneBy[e.ID]
	return !undone && !e.IsUndo()
}

// Standing follows a change through its undos. What was put back stands under the id of the entry
// that did so. It returns the entry in force, or the undo that has the last word. The entry has only
// an id when the history does not hold it.
func (t Trail) Standing(id string) (entry Entry, undone bool) {
	for range len(t.undoneBy) + 1 {
		undo, isUndone := t.undoneBy[id]
		if !isUndone {
			break
		}
		back, isBack := t.backBy[undo.ID]
		if !isBack {
			return undo, true
		}
		id = back.ID
	}
	if entry, ok := t.entries[id]; ok {
		return entry, false
	}
	return Entry{ID: id}, false
}

// UndoID returns the id of the entry that takes back the given ones, or puts back an undo, as action
// says. It follows from them, so that two devices that undo the same thing make the same entry, and
// it counts once when they meet.
func UndoID(action string, ids ...string) string {
	sorted := slices.Sorted(slices.Values(ids))
	sum := sha256.Sum256([]byte(action + "\n" + strings.Join(sorted, "\n")))
	return hex.EncodeToString(sum[:16])
}

// NewUndo returns the entry for taking back the change id, or for putting it back when redo is true.
// Its time and its member are the caller's to fill in. It fails when things stand that way already.
func NewUndo(entries []Entry, id string, redo bool) (Entry, error) {
	trail := NewTrail(entries)
	target, undone := trail.Standing(id)
	if undone != redo {
		return Entry{}, errors.New("the history says that this was done already")
	}
	action, verb := ActionUndone, "Undid"
	if redo {
		action, verb = ActionRedone, "Put back"
	}
	e := Entry{ID: UndoID(action, target.ID), Actor: "user", Action: action, Undoes: []string{target.ID}, Summary: verb + " a change"}
	if original, ok := trail.Entry(id); ok {
		e.EntityType, e.EntityID = original.EntityType, original.EntityID
		e.Summary = verb + ": " + original.Summary
	}
	return e, nil
}
