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

	"github.com/monstercameron/CashFlux/internal/browserstore"
	"github.com/monstercameron/CashFlux/internal/checkpoint"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/store"
	"github.com/monstercameron/CashFlux/internal/syncengine"
	"github.com/monstercameron/CashFlux/internal/syncstate"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/GoWebComponents/v8/testkit/render"
	uic "github.com/monstercameron/GoWebComponents/v8/ui"
)

func TestV2ArrivedStatusLineAndActivityLink(t *testing.T) {
	oldStatus := lsGet(syncStatusKey)
	t.Cleanup(func() {
		if oldStatus == "" {
			lsRemove(syncStatusKey)
		} else {
			lsSet(syncStatusKey, oldStatus)
		}
	})
	lsRemove(syncStatusKey)

	now := time.Date(2026, 12, 24, 15, 0, 0, 0, time.UTC)
	publishV2SyncStatus(syncengine.StatusSnapshot{Phase: syncstate.PhaseSynced, Arrived: 1, LastSyncedAt: now})
	if got := loadSyncStatus().Arrived; got != 1 {
		t.Fatalf("Arrived after 1-change sync = %d, want 1", got)
	}
	// A subsequent no-op sync keeps the last arrived count until the scope resets.
	publishV2SyncStatus(syncengine.StatusSnapshot{Phase: syncstate.PhaseSynced, Arrived: 0, LastSyncedAt: now})
	if got := loadSyncStatus().Arrived; got != 1 {
		t.Fatalf("Arrived after 0-change sync = %d, want 1", got)
	}
	publishV2SyncStatus(syncengine.StatusSnapshot{Phase: syncstate.PhaseSynced, Arrived: 3, LastSyncedAt: now})
	if got := loadSyncStatus().Arrived; got != 3 {
		t.Fatalf("Arrived after 3-change sync = %d, want 3", got)
	}

	f := render.New(t)
	defer f.Cleanup()

	clicked := 0
	renderStatus := func(arrived int) {
		f.Render(uic.CreateElement(cloudStatusView, cloudStatusProps{
			Facts:      cloudFacts{SignedIn: true, Protected: true, State: string(syncstate.PhaseSynced)},
			Step:       cloudDone,
			Arrived:    arrived,
			LastSync:   "just now",
			Device:     "This browser",
			Server:     "sync.example",
			OnActivity: func() { clicked++ },
		}))
		f.Stabilize()
	}

	renderStatus(0)
	if node := cloudTestID(f, "div", "sync-arrived-status"); node != nil {
		t.Fatal("arrived status line rendered when Arrived is 0")
	}

	renderStatus(1)
	if text := f.Text(); !strings.Contains(text, uistate.T("cloud1.arrivedOne")) || !strings.Contains(text, uistate.T("cloud1.viewActivity")) {
		t.Fatalf("1-change arrived status text = %q", text)
	}
	btn := cloudTestID(f, "button", "sync-arrived-activity")
	if btn == nil {
		t.Fatal("missing sync-arrived-activity button")
	}
	btn.Click()
	f.Stabilize()
	if clicked != 1 {
		t.Fatalf("activity click count = %d, want 1", clicked)
	}

	renderStatus(3)
	if text := f.Text(); !strings.Contains(text, uistate.T("cloud1.arrivedMany", 3)) || !strings.Contains(text, uistate.T("cloud1.viewActivity")) {
		t.Fatalf("3-change arrived status text = %q", text)
	}
}

