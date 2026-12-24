// SPDX-License-Identifier: MIT

//go:build js && wasm

package app

import (
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/browserstore"
	"github.com/monstercameron/CashFlux/internal/conflictcheckpoint"
	"github.com/monstercameron/CashFlux/internal/id"
	"github.com/monstercameron/CashFlux/internal/prefs"
	"github.com/monstercameron/CashFlux/internal/store"
	"github.com/monstercameron/CashFlux/internal/syncengine"
	"github.com/monstercameron/CashFlux/internal/uistate"
)

// drainCommits finishes any background autosave commit queued after the test stops reading
// commits (for example, a follow-up save triggered by notify catch-up after undo), so its
// keepUnsent release callback always runs before the next test starts.
func drainCommits(t *testing.T, commits chan solp2Commit) {
	t.Helper()
	t.Cleanup(func() {
		idle := make(chan struct{}, 1)
		if onAutosaveIdle != nil {
			onAutosaveIdle(func() { idle <- struct{}{} })
		} else {
			close(idle)
		}
		for {
			select {
			case c := <-commits:
				c.done(errors.New("test ended"))
			case <-idle:
				for {
					select {
					case c := <-commits:
						c.done(errors.New("test ended"))
					default:
						return
					}
				}
			}
		}
	})
}

func undoKeyWithCommits(t *testing.T, commits chan solp2Commit, redo bool) error {
	t.Helper()
	answer := make(chan error, 1)
	undoLastChangeThen(redo, func(err error) { answer <- err })
	for {
		select {
		case err := <-answer:
			return err
		case c := <-commits:
			bv6dFinish(t, c)
		}
	}
}

func assertEditInOutbox(t *testing.T, scope conflictcheckpoint.Scope, budgetID string, wantLimit int64) {
	t.Helper()
	browserstore.Barrier()
	browserstore.Reload(v2OutboxStoreKey, v2ScopeKey(v2UnsentKeyPrefix, scope))
	confirmSignIn(true)
	startV2Watch()
	fixpullWait(t, func() bool { _, ok := queued(outboxNow(t), budgetID); return ok })
	after, _ := queued(outboxNow(t), budgetID)
	var budget struct {
		Limit struct{ Amount int64 }
	}
	if err := json.Unmarshal(after, &budget); err != nil || budget.Limit.Amount != wantLimit {
		t.Fatalf("queued budget %q is %s, want limit %d (%v)", budgetID, after, wantLimit, err)
	}
	fixpullWait(t, func() bool { return browserstore.GetString(v2ScopeKey(v2UnsentKeyPrefix, scope)) == "" })
}

func budgetAmountInSnapshot(t *testing.T, snap, budgetID string) (int64, bool) {
	t.Helper()
	ds, err := store.Import([]byte(snap))
	if err != nil {
		t.Fatalf("parse recovered snapshot: %v", err)
	}
	for _, b := range ds.Budgets {
		if b.ID == budgetID {
			return b.Limit.Amount, true
		}
	}
	return 0, false
}

