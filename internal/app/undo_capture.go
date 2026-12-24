// SPDX-License-Identifier: MIT

//go:build js && wasm

package app

import (
	"encoding/json"
	"fmt"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/auditlog"
	"github.com/monstercameron/CashFlux/internal/auditview"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/history"
	"github.com/monstercameron/CashFlux/internal/store"
	"github.com/monstercameron/CashFlux/internal/uistate"
)

var undoCaptureCursor uint64
var undoPending []pendingUndoCapture

type pendingUndoCapture struct {
	through uint64
	change  history.ChangeSet
}

// undoWith names the step before a step that has to go with it: one run of the assistant made both, or
// the later one is what the app did because of the earlier one.
var undoWith = map[string]string{}

// undoLeader is the step that the next follow-up belongs to. It is "" after an undo, because the next
// undo or redo makes the follow-ups of an undo again.
var undoLeader string

// commandEntry returns the entry that a command of the kernel wrote into the history together with
// its changes.
func commandEntry(group store.ChangeGroup) (auditlog.Entry, bool) {
	if !group.Committed {
		return auditlog.Entry{}, false
	}
	for _, change := range group.Changes {
		var entry auditlog.Entry
		if change.Table == "audit_log" && change.After != nil && json.Unmarshal(change.After, &entry) == nil && entry.Command != "" {
			return entry, true
		}
	}
	return auditlog.Entry{}, false
}

// noStep reports a commit that only says how somebody looks at things, or that moved an old setting
// into the dataset.
func noStep(group store.ChangeGroup) bool {
	_, command := commandEntry(group)
	return group.Committed && !command
}

var recordCollections = map[string]string{
	"transfer_operations": "transferOperations",
	"members":             "members", "accounts": "accounts", "categories": "categories", "transactions": "transactions",
	"budgets": "budgets", "goals": "goals", "holdings": "holdings", "realizedsales": "realizedSales",
	"balance_snapshots": "balanceSnapshots", "tasks": "tasks", "customfielddefs": "customFieldDefs", "rules": "rules",
	"documents": "documents", "savedinsights": "savedInsights", "conversations": "conversations", "recurring": "recurring",
	"allocprofiles": "allocProfiles", "formulas": "formulas", "plans": "plans", "custompages": "customPages",
	"placements": "placements", "molecules": "molecules", "artifacts": "artifacts", "workflows": "workflows",
	"workflowruns": "workflowRuns", "sharedexpenses": "sharedExpenses", "settlements": "settlements", "earmarks": "earmarks",
	"txnlinks": "txnLinks", "events": "events", "accountgroups": "accountGroups", "payeealiases": "payeeAliases",
	"subcancellations": "subscriptionCancellations", "subignores": "subscriptionIgnores", "institutions": "institutions",
	"sweeprules": "sweepRules", "debt_payment_links": "debtPaymentLinks", "debt_payee_rules": "debtPayeeRules", "audit_log": "auditEntries",
}

// applyCapturedRecords touches only changed snapshot rows; the returned diff
// retains full scalar-KV values for compatibility with existing history undo.
func applyCapturedRecords(snapshot history.Snapshot, records []store.RecordChange) (history.ChangeSet, error) {
	before, after := history.Snapshot{}, history.Snapshot{}
	for _, record := range records {
		collection, id := recordCollections[record.Table], record.ID
		value := record.After
		switch record.Table {
		case "transfer_operations":
			if record.After != nil {
				var transactions []domain.Transaction
				if err := json.Unmarshal(record.After, &transactions); err != nil {
					return history.ChangeSet{}, err
				}
				var err error
				value, err = json.Marshal(store.TransferOperationReceipt{ID: record.ID, Transactions: transactions})
				if err != nil {
					return history.ChangeSet{}, err
				}
			}
		case "settings":
			collection, id = "_meta:settings", "settings"
		case "appkv", "settingskv":
			id = "appState"
			if record.Table == "settingskv" {
				id = "settingsState"
			}
			collection = "_meta:" + id
			values := map[string]string{}
			if raw := snapshot[collection][id]; len(raw) > 0 {
				if err := json.Unmarshal(raw, &values); err != nil {
					return history.ChangeSet{}, fmt.Errorf("decode undo KV: %w", err)
				}
			}
			if values == nil {
				values = map[string]string{}
			}
			if record.After == nil {
				delete(values, record.ID)
			} else {
				var text string
				if err := json.Unmarshal(record.After, &text); err != nil {
					return history.ChangeSet{}, err
				}
				values[record.ID] = text
			}
			var err error
			value, err = json.Marshal(values)
			if err != nil {
				return history.ChangeSet{}, err
			}
		}
		if collection == "" {
			continue
		} // SQL receipt/membership tables are not dataset collections.
		if record.Table != "settings" && record.Table != "appkv" && record.Table != "settingskv" {
			delete(snapshot, "_meta:"+collection)
		}
		if before[collection] == nil {
			before[collection] = map[string]json.RawMessage{}
			after[collection] = map[string]json.RawMessage{}
		}
		if _, touched := after[collection][id]; !touched {
			if old := snapshot[collection][id]; old != nil {
				before[collection][id] = old
			}
		}
		if snapshot[collection] == nil {
			snapshot[collection] = map[string]json.RawMessage{}
		}
		if value == nil {
			delete(snapshot[collection], id)
			delete(after[collection], id)
		} else {
			snapshot[collection][id] = value
			after[collection][id] = value
		}
	}
	return history.Diff(before, after), nil
}

