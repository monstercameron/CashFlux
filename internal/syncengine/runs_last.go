// SPDX-License-Identifier: MIT

package syncengine

import (
	"cmp"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/auditlog"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/prefs"
	"github.com/monstercameron/CashFlux/internal/store"
	"github.com/monstercameron/CashFlux/internal/workflow"
)

// After a run the app writes down for which week or month it was, and the other device wrote down another one. Only one of
// the two can be there, and that is the later one. It is no reason to ask anybody, or to give up a transfer.

// The marks in the history: two in the preferences, and the next day of a schedule.
const (
	sweepMark   = "sweepLastPeriod"
	roundUpMark = "roundUpLastPeriod"
	leftOutMark = "roundUpLeftOut" // goes with roundUpMark
	nextRunMark = "trigger"
)

// These are not in the history. What begins with handledKey says which turn of a workflow was carried out last, and on
// which day, or for which due date of a bill. lookedAtKey is the day from which due dates count for old workflows.
const (
	handledKey  = "workflow-handled:"
	lookedAtKey = "workflow-bills"
)

var preferencesKey = RecordKey{Table: settingValueTable, ID: prefs.StorageKey}

func isRunValue(k RecordKey) bool {
	return k.Table == valueTable && (k.ID == lookedAtKey || strings.HasPrefix(k.ID, handledKey))
}

// marksOnly reports whether a change of a run only says what was done last.
func marksOnly(e auditlog.Entry, c auditlog.RecordChange) bool {
	if !runCommands[e.Command] || len(e.Undoes) > 0 || !holdsMarks(c) || c.Added() || c.Removed() || len(c.Hidden) > 0 {
		return false
	}
	return len(c.Fields) > 0 && !slices.ContainsFunc(c.Fields, func(f auditlog.FieldValues) bool {
		return f.Key != sweepMark && f.Key != roundUpMark && f.Key != leftOutMark && f.Key != nextRunMark
	})
}

func holdsMarks(c auditlog.RecordChange) bool {
	return c.Table == workflowTable || c.Table == preferencesKey.Table && c.ID == preferencesKey.ID
}

// markedBy says who changed a record with marks on one side.
type markedBy struct {
	run    bool
	person map[string]bool // the parts that somebody changed, or nil
}

func marksBy(entries []auditlog.Entry) map[RecordKey]markedBy {
	out := map[RecordKey]markedBy{}
	for _, e := range entries {
		for _, c := range e.Changes {
			if IsUpkeep(e.Command) || !holdsMarks(c) {
				continue
			}
			k := RecordKey{Table: c.Table, ID: c.ID}
			by := out[k]
			if marksOnly(e, c) {
				by.run = true
			} else {
				if by.person == nil {
					by.person = map[string]bool{}
				}
				for _, f := range c.Fields {
					by.person[f.Key] = true
				}
			}
			out[k] = by
		}
	}
	return out
}

// addMarks adds the records with marks that a run of one side changed, and anything on the other one. A run gives way there:
// latestMarks puts its marks into what stays.
func (b *bothSides) addMarks(mine, theirs []auditlog.Entry) {
	left := marksBy(mine)
	if len(left) == 0 {
		return
	}
	for k, others := range marksBy(theirs) {
		if ours, both := left[k]; both && (ours.run || others.run) {
			b.add(k, ours.person == nil, others.person == nil)
		}
	}
}