// TestCommitLiveAppliedCheckpointAtKeepsConcurrentEditUnsentAndUndoable verifies #911: when a
// local edit commits right after remote apply (before commitLiveAppliedCheckpointAt exports and
// saves), hydratedRecordCursor stays at the exact post-apply cursor, the edit is recorded in the
// unsent book in the same transaction, remains saved after reload, and can still be undone.
func TestCommitLiveAppliedCheckpointAtKeepsConcurrentEditUnsentAndUndoable(t *testing.T) {
	a, commits, scope := unsentHousehold(t)
	drainCommits(t, commits)
	key := v2ScopeKey(v2UnsentKeyPrefix, scope)
	saveUnsent(t, a, commits)
	solp22Batch(t, map[string]string{key: ""}, nil)
	initUndo()

	// Record the exact post-apply cursor/revision before a concurrent local edit lands.
	afterCursor, err := a.Store().ChangeCursor()
	if err != nil {
		t.Fatal(err)
	}
	afterRev := a.Rev()

	// Simulate a local edit landing between remote apply and commitLiveAppliedCheckpointAt's export/save.
	mine, raisedLimit := raiseBudget(t, a)
	beforeLimit := raisedLimit - 500
	editCursor, err := a.Store().ChangeCursor()
	if err != nil {
		t.Fatal(err)
	}
	if editCursor <= afterCursor {
		t.Fatalf("expected editCursor (%d) > afterCursor (%d)", editCursor, afterCursor)
	}

	if err := commitLiveAppliedCheckpointAt(a, scope, afterCursor, afterRev); err != nil {
		t.Fatalf("commitLiveAppliedCheckpointAt: %v", err)
	}
	if hydratedRecordCursor != afterCursor {
		t.Fatalf("hydratedRecordCursor = %d, want exact post-apply cursor %d (must not swallow %d)", hydratedRecordCursor, afterCursor, editCursor)
	}
	if hydratedRecordRevision != afterRev {
		t.Fatalf("hydratedRecordRevision = %d, want %d", hydratedRecordRevision, afterRev)
	}

	// The concurrent edit must already be in the unsent book written with the checkpoint.
	foundUnsent := false
	for _, batch := range syncengine.ReadUnsent(browserstore.GetString(key)).Batches {
		if batch.Whole {
			foundUnsent = true
		}
		for _, ch := range batch.Changes {
			if ch.ID == mine {
				foundUnsent = true
			}
		}
	}
	if !foundUnsent {
		t.Fatalf("concurrent edit %q was not recorded in unsent book: %q", mine, browserstore.GetString(key))
	}

	// Next autosave must still treat the edit as unsaved and persist it, and reload keeps it.
	saveUnsent(t, a, commits)
	snap, repair, err := recoverDatasetSnapshot(jrnlRead(t))
	if err != nil || repair {
		t.Fatalf("reload after concurrent edit needed repair: repair=%v err=%v", repair, err)
	}
	if got, ok := budgetAmountInSnapshot(t, snap, mine); !ok || got != raisedLimit {
		t.Fatalf("saved snapshot budget %q = (%d, %v), want (%d, true)", mine, got, ok, raisedLimit)
	}

	// Confirm the unsent edit moves into the outbox with the raised limit once sign-in is confirmed.
	assertEditInOutbox(t, scope, mine, raisedLimit)
	stopV2Watch()

	// Undo must still be able to revert the concurrent edit exactly.
	if err := undoKeyWithCommits(t, commits, false); err != nil {
		t.Fatalf("undo concurrent edit after commitLiveAppliedCheckpointAt: %v", err)
	}
	for _, b := range a.Budgets() {
		if b.ID == mine && b.Limit.Amount != beforeLimit {
			t.Fatalf("undo budget %q = %d, want exact previous limit %d", mine, b.Limit.Amount, beforeLimit)
		}
	}
}

// TestSaveSyncedDatasetAtThenKeepsConcurrentEditAndSkipsReload verifies #911: when a local edit
// commits while saveSyncedDatasetAtThen runs asynchronously, hydratedRecordCursor and
// hydratedRecordRevision stay at the pre-write values, the edit is recorded in unsent, reload
// keeps it, and done(localChanged) receives true so resolve-server does not reload over the edit.
func TestSaveSyncedDatasetAtThenKeepsConcurrentEditAndSkipsReload(t *testing.T) {
	a, commits, scope := unsentHousehold(t)
	drainCommits(t, commits)
	key := v2ScopeKey(v2UnsentKeyPrefix, scope)
	saveUnsent(t, a, commits)
	solp22Batch(t, map[string]string{key: ""}, nil)
	initUndo()

	all, err := localDatasetExport(a)
	if err != nil {
		t.Fatal(err)
	}
	appliedCursor, err := a.Store().ChangeCursor()
	if err != nil {
		t.Fatal(err)
	}
	appliedRev := a.Rev()

	// Simulate a local edit landing before saveSyncedDatasetAtThen finishes saving.
	mine, raisedLimit := raiseBudget(t, a)
	editCursor, err := a.Store().ChangeCursor()
	if err != nil {
		t.Fatal(err)
	}
	if editCursor <= appliedCursor {
		t.Fatalf("expected editCursor (%d) > appliedCursor (%d)", editCursor, appliedCursor)
	}

	syncApplyPaused = true
	done := make(chan bool, 1)
	saveSyncedDatasetAtThen(
		scope.WorkspaceID,
		all,
		syncMeta{Owner: scope.AccountID, Server: scope.ServerID},
		appliedCursor,
		appliedRev,
		true,
		func(localChanged bool) { done <- localChanged },
	)
	localChanged := <-done
	if !localChanged {
		t.Fatal("saveSyncedDatasetAtThen reported localChanged=false despite concurrent edit")
	}
	if hydratedRecordCursor != appliedCursor || hydratedRecordRevision != appliedRev {
		t.Fatalf("cursor/rev = (%d,%d), want (%d,%d)", hydratedRecordCursor, hydratedRecordRevision, appliedCursor, appliedRev)
	}

	foundUnsent := false
	for _, batch := range syncengine.ReadUnsent(browserstore.GetString(key)).Batches {
		if batch.Whole {
			foundUnsent = true
		}
		for _, ch := range batch.Changes {
			if ch.ID == mine {
				foundUnsent = true
			}
		}
	}
	if !foundUnsent {
		t.Fatalf("concurrent edit %q was not recorded in unsent book: %q", mine, browserstore.GetString(key))
	}

	// Next autosave saves it cleanly and reload preserves the raised limit.
	saveUnsent(t, a, commits)
	uistate.BumpDataRevision()
	snap, repair, err := recoverDatasetSnapshot(jrnlRead(t))
	if err != nil || repair {
		t.Fatalf("reload after saveSyncedDatasetAtThen needed repair: repair=%v err=%v", repair, err)
	}
	if got, ok := budgetAmountInSnapshot(t, snap, mine); !ok || got != raisedLimit {
		t.Fatalf("saved snapshot budget %q = (%d, %v), want (%d, true)", mine, got, ok, raisedLimit)
	}

	assertEditInOutbox(t, scope, mine, raisedLimit)
	stopV2Watch()

	// Undo must still be able to revert the concurrent edit exactly.
	if err := undoKeyWithCommits(t, commits, false); err != nil {
		t.Fatalf("undo concurrent edit after saveSyncedDatasetAtThen: %v", err)
	}
	for _, b := range a.Budgets() {
		if b.ID == mine && b.Limit.Amount != raisedLimit-500 {
			t.Fatalf("undo budget %q = %d, want exact previous limit %d", mine, b.Limit.Amount, raisedLimit-500)
		}
	}
}