// newestUndoID returns the id of the newest change that can be undone, whether it is on disk yet or
// not, or "" when there is none.
func newestUndoID() string {
	if n := len(undoPending); n > 0 {
		return undoPending[n-1].change.UndoID
	}
	return undoStack.UndoID()
}

// applyOthersChanges writes changes that were made elsewhere. What this device changed before is
// recorded first and stays its own step; the others' changes become part of the state it starts
// from, so undoing here never takes back what somebody else did (#594).
func applyOthersChanges(app *appstate.App, write func() error) error {
	_, _, err := applyOthersChangesAt(app, func() (uint64, error) {
		return 0, write()
	})
	return err
}

// captureUndoAuditBase records any pending local undo/audit entry before a conditional
// dataset import and advances base only past audit_log rows appended by that call, so
// any concurrent household edit still triggers store.ErrStaleCommit.
func captureUndoAuditBase(target *appstate.App, base uint64) (uint64, error) {
	if lastUndoCaptureApp != target || lastUndoSnap == nil || applyingUndo {
		return base, nil
	}
	beforeUndo, bErr := target.Store().ChangeCursor()
	if err := captureIncrementalUndo(target); err != nil {
		return 0, fmt.Errorf("record this device's changes: %w", err)
	}
	if afterUndo, aErr := target.Store().ChangeCursor(); bErr == nil && aErr == nil && beforeUndo == base && afterUndo != base {
		if _, ch, cErr := target.Store().ChangesSince(base); cErr == nil && onlyAuditLog(ch) {
			return afterUndo, nil
		}
	}
	return base, nil
}

func onlyAuditLog(changes []store.RecordChange) bool {
	if len(changes) == 0 {
		return false
	}
	for _, c := range changes {
		if c.Table != "audit_log" {
			return false
		}
	}
	return true
}

// applyOthersChangesAt is applyOthersChanges for writers that check the store's change cursor
// inside the same SQLite transaction and return the exact post-write cursor and revision.
func applyOthersChangesAt(app *appstate.App, write func() (uint64, error)) (uint64, uint64, error) {
	ours := lastUndoCaptureApp == app && lastUndoSnap != nil
	if ours && !applyingUndo {
		if err := captureIncrementalUndo(app); err != nil {
			return 0, 0, fmt.Errorf("record this device's changes: %w", err)
		}
	}
	after, rev, records, wrote, err := app.ApplyAndChangesThrough(undoCaptureCursor, ours, write)
	if !wrote {
		return 0, 0, err
	}
	if !ours {
		return after, rev, nil
	}
	if err == nil {
		_, err = applyCapturedRecords(lastUndoSnap, records)
	}
	if err != nil {
		// The changes are in. Start from the state as it is now instead of half of them.
		captureFailed(app, "changes from elsewhere", err)
		initUndo()
		return after, rev, nil
	}
	followed(app, after)
	return after, rev, nil
}

func captureFailed(app *appstate.App, what string, err error) {
	app.Log().Error("capture for undo failed", "of", what, "err", err)
}

// followed notes that the baseline holds everything up to this place among the changes.
func followed(app *appstate.App, through uint64) {
	undoCaptureCursor = through
	lastUndoCaptureApp, lastUndoCaptureRev = app, app.Rev()
}

// captureIncrementalUndo stages what was changed since the last time as steps that can be undone.
// Every command of the kernel is a step of its own and is in the history already. What was written
// in between is one step, which gets its entry here.
func captureIncrementalUndo(app *appstate.App) error {
	_, err := captureSteps(app)
	return err
}

