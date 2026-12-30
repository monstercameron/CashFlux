// SPDX-License-Identifier: MIT

package kernel

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/auditlog"
)

// The history is what the kernel remembers of every command: one entry, written in the same commit
// as the records it changed. formal/activity/History.tla has the rules it follows, and
// HistoryDevices.tla what holds when two devices meet.

const (
	// undoDays is how long the values are kept that an undo needs, and historyMonths how long an
	// entry is. Both count from the time of the entry, so that every device comes to the same.
	undoDays      = 90
	historyMonths = 12
	// maxValues is how large the values of one entry may be. The history goes into every backup and
	// to every device. A command that changed more is undone from its message only.
	maxValues = 2 << 20
	// allValues is how large the values of all entries may be together. Those of the newest entries
	// stay. formal/activity/HistorySize.tla shows that every device comes to the same.
	allValues = 20 << 20
)

// Cause is what started a command when it was not a person.
type Cause struct {
	Kind CauseKind
	// ID is the rule, workflow or file, if there is one.
	ID string
}

// CauseKind is a kind of cause.
type CauseKind string

// The kinds of causes. Upkeep that the app does by itself needs none: its commands are Automatic.
const (
	CauseRule      CauseKind = "rule"
	CauseWorkflow  CauseKind = "workflow"
	CauseAssistant CauseKind = "assistant" // proposed by the assistant and approved by a person
	CauseImport    CauseKind = "import"
)

type causeKey struct{}

// Through returns a context for commands that something other than a person started, so that the
// history says so.
func Through(ctx context.Context, cause Cause) context.Context {
	return context.WithValue(ctx, causeKey{}, cause)
}

// CauseOf returns what started the command of a context, and false when a person did.
func CauseOf(ctx context.Context) (Cause, bool) {
	cause, ok := ctx.Value(causeKey{}).(Cause)
	return cause, ok
}

// accessNames are the names access is stored under. They never change.
var accessNames = map[Access]string{EditRecords: "records", ManageMembers: "members", EditOwn: "own", Automatic: "app"}

// AccessOf returns the access that somebody needs to undo an entry: what its command needed. What
// another member did for themselves takes the right to edit records. It permits nobody when the entry
// does not say.
func AccessOf(entry auditlog.Entry, who Actor) Access {
	if entry.Needs == accessNames[EditOwn] && entry.MemberID != who.MemberID {
		return EditRecords
	}
	for access, name := range accessNames {
		if name == entry.Needs {
			return access
		}
	}
	return accessUnset
}

// entryDraft is what is known about an entry before the command has run.
type entryDraft struct {
	id     string
	at     time.Time
	action string
	undoes []string
}

// entry returns what the history says about a command, and false when there is nothing to say: it
// changed only how somebody looks at things.
func (k *Kernel) entry(tx *Tx, cmd Command, draft entryDraft, changes []Change) (auditlog.Entry, bool, error) {
	if cmd.Whole {
		return k.wholeEntry(tx, cmd, draft, changes)
	}
	described := Describe(changes)
	if len(described) == 0 {
		return auditlog.Entry{}, false, nil
	}
	for i, change := range described {
		described[i].WorkedOut = tx.workedOut[recordKey{change.Table, change.ID}]
	}
	e := auditlog.Entry{
		ID: draft.id, At: draft.at.UTC(), Actor: "user", Action: draft.action, Undoes: draft.undoes,
		EntityType: earlierName(described[0].Table), EntityID: described[0].ID, Summary: described[0].Name,
		Command: cmd.Name, Needs: accessNames[cmd.Needs], MemberID: tx.actor.MemberID, Changes: described, Final: cmd.Final,
	}
	if cause, ok := CauseOf(tx.Context()); ok {
		e.Cause, e.CauseID = string(cause.Kind), cause.ID
	}
	if e.Action == "" {
		switch first := described[0]; {
		case first.Added():
			e.Action = "added"
		case first.Removed():
			e.Action = "deleted"
		default:
			e.Action = "updated"
		}
	}
	member, _, err := Get(tx, Members, e.MemberID)
	if errors.Is(err, ErrStale) {
		return auditlog.Entry{}, false, err
	}
	e.MemberName = member.Name
	if e.ValuesSize() > maxValues {
		e = e.WithoutValues()
		e.Size = 0 // they were never part of the history
	}
	return e, true, nil
}