// TestApplyRemoteChangesDetectsStaleBaseCursor verifies #911: SaveChangesOfOthersAt and
// ImportJSONWithBlobsAt reject a stale base cursor inside the same SQLite write transaction.
func TestApplyRemoteChangesDetectsStaleBaseCursor(t *testing.T) {
	a, commits, scope := unsentHousehold(t)
	drainCommits(t, commits)
	saveUnsent(t, a, commits)
	key := v2ScopeKey(v2UnsentKeyPrefix, scope)
	solp22Batch(t, map[string]string{key: ""}, nil)

	staleBase, err := a.Store().ChangeCursor()
	if err != nil {
		t.Fatal(err)
	}
	mine, _ := raiseBudget(t, a)
	if _, err := a.SaveChangesOfOthersAt([]store.RecordChange{{Table: "budgets", ID: mine}}, nil, staleBase); !errors.Is(err, store.ErrStaleCommit) {
		t.Fatalf("SaveChangesOfOthersAt with stale base = %v, want ErrStaleCommit", err)
	}
	all, err := localDatasetExport(a)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.ImportJSONWithBlobsAt(all, staleBase); !errors.Is(err, store.ErrStaleCommit) {
		t.Fatalf("ImportJSONWithBlobsAt with stale base = %v, want ErrStaleCommit", err)
	}
}

