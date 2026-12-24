// SPDX-License-Identifier: MIT

//go:build js && wasm

package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/auditview"
	"github.com/monstercameron/CashFlux/internal/history"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/store"
	"github.com/monstercameron/CashFlux/internal/uistate"
)

// undoStack is the bounded per-session undo/redo stack.  4 MB gives roughly
// 50–200 undo steps for a typical household dataset.
var undoStack = history.NewStack(4 * 1024 * 1024)

// lastUndoSnap is the snapshot that corresponds to the current (post-stack)
// state of the dataset.  It is updated on every captureUndoPoint call and on
// every undo/redo application so the stack cursor always reflects reality.
var lastUndoSnap history.Snapshot

// applyingUndo is true while undoLastChange / redoLastChange are writing back
// to the dataset, preventing captureUndoPoint (triggered by the autosave) from
// recording the restoration itself as a new undo step.
var applyingUndo bool
var undoPersistencePending bool
var undoDurableCursor uint64

var lastUndoCaptureApp *appstate.App
var lastUndoCaptureRev uint64

// initUndo captures the baseline snapshot immediately after the dataset has
// been hydrated from localStorage (or seeded).  Call once, after hydrateDataset.
func initUndo() {
	snap, err := currentSnapshot()
	if err != nil {
		appstate.Default.Log().Error("initUndo: snapshot failed", "err", err)
		return
	}
	lastUndoSnap = snap
	undoCaptureCursor, _ = appstate.Default.Store().ChangeCursor()
	undoPending, undoLeader = nil, ""
	lastUndoCaptureApp, lastUndoCaptureRev = appstate.Default, appstate.Default.Rev()
}

// captureUndoPoint prepares history from changed records only. It updates the
// live baseline and stages undo/audit changes; persistence publishes staged undo
// points only after the strict commit succeeds. Replay does not capture itself.
func captureUndoPoint() {
	if applyingUndo {
		return
	}
	if app := appstate.Default; app != nil && lastUndoCaptureApp == app && lastUndoCaptureRev == app.Rev() {
		return
	}
	if app := appstate.Default; app != nil {
		if lastUndoCaptureApp != app || lastUndoSnap == nil {
			initUndo()
			return
		}
		if err := captureIncrementalUndo(app); err != nil {
			captureFailed(app, "changes", err)
		}
	}
}

// capturedSkipCollections are dataset collections that mutate as DERIVED UI
// state (not user actions), so they must not become undo steps or activity
// entries. The dashboard writes its placement mirror on every render, and the
// audit log records every capture: without skipping auditEntries here, the
// autosave that follows a captured mutation diffs the just-written audit row
// into an auditEntries-only undo step — the stack's top entry then undoes
// nothing the user can see, so the toast's "Undo" silently no-ops.
var capturedSkipCollections = map[string]bool{
	"transferOperations": true,
	"placements":         true,
	"auditEntries":       true,
}

// derivedKVKeys maps the dataset's scalar KV collections to the keys inside
// them that mutate as DERIVED, self-healing state rather than user actions:
// the notification feed auto-resolves alerts whose condition cleared (e.g.
// right after "Mark all updated" refreshes every stale balance), the engines
// re-persist their delivery log / detection state, and the health score
// records a trend point on every recompute. If such a write lands after a
// user mutation's capture, it becomes the stack's top entry and STEALS the
// undoable toast's target — clicking Undo silently reverts an invisible blob
// instead of the user's change (#77). Same rationale as placements above.
var derivedKVKeys = map[string]map[string]bool{
	"_meta:appState": {
		"cashflux:notify:feed":      true,
		"cashflux:notify:delivered": true,
		"cashflux:notify:lastSeen":  true,
		"cashflux:notifhistory":     true,
		"cashflux:wins-seen":        true,
		"cashflux:health:trend":     true,
	},
	"_meta:settingsState": {
		"cashflux:smart-settings": true,
	},
}

