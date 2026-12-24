// SPDX-License-Identifier: MIT

//go:build js && wasm

package app

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/browserstore"
	"github.com/monstercameron/CashFlux/internal/conflictcheckpoint"
	"github.com/monstercameron/CashFlux/internal/prefs"
	"github.com/monstercameron/CashFlux/internal/rpcprotocol"
	"github.com/monstercameron/CashFlux/internal/rpcworker"
	"github.com/monstercameron/CashFlux/internal/store"
	"github.com/monstercameron/CashFlux/internal/syncengine"
	"github.com/monstercameron/CashFlux/internal/uistate"
)

// unsentHousehold is a household that belongs to an account whose sign-in is confirmed or not. Its
// server cannot be reached, so that what is queued stays queued.
func unsentHousehold(t *testing.T) (*appstate.App, chan solp2Commit, conflictcheckpoint.Scope) {
	t.Helper()
	fixpullFixture(t)
	const url = "https://fixpull.test"
	endpoint := normalizedDatasetServerURL(url)
	datasetServerIDCache.Lock()
	oldID := datasetServerIDCache.ids[endpoint]
	datasetServerIDCache.ids[endpoint] = "fixpull-server"
	datasetServerIDCache.Unlock()
	oldOpen, oldApplied := openWatchStream, appliedRecords
	openWatchStream = func(context.Context, string, string, string, any) (*rpcworker.Stream, error) {
		return nil, &rpcprotocol.Error{Code: "Unavailable", Message: "no server"}
	}
	scope := conflictcheckpoint.Scope{ServerID: "fixpull-server", AccountID: "fixpull-account", WorkspaceID: "fixpull-workspace"}
	wipe := func() {
		solp22Batch(t, map[string]string{
			v2OutboxStoreKey: "", v2ScopeKey(v2UnsentKeyPrefix, scope): "",
			v2ScopeKey(v2CursorKeyPrefix, scope): "", v2ScopeKey(v2ConflictKeyPrefix, scope): "",
		}, nil)
		v2SyncCoord.mu.Lock()
		v2SyncCoord.engine = nil
		v2SyncCoord.mu.Unlock()
	}
	wipe()
	t.Cleanup(func() {
		stopV2Watch()
		cancelV2Retry()
		browserstore.Barrier()
		wipe()
		openWatchStream, appliedRecords = oldOpen, oldApplied
		datasetServerIDCache.Lock()
		datasetServerIDCache.ids[endpoint] = oldID
		datasetServerIDCache.Unlock()
	})
	solp22Batch(t, map[string]string{datasetOwnerKey: `{"serverId":"fixpull-server","userId":"fixpull-account"}`}, nil)
	if owner := datasetOwner(); owner.ServerID != scope.ServerID || owner.UserID != scope.AccountID {
		t.Fatalf("the household belongs to %+v", owner)
	}
	a, commits := bv6dJournal(t, false)
	pr := prefs.Default()
	pr.ServerURL, pr.ServerToken, pr.BackendDisabled = url, "fixpull-token", false
	uistate.PersistPrefs(pr)
	confirmSignIn(true)
	if got, ok := currentV2Scope(); !ok || !got.Same(scope) {
		t.Fatalf("the scope is %+v, %v", got, ok)
	}
	confirmSignIn(false)
	return a, commits, scope
}

// confirmSignIn is what the start of the page does when the server answered, or could not be reached.
func confirmSignIn(yes bool) {
	pageRefreshState.Lock()
	pageRefreshState.scope, pageRefreshState.ready, pageRefreshState.blocked = nil, yes, !yes
	pageRefreshState.Unlock()
}

func saveUnsent(t *testing.T, a *appstate.App, commits chan solp2Commit) solp2Commit {
	t.Helper()
	done := make(chan appstate.DurableResult, 1)
	a.RequestDurable(func(r appstate.DurableResult) { done <- r })
	c := waitSOLP2Commit(t, commits)
	bv6dFinish(t, c)
	if r := <-done; r.Err != nil {
		t.Fatal(r.Err)
	}
	return c
}