// TestKeepUnsentFailureRefusesCheckpointWrite verifies #911: when keepUnsent cannot record a
// concurrent local edit (kept == false), neither commitLiveAppliedCheckpointAt nor
// saveSyncedDatasetAtThen writes the household as complete or advances hydratedRecordCursor.
func TestKeepUnsentFailureRefusesCheckpointWrite(t *testing.T) {
	t.Run("commitLiveAppliedCheckpointAt", func(t *testing.T) {
		a, commits, scope := unsentHousehold(t)
		drainCommits(t, commits)
		saveUnsent(t, a, commits)
		genBefore := readDatasetGen()
		cursorBefore, err := a.Store().ChangeCursor()
		if err != nil {
			t.Fatal(err)
		}
		revBefore := a.Rev()
		raiseBudget(t, a)

		// An invalid scope (missing ServerID/AccountID) causes keepUnsent to return kept=false.
		badScope := conflictcheckpoint.Scope{WorkspaceID: scope.WorkspaceID}
		if err := commitLiveAppliedCheckpointAt(a, badScope, cursorBefore, revBefore); !errors.Is(err, syncengine.ErrLocalWaiting) {
			t.Fatalf("commitLiveAppliedCheckpointAt with kept=false = %v, want ErrLocalWaiting", err)
		}
		if got := readDatasetGen(); got != genBefore {
			t.Fatalf("dataset generation changed from %q to %q despite keepUnsent refusing", genBefore, got)
		}
		if hydratedRecordCursor != cursorBefore || hydratedRecordRevision != revBefore {
			t.Fatalf("cursor/rev = (%d,%d), want unchanged (%d,%d)", hydratedRecordCursor, hydratedRecordRevision, cursorBefore, revBefore)
		}
	})

	t.Run("saveSyncedDatasetAtThen", func(t *testing.T) {
		a, commits, scope := unsentHousehold(t)
		drainCommits(t, commits)
		saveUnsent(t, a, commits)
		all, err := localDatasetExport(a)
		if err != nil {
			t.Fatal(err)
		}
		uistate.SetSampleActive(true)
		t.Cleanup(func() { uistate.SetSampleActive(false) })
		genBefore := readDatasetGen()
		hydratedBefore, revBefore := hydratedRecordCursor, hydratedRecordRevision
		cursorBefore, err := a.Store().ChangeCursor()
		if err != nil {
			t.Fatal(err)
		}
		raiseBudget(t, a)

		syncApplyPaused = true
		doneCalled := make(chan bool, 1)
		saveSyncedDatasetAtThen(
			scope.WorkspaceID,
			all,
			syncMeta{},
			cursorBefore,
			revBefore,
			true,
			func(localChanged bool) { doneCalled <- localChanged },
		)
		fixpullWait(t, func() bool { return !syncApplyPaused })
		select {
		case v := <-doneCalled:
			t.Fatalf("saveSyncedDatasetAtThen called done(%v) despite keepUnsent returning kept=false", v)
		default:
		}
		if got := readDatasetGen(); got != genBefore {
			t.Fatalf("dataset generation changed from %q to %q despite keepUnsent refusing", genBefore, got)
		}
		if hydratedRecordCursor != hydratedBefore || hydratedRecordRevision != revBefore {
			t.Fatalf("cursor/rev = (%d,%d), want unchanged (%d,%d)", hydratedRecordCursor, hydratedRecordRevision, hydratedBefore, revBefore)
		}
		var st syncStatus
		if err := json.Unmarshal([]byte(lsGet(syncStatusKey)), &st); err != nil || st.State != "error" {
			t.Fatalf("saved sync status = %q (%+v, err=%v), want state=error", lsGet(syncStatusKey), st, err)
		}
	})
}

// TestResolveConflictBackupIncludesEditAndRejectsLaterEdit verifies #911: resolveConflictUseServer
// exports the live household (including local edits) into the conflict backup before importing,
// refuses any import once a later edit lands after export, and honors lockIncomingPaused (#838).
func TestResolveConflictBackupIncludesEditAndRejectsLaterEdit(t *testing.T) {
	a, commits, scope := unsentHousehold(t)
	drainCommits(t, commits)
	saveUnsent(t, a, commits)
	oldPaused := lockIncomingPaused
	t.Cleanup(func() { lockIncomingPaused = oldPaused })

	serverDataset, err := localDatasetExport(a)
	if err != nil {
		t.Fatal(err)
	}

	// First local edit must be present inside the kept conflict backup.
	mine, firstLimit := raiseBudget(t, a)
	baseCursor, err := preserveLiveCopyForResolve(a, scope.WorkspaceID, "Household", scope.AccountID)
	if err != nil {
		t.Fatalf("preserveLiveCopyForResolve: %v", err)
	}
	backup, ok := loadConflictBackup(scope.WorkspaceID)
	if !ok {
		t.Fatal("conflict backup was not saved")
	}
	if got, ok := budgetAmountInSnapshot(t, backup.Dataset, mine); !ok || got != firstLimit {
		t.Fatalf("conflict backup budget %q = (%d, %v), want (%d, true)", mine, got, ok, firstLimit)
	}

	// A second edit after backup export must cause importRemoteDatasetAt to return ErrStaleCommit.
	_, secondLimit := raiseBudget(t, a)
	if _, _, _, err := importRemoteDatasetAt(a, serverDataset, baseCursor); !errors.Is(err, store.ErrStaleCommit) {
		t.Fatalf("importRemoteDatasetAt after later edit = %v, want ErrStaleCommit", err)
	}
	for _, b := range a.Budgets() {
		if b.ID == mine && b.Limit.Amount != secondLimit {
			t.Fatalf("live budget %q = %d after rejected import, want %d", mine, b.Limit.Amount, secondLimit)
		}
	}
	if _, stillOK := loadConflictBackup(scope.WorkspaceID); !stillOK {
		t.Fatal("conflict backup was cleared despite rejected import")
	}

	// App Lock incoming pause (#838) must also refuse importRemoteDatasetAt cleanly.
	lockIncomingPaused = true
	curNow, err := a.Store().ChangeCursor()
	if err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := importRemoteDatasetAt(a, serverDataset, curNow); !errors.Is(err, syncengine.ErrLocalWaiting) {
		t.Fatalf("importRemoteDatasetAt under lockIncomingPaused = %v, want ErrLocalWaiting", err)
	}
}