// filterCapturedChanges removes derived-UI-state changes from a change set so
// only genuine user mutations reach the undo stack and the activity feed. A
// change set whose ONLY real content is scalar-KV updates confined to derived
// keys (or no-op re-serializations) is emptied entirely — absorbed into the
// baseline, not undoable, not shown.
func filterCapturedChanges(cs history.ChangeSet) history.ChangeSet {
	kept := cs.Changes[:0:0]
	for _, c := range cs.Changes {
		if capturedSkipCollections[c.Collection] {
			continue
		}
		kept = append(kept, c)
	}
	cs.Changes = kept
	if derivedKVOnly(cs) {
		cs.Changes = nil
	}
	return cs
}

// derivedKVOnly reports whether every change in cs is an update to a scalar KV
// collection whose before/after differ only in that collection's derived keys.
// An update whose diff is EMPTY (a byte-level re-serialization of identical
// state) counts too — undoing it would visibly do nothing.
func derivedKVOnly(cs history.ChangeSet) bool {
	if len(cs.Changes) == 0 {
		return false
	}
	for _, c := range cs.Changes {
		derived, kvColl := derivedKVKeys[c.Collection]
		if !kvColl || c.Op != history.OpUpdate {
			return false
		}
		keys, ok := history.ScalarMapDiffKeys(c.Before, c.After)
		if !ok {
			return false
		}
		for _, k := range keys {
			if !derived[k] {
				return false
			}
		}
	}
	return true
}

// undoLastChangeThen takes back the newest change, whatever it is, or puts the last undone one back.
func undoLastChangeThen(redo bool, done func(error)) {
	undoChangeThen(redo, "", done)
}

// undoExpected accepts an undo only when the named receipt still owns the
// published top stack entry. The ID is checked again immediately before pop.
func undoExpected(expectedID string, done func(error)) bool {
	if expectedID == "" || applyingUndo {
		return false
	}
	undoChangeThen(false, expectedID, done)
	return true
}

// undoChangeThen undoes a step, or puts it back, together with those that belong to it. When one of
// them cannot be, the others are as before.
func undoChangeThen(redo bool, expectedID string, done func(error)) {
	undoStepThen(redo, expectedID, func(stepID string, err error) {
		next := undoWith[stepID]
		if redo {
			next = undoStack.RedoID()
			if next == "" || undoWith[next] != stepID {
				next = ""
			}
		} else if next != undoStack.UndoID() {
			next = "" // it was undone by itself
		}
		if err != nil || next == "" {
			done(err)
			return
		}
		undoChangeThen(redo, next, func(err error) {
			if err == nil {
				done(nil)
				return
			}
			undoStepThen(!redo, stepID, func(string, error) { done(err) })
		})
	})
}

