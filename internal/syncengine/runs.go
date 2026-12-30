// SPDX-License-Identifier: MIT

package syncengine

import (
	"encoding/json"
	"slices"
	"strings"

	"github.com/monstercameron/CashFlux/internal/auditlog"
	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/store"
	transfers "github.com/monstercameron/CashFlux/internal/transfer"
	"github.com/monstercameron/CashFlux/internal/workflow"
)

// Money that the app moves by itself every week or month is moved by whichever device is open. Devices that did not
// meet for a while did the same turn, or different ones, and nobody has to choose between these.
//
// Different turns are different transfers, and all of them stay. The same turn has the same ids on every device, so that it
// is there once. When the two differ, in their day or their amount, the one that came to the server first stays as a
// whole, whatever the clocks say, and people are told of the other one. A run that somebody has changed since is theirs
// and stays before one that nobody touched. What was done last is in runs_last.go. formal/workflows/SyncRuns.tla
// has the rule.

// runCommands carry out what is due.
var runCommands = map[string]bool{"workflows.run-due": true, "workflows.run": true, "accounts.monthly-sweep": true, "accounts.monthly-round-up": true}

var (
	workflowTable    = kernel.Workflows.Table()
	workflowRunTable = kernel.WorkflowRuns.Table()
	taskTable        = kernel.Tasks.Table()
)

// sideReader returns a record as one side has it, or nil.
type sideReader func(RecordKey) (json.RawMessage, error)

// recordIn reads the records of a household that runs of both sides can have written.
func recordIn(ds store.Dataset) sideReader {
	var payments map[string]int
	return func(k RecordKey) (json.RawMessage, error) {
		switch k.Table {
		case transactionTable:
			if payments == nil {
				payments = make(map[string]int, len(ds.Transactions))
				for i, t := range ds.Transactions {
					payments[t.ID] = i
				}
			}
			if i, there := payments[k.ID]; there {
				return json.Marshal(ds.Transactions[i])
			}
		case workflowTable:
			if i := slices.IndexFunc(ds.Workflows, func(w workflow.Workflow) bool { return w.ID == k.ID }); i >= 0 {
				return json.Marshal(ds.Workflows[i])
			}
		case workflowRunTable:
			if i := slices.IndexFunc(ds.WorkflowRuns, func(r workflow.Run) bool { return r.ID == k.ID }); i >= 0 {
				return json.Marshal(ds.WorkflowRuns[i])
			}
		case valueTable, settingValueTable:
			if value := datasetValue(ds, k.Table, k.ID); value != "" {
				return json.Marshal(value)
			}
		}
		return nil, nil
	}
}

// recordAfter reads what changes left.
func recordAfter(changes map[RecordKey]store.RecordChange) sideReader {
	return func(k RecordKey) (json.RawMessage, error) { return changes[k].After, nil }
}

// madeBy returns what a run of the app added: transfers, to-dos and the record of the run. Bills that a workflow booked
// have a rule of their own, see booked_bills.go. It returns nothing for any other command, and for an undo.
func madeBy(e auditlog.Entry) []RecordKey {
	if !runCommands[e.Command] || len(e.Undoes) > 0 {
		return nil
	}
	booked := map[RecordKey]bool{}
	for _, c := range e.Changes {
		if bill, due, is := bills.BookedOf(c.ID); is && c.Table == valueTable {
			for _, k := range bookingKeys(bill, due) {
				booked[k] = true
			}
		}
	}
	var out []RecordKey
	for _, c := range e.Changes {
		k := RecordKey{Table: c.Table, ID: c.ID}
		moved := k.Table == transactionTable && strings.HasPrefix(k.ID, transfers.RowPrefix) && !booked[k]
		if c.Added() && (moved || k.Table == workflowRunTable || k.Table == taskTable) {
			out = append(out, k)
		}
	}
	return out
}

// addSameRuns adds what runs of both sides made for the same turn. Those of the others are on the server already.
func (b *bothSides) addSameRuns(mine, theirs []auditlog.Entry, here, there sideReader) {
	made := map[RecordKey]bool{}
	for _, e := range standingRuns(theirs) {
		for _, k := range madeBy(e) {
			made[k] = true
		}
	}
	if len(made) == 0 {
		return
	}
	for _, e := range standingRuns(mine) {
		shared := map[RecordKey]bool{}
		for _, k := range madeBy(e) {
			if made[k] {
				shared[k] = true
			}
		}
		ours, others := changedByPeople(mine, shared), changedByPeople(theirs, shared)
		if ours && others {
			continue // a person decides
		}
		for k := range shared {
			stays := ours
			if !ours && !others && k.Table == workflowRunTable {
				stays = movedMoney(k, here) && !movedMoney(k, there) // its transfer is only here, and stays
			}
			b.add(k, !stays, stays)
		}
	}
}

// standingRuns returns the runs of the app that nobody took back.
func standingRuns(entries []auditlog.Entry) []auditlog.Entry {
	takenBack := map[string]bool{}
	for _, e := range entries {
		for _, id := range e.Undoes {
			takenBack[id] = true
		}
	}
	return slices.DeleteFunc(slices.Clone(entries), func(e auditlog.Entry) bool {
		return !runCommands[e.Command] || len(e.Undoes) > 0 || takenBack[e.ID]
	})
}

// changedByPeople reports whether somebody changed one of these records after a run had made it.
func changedByPeople(entries []auditlog.Entry, made map[RecordKey]bool) bool {
	return slices.ContainsFunc(entries, func(e auditlog.Entry) bool {
		return !runCommands[e.Command] && !IsUpkeep(e.Command) &&
			slices.ContainsFunc(e.Changes, func(c auditlog.RecordChange) bool { return made[RecordKey{Table: c.Table, ID: c.ID}] })
	})
}

// movedMoney reports whether a side has a run that made a transfer.
func movedMoney(k RecordKey, side sideReader) bool {
	raw, err := side(k)
	var run workflow.Run
	return err == nil && raw != nil && json.Unmarshal(raw, &run) == nil && slices.ContainsFunc(run.Effects, func(e workflow.Effect) bool {
		return e.State == workflow.EffectDone && e.DedupeKey != ""
	})
}

// repairRuns puts the marks right after runs of both sides met, and returns what people should know about these.
func repairRuns(ds *store.Dataset, own, others []auditlog.Entry, here, there sideReader, stays func(id string) bool, unsent []auditlog.Entry) ([]store.RecordChange, []PaidTwice, error) {
	changes, err := latestMarks(ds, own, others, here, there, stays, entryIDs(unsent))
	if err != nil {
		return nil, nil, err
	}
	gone, err := givenUpRuns(ds, own, others, here, there)
	if err != nil {
		return nil, nil, err
	}
	spare, notes, err := spareTwice(ds, own, others)
	return append(changes, notes...), append(inOrder(gone), inOrder(spare)...), err
}