// wholeEntry returns the history entry of a command that replaced the whole household. It keeps only
// how many records it changed, without their ids, names or values, so a new household does not carry
// the replaced records. Undo from the command's receipt still restores every record exactly while the
// message is offered.
func (k *Kernel) wholeEntry(tx *Tx, cmd Command, draft entryDraft, changes []Change) (auditlog.Entry, bool, error) {
	count := 0
	var first Change
	for _, change := range changes {
		if recordedOf(change.Table, change.ID).skip {
			continue
		}
		if count == 0 {
			first = change
		}
		count++
	}
	if count == 0 {
		return auditlog.Entry{}, false, nil
	}
	e := auditlog.Entry{
		ID: draft.id, At: draft.at.UTC(), Actor: "user", Action: draft.action, Undoes: draft.undoes,
		Command: cmd.Name, Needs: accessNames[cmd.Needs], MemberID: tx.actor.MemberID,
		Final: cmd.Final, Whole: true, Records: count, Dropped: true,
	}
	if cause, ok := CauseOf(tx.Context()); ok {
		e.Cause, e.CauseID = string(cause.Kind), cause.ID
	}
	if e.Action == "" {
		switch {
		case first.Before == nil:
			e.Action = "added"
		case first.After == nil:
			e.Action = "deleted"
		default:
			e.Action = "updated"
		}
	}
	member, _, err := Get(tx, Members, e.MemberID)
	if errors.Is(err, ErrStale) {
		return auditlog.Entry{}, false, err
	}
	e.MemberName = member.Name
	return e, true, nil
}

// wholeCommand reports whether an entry recorded before Whole was set belongs to a command that
// replaced the whole household.
func wholeCommand(name string) bool {
	switch name {
	case "setup.loadSample", "setup.loadSample.undo", "setup.startOwn", "setup.startOwn.undo":
		return true
	}
	return false
}

// wholeOnly strips the per-record changes from a Whole entry while keeping how many it changed.
func wholeOnly(e auditlog.Entry) auditlog.Entry {
	if len(e.Changes) > 0 {
		e.Records = len(e.Changes)
		e.Changes = nil
	}
	e.EntityType, e.EntityID, e.Summary = "", "", ""
	e.Whole, e.Dropped, e.Size = true, true, 0
	return e
}

// earlierName is what earlier versions of the app call a kind of record. They show the history too
// when a device has not been updated.
func earlierName(table string) string {
	switch table {
	case Transactions.table, Accounts.table, Budgets.table, Goals.table, Tasks.table, Members.table, Rules.table, Documents.table:
		return strings.TrimSuffix(table, "s")
	case Categories.table:
		return "category"
	}
	return table
}

// Describe returns what the history records about changes. It is for code outside the kernel that
// still writes records itself; commands are recorded without it.
func Describe(changes []Change) auditlog.Changes {
	var out, along auditlog.Changes
	for _, change := range changes {
		as := recordedOf(change.Table, change.ID)
		if as.skip {
			if as.goesAlong(change, changes) {
				described, _ := describe(change, as.along())
				along = append(along, described)
			}
			continue
		}
		if described, ok := describe(change, as); ok {
			out = append(out, described)
		}
	}
	return append(out, along...) // the record itself names the entry
}

