// SPDX-License-Identifier: MIT

//go:build js && wasm

package app

import (
	"bytes"
	"context"
	"encoding/json"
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
		"cashflux:checkpoints":                 checkpoint.EncodeIndex(index),
		"cashflux:checkpoint-data:old-1":       "{}",
		"cashflux:checkpoint-data:old-2":       "{}",
		"cashflux:checkpoint-data:old-3":       "{}",
		"cashflux:checkpoint-data:old-4":       "{}",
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

func TestV2ReplacedWholeCopySafetyBehavior(t *testing.T) {
	a, commits, scope := unsentHousehold(t)
	drainCommits(t, commits)
	saveUnsent(t, a, commits)

	day := time.Date(2026, 12, 24, 14, 0, 0, 0, time.UTC)
	a.SetClock(func() time.Time { return day })

	oldHad := hadLocalDataset
	oldSample := uistate.SampleActive()
	oldStatus := lsGet(syncStatusKey)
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
	lsRemove(syncStatusKey)

	f := render.New(t)
	var noticeAtom interface{ Get() uistate.Notice }
	f.Render(uic.CreateElement(func() uic.Node {
		noticeAtom = uistate.UseNotice()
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
		if oldStatus == "" {
			lsRemove(syncStatusKey)
		} else {
			lsSet(syncStatusKey, oldStatus)
		}
		hadLocalDataset = oldHad
		uistate.SetSampleActive(oldSample)
		staleDatasetNotice, staleDatasetNoticeLive = oldStaleNotice, oldStaleLive
		capturedHostedHydrationRev, hostedHydrationRevCaptured = oldHostedRev, oldHostedRevLive
		capturedSyncActivity, syncActivityCaptured = oldSyncAct, oldSyncActLive
		f.Cleanup()
	})

	if err := a.PutAccount(domain.Account{
		ID: "acc-base-rep", Name: "Checking", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
		Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OpeningBalance: money.New(1000, "USD"),
	}); err != nil {
		t.Fatal(err)
	}
	olderJSON, err := localDatasetExport(a)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.PutAccount(domain.Account{
		ID: "acc-sent-rep", Name: "Already Sent Edit", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
		Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OpeningBalance: money.New(2000, "USD"),
	}); err != nil {
		t.Fatal(err)
	}
	saveUnsent(t, a, commits)
	solp22Batch(t, map[string]string{v2ScopeKey(v2UnsentKeyPrefix, scope): ""}, nil)

	// Seed today's daily sync copy to prove the replaced copy is still saved today.
	withSentJSON, err := localDatasetExport(a)
	if err != nil {
		t.Fatal(err)
	}
	dailyPlan, err := uistate.PlanDailySyncCopy(context.Background(), a, withSentJSON)
	if err != nil || dailyPlan == nil {
		t.Fatalf("seed PlanDailySyncCopy = (%v, %v)", dailyPlan, err)
	}
	solp22Batch(t, dailyPlan.Values, nil)
	if len(uistate.Checkpoints()) != 1 {
		t.Fatalf("seeded checkpoints = %d, want 1", len(uistate.Checkpoints()))
	}

	adapter := v2LocalDatasetAdapter{scope: scope}
	hasAccount := func(id string) bool {
		for _, acc := range a.Accounts() {
			if acc.ID == id {
				return true
			}
		}
		return false
	}

	// 1. A normal whole copy that removes nothing creates no extra copy and posts no message.
	additiveDS, err := store.Import(withSentJSON)
	if err != nil {
		t.Fatal(err)
	}
	additiveDS.Accounts = append(additiveDS.Accounts, domain.Account{
		ID: "acc-added-rep", Name: "Added Elsewhere", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
		Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OpeningBalance: money.New(300, "USD"),
	})
	additiveJSON, err := store.Export(additiveDS)
	if err != nil {
		t.Fatal(err)
	}
	if err := adapter.ApplyRemoteSnapshot(additiveJSON); err != nil {
		t.Fatalf("additive ApplyRemoteSnapshot: %v", err)
	}
	if got := len(uistate.Checkpoints()); got != 1 {
		t.Fatalf("checkpoints after additive snapshot = %d, want 1", got)
	}
	if raw := lsGet(syncStatusKey); raw != "" {
		var st syncStatus
		_ = json.Unmarshal([]byte(raw), &st)
		if st.Replaced != 0 {
			t.Fatalf("syncStatus.Replaced after additive snapshot = %d, want 0", st.Replaced)
		}
	}
	if got := noticeAtom.Get().Text; got != "" {
		t.Fatalf("unexpected notice after additive snapshot: %q", got)
	}

	// 2. Unreadable checkpoint index blocks the older whole copy completely and tells the person.
	savedIdx := browserstore.GetString("cashflux:checkpoints")
	solp22Batch(t, map[string]string{"cashflux:checkpoints": "{broken"}, nil)
	if err := adapter.ApplyRemoteSnapshot(olderJSON); err == nil {
		t.Fatal("ApplyRemoteSnapshot succeeded with unreadable checkpoint index")
	}
	if !hasAccount("acc-sent-rep") || !hasAccount("acc-added-rep") {
		t.Fatal("blocked older snapshot still replaced local accounts")
	}
	if got := noticeAtom.Get(); !got.Err || got.Text != uistate.T("sync.replacedCopyFailed") {
		t.Fatalf("notice after blocked older snapshot = %+v, want replacedCopyFailed", got)
	}
	solp22Batch(t, map[string]string{"cashflux:checkpoints": savedIdx}, nil)

	// 3. Exact rollout case: older whole copy removes acc-sent-rep, its balance snapshot, and acc-added-rep.
	if err := adapter.ApplyRemoteSnapshot(olderJSON); err != nil {
		t.Fatalf("older ApplyRemoteSnapshot: %v", err)
	}
	cps := uistate.Checkpoints()
	if len(cps) != 2 {
		t.Fatalf("checkpoints after older snapshot = %d, want 2 (daily + replaced)", len(cps))
	}
	newest := cps[len(cps)-1]
	if got := uistate.CheckpointLabel(newest); got != uistate.T("ckpt.beforeReplaced") {
		t.Fatalf("replaced copy label = %q, want %q", got, uistate.T("ckpt.beforeReplaced"))
	}
	var savedStatus syncStatus
	if err := json.Unmarshal([]byte(lsGet(syncStatusKey)), &savedStatus); err != nil || savedStatus.Replaced != 3 {
		t.Fatalf("saved sync status = %q (%+v, err=%v), want replaced=3", lsGet(syncStatusKey), savedStatus, err)
	}
	if got := noticeAtom.Get(); got.Err || got.Text != uistate.T("cloud1.replacedNoticeMany", 3) {
		t.Fatalf("notice after older snapshot = %+v, want %q", got, uistate.T("cloud1.replacedNoticeMany", 3))
	}

	// 4. Cloud status card shows how many entries changed back and links to saved copies.
	clicked := 0
	f.Render(uic.CreateElement(cloudStatusView, cloudStatusProps{
		Facts:    cloudFacts{SignedIn: true, Protected: true, State: string(syncstate.PhaseSynced)},
		Step:     cloudDone,
		Replaced: 3,
		LastSync: "just now",
		Device:   "This browser",
		Server:   "sync.example",
		OnCopies: func() { clicked++ },
	}))
	f.Stabilize()
	if text := f.Text(); !strings.Contains(text, uistate.T("cloud1.replacedMany", 3)) || !strings.Contains(text, uistate.T("cloud1.viewCopies")) {
		t.Fatalf("cloud status replaced text = %q", text)
	}
	copiesBtn := cloudTestID(f, "button", "sync-replaced-copies")
	if copiesBtn == nil {
		t.Fatal("missing sync-replaced-copies button")
	}
	copiesBtn.Click()
	f.Stabilize()
	if clicked != 1 {
		t.Fatalf("copies click count = %d, want 1", clicked)
	}

	// 5. Restore recovers the replaced accounts.
	if why, ok := uistate.RestoreCheckpoint(newest.ID); !ok {
		t.Fatalf("RestoreCheckpoint failed: %s", why)
	}
	if !hasAccount("acc-sent-rep") || !hasAccount("acc-added-rep") {
		t.Fatal("restoring replaced copy did not recover local accounts")
	}

	// 6. Cap at checkpoint.MaxEntries (5 newest non-repair copies).
	for i := range checkpoint.MaxEntries {
		day = day.Add(time.Minute)
		if err := a.PutAccount(domain.Account{
			ID: "acc-cap-rep-" + string(rune('a'+i)), Name: "Temp", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
			Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OpeningBalance: money.New(100, "USD"),
		}); err != nil {
			t.Fatal(err)
		}
		saveUnsent(t, a, commits)
		solp22Batch(t, map[string]string{v2ScopeKey(v2UnsentKeyPrefix, scope): ""}, nil)
		if err := adapter.ApplyRemoteSnapshot(olderJSON); err != nil {
			t.Fatalf("cap round %d ApplyRemoteSnapshot: %v", i, err)
		}
	}
	if got := len(uistate.Checkpoints()); got != checkpoint.MaxEntries {
		t.Fatalf("checkpoints after cap rounds = %d, want %d", got, checkpoint.MaxEntries)
	}
}
