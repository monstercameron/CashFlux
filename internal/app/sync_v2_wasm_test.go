// SPDX-License-Identifier: MIT

//go:build js && wasm

package app

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/backendrpc"
	"github.com/monstercameron/CashFlux/internal/browserstore"
	"github.com/monstercameron/CashFlux/internal/conflictcheckpoint"
	"github.com/monstercameron/CashFlux/internal/prefs"
	"github.com/monstercameron/CashFlux/internal/store"
	"github.com/monstercameron/CashFlux/internal/syncengine"
	"github.com/monstercameron/CashFlux/internal/syncstate"
	"github.com/monstercameron/CashFlux/internal/uistate"
	uic "github.com/monstercameron/GoWebComponents/v8/ui"
)

func TestSyncV2StatusLabelsAndFacesHandleLockedAndProtection(t *testing.T) {
	for _, state := range []string{"locked", "needs-data-protection"} {
		key, cls, ok := syncChipFace(state)
		if !ok || key == "" || cls != "sync-chip sync-warn" {
			t.Fatalf("syncChipFace(%q) = (%q, %q, %v), want warn chip", state, key, cls, ok)
		}
		title, hint := cloudFace(cloudFacts{SignedIn: true, Protected: true, State: state}, cloudDone)
		if title != "cloud1.attention" || hint != "cloud1.protectHint" {
			t.Fatalf("cloudFace(%q) = (%q, %q), want attention/protectHint", state, title, hint)
		}
	}
}

func TestCloudConflictReviewRendersV2DiffAndMergeAction(t *testing.T) {
	merged := 0
	cmp, err := conflictcheckpoint.Compare(
		conflictcheckpoint.Snapshot{Available: true, Records: []conflictcheckpoint.Record{
			{Entity: "transaction", ID: "tx-1", Label: "Coffee", Values: map[string]string{"payee": "Coffee"}},
			{Entity: "transaction", ID: "tx-2", Label: "Lunch"},
		}},
		conflictcheckpoint.Snapshot{Available: true, Records: []conflictcheckpoint.Record{
			{Entity: "transaction", ID: "tx-1", Label: "Cafe", Values: map[string]string{"payee": "Cafe"}},
		}},
	)
	if err != nil {
		t.Fatal(err)
	}
	f := cloudTestFixture(t, uic.CreateElement(cloudConflictReview, cloudConflictReviewProps{
		Open:        true,
		HasDiff:     true,
		Comparison:  cmp,
		OnClose:     func() {},
		OnMerge:     func() { merged++ },
		OnKeepLocal: func() {},
		OnUseServer: func() {},
	}))
	diff := cloudTestID(f, "div", "sync-conflict-diff")
	if diff == nil {
		t.Fatal("expected sync-conflict-diff summary card")
	}
	if want := uistate.T("cloud1.diffSummary", 2, 1, len(cmp.Changes)); !strings.Contains(diff.Text(), want) {
		t.Fatalf("conflict summary = %q, want %q", diff.Text(), want)
	}
	btn := cloudTestID(f, "button", "sync-conflict-merge")
	if btn == nil {
		t.Fatal("expected sync-conflict-merge button")
	}
	btn.Click()
	f.Stabilize()
	if merged != 1 {
		t.Fatalf("OnMerge calls = %d, want 1", merged)
	}
}

func TestHostedHydrationWakeSyncAndManualSyncDoNotDeadlockOnPushBlocked(t *testing.T) {
	fixpullFixture(t)
	oldPull, oldWake := hostedPullWorkspaceRPC, lastWakeAt
	t.Cleanup(func() {
		hostedPullWorkspaceRPC = oldPull
		wakeMu.Lock()
		lastWakeAt = oldWake
		wakeMu.Unlock()
	})
	calls := 0
	hostedPullWorkspaceRPC = func(_ context.Context, _ prefs.Prefs, req backendrpc.GetWorkspaceRequest, out *backendrpc.GetWorkspaceResponse) error {
		calls++
		out.Found, out.Workspace.ID, out.Dataset = true, req.ID, hostgateEnvelope()
		return nil
	}
	mergedRemoteWorkspaces = true
	wakeMu.Lock()
	lastWakeAt = time.Time{}
	wakeMu.Unlock()

	wakeSync()
	hostgateWaitPull(t)
	if calls != 1 || currentHostedHydration().Phase != hostedHydrationLocked {
		t.Fatalf("wakeSync during hosted hydration: calls=%d phase=%s, want 1 / %s", calls, currentHostedHydration().Phase, hostedHydrationLocked)
	}

	// Reset back to waiting and verify requestBackendSyncNow also drives hosted hydration.
	setHostedHydration(hostedHydrationStatus{Required: true, Phase: hostedHydrationWaiting})
	requestBackendSyncNow()
	hostgateWaitPull(t)
	if calls != 2 || currentHostedHydration().Phase != hostedHydrationLocked {
		t.Fatalf("requestBackendSyncNow during hosted hydration: calls=%d phase=%s, want 2 / %s", calls, currentHostedHydration().Phase, hostedHydrationLocked)
	}
}