// undoStepThen undoes one step, or puts it back, and says which it was.
func undoStepThen(redo bool, expectedID string, answer func(stepID string, err error)) {
	stepID := ""
	done := func(err error) { answer(stepID, err) }
	app := appstate.Default
	if app == nil || applyingUndo {
		done(fmt.Errorf("another change is still being saved"))
		return
	}

	if undoPersistencePending {
		app.RequestDurable(func(result appstate.DurableResult) {
			if result.Err == nil {
				undoPersistencePending = false
			}
			if result.Err != nil || expectedID == "" {
				done(result.Err)
				return
			}
			undoStepThen(redo, expectedID, answer)
		})
		return
	}

	if expectedID != "" {
		// Check the store cursor even when App.Rev did not move: the undo target
		// must not hide a newer manual write behind a stale top-of-stack view.
		if !captureAssistantBaseline() {
			done(fmt.Errorf("could not verify the top Assistant undo item"))
			return
		}
	} else {
		captureUndoPoint()
	}
	if len(undoPending) > 0 {
		applyingUndo = true
		app.RequestDurable(func(result appstate.DurableResult) {
			applyingUndo = false
			if result.Err != nil {
				done(result.Err)
				return
			}
			undoStepThen(redo, expectedID, answer)
		})
		return
	}
	if expectedID == "" {
		settleUndo()
	}
	next := undoStack.UndoID()
	if redo {
		next = undoStack.RedoID()
	}
	if expectedID != "" && next != expectedID {
		done(fmt.Errorf("the Assistant change is no longer the top undo item"))
		return
	}
	var cs history.ChangeSet
	var ok bool
	if redo {
		cs, ok = undoStack.Redo()
	} else {
		cs, ok = undoStack.Undo()
	}
	if !ok {
		done(fmt.Errorf("there is no change to undo"))
		return
	}
	stepID = cs.UndoID
	if expectedID != "" && cs.UndoID != expectedID {
		// The stack is single-threaded, but keep this guard adjacent to the
		// cursor move so a future caller cannot accidentally weaken the check.
		if redo {
			_, _ = undoStack.Undo()
		} else {
			_, _ = undoStack.Redo()
		}
		done(fmt.Errorf("the Assistant change is no longer the top undo item"))
		return
	}
	restoreCursor := func() {
		if redo {
			_, _ = undoStack.Undo()
		} else {
			_, _ = undoStack.Redo()
		}
	}
	if cs.Command {
		if err := reverseCommand(app, cs.UndoID, redo, done); err != nil {
			restoreCursor()
			done(err)
		}
		return
	}
	records, err := undoRecordChanges(cs)
	if err != nil {
		restoreCursor()
		done(err)
		return
	}
	if err := uistate.MayReplay(app, records); err != nil {
		restoreCursor()
		done(err)
		return
	}
	// The history hears about it in the same commit: an entry of its own, which names the change.
	entry, err := app.UndoEntry(cs.UndoID, uistate.ActiveIdentityID(), redo)
	if err != nil {
		restoreCursor()
		done(err)
		return
	}
	raw, err := json.Marshal(entry)
	if err != nil {
		restoreCursor()
		done(err)
		return
	}
	records = append(records, store.RecordChange{Table: "audit_log", ID: entry.ID, After: raw})
	applyingUndo = true
	undoPersistencePending = true
	if err = app.Store().ReplayChangesExpected(records); err != nil {
		applyingUndo = false
		undoPersistencePending = false
		restoreCursor()
		done(err)
		return
	}
	if _, err = applyCapturedRecords(lastUndoSnap, records); err != nil {
		applyingUndo = false
		done(err)
		return
	}
	auditview.Feed.Append(entry)
	through, _ := app.Store().ChangeCursor()
	followed(app, through)
	undoDurableCursor = through
	uistate.BumpDataRevision()
	runNotifyCatchUp()
	ids := []string{}
	for _, record := range records {
		if record.Table == "transactions" {
			ids = append(ids, record.ID)
		}
	}
	app.RequestTransactionsDurable(ids, func(result appstate.DurableResult) {
		applyingUndo = false
		if result.Err == nil {
			undoPersistencePending = false
		}
		// On failure retain the live restoration and dirty capture. A second undo
		// must not move the cursor farther until this restoration has committed.
		done(result.Err)
	})
}

// settleUndo leaves out the steps that were undone or put back since: from the message of a command,
// on the Activity page, or on another device.
func settleUndo() {
	host, err := uistate.Kernel()
	if err != nil {
		return // an undo that is not possible any more is refused later
	}
	standing, err := kernel.Query(context.Background(), host.Kernel, kernel.StandingOf)
	if err != nil {
		return
	}
	undoStack.Settle(standing)
}