// latestMarks makes every mark the later one of both sides, after their commands met. own and others are what only one
// side did, here and there read what each one has, and stays says which commands are still there. unsent are those that
// nobody else has got yet. What a person set up anew in the meantime stays as it is.
func latestMarks(ds *store.Dataset, own, others []auditlog.Entry, here, there sideReader, stays func(id string) bool, unsent map[string]bool) ([]store.RecordChange, error) {
	isRun := func(e auditlog.Entry) bool { return runCommands[e.Command] && len(e.Undoes) == 0 }
	if !slices.ContainsFunc(own, isRun) && !slices.ContainsFunc(others, isRun) {
		return nil, nil
	}
	var sides []sideReader
	for i, did := range [][]auditlog.Entry{own, others} {
		// A side that had to give up a run does it again. What is there already is not made twice.
		if !slices.ContainsFunc(did, func(e auditlog.Entry) bool { return isRun(e) && !stays(e.ID) }) {
			sides = append(sides, []sideReader{here, there}[i])
		}
	}
	var changes []store.RecordChange
	for _, id := range slices.Sorted(maps.Keys(ds.KV)) {
		k := RecordKey{Table: valueTable, ID: id}
		if !isRunValue(k) {
			continue
		}
		made, err := putMark(ds, k, func(record json.RawMessage) (json.RawMessage, error) { return latestValue(k, record, sides) })
		if err != nil {
			return nil, err
		}
		changes = append(changes, made...)
	}
	var goOn []RecordKey              // the history can say it with the runs
	var repaired []store.RecordChange // it needs an entry of its own
	left, right := marksBy(own), marksBy(others)
	for _, k := range sortedKeys(left) {
		ours, theirs := left[k], right[k]
		if _, both := right[k]; !both || !ours.run && !theirs.run {
			continue
		}
		made, err := putMark(ds, k, func(record json.RawMessage) (json.RawMessage, error) {
			for _, side := range sides {
				for _, mark := range []string{sweepMark, roundUpMark, nextRunMark} {
					if ours.person[mark] || theirs.person[mark] {
						continue
					}
					var err error
					if record, err = withLater(ds, k, mark, record, side); err != nil {
						return nil, err
					}
				}
			}
			return record, nil
		})
		if err != nil {
			return nil, err
		}
		if ours.person == nil && theirs.person == nil && !slices.ContainsFunc(own, func(e auditlog.Entry) bool {
			return stays(e.ID) && !unsent[e.ID] && says(e, k)
		}) {
			goOn, changes = append(goOn, k), append(changes, made...)
		} else {
			repaired = append(repaired, made...)
		}
	}
	entries, err := marksGoOn(ds, goOn, entryIDs(others), unsent, there)
	if err != nil {
		return nil, err
	}
	newest := maxAuditEntryTime(ds.AuditEntries)
	repaired, err = addRepairEntries(ds, sortedChanges(repaired), func(RecordKey) time.Time { return newest })
	return slices.Concat(changes, entries, repaired), err
}

func says(e auditlog.Entry, k RecordKey) bool {
	return writes(e, auditlog.RecordChange{Table: k.Table, ID: k.ID})
}

// putMark makes a record what with returns for it, unless somebody removed it.
func putMark(ds *store.Dataset, k RecordKey, with func(record json.RawMessage) (json.RawMessage, error)) ([]store.RecordChange, error) {
	before, err := recordIn(*ds)(k)
	if err != nil || before == nil {
		return nil, err
	}
	after, err := with(before)
	if err != nil || sameJSONRaw(before, after) {
		return nil, err
	}
	return []store.RecordChange{{Table: k.Table, ID: k.ID, Before: before, After: after}}, putMarks(ds, k, after)
}

// marksGoOn makes the runs of this side that nobody else has got yet say that they moved these marks on from where the
// others left them. Both sides had begun with the same mark, and Undo needs a history in which each change begins where the
// last one ended. The last of these runs says it, after those of the others whatever the clocks say.
func marksGoOn(ds *store.Dataset, marks []RecordKey, others, unsent map[string]bool, there sideReader) ([]store.RecordChange, error) {
	instead, follows := map[string]map[RecordKey]*auditlog.RecordChange{}, map[string]auditlog.Entry{}
	for _, k := range marks {
		var mine, theirs auditlog.Entry
		for _, e := range ds.AuditEntries {
			switch {
			case !says(e, k):
			case unsent[e.ID]:
				if instead[e.ID] == nil {
					instead[e.ID] = map[RecordKey]*auditlog.RecordChange{}
				}
				instead[e.ID][k] = nil
				if mine.ID == "" || e.Later(mine) {
					mine = e
				}
			case others[e.ID] && (theirs.ID == "" || e.Later(theirs)):
				theirs = e
			}
		}
		before, err := there(k)
		if err != nil {
			return nil, err
		}
		after, err := recordIn(*ds)(k)
		if err != nil {
			return nil, err
		}
		if mine.ID == "" || sameJSONRaw(before, after) {
			continue
		}
		for _, c := range kernel.Describe([]kernel.Change{{Table: k.Table, ID: k.ID, Before: before, After: after}}) {
			instead[mine.ID][k] = &c
		}
		if first, other := follows[mine.ID]; theirs.ID != "" && (!other || theirs.Later(first)) {
			follows[mine.ID] = theirs
		}
	}
	if len(instead) == 0 {
		return nil, nil
	}
	times := timesAfter(ds.AuditEntries, unsent, follows)
	return rewriteEntries(ds, func(e *auditlog.Entry) bool {
		of, at := instead[e.ID], times[e.ID]
		if of == nil && at.IsZero() {
			return false
		}
		var changes auditlog.Changes
		for _, c := range e.Changes {
			if now, other := of[RecordKey{Table: c.Table, ID: c.ID}]; !other {
				changes = append(changes, c)
			} else if now != nil {
				changes = append(changes, *now)
			}
		}
		if e.Changes = changes; !at.IsZero() {
			e.At = at
		}
		return true
	})
}