// captureSteps is captureIncrementalUndo and returns the ids of the steps, oldest first.
func captureSteps(app *appstate.App) ([]string, error) {
	target, groups, err := app.Store().ChangeGroups(undoCaptureCursor)
	if err != nil {
		return nil, err
	}
	var steps []string
	for _, group := range store.JoinEdits(groups, noStep) {
		cs, err := applyCapturedRecords(lastUndoSnap, group.Changes)
		if err != nil {
			return steps, err
		}
		undoCaptureCursor = max(undoCaptureCursor, group.Through)
		entry, command := commandEntry(group)
		switch {
		case command:
			auditview.Feed.Append(entry)
			if entry.IsUndo() || entry.Action == auditlog.ActionRedone {
				undoLeader = ""
				continue // the step it took back or put back is there; Settle finds it
			}
			if group.FollowsUp && undoLeader == "" {
				continue // as below
			}
			// The kernel has the values. The entry stands for them.
			cs = history.ChangeSet{UndoID: entry.ID, Command: true, Changes: []history.Change{{Collection: "auditEntries", ID: entry.ID, Op: history.OpAdd}}}
		case group.Committed:
			continue // only how somebody looks at things
		case group.FollowsUp && undoLeader == "":
			continue // it follows from an undo, and the next undo or redo does it again
		default:
			if cs = filterCapturedChanges(cs); cs.IsEmpty() {
				continue
			}
			cs.UndoID = RecordAuditPoint(cs)
		}
		if cs.UndoID != "" {
			steps = append(steps, cs.UndoID)
			if group.FollowsUp {
				undoWith[cs.UndoID] = undoLeader
			}
			undoLeader = cs.UndoID
		}
		undoPending = append(undoPending, pendingUndoCapture{through: group.Through, change: cs})
	}
	followed(app, target)
	return steps, nil
}

// captureAssistantBaseline forces the ordinary household capture before an
// approved Assistant tool starts. This keeps any earlier pending manual writes
// separate and preserves the actor attached when each pending point was made.
func captureAssistantBaseline() bool {
	return captureAssistantBaselineChecked() == nil
}

func captureAssistantBaselineChecked() error {
	if applyingUndo {
		return fmt.Errorf("undo replay is in progress")
	}
	app := appstate.Default
	if app == nil {
		return fmt.Errorf("app state is unavailable")
	}
	if lastUndoCaptureApp != app || lastUndoSnap == nil {
		initUndo()
		if lastUndoCaptureApp != app || lastUndoSnap == nil {
			return fmt.Errorf("could not initialize undo baseline")
		}
		return nil
	}
	if err := captureIncrementalUndo(app); err != nil {
		captureFailed(app, "before an assistant change", err)
		return err
	}
	return nil
}

// captureAssistantReceipt forces one capture after the synchronous Assistant
// tool run. Store changes since the baseline are therefore exactly this tool's
// mutation, and only a nonempty filtered diff receives a receipt.
func captureAssistantReceipt() (string, bool) {
	id, changed, _ := captureAssistantReceiptChecked()
	return id, changed
}

func captureAssistantReceiptChecked() (string, bool, error) {
	if applyingUndo {
		return "", false, fmt.Errorf("undo replay is in progress")
	}
	app := appstate.Default
	if app == nil {
		return "", false, fmt.Errorf("app state is unavailable")
	}
	if lastUndoCaptureApp != app || lastUndoSnap == nil {
		initUndo()
		return "", false, fmt.Errorf("could not initialize undo baseline")
	}
	steps, err := captureSteps(app)
	if err != nil {
		captureFailed(app, "assistant change", err)
		return "", false, err
	}
	if len(steps) == 0 {
		return "", false, nil
	}
	for i := 1; i < len(steps); i++ {
		undoWith[steps[i]] = steps[i-1]
	}
	return steps[len(steps)-1], true, nil
}

// publishDurableUndo is called when everything up to a place among the changes is on the disk.
func publishDurableUndo(through uint64) {
	uistate.ForgetOldCopies(appstate.Default, through)
	if undoPersistencePending && through >= undoDurableCursor {
		undoPersistencePending = false
	}
	i := 0
	for i < len(undoPending) && undoPending[i].through <= through {
		undoStack.Push(undoPending[i].change)
		i++
	}
	undoPending = undoPending[i:]
	if i > 0 {
		uistate.NotifyAssistantUndoStateChanged()
	}
}