// reverseCommand lets the kernel undo one of its commands, or put it back. When it returns an error
// nothing was changed; otherwise done hears when it is saved. The keys for it never take back more
// than the step they stand on.
func reverseCommand(app *appstate.App, entryID string, redo bool, done func(error)) error {
	host, err := uistate.Kernel()
	if err != nil {
		return err
	}
	if _, err := host.Kernel.Reverse(context.Background(), entryID, func(_ *kernel.Tx, r kernel.Reversal) error {
		if len(r.Entries) != 1 || r.PutsBack != redo {
			return fmt.Errorf("%w: other changes would go with it", kernel.ErrConflict)
		}
		return nil
	}); err != nil {
		return err
	}
	if err := captureIncrementalUndo(app); err != nil {
		captureFailed(app, "undoing a command", err)
	}
	undoPersistencePending = true
	undoDurableCursor, _ = app.Store().ChangeCursor()
	runNotifyCatchUp()
	applyingUndo = true
	app.RequestDurable(func(result appstate.DurableResult) {
		applyingUndo = false
		if result.Err == nil {
			undoPersistencePending = false
		}
		done(result.Err)
	})
	return nil
}

func undoRecordChanges(cs history.ChangeSet) ([]store.RecordChange, error) {
	tables := map[string]string{}
	for table, collection := range recordCollections {
		tables[collection] = table
	}
	var records []store.RecordChange
	for _, c := range cs.Changes {
		if c.Collection == "_meta:settings" {
			records = append(records, store.RecordChange{Table: "settings", ID: "app", Before: c.Before, After: c.After})
			continue
		}
		if c.Collection == "_meta:appState" || c.Collection == "_meta:settingsState" {
			table := "appkv"
			if c.Collection == "_meta:settingsState" {
				table = "settingskv"
			}
			before, after := map[string]string{}, map[string]string{}
			if len(c.Before) > 0 {
				if err := json.Unmarshal(c.Before, &before); err != nil {
					return nil, err
				}
			}
			if len(c.After) > 0 {
				if err := json.Unmarshal(c.After, &after); err != nil {
					return nil, err
				}
			}
			keys := map[string]bool{}
			for key := range before {
				keys[key] = true
			}
			for key := range after {
				keys[key] = true
			}
			for key := range keys {
				b, bok := before[key]
				a, aok := after[key]
				if bok == aok && a == b {
					continue
				}
				record := store.RecordChange{Table: table, ID: key}
				if bok {
					record.Before, _ = json.Marshal(b)
				}
				if aok {
					record.After, _ = json.Marshal(a)
				}
				records = append(records, record)
			}
			continue
		}
		table, ok := tables[c.Collection]
		if !ok {
			return nil, fmt.Errorf("cannot undo collection %q", c.Collection)
		}
		records = append(records, store.RecordChange{Table: table, ID: c.ID, Before: c.Before, After: c.After})
	}
	return records, nil
}

// currentSnapshot returns the shared typed-dataset undo snapshot. Device
// credentials are outside dataset state and never enter undo.
func currentSnapshot() (history.Snapshot, error) {
	return sharedDatasetSnapshot(appstate.Default)
}

func requestUndoNotice(redo bool) {
	if app := appstate.Default; app != nil && !applyingUndo {
		settleUndo()
	}
	available := undoStack.CanUndo()
	emptyKey, successKey := "cmd.nothingToUndo", "cmd.undone"
	if redo {
		available = undoStack.CanRedo()
		emptyKey, successKey = "cmd.nothingToRedo", "cmd.redone"
	}
	if !available && !undoPersistencePending && len(undoPending) == 0 {
		paletteNotify(uistate.T(emptyKey), false)
		return
	}
	paletteNotify(uistate.T("tc4n9.savingUndo"), false)
	undoLastChangeThen(redo, func(err error) {
		if err != nil {
			text := uistate.T("tc4n9.undoNotSaved")
			if errors.Is(err, kernel.ErrInvalid) || errors.Is(err, kernel.ErrConflict) || errors.Is(err, kernel.ErrForbidden) {
				text = uistate.KernelProblem(err)
			}
			paletteNotify(text, true)
			return
		}
		paletteNotify(uistate.T(successKey), false)
	})
}