// latestValue returns the latest value of the sides, or record when none of them has one.
func latestValue(k RecordKey, record json.RawMessage, sides []sideReader) (json.RawMessage, error) {
	var latest json.RawMessage
	for _, side := range sides {
		value, err := side(k)
		if err != nil {
			return nil, err
		}
		if value != nil && (latest == nil || laterValue(k.ID, value, latest)) {
			latest = value
		}
	}
	if latest == nil {
		return record, nil
	}
	return latest, nil
}

// laterValue reports whether a value that is not in the history says more than another one.
func laterValue(id string, value, than json.RawMessage) bool {
	a, _ := rawToString(value)
	b, _ := rawToString(than)
	if id == lookedAtKey {
		return a < b // a due date in between was not looked at everywhere
	}
	turn, on, _ := strings.Cut(a, " ")
	other, otherOn, _ := strings.Cut(b, " ")
	// Of the same turn the earlier day counts: whoever comes late carries several turns out as one, and those after the
	// first one are still to do.
	return cmp.Or(cmp.Compare(turn, other), cmp.Compare(otherOn, on)) > 0
}

// withLater returns a record with a mark of a side, when that is the later one. ds has the latest values already.
func withLater(ds *store.Dataset, k RecordKey, mark string, record json.RawMessage, side sideReader) (json.RawMessage, error) {
	theirs, err := side(k)
	if err != nil || theirs == nil || (k.Table == workflowTable) != (mark == nextRunMark) {
		return record, err
	}
	if k.Table == workflowTable { // the next day of a schedule goes with the turn that was carried out last
		value, err := side(RecordKey{Table: valueTable, ID: handledKey + k.ID})
		if done, _ := rawToString(value); err != nil || done == "" || done != ds.KV[handledKey+k.ID] {
			return record, err
		}
		return withNextRun(k, record, theirs)
	}
	var to, from string
	if err := cmp.Or(json.Unmarshal(record, &to), json.Unmarshal(theirs, &from)); err != nil {
		return nil, fmt.Errorf("syncengine: read %s: %w", k.ID, err)
	}
	has, _ := parseJSONObject(to)
	fields, _ := parseJSONObject(from)
	var month, other string
	_ = json.Unmarshal(has[mark], &month) // a missing one is earlier than all
	_ = json.Unmarshal(fields[mark], &other)
	if other <= month {
		return record, nil
	}
	changes := map[string]any{mark: other}
	if months, known := fields[leftOutMark]; known && mark == roundUpMark {
		changes[leftOutMark] = months
	}
	value, err := prefs.WithFields(to, changes)
	if err != nil {
		return nil, fmt.Errorf("syncengine: write what was done last: %w", err)
	}
	return json.Marshal(value)
}

func withNextRun(k RecordKey, record, from json.RawMessage) (json.RawMessage, error) {
	var to, source workflow.Workflow
	if err := cmp.Or(json.Unmarshal(record, &to), json.Unmarshal(from, &source)); err != nil {
		return nil, fmt.Errorf("syncengine: read workflow %s: %w", k.ID, err)
	}
	to.Trigger.NextRun, to.Trigger.Day = source.Trigger.NextRun, source.Trigger.Day
	return json.Marshal(to)
}

func putMarks(ds *store.Dataset, k RecordKey, raw json.RawMessage) error {
	if k.Table == workflowTable {
		var w workflow.Workflow
		if err := json.Unmarshal(raw, &w); err != nil {
			return fmt.Errorf("syncengine: read workflow %s: %w", k.ID, err)
		}
		ds.Workflows = slices.Clone(ds.Workflows)
		ds.Workflows[slices.IndexFunc(ds.Workflows, func(w workflow.Workflow) bool { return w.ID == k.ID })] = w
		return nil
	}
	var value string
	if err := json.Unmarshal(raw, &value); err != nil {
		return fmt.Errorf("syncengine: read %s: %w", k.ID, err)
	}
	ds.KV, ds.SettingsKV = maps.Clone(ds.KV), maps.Clone(ds.SettingsKV)
	setDatasetValue(ds, k.Table, k.ID, value)
	return nil
}