// describe returns the recorded form of a change, and false when it only touched parts of a view.
func describe(change Change, as recordedAs) (auditlog.RecordChange, bool) {
	out := auditlog.RecordChange{Table: change.Table, ID: change.ID, Before: check(change.Before, as, change.Table), After: check(change.After, as, change.Table)}
	before, errBefore := partsOf(change.Table, as, change.Before)
	after, errAfter := partsOf(change.Table, as, change.After)
	if errBefore != nil || errAfter != nil {
		out.Hidden = []string{""} // what cannot be read cannot be brought back
		return out, true
	}
	out.Name = nameOf(as, before, after)
	keys := slices.Sorted(maps.Keys(before))
	for _, key := range slices.Sorted(maps.Keys(after)) {
		if _, ok := before[key]; !ok {
			keys = append(keys, key)
		}
	}
	touched := false
	for _, key := range keys {
		b, a := before[key], after[key]
		switch {
		case string(b) == string(a) || as.view[key]:
			continue
		case !as.whole && !as.kept[key]:
			out.Hidden = append(out.Hidden, key)
		case change.Before != nil && change.After != nil:
			out.Fields = append(out.Fields, auditlog.FieldValues{Key: key, Before: b, After: a})
		}
		touched = true
	}
	if change.After == nil && len(out.Hidden) == 0 {
		out.Record = change.Before
	}
	return out, touched
}

func nameOf(as recordedAs, before, after map[string]json.RawMessage) string {
	for _, from := range []map[string]json.RawMessage{after, before} {
		for _, key := range as.name {
			var name string
			if json.Unmarshal(from[key], &name) == nil && name != "" {
				return name
			}
		}
	}
	return ""
}

// check returns the check of a record's contents, without the parts that are hidden or a matter of
// view. It is empty for a record that does not exist.
func check(raw json.RawMessage, as recordedAs, table string) string {
	if raw == nil {
		return ""
	}
	if as.plain {
		// In the form it has inside an entry, so that it is the same after a sync or a backup.
		if compact, err := json.Marshal(raw); err == nil {
			raw = compact
		}
	} else {
		if parts, err := partsOf(table, as, raw); err == nil {
			maps.DeleteFunc(parts, func(key string, _ json.RawMessage) bool { return !as.whole && !as.kept[key] })
			if kept, err := json.Marshal(parts); err == nil {
				raw = kept
			}
		}
	}
	sum := sha256.Sum256(raw)
	return base64.RawURLEncoding.EncodeToString(sum[:9])
}

// TrimHistory drops entries that are older than twelve months, and the values of those older than
// the days an undo is possible. When the values that are left are too large together, those of the
// oldest entries go too. The app runs it once a day. What it does depends only on the entries and the
// day, so every device that has the same ones comes to the same.
func (k *Kernel) TrimHistory(ctx context.Context) (Receipt, error) {
	return k.Do(ctx, Command{Name: "history.trim", Needs: Automatic, Plan: func(tx *Tx) error {
		entries, err := List(tx, History)
		if err != nil {
			return err
		}
		auditlog.Sort(entries) // newest first
		total := 0
		for _, e := range entries {
			whole := e.Whole || wholeCommand(e.Command)
			if !tooOld(e, tx.now) && !whole {
				total += e.ValuesSize()
			}
			switch {
			case !e.At.IsZero() && e.At.Before(tx.now.AddDate(0, -historyMonths, 0)):
				if _, err := Delete(tx, History, e.ID); err != nil {
					return err
				}
			case len(e.Changes) > 0 && whole:
				if err := Put(tx, History, wholeOnly(e)); err != nil {
					return err
				}
			case e.At.IsZero(): // an earlier version did not say when
			case !e.Dropped && len(e.Changes) > 0 && (tooOld(e, tx.now) || total > allValues):
				if err := Put(tx, History, e.WithoutValues()); err != nil {
					return err
				}
			}
		}
		return nil
	}})
}

func tooOld(e auditlog.Entry, now time.Time) bool { return e.At.Before(now.AddDate(0, 0, -undoDays)) }