func outboxNow(t *testing.T) []syncengine.OutboxEntry {
	t.Helper()
	entries, err := v2BrowserStateStore{}.LoadOutbox()
	if err != nil {
		t.Fatal(err)
	}
	return entries
}

func raiseBudget(t *testing.T, a *appstate.App) (id string, limit int64) {
	t.Helper()
	budget := a.Budgets()[0]
	budget.Limit.Amount += 500
	if err := a.PutBudget(budget); err != nil {
		t.Fatal(err)
	}
	return budget.ID, budget.Limit.Amount
}

func queued(entries []syncengine.OutboxEntry, id string) (json.RawMessage, bool) {
	for _, e := range entries {
		for _, c := range e.Changes {
			if c.Table == "budgets" && c.ID == id {
				return c.After, true
			}
		}
	}
	return nil, false
}

// A device that started without a network saves changes while nobody has confirmed its sign-in. They
// are sent when it is confirmed, also when the app was closed in between (#763).
func TestAChangeSavedBeforeTheSignInIsConfirmedIsSent(t *testing.T) {
	a, commits, scope := unsentHousehold(t)
	id, limit := raiseBudget(t, a)
	saveUnsent(t, a, commits)
	if n := len(outboxNow(t)); n != 0 {
		t.Fatalf("%d changes are queued without a confirmed sign-in", n)
	}

	// Only what is on the disk counts now, as after a new start.
	browserstore.Barrier()
	browserstore.Reload(v2OutboxStoreKey, v2ScopeKey(v2UnsentKeyPrefix, scope))
	confirmSignIn(true)
	startV2Watch()
	fixpullWait(t, func() bool { _, ok := queued(outboxNow(t), id); return ok })
	after, _ := queued(outboxNow(t), id)
	var budget struct {
		Limit struct{ Amount int64 }
	}
	if err := json.Unmarshal(after, &budget); err != nil || budget.Limit.Amount != limit {
		t.Errorf("queued is %s, want a limit of %d (%v)", after, limit, err)
	}
	fixpullWait(t, func() bool { return browserstore.GetString(v2ScopeKey(v2UnsentKeyPrefix, scope)) == "" })
	n := len(outboxNow(t))
	requestV2Sync()
	time.Sleep(100 * time.Millisecond)
	if got := len(outboxNow(t)); got != n {
		t.Errorf("%d changes are queued after another try, want %d", got, n)
	}
}

// When the household cannot be saved, neither can its changes, and the other way round.
func TestUnsentChangesAreSavedInOneStepWithTheHousehold(t *testing.T) {
	a, commits, scope := unsentHousehold(t)
	id, _ := raiseBudget(t, a)
	key := v2ScopeKey(v2UnsentKeyPrefix, scope)
	done := make(chan appstate.DurableResult, 2)
	a.RequestDurable(func(r appstate.DurableResult) { done <- r })
	c := waitSOLP2Commit(t, commits)
	unsent := syncengine.ReadUnsent(c.values[key])
	if len(unsent.Batches) != 1 || unsent.Batches[0].Whole || c.values[datasetGenKey] == "" {
		t.Fatalf("the save has the unsent changes %+v", unsent)
	}
	c.done(errors.New("the disk is full"))
	if r := <-done; r.Err == nil {
		t.Fatal("a save that failed was called done")
	}
	if raw := browserstore.GetString(key); raw != "" {
		t.Errorf("a save that failed left %s", raw)
	}
	saveUnsent(t, a, commits)
	found := false
	for _, b := range syncengine.ReadUnsent(browserstore.GetString(key)).Batches {
		for _, change := range b.Changes {
			found = found || change.ID == id
		}
	}
	if !found {
		t.Error("the change is not among the unsent ones after the save that worked")
	}
}