func TestIdleAutosaveDuringHostedHydrationDoesNotRaiseUnsavedBanner(t *testing.T) {
	oldHosted := currentHostedHydration()
	oldApp := appstate.Default
	t.Cleanup(func() {
		setHostedHydration(oldHosted)
		appstate.Default = oldApp
		uistate.ClearPersistFailure("dataset")
	})

	if err := appstate.Init(nil, false); err != nil {
		t.Fatalf("appstate.Init: %v", err)
	}
	app := appstate.Default
	t.Cleanup(func() { _ = app.Store().Close() })

	uistate.ClearPersistFailure("dataset")
	initializeHostedHydration(true)

	save, _ := newRecordAutosave(app, func(_ map[string]string, _ map[string]string, cb func(error)) {
		cb(nil)
	}, nil)

	f := cloudTestFixture(t, uic.CreateElement(SaveFailureBanner))
	// Idle boot/ticker save while hosted hydration is still checking the server
	// must stay silent and not flash "Changes aren't saved yet".
	save()
	runNotifyCatchUp()
	time.Sleep(notifySettle + 50*time.Millisecond)
	f.Stabilize()
	if cloudTestID(f, "div", "unsaved-changes") != nil {
		t.Fatal("idle autosave or notify catch-up during hosted hydration raised persist failure banner")
	}

	// An explicit durable writer request must still fail loudly while paused.
	done := make(chan appstate.DurableResult, 1)
	app.RequestDurable(func(res appstate.DurableResult) { done <- res })
	select {
	case res := <-done:
		if res.Err == nil {
			t.Fatal("explicit durable request succeeded while hosted hydration was required")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("explicit durable request timed out")
	}
}

// The seeded sample is never uploaded. A refused sync must settle on that
// explanation: it used to leave "syncing" on screen forever after the first-sync
// button, because neither engine ran to replace it.
func TestSampleDatasetRefusedSyncSettlesInsteadOfSpinning(t *testing.T) {
	fixpullFixture(t)
	if err := appstate.Init(nil, false); err != nil {
		t.Fatalf("appstate.Init: %v", err)
	}
	app := appstate.Default
	t.Cleanup(func() { _ = app.Store().Close() })
	setHostedHydration(hostedHydrationStatus{})
	uistate.SetSampleActive(true)
	t.Cleanup(func() { uistate.SetSampleActive(false) })

	setSyncStatus(syncStatus{State: "syncing"})
	pushActiveWorkspaceToBackend([]byte(`{"schemaVersion":1}`), time.Now())
	state := loadSyncStatus().State
	if state != "sample-data" {
		t.Fatalf("status after a refused sample push = %q, want sample-data", state)
	}
	if key, cls, ok := syncChipFace(state); !ok || key != "sync.sampleData" || cls != "sync-chip sync-warn" {
		t.Fatalf("syncChipFace(%q) = (%q, %q, %v), want sample warn chip", state, key, cls, ok)
	}
	if tone, ok := syncPulseTone(state); !ok || tone != "sync-warn" {
		t.Fatalf("syncPulseTone(%q) = (%q, %v), want sync-warn", state, tone, ok)
	}
	if pendingSyncCount() != 0 {
		t.Fatalf("sample data was queued for upload: %d", pendingSyncCount())
	}

	// A more specific problem stays on screen.
	setSyncStatus(syncStatus{State: "needs-data-protection"})
	pushActiveWorkspaceToBackend([]byte(`{"schemaVersion":1}`), time.Now())
	if got := loadSyncStatus().State; got != "needs-data-protection" {
		t.Fatalf("refused sample push replaced needs-data-protection with %q", got)
	}
}

// A tab left behind by another tab's save holds an outdated dataset. It must
// neither upload that copy nor apply server changes onto it.
func TestSupersededTabRefusesV2Sync(t *testing.T) {
	fixpullFixture(t)
	if err := appstate.Init(nil, false); err != nil {
		t.Fatalf("appstate.Init: %v", err)
	}
	app := appstate.Default
	t.Cleanup(func() { _ = app.Store().Close() })
	adapter := v2LocalDatasetAdapter{}

	datasetMyGen = readDatasetGen()
	if tabSuperseded() {
		t.Fatal("the tab that owns the saved generation reads as superseded")
	}
	if err := app.SetSettingKV(prefsKey, `{"serverToken":"made-up","weekStart":"monday"}`); err != nil {
		t.Fatal(err)
	}
	if sent, err := adapter.ExportRedactedJSON(); err != nil {
		t.Fatalf("current tab export: %v", err)
	} else if bytes.Contains(sent, []byte("made-up")) || !bytes.Contains(sent, []byte("monday")) {
		t.Errorf("the copy for the server has the connection of the device, or no preferences: %s", sent)
	}

	bumpDatasetGen() // another tab saved
	t.Cleanup(func() { browserstore.Set(datasetGenKey, "") })
	if !tabSuperseded() {
		t.Fatal("a newer saved generation did not supersede this tab")
	}
	if _, err := adapter.ExportRedactedJSON(); !errors.Is(err, errTabSuperseded) {
		t.Fatalf("superseded export error = %v", err)
	}
	if err := adapter.ApplyRemoteChanges([]store.RecordChange{{}}, nil); !errors.Is(err, errTabSuperseded) {
		t.Fatalf("superseded apply changes error = %v", err)
	}
	if err := adapter.ApplyRemoteSnapshot([]byte(`{"schemaVersion":1}`)); !errors.Is(err, errTabSuperseded) {
		t.Fatalf("superseded apply snapshot error = %v", err)
	}
}

// An upload queued under another account is only ever resolved by the user. A
// finished v2 cycle must not report "synced" over it: that hid the card which
// is the one way to place the stranded work.
func TestFinishedV2CycleKeepsTheRebindDecisionVisible(t *testing.T) {
	fixpullFixture(t)
	if err := appstate.Init(nil, false); err != nil {
		t.Fatalf("appstate.Init: %v", err)
	}
	app := appstate.Default
	t.Cleanup(func() { _ = app.Store().Close() })
	setHostedHydration(hostedHydrationStatus{})
	uistate.PersistPrefs(func() prefs.Prefs {
		pr := prefs.Default()
		pr.ServerURL, pr.ServerToken, pr.BackendDisabled = "https://fixpull.test", "fixpull-token", false
		return pr
	}())
	saveSyncQueue(nil)
	t.Cleanup(func() { saveSyncQueue(nil) })
	synced := syncengine.StatusSnapshot{Phase: syncstate.PhaseSynced, LastSyncedAt: time.Now()}

	publishV2SyncStatus(synced)
	if got := loadSyncStatus().State; got != string(syncstate.PhaseSynced) {
		t.Fatalf("status with an empty queue = %q, want synced", got)
	}

	saveSyncQueue([]queuedSyncMutation{{UserID: "older-account", WorkspaceID: "fixpull-workspace", Dataset: `{}`}})
	publishV2SyncStatus(synced)
	if got := loadSyncStatus(); got.State != syncStateRebind || got.Pending != 1 {
		t.Fatalf("status with stranded work = %q (%d pending), want rebind with 1", got.State, got.Pending)
	}

	// This account's queued work is still pending even after v2 finishes.
	saveSyncQueue([]queuedSyncMutation{{UserID: "fixpull-account", WorkspaceID: "fixpull-workspace", Dataset: `{}`}})
	publishV2SyncStatus(synced)
	if got := loadSyncStatus(); got.State != "syncing" || got.Pending != 1 {
		t.Fatalf("status with this account's queued work = %+v, want syncing with one pending", got)
	}
	// Another device has a newer version: nothing is synced, and every screen has to say so.
	saveSyncQueue(nil)
	publishV2SyncStatus(syncengine.StatusSnapshot{Phase: syncstate.PhaseNewerApp, Message: syncengine.ErrNewerApp.Error()})
	if got := loadSyncStatus(); got.State != string(syncstate.PhaseError) || got.Message != syncengine.ErrNewerApp.Error() {
		t.Fatalf("status with a newer app elsewhere = %+v, want an error that says so", got)
	}
	if got := syncStatusLabel(); got == "Synced" {
		t.Fatalf("the label with a newer app elsewhere is %q", got)
	}
	if _, _, ok := syncChipFace(loadSyncStatus().State); !ok {
		t.Fatal("the sync chip is hidden while a newer app elsewhere stops sync")
	}
	saveSyncQueue([]queuedSyncMutation{{UserID: "fixpull-account", WorkspaceID: "fixpull-workspace", Dataset: `{}`}})
	setSyncStatus(syncStatus{State: "conflict", LegacyConflict: true, Pending: 1, Message: "client copy retained"})
	publishV2SyncStatus(synced)
	if got := loadSyncStatus(); got.State != "conflict" || !got.LegacyConflict || got.Pending != 1 {
		t.Fatalf("v2 success hid the legacy conflict: %+v", got)
	}
}