// TestCloudCommitPreferencesRebaseRejectsConcurrentEdit verifies #911: when cloudCommitPreferences
// retries after a second window advances the journal and a local edit lands right before the
// rebased commit, ImportJSONWithBlobsAt rejects overwriting the local edit and leaves
// hydratedRecordCursor strictly below it.
func TestCloudCommitPreferencesRebaseRejectsConcurrentEdit(t *testing.T) {
	isolateDurableGlobals(t)
	fixture := solp22Journal(t)

	ws := recordWorkspace()
	secondWinTxn := fixture.row
	secondWinTxn.ID = "tx-911-second-window"
	secondWinTxn.Desc = "Added by second window"
	rawSecondTxn, err := json.Marshal(secondWinTxn)
	if err != nil {
		t.Fatal(err)
	}

	var (
		mine       string
		localLimit int64
		attempts   int
	)
	cursorBefore := hydratedRecordCursor
	oldHook := cloudCommitBeforeBatch
	t.Cleanup(func() { cloudCommitBeforeBatch = oldHook })
	cloudCommitBeforeBatch = func(attempt int) {
		attempts++
		if attempt == 0 {
			curGen := readDatasetGen()
			curHeadRaw := browserstore.GetString(datasetHeadKey)
			curCkpt := browserstore.GetString(datasetStoreKey)
			var prevHead datasetRecordHead
			if err := json.Unmarshal([]byte(curHeadRaw), &prevHead); err != nil {
				t.Errorf("unmarshal head: %v", err)
				return
			}
			win2Gen := id.New()
			prefix := recordWorkspacePrefix(ws) + win2Gen + ":"
			recKey := prefix + "0"
			batchKey := prefix + "batch"
			change := store.RecordChange{Table: "transactions", ID: secondWinTxn.ID, After: rawSecondTxn}
			recBytes, _ := json.Marshal(change)
			node := datasetRecordNode{
				Parent:           prevHead.Tail,
				Keys:             []string{recKey},
				Generation:       win2Gen,
				ParentGeneration: curGen,
				BaseHash:         checkpointHash(curCkpt),
				Workspace:        ws,
				From:             prevHead.Cursor,
				Through:          prevHead.Cursor + 1,
			}
			nodeBytes, _ := json.Marshal(node)
			nextHead := datasetRecordHead{
				Version:    1,
				Workspace:  ws,
				BaseHash:   checkpointHash(curCkpt),
				Generation: win2Gen,
				Tail:       batchKey,
				Cursor:     node.Through,
			}
			nextHeadBytes, _ := json.Marshal(nextHead)
			if err := enc31Wait(t, func(done func(error)) {
				browserstore.SetSecureBatch(
					map[string]string{
						recKey:         string(recBytes),
						batchKey:       string(nodeBytes),
						datasetHeadKey: string(nextHeadBytes),
						datasetGenKey:  win2Gen,
					},
					map[string]string{
						datasetGenKey:  curGen,
						datasetHeadKey: curHeadRaw,
					},
					done,
				)
			}); err != nil {
				t.Errorf("simulate second window commit: %v", err)
			}
			return
		}
		if attempt == 1 {
			mine, localLimit = raiseBudget(t, fixture.app)
		}
	}

	next := prefs.Default()
	next.WeekStart = prefs.WeekMonday
	done := make(chan error, 1)
	cloudCommitPreferences(fixture.atom, next, func(err error) { done <- err })
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("cloudCommitPreferences succeeded despite concurrent local edit during rebase")
		}
		if !errors.Is(err, store.ErrStaleCommit) {
			t.Fatalf("cloudCommitPreferences error = %v, want ErrStaleCommit", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("cloudCommitPreferences timed out")
	}
	if attempts < 2 {
		t.Fatalf("expected rebase retry (attempts >= 2), got %d", attempts)
	}
	for _, b := range fixture.app.Budgets() {
		if b.ID == mine && b.Limit.Amount != localLimit {
			t.Fatalf("local budget %q = %d after rejected rebase, want %d", mine, b.Limit.Amount, localLimit)
		}
	}
	if hydratedRecordCursor != cursorBefore {
		t.Fatalf("hydratedRecordCursor = %d, want unchanged %d", hydratedRecordCursor, cursorBefore)
	}
}