func TestV2DailySyncCopyAtomicityEvictionAndFailure(t *testing.T) {
	a, commits, scope := unsentHousehold(t)
	drainCommits(t, commits)
	saveUnsent(t, a, commits)

	day := time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC)
	a.SetClock(func() time.Time { return day })

	oldHad := hadLocalDataset
	oldSample := uistate.SampleActive()
	oldStaleNotice, oldStaleLive := staleDatasetNotice, staleDatasetNoticeLive
	oldHostedRev, oldHostedRevLive := capturedHostedHydrationRev, hostedHydrationRevCaptured
	oldSyncAct, oldSyncActLive := capturedSyncActivity, syncActivityCaptured
	oldPre := browserstore.GetString(v2ScopeKey(v2PreCombineKeyPrefix, scope))
	oldCkptKeys := map[string]string{}
	for _, key := range browserstore.Keys() {
		if uistate.IsCheckpointKey(key) {
			oldCkptKeys[key] = browserstore.GetString(key)
		}
	}
	oldCkptIndex := browserstore.GetString("cashflux:checkpoints")
	hadLocalDataset = true
	uistate.SetSampleActive(false)
	staleDatasetNoticeLive, hostedHydrationRevCaptured, syncActivityCaptured = false, false, false

	f := render.New(t)
	var notice = uistate.UseNotice
	var noticeAtom interface{ Get() uistate.Notice }
	f.Render(uic.CreateElement(func() uic.Node {
		noticeAtom = notice()
		return nil
	}))
	f.Stabilize()

	clearCkpts := func() {
		batch := map[string]string{}
		for _, key := range browserstore.Keys() {
			if uistate.IsCheckpointKey(key) {
				batch[key] = ""
			}
		}
		if len(batch) > 0 {
			solp22Batch(t, batch, nil)
		}
	}
	clearCkpts()
	solp22Batch(t, map[string]string{v2ScopeKey(v2PreCombineKeyPrefix, scope): ""}, nil)

	t.Cleanup(func() {
		clearCkpts()
		restore := map[string]string{}
		for k, v := range oldCkptKeys {
			restore[k] = v
		}
		if _, ok := restore["cashflux:checkpoints"]; !ok {
			restore["cashflux:checkpoints"] = oldCkptIndex
		}
		restore[v2ScopeKey(v2PreCombineKeyPrefix, scope)] = oldPre
		solp22Batch(t, restore, nil)
		hadLocalDataset = oldHad
		uistate.SetSampleActive(oldSample)
		staleDatasetNotice, staleDatasetNoticeLive = oldStaleNotice, oldStaleLive
		capturedHostedHydrationRev, hostedHydrationRevCaptured = oldHostedRev, oldHostedRevLive
		capturedSyncActivity, syncActivityCaptured = oldSyncAct, oldSyncActLive
		f.Cleanup()
	})

	if err := a.PutAccount(domain.Account{
		ID: "acc-local-851", Name: "Local Before Sync", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
		Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OpeningBalance: money.New(10000, "USD"),
	}); err != nil {
		t.Fatal(err)
	}
	saveUnsent(t, a, commits)
	solp22Batch(t, map[string]string{v2ScopeKey(v2UnsentKeyPrefix, scope): ""}, nil)

	adapter := v2LocalDatasetAdapter{scope: scope}
	makeRemoteAcc := func(id, name string) []store.RecordChange {
		db, err := store.NewMemory()
		if err != nil {
			t.Fatal(err)
		}
		defer db.Close()
		return wasmDelta(t, db, func() {
			if err := db.PutAccount(domain.Account{
				ID: id, Name: name, OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
				Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OpeningBalance: money.New(500, "USD"),
			}); err != nil {
				t.Fatal(err)
			}
		})
	}

	// 1. First combine of the day keeps one daily safety copy without the remote account.
	if err := adapter.ApplyRemoteChanges(makeRemoteAcc("acc-rem-1", "Remote 1"), currency.Units{}); err != nil {
		t.Fatalf("first ApplyRemoteChanges: %v", err)
	}
	cps := uistate.Checkpoints()
	if len(cps) != 1 {
		t.Fatalf("checkpoints after day 1 first combine = %d, want 1", len(cps))
	}
	if got := uistate.CheckpointLabel(cps[0]); got != uistate.T("ckpt.beforeSync") {
		t.Fatalf("daily sync copy label = %q, want %q", got, uistate.T("ckpt.beforeSync"))
	}
	savedCopy := browserstore.GetString("cashflux:checkpoint-data:" + cps[0].ID)
	if !strings.Contains(savedCopy, "acc-local-851") || strings.Contains(savedCopy, "acc-rem-1") {
		t.Fatalf("daily sync copy content mismatch")
	}

	// 2. Second combine on the same day keeps no extra daily copy.
	if err := adapter.ApplyRemoteChanges(makeRemoteAcc("acc-rem-2", "Remote 2"), currency.Units{}); err != nil {
		t.Fatalf("second ApplyRemoteChanges: %v", err)
	}
	if got := len(uistate.Checkpoints()); got != 1 {
		t.Fatalf("checkpoints after day 1 second combine = %d, want 1", got)
	}

	// 3. Atomic failure on v2CheckpointBatch writes neither the daily copy nor the combined household.
	day = day.Add(24 * time.Hour)
	localExport, err := localDatasetExport(a)
	if err != nil {
		t.Fatal(err)
	}
	plan, err := uistate.PlanDailySyncCopy(context.Background(), a, localExport)
	if err != nil || plan == nil {
		t.Fatalf("PlanDailySyncCopy on day 2 = (%v, %v), want non-nil plan", plan, err)
	}
	oldBatch := v2CheckpointBatch
	failErr := errors.New("quota exceeded")
	var sawIndex, sawBlob bool
	v2CheckpointBatch = func(values, expected map[string]string, done func(error)) {
		sawIndex = values["cashflux:checkpoints"] != ""
		if _, ok := expected["cashflux:checkpoints"]; !ok {
			t.Error("expected cashflux:checkpoints precondition in batch")
		}
		for k, v := range values {
			if strings.HasPrefix(k, "cashflux:checkpoint-data:") && v != "" {
				sawBlob = true
			}
		}
		done(failErr)
	}
	origGen := datasetMyGen
	if err := commitLiveAppliedCheckpointWithPreCombineAndDailyAt(a, scope, hydratedRecordCursor, hydratedRecordRevision, "", nil, plan); !errors.Is(err, failErr) {
		t.Fatalf("commitLiveAppliedCheckpointWithPreCombineAndDailyAt = %v, want %v", err, failErr)
	}
	v2CheckpointBatch = oldBatch
	if !sawIndex || !sawBlob {
		t.Fatalf("daily copy writes missing from atomic batch: sawIndex=%v sawBlob=%v", sawIndex, sawBlob)
	}
	if datasetMyGen != origGen || len(uistate.Checkpoints()) != 1 {
		t.Fatalf("failed batch mutated gen (%q vs %q) or checkpoints (%d)", datasetMyGen, origGen, len(uistate.Checkpoints()))
	}
	if got := noticeAtom.Get(); !got.Err || got.Text != uistate.T("sync.dailyCopyFailed") {
		t.Fatalf("notice after failed daily copy commit = %+v, want dailyCopyFailed", got)
	}

	hasAccount := func(id string) bool {
		for _, acc := range a.Accounts() {
			if acc.ID == id {
				return true
			}
		}
		return false
	}

	// 4. Unreadable checkpoint index blocks combining completely and tells the person.
	solp22Batch(t, map[string]string{"cashflux:checkpoints": "{broken"}, nil)
	if err := adapter.ApplyRemoteChanges(makeRemoteAcc("acc-rem-blocked", "Blocked"), currency.Units{}); err == nil {
		t.Fatal("ApplyRemoteChanges succeeded with unreadable checkpoint index")
	}
	if hasAccount("acc-rem-blocked") {
		t.Fatal("remote account was applied even though daily safety copy failed")
	}
	snapBytes, err := store.Export(store.SampleDataset())
	if err != nil {
		t.Fatal(err)
	}
	if err := adapter.ApplyRemoteSnapshot(snapBytes); err == nil {
		t.Fatal("ApplyRemoteSnapshot succeeded with unreadable checkpoint index")
	}

	// 5. Eviction rule matches checkpoint.MaxEntries while keeping repair originals.
	day1 := cps[0]
	index := []checkpoint.Checkpoint{
		day1,
		{ID: "repair-keep", At: day.Add(-10 * 24 * time.Hour), Label: "repair", Size: 10, Repair: "legacy"},
		{ID: "old-1", At: day.Add(-9 * 24 * time.Hour), Label: "Old 1", Size: 10},
		{ID: "old-2", At: day.Add(-8 * 24 * time.Hour), Label: "Old 2", Size: 10},
		{ID: "old-3", At: day.Add(-7 * 24 * time.Hour), Label: "Old 3", Size: 10},
		{ID: "old-4", At: day.Add(-6 * 24 * time.Hour), Label: "Old 4", Size: 10},
	}
	seed := map[string]string{
		"cashflux:checkpoints":             checkpoint.EncodeIndex(index),
		"cashflux:checkpoint-data:old-1":   "{}",
		"cashflux:checkpoint-data:old-2":   "{}",
		"cashflux:checkpoint-data:old-3":   "{}",
		"cashflux:checkpoint-data:old-4":   "{}",
		"cashflux:checkpoint-data:repair-keep": "{}",
	}
	solp22Batch(t, seed, nil)
	if err := adapter.ApplyRemoteChanges(makeRemoteAcc("acc-rem-3", "Remote 3"), currency.Units{}); err != nil {
		t.Fatalf("day 2 ApplyRemoteChanges: %v", err)
	}
	after := uistate.Checkpoints()
	if _, ok := checkpoint.Find(after, "repair-keep"); !ok {
		t.Fatal("repair checkpoint was evicted by daily sync copy")
	}
	nonRepair := 0
	for _, c := range after {
		if c.Repair == "" {
			nonRepair++
		}
	}
	if nonRepair != checkpoint.MaxEntries {
		t.Fatalf("non-repair checkpoints = %d, want %d", nonRepair, checkpoint.MaxEntries)
	}
	if _, ok := checkpoint.Find(after, day1.ID); ok {
		t.Fatal("oldest non-repair checkpoint was not evicted")
	}
	if browserstore.GetString("cashflux:checkpoint-data:"+day1.ID) != "" {
		t.Fatal("evicted daily copy blob was not deleted")
	}

	// 6. The saved daily copy can be restored from the checkpoints store.
	newest := after[len(after)-1]
	if got := uistate.CheckpointLabel(newest); got != uistate.T("ckpt.beforeSync") {
		t.Fatalf("newest checkpoint label = %q, want %q", got, uistate.T("ckpt.beforeSync"))
	}
	if raw := browserstore.GetString("cashflux:checkpoint-data:" + newest.ID); bytes.Contains([]byte(raw), []byte("acc-rem-3")) {
		t.Fatal("newest daily copy contains remote account applied after it")
	}
	if why, ok := uistate.RestoreCheckpoint(newest.ID); !ok {
		t.Fatalf("RestoreCheckpoint failed: %s", why)
	}
	if hasAccount("acc-rem-3") {
		t.Fatal("restoring daily sync copy kept acc-rem-3")
	}
	if !hasAccount("acc-local-851") {
		t.Fatal("restoring daily sync copy lost acc-local-851")
	}
}