// After changes of others, or after loading the household of the account, it is saved whole. The changes
// saved one by one before are part of it. Left behind, they made the next start say that saved data could
// not be read.
func TestAStartAfterChangesOfOthersFindsNothingUnreadable(t *testing.T) {
	for name, replace := range map[string]func(*testing.T, *appstate.App, conflictcheckpoint.Scope, []byte){
		"changes of others": func(t *testing.T, a *appstate.App, scope conflictcheckpoint.Scope, _ []byte) {
			if err := commitLiveAppliedCheckpoint(a, scope); err != nil {
				t.Fatal(err)
			}
		},
		"the household of the account": func(t *testing.T, _ *appstate.App, scope conflictcheckpoint.Scope, all []byte) {
			done := make(chan struct{})
			syncApplyPaused = true
			saveSyncedDatasetThen(scope.WorkspaceID, all, syncMeta{Owner: scope.AccountID, Server: scope.ServerID}, func() { close(done) })
			<-done
		},
	} {
		t.Run(name, func(t *testing.T) {
			a, commits, scope := unsentHousehold(t)
			saveUnsent(t, a, commits)
			raiseBudget(t, a)
			if c := saveUnsent(t, a, commits); c.values[datasetStoreKey] != "" || len(changeRecords(scope.WorkspaceID)) == 0 {
				t.Fatal("the change was not saved by itself, so this test shows nothing")
			}
			all, err := localDatasetExport(a)
			if err != nil {
				t.Fatal(err)
			}
			replace(t, a, scope, all)
			if _, repair, err := recoverDatasetSnapshot(jrnlRead(t)); err != nil || repair {
				t.Errorf("the next start repairs something: %v (%v)", repair, err)
			}
		})
	}
}

// Changes of others are saved with the whole household. It is not sent back to them: only what was
// changed here is new. They wait as long as this device has changes the sync does not know of.
func TestChangesOfOthersAreNotSentBack(t *testing.T) {
	a, commits, scope := unsentHousehold(t)
	key := v2ScopeKey(v2UnsentKeyPrefix, scope)
	saveUnsent(t, a, commits)
	solp22Batch(t, map[string]string{key: ""}, nil) // sent

	theirs := a.Budgets()[1]
	theirs.Name = "Changed on another device"
	raw, err := json.Marshal(theirs)
	if err != nil {
		t.Fatal(err)
	}
	change := []store.RecordChange{{Table: "budgets", ID: theirs.ID, After: raw}}
	adapter := v2LocalDatasetAdapter{scope: scope}
	mine, _ := raiseBudget(t, a)
	if err := adapter.ApplyRemoteChanges(change, nil); !errors.Is(err, syncengine.ErrLocalWaiting) {
		t.Fatalf("applied over an edit that is not saved: %v", err)
	}
	saveUnsent(t, a, commits)
	if err := adapter.ApplyRemoteChanges(change, nil); !errors.Is(err, syncengine.ErrLocalWaiting) {
		t.Fatalf("applied over a change that is not queued: %v", err)
	}
	solp22Batch(t, map[string]string{key: ""}, nil)
	if err := adapter.ApplyRemoteChanges(change, nil); err != nil {
		t.Fatal(err)
	}

	c := saveUnsent(t, a, commits)
	if c.values[datasetStoreKey] == "" {
		t.Fatal("the household was not saved whole, so this test shows nothing")
	}
	if raw := browserstore.GetString(key); raw != "" {
		t.Errorf("sent back to the others: %.300s", raw)
	}
	raiseBudget(t, a)
	saveUnsent(t, a, commits)
	own, whole, back := false, false, false
	for _, batch := range syncengine.ReadUnsent(browserstore.GetString(key)).Batches {
		whole = whole || batch.Whole
		for _, change := range batch.Changes {
			own, back = own || change.ID == mine, back || change.ID == theirs.ID
		}
	}
	if !own || whole || back {
		t.Errorf("after a change of this device: it is sent %v, the whole household %v, theirs %v", own, whole, back)
	}
}
