// SPDX-License-Identifier: MIT

package websync_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/backendrpc"
	"github.com/monstercameron/CashFlux/internal/device"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/connection"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/rpcprotocol"
	"github.com/monstercameron/CashFlux/internal/store"
	"github.com/monstercameron/CashFlux/internal/syncengine"
	"github.com/monstercameron/CashFlux/internal/websync"
)

// ---------------------------------------------------------------------------
// 1. Exact Go mirror of formal/household-sync/HouseholdSync.tla + broken-config check
// ---------------------------------------------------------------------------

type hsGuards struct {
	DisableBeforeDelete             bool
	KeepQueueUntilDeleteAccepted    bool
	RestoreOnDeleteRefusal          bool
	QueueInFlightEditsOnDeleteRefus bool
	PreserveOutboxOnRefusedWrite    bool
	HaltAutoSyncOnDeleted           bool
	ShowDeletedReason               bool
	StopListenOnDeleted             bool
	PreserveLocalDataOnStopSync     bool
}

func allHSGuards() hsGuards {
	return hsGuards{
		DisableBeforeDelete:             true,
		KeepQueueUntilDeleteAccepted:    true,
		RestoreOnDeleteRefusal:          true,
		QueueInFlightEditsOnDeleteRefus: true,
		PreserveOutboxOnRefusedWrite:    true,
		HaltAutoSyncOnDeleted:           true,
		ShowDeletedReason:               true,
		StopListenOnDeleted:             true,
		PreserveLocalDataOnStopSync:     true,
	}
}

type hsState struct {
	localData              uint8 // bitmask of edit ids (bit i-1 => edit i)
	serverData             uint8
	unsent                 uint8
	outbox                 uint8
	writeInFlight          uint8
	syncEnabled            bool
	stoppedByUser          bool
	userDeleted            bool
	deleteInFlight         bool
	preDeleteQueued        uint8
	serverDeleted          bool
	haltedDeleted          bool
	autoSyncAllowed        bool
	retryScheduled         bool
	listening              bool
	shownReason            uint8 // 0=none, 1=WORKSPACE_DELETED
	lastWriteError         uint8 // 0=none, 1=409, 2=412, 3=403, 4=5xx
	postDeleteAutoAttempts uint8
	made                   uint8
	refusals               uint8
}

func hsInit() hsState {
	return hsState{
		syncEnabled:     true,
		autoSyncAllowed: true,
		listening:       true,
	}
}

func hsBitMask(made uint8) uint8 {
	return (uint8(1) << made) - 1
}

func hsCheckInvariants(st hsState) string {
	if st.localData != hsBitMask(st.made) {
		return "LocalDataAlwaysIntact"
	}
	if st.userDeleted && st.serverDeleted && st.syncEnabled {
		return "NoSyncEnabledAfterUserDelete"
	}
	if !st.stoppedByUser && !st.deleteInFlight && !st.syncEnabled {
		return "SyncStateConsistent"
	}
	if st.deleteInFlight && (st.preDeleteQueued & ^(st.unsent|st.outbox|st.serverData)) != 0 {
		return "QueueIntactWhileDeleteInFlight"
	}
	if st.syncEnabled && !st.stoppedByUser && !st.deleteInFlight {
		if (st.localData & ^(st.serverData | st.unsent | st.outbox)) != 0 {
			return "NoQueuedEditLost"
		}
	}
	if (st.haltedDeleted && (st.autoSyncAllowed || st.retryScheduled)) || st.postDeleteAutoAttempts != 0 {
		return "NoRetryStormAfterDeleted"
	}
	if st.haltedDeleted && !st.stoppedByUser && st.shownReason != 1 {
		return "DeletedReasonShown"
	}
	if st.haltedDeleted && st.listening {
		return "NoListenerAfterDeleted"
	}
	return ""
}

func hsNextStates(st hsState, g hsGuards, maxEdits, maxRefusals uint8) []hsState {
	var out []hsState

	// LocalEdit
	if st.made < maxEdits {
		n := st
		n.made++
		bit := uint8(1) << (n.made - 1)
		n.localData |= bit
		if st.syncEnabled && !st.stoppedByUser {
			n.unsent |= bit
		}
		if st.syncEnabled && !st.stoppedByUser && !st.deleteInFlight && st.autoSyncAllowed {
			n.retryScheduled = true
		}
		out = append(out, n)
	}

	// FlushUnsentToOutbox
	if st.syncEnabled && !st.stoppedByUser && !st.deleteInFlight && !st.haltedDeleted && st.unsent != 0 {
		n := st
		n.outbox |= st.unsent
		n.unsent = 0
		out = append(out, n)
	}

	// BeginWrite
	if st.syncEnabled && !st.stoppedByUser && !st.deleteInFlight && !st.haltedDeleted && st.writeInFlight == 0 && st.outbox != 0 {
		n := st
		n.writeInFlight = st.outbox
		n.retryScheduled = false
		out = append(out, n)
	}

	// FinishWriteOK
	if st.writeInFlight != 0 && !st.serverDeleted {
		n := st
		n.serverData |= st.writeInFlight
		n.outbox &^= st.writeInFlight
		n.writeInFlight = 0
		n.lastWriteError = 0
		out = append(out, n)
	}

	// FinishWriteRefused(errCode) for 409, 412, 403, 5xx
	if st.writeInFlight != 0 && !st.serverDeleted && st.refusals < maxRefusals {
		for errCode := uint8(1); errCode <= 4; errCode++ {
			n := st
			n.refusals++
			n.writeInFlight = 0
			n.lastWriteError = errCode
			if !g.PreserveOutboxOnRefusedWrite {
				n.outbox &^= st.writeInFlight
			}
			n.retryScheduled = st.autoSyncAllowed
			out = append(out, n)
		}
	}

	// BeginDelete
	if st.syncEnabled && !st.stoppedByUser && !st.deleteInFlight && !st.haltedDeleted && st.writeInFlight == 0 {
		n := st
		n.deleteInFlight = true
		n.preDeleteQueued = st.unsent | st.outbox
		if g.DisableBeforeDelete {
			n.syncEnabled = false
		}
		n.listening = false
		n.retryScheduled = false
		if !g.KeepQueueUntilDeleteAccepted {
			n.unsent = 0
			n.outbox = 0
		}
		out = append(out, n)
	}

	// FinishDeleteOK
	if st.deleteInFlight {
		base := st
		base.deleteInFlight = false
		base.preDeleteQueued = 0
		base.serverDeleted = true
		base.userDeleted = true
		base.stoppedByUser = true
		base.autoSyncAllowed = false
		base.retryScheduled = false
		base.listening = false
		base.unsent = 0
		base.outbox = 0
		base.lastWriteError = 0
		if g.DisableBeforeDelete {
			base.syncEnabled = false
			out = append(out, base)
		} else {
			n1 := base
			n1.syncEnabled = false
			n2 := base
			n2.syncEnabled = true
			out = append(out, n1, n2)
		}
	}

	// FinishDeleteRefused
	if st.deleteInFlight && !st.serverDeleted && st.refusals < maxRefusals {
		n := st
		n.refusals++
		n.deleteInFlight = false
		n.preDeleteQueued = 0
		n.syncEnabled = g.RestoreOnDeleteRefusal
		n.listening = g.RestoreOnDeleteRefusal
		if g.QueueInFlightEditsOnDeleteRefus {
			n.unsent |= st.localData &^ (st.serverData | st.outbox)
		}
		out = append(out, n)
	}

	// RemoteDeleteWorkspace
	if !st.serverDeleted && !st.stoppedByUser {
		n := st
		n.serverDeleted = true
		out = append(out, n)
	}

	// ObserveWorkspaceDeleted
	if st.serverDeleted && st.syncEnabled && !st.stoppedByUser && !st.deleteInFlight && !st.haltedDeleted {
		n := st
		n.haltedDeleted = true
		n.writeInFlight = 0
		if g.ShowDeletedReason {
			n.shownReason = 1
		} else {
			n.shownReason = 0
		}
		if g.HaltAutoSyncOnDeleted {
			n.autoSyncAllowed = false
			n.retryScheduled = false
		} else {
			n.retryScheduled = true
		}
		if g.StopListenOnDeleted {
			n.listening = false
		}
		out = append(out, n)
	}

	// ResumeTrigger
	if st.syncEnabled && !st.stoppedByUser && !st.deleteInFlight {
		n := st
		if st.haltedDeleted {
			if !g.StopListenOnDeleted {
				n.listening = true
			}
			if !g.HaltAutoSyncOnDeleted {
				n.retryScheduled = true
			}
		} else {
			n.listening = true
			if (st.unsent != 0 || st.outbox != 0) && st.autoSyncAllowed {
				n.retryScheduled = true
			}
		}
		out = append(out, n)
	}

	// AutoSyncAttempt
	if st.syncEnabled && !st.stoppedByUser && !st.deleteInFlight && st.haltedDeleted && (st.autoSyncAllowed || st.retryScheduled) && st.postDeleteAutoAttempts < 1 {
		n := st
		n.postDeleteAutoAttempts++
		out = append(out, n)
	}

	// StopSync
	if st.syncEnabled && !st.stoppedByUser && !st.deleteInFlight && st.writeInFlight == 0 {
		n := st
		n.syncEnabled = false
		n.stoppedByUser = true
		n.haltedDeleted = false
		n.autoSyncAllowed = false
		n.retryScheduled = false
		n.listening = false
		n.shownReason = 0
		n.lastWriteError = 0
		n.unsent = 0
		n.outbox = 0
		if !g.PreserveLocalDataOnStopSync {
			n.localData = 0
		}
		out = append(out, n)
	}

	return out
}

func hsExplore(g hsGuards, maxEdits, maxRefusals uint8) (states int, violated string) {
	init := hsInit()
	if v := hsCheckInvariants(init); v != "" {
		return 1, v
	}
	seen := map[hsState]struct{}{init: {}}
	queue := []hsState{init}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		for _, nxt := range hsNextStates(cur, g, maxEdits, maxRefusals) {
			if _, ok := seen[nxt]; ok {
				continue
			}
			seen[nxt] = struct{}{}
			if v := hsCheckInvariants(nxt); v != "" {
				return len(seen), v
			}
			queue = append(queue, nxt)
		}
	}
	return len(seen), ""
}

// TestHouseholdSyncTLAModelAndBrokenConfigs exhaustively verifies the state
// space of formal/household-sync/HouseholdSync.tla and confirms every broken
// config flips exactly one guard and triggers an invariant violation.
func TestHouseholdSyncTLAModelAndBrokenConfigs(t *testing.T) {
	states, violated := hsExplore(allHSGuards(), 2, 2)
	if violated != "" {
		t.Fatalf("HouseholdSync.cfg violated %s after %d states", violated, states)
	}
	t.Logf("HouseholdSync.cfg explored %d distinct states with 0 violations", states)
	if states < 100 {
		t.Fatalf("HouseholdSync.cfg explored unexpectedly few states: %d", states)
	}

	cases := []struct {
		cfgFile       string
		tlaGuard      string
		disable       func(*hsGuards)
		wantInvariant string
	}{
		{
			cfgFile:       "HouseholdSync.no-disable-before-delete.broken.cfg",
			tlaGuard:      "CheckDisableBeforeDelete",
			disable:       func(g *hsGuards) { g.DisableBeforeDelete = false },
			wantInvariant: "NoSyncEnabledAfterUserDelete",
		},
		{
			cfgFile:       "HouseholdSync.clear-queue-before-delete.broken.cfg",
			tlaGuard:      "CheckKeepQueueUntilDeleteAccepted",
			disable:       func(g *hsGuards) { g.KeepQueueUntilDeleteAccepted = false },
			wantInvariant: "QueueIntactWhileDeleteInFlight",
		},
		{
			cfgFile:       "HouseholdSync.no-restore-on-delete-refusal.broken.cfg",
			tlaGuard:      "CheckRestoreOnDeleteRefusal",
			disable:       func(g *hsGuards) { g.RestoreOnDeleteRefusal = false },
			wantInvariant: "SyncStateConsistent",
		},
		{
			cfgFile:       "HouseholdSync.drop-inflight-edit-on-delete-refusal.broken.cfg",
			tlaGuard:      "CheckQueueInFlightEditsOnDeleteRefusal",
			disable:       func(g *hsGuards) { g.QueueInFlightEditsOnDeleteRefus = false },
			wantInvariant: "NoQueuedEditLost",
		},
		{
			cfgFile:       "HouseholdSync.drop-outbox-on-refused-write.broken.cfg",
			tlaGuard:      "CheckPreserveOutboxOnRefusedWrite",
			disable:       func(g *hsGuards) { g.PreserveOutboxOnRefusedWrite = false },
			wantInvariant: "NoQueuedEditLost",
		},
		{
			cfgFile:       "HouseholdSync.no-halt-on-workspace-deleted.broken.cfg",
			tlaGuard:      "CheckHaltAutoSyncOnDeleted",
			disable:       func(g *hsGuards) { g.HaltAutoSyncOnDeleted = false },
			wantInvariant: "NoRetryStormAfterDeleted",
		},
		{
			cfgFile:       "HouseholdSync.no-reason-on-workspace-deleted.broken.cfg",
			tlaGuard:      "CheckShowDeletedReason",
			disable:       func(g *hsGuards) { g.ShowDeletedReason = false },
			wantInvariant: "DeletedReasonShown",
		},
		{
			cfgFile:       "HouseholdSync.no-stop-listen-on-deleted.broken.cfg",
			tlaGuard:      "CheckStopListenOnDeleted",
			disable:       func(g *hsGuards) { g.StopListenOnDeleted = false },
			wantInvariant: "NoListenerAfterDeleted",
		},
		{
			cfgFile:       "HouseholdSync.wipe-local-on-stop-sync.broken.cfg",
			tlaGuard:      "CheckPreserveLocalDataOnStopSync",
			disable:       func(g *hsGuards) { g.PreserveLocalDataOnStopSync = false },
			wantInvariant: "LocalDataAlwaysIntact",
		},
	}

	formalDir := filepath.Join("..", "..", "formal", "household-sync")
	for _, tc := range cases {
		t.Run(tc.tlaGuard, func(t *testing.T) {
			g := allHSGuards()
			tc.disable(&g)
			_, v := hsExplore(g, 2, 2)
			if v != tc.wantInvariant {
				t.Fatalf("disabling %s violated %q, want %q", tc.tlaGuard, v, tc.wantInvariant)
			}

			raw, err := os.ReadFile(filepath.Join(formalDir, tc.cfgFile))
			if err != nil {
				t.Fatalf("read %s: %v", tc.cfgFile, err)
			}
			text := string(raw)
			if !strings.Contains(text, tc.tlaGuard+" = FALSE") {
				t.Fatalf("%s does not set %s = FALSE", tc.cfgFile, tc.tlaGuard)
			}
			// Every other guard must remain TRUE in this broken config.
			for _, other := range cases {
				if other.tlaGuard == tc.tlaGuard {
					continue
				}
				if !strings.Contains(text, other.tlaGuard+" = TRUE") {
					t.Fatalf("%s must keep %s = TRUE", tc.cfgFile, other.tlaGuard)
				}
			}
		})
	}
}

// ---------------------------------------------------------------------------
// 2. Controllable websync rig for exercising real internal/websync/ against the model
// ---------------------------------------------------------------------------

type modelObserver struct {
	mu       sync.Mutex
	commands []string
}

func (o *modelObserver) Committed(_ context.Context, r kernel.Receipt) {
	o.mu.Lock()
	o.commands = append(o.commands, r.Command)
	o.mu.Unlock()
}

func (o *modelObserver) has(cmd string) bool {
	o.mu.Lock()
	defer o.mu.Unlock()
	return slices.Contains(o.commands, cmd)
}

type modelTab struct {
	*unitTab
	mu           sync.Mutex
	deleted      bool
	deletedErr   error
	deleteRefuse error
	writeRefuse  error
	onRPC        func(method string)
	rpcCalls     atomic.Int32
}

func (m *modelTab) Send(ctx context.Context, who connection.Who, req connection.Request) (connection.Answer, error) {
	m.rpcCalls.Add(1)
	m.mu.Lock()
	hook := m.onRPC
	deleted := m.deleted
	delErr := m.deletedErr
	deleteRefuse := m.deleteRefuse
	writeRefuse := m.writeRefuse
	m.mu.Unlock()

	if hook != nil {
		hook(req.Path)
	}

	if deleted {
		switch req.Path {
		case backendrpc.MethodBlobSyncListChanges, backendrpc.MethodBlobSyncGetSnapshot,
			backendrpc.MethodBlobSyncAppendChanges, backendrpc.MethodBlobSyncPutSnapshot:
			if delErr != nil {
				return connection.Answer{}, delErr
			}
			return connection.Answer{}, &rpcprotocol.Error{
				Code:    "FailedPrecondition",
				Reason:  "WORKSPACE_DELETED",
				Message: "workspace has been deleted",
			}
		}
	}

	if req.Path == backendrpc.MethodBlobSyncDelete && deleteRefuse != nil {
		return connection.Answer{}, deleteRefuse
	}
	if req.Path == backendrpc.MethodBlobSyncAppendChanges && writeRefuse != nil {
		return connection.Answer{}, writeRefuse
	}
	return m.unitTab.Send(ctx, who, req)
}

type modelRig struct {
	t         *testing.T
	srv       *unitServer
	tab       *modelTab
	drawer    *unitDrawer
	lck       *unitLock
	app       *appstate.App
	dev       *device.Device
	syncer    *websync.Sync
	sched     *fakeScheduler
	clock     *fakeClock
	obs       *modelObserver
	openCh    chan *fakeWatchStream
	openCount atomic.Int32
	activeW   atomic.Int32
	wsID      string
	nextAcc   int
	expected  map[string]int64
}

func newModelRig(t *testing.T, householdName string) *modelRig {
	t.Helper()
	ctx := t.Context()
	srv := newUnitServer()
	ut := newUnitTab(srv)
	mt := &modelTab{unitTab: ut}
	drawer := newUnitDrawer(householdName)
	lck := &unitLock{on: true, passcode: "secret-pass"}
	app, err := appstate.New(nil, false)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = app.Store().Close() })

	sched := &fakeScheduler{}
	clk := newFakeClock(time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC))
	obs := &modelObserver{}
	rig := &modelRig{
		t:        t,
		srv:      srv,
		tab:      mt,
		drawer:   drawer,
		lck:      lck,
		app:      app,
		sched:    sched,
		clock:    clk,
		obs:      obs,
		openCh:   make(chan *fakeWatchStream, 32),
		expected: map[string]int64{},
	}

	var syncer *websync.Sync
	dev := device.New(app, device.Options{
		Drawer: drawer,
		KeepUnsent: func(bookID string, changes []store.RecordChange, whole bool, values map[string]string) (func(), error) {
			if syncer == nil {
				return func() {}, nil
			}
			return syncer.KeepUnsent(bookID, changes, whole, values)
		},
	})
	rig.dev = dev

	syncer = websync.New(websync.Options{
		App:       app,
		Tab:       mt,
		Drawer:    drawer,
		Lock:      lck,
		Cipher:    unitCipher{},
		Copies:    &unitCopies{},
		Household: dev,
		Save: func(ctx context.Context) error {
			_, err := dev.Save(ctx)
			return err
		},
		AllowUpload:  true,
		DeviceID:     "dev-model",
		PollInterval: 10 * time.Minute,
		Now:          clk.Now,
		After:        sched.After,
		ListenAfter:  clk.After,
		Random:       func() float64 { return 0.5 },
		Observers:    []kernel.Observer{obs},
		OpenStream: func(_ context.Context, _ connection.Who, _ string, _ any) (websync.EventStream, error) {
			rig.openCount.Add(1)
			rig.activeW.Add(1)
			mt.mu.Lock()
			deleted := mt.deleted
			delErr := mt.deletedErr
			mt.mu.Unlock()
			if deleted {
				rig.activeW.Add(-1)
				if delErr != nil {
					return nil, delErr
				}
				return nil, &rpcprotocol.Error{
					Code:    "FailedPrecondition",
					Reason:  "WORKSPACE_DELETED",
					Message: "workspace has been deleted",
				}
			}
			fs := newFakeWatchStream()
			select {
			case rig.openCh <- fs:
			default:
			}
			return &modelWatchWrap{inner: fs, rig: rig}, nil
		},
	})
	t.Cleanup(syncer.Close)
	rig.syncer = syncer

	if err := syncer.FindServer(ctx, "https://sync.example"); err != nil {
		t.Fatal(err)
	}
	if err := syncer.SignIn(ctx, settings.SignInDraft{Name: "ana", Password: "correct-horse-battery"}); err != nil {
		t.Fatal(err)
	}
	if err := syncer.Unlock(ctx, "secret-pass"); err != nil {
		t.Fatal(err)
	}
	return rig
}

type modelWatchWrap struct {
	inner *fakeWatchStream
	rig   *modelRig
	once  sync.Once
}

func (w *modelWatchWrap) Next(out any) error { return w.inner.Next(out) }
func (w *modelWatchWrap) Close() error {
	w.once.Do(func() { w.rig.activeW.Add(-1) })
	return w.inner.Close()
}

func (r *modelRig) addLocalEdit(ctx context.Context, label string) string {
	r.t.Helper()
	r.nextAcc++
	id := fmt.Sprintf("acc-%03d-%s", r.nextAcc, label)
	amt := int64(10000 + r.nextAcc*100)
	if err := r.app.PutAccount(makeAccount(id, "Acct "+id, amt, "USD")); err != nil {
		r.t.Fatalf("PutAccount(%s): %v", id, err)
	}
	if _, err := r.dev.Save(ctx); err != nil {
		r.t.Fatalf("dev.Save(%s): %v", id, err)
	}
	r.syncer.Committed(ctx, kernel.Receipt{Command: "account.put"})
	r.expected[id] = amt
	return id
}

func (r *modelRig) startSync(ctx context.Context) *fakeWatchStream {
	r.t.Helper()
	if err := r.syncer.StartSync(ctx, ""); err != nil {
		r.t.Fatalf("StartSync: %v", err)
	}
	r.srv.mu.Lock()
	for id := range r.srv.workspaces {
		r.wsID = id
	}
	r.srv.mu.Unlock()
	return waitStream(r.t, r.openCh)
}

func (r *modelRig) assertAllLocalDataIntact() {
	r.t.Helper()
	got := map[string]int64{}
	for _, a := range r.app.Accounts() {
		got[a.ID] = a.OpeningBalance.Amount
	}
	for id, wantAmt := range r.expected {
		if got[id] != wantAmt {
			r.t.Fatalf("local data lost or corrupted for %s: got=%d want=%d (all=%v)", id, got[id], wantAmt, got)
		}
	}
}

func (r *modelRig) verifyPeerSeesAllExpected(ctx context.Context) {
	r.t.Helper()
	peerApp, err := appstate.New(nil, false)
	if err != nil {
		r.t.Fatal(err)
	}
	defer func() { _ = peerApp.Store().Close() }()
	peerTab := newUnitTab(r.srv)
	peerDrawer := newUnitDrawer("Peer")
	peer := websync.New(websync.Options{
		App: peerApp, Tab: peerTab, Drawer: peerDrawer,
		Lock: &unitLock{on: true, passcode: "secret-pass"}, Cipher: unitCipher{},
		Copies: &unitCopies{}, AllowUpload: true, DeviceID: "dev-peer",
		After: func(time.Duration, func()) {},
	})
	defer peer.Close()
	if err := peer.FindServer(ctx, "https://sync.example"); err != nil {
		r.t.Fatal(err)
	}
	if err := peer.SignIn(ctx, settings.SignInDraft{Name: "ana", Password: "correct-horse-battery"}); err != nil {
		r.t.Fatal(err)
	}
	if err := peer.Unlock(ctx, "secret-pass"); err != nil {
		r.t.Fatal(err)
	}
	if err := peer.StartSync(ctx, r.wsID); err != nil {
		r.t.Fatalf("peer StartSync(%s): %v", r.wsID, err)
	}
	got := map[string]int64{}
	for _, a := range peerApp.Accounts() {
		got[a.ID] = a.OpeningBalance.Amount
	}
	for id, wantAmt := range r.expected {
		if got[id] != wantAmt {
			r.t.Fatalf("peer missing edit %s: got=%d want=%d (peer=%v)", id, got[id], wantAmt, got)
		}
	}
}

func (r *modelRig) persistedEnabled() bool {
	raw, err := r.drawer.Get("cashflux:websync-state:default")
	if err != nil || raw == "" {
		return false
	}
	var st struct {
		Enabled bool `json:"enabled"`
	}
	_ = json.Unmarshal([]byte(raw), &st)
	return st.Enabled
}

func (r *modelRig) hasQueuedOnDisk() bool {
	r.drawer.mu.Lock()
	defer r.drawer.mu.Unlock()
	for k, v := range r.drawer.values {
		if (strings.HasPrefix(k, "cashflux:websync-unsent:") || k == "cashflux:websync-outbox") && v != "" {
			return true
		}
	}
	return false
}

// ---------------------------------------------------------------------------
// 3. Refused server writes (409 / 412 / 403 / 5xx): no silent drop, outbox preserved
// ---------------------------------------------------------------------------

func TestHouseholdSyncRefusedWriteMatrix(t *testing.T) {
	refusals := []struct {
		name string
		err  error
	}{
		{"409_conflict_aborted", &rpcprotocol.Error{Code: "Aborted", Message: "request conflicts with current state"}},
		{"409_conflict_exists", &rpcprotocol.Error{Code: "AlreadyExists", Message: "resource already exists"}},
		{"412_precondition_failed", &rpcprotocol.Error{Code: "FailedPrecondition", Message: "precondition failed"}},
		{"403_permission_denied", &rpcprotocol.Error{Code: "PermissionDenied", Message: "access denied"}},
		{"403_billing_lapsed", &rpcprotocol.Error{Code: "PermissionDenied", Reason: "BILLING_LAPSED", Message: "subscription ended"}},
		{"500_internal", &rpcprotocol.Error{Code: "Internal", Message: "internal server error"}},
		{"503_unavailable", &rpcprotocol.Error{Code: "Unavailable", Message: "service temporarily unavailable", MayHaveApplied: true}},
	}

	for _, tc := range refusals {
		t.Run(tc.name, func(t *testing.T) {
			ctx := t.Context()
			rig := newModelRig(t, "Family")
			rig.addLocalEdit(ctx, "base")
			_ = rig.startSync(ctx)

			// Queue edit 1, and inject concurrent edit 2 while AppendChanges is refused.
			rig.addLocalEdit(ctx, "queued")
			injected := false
			rig.tab.mu.Lock()
			rig.tab.writeRefuse = tc.err
			rig.tab.onRPC = func(method string) {
				if method == backendrpc.MethodBlobSyncAppendChanges && !injected {
					injected = true
					rig.addLocalEdit(ctx, "concurrent-write")
				}
			}
			rig.tab.mu.Unlock()

			if err := rig.syncer.SyncNow(ctx); err == nil {
				t.Fatalf("SyncNow succeeded despite %s refusal", tc.name)
			}
			if !injected {
				t.Fatal("concurrent write edit hook did not fire")
			}

			st, err := rig.syncer.SyncStatus(ctx)
			if err != nil {
				t.Fatal(err)
			}
			if st.State != settings.SyncFailed {
				t.Fatalf("SyncStatus().State = %q, want SyncFailed", st.State)
			}
			if st.Reason == settings.ProblemWorkspaceDeleted {
				t.Fatalf("non-delete refusal %s wrongly reported ProblemWorkspaceDeleted", tc.name)
			}
			if st.Waiting == 0 {
				t.Fatalf("refused write %s dropped outbox/unsent (Waiting=0)", tc.name)
			}
			if !rig.hasQueuedOnDisk() {
				t.Fatalf("refused write %s cleared durable outbox/unsent on disk", tc.name)
			}
			rig.assertAllLocalDataIntact()

			// Clear refusal and sync: both the refused edit and the concurrent in-flight edit must arrive.
			rig.tab.mu.Lock()
			rig.tab.writeRefuse = nil
			rig.tab.onRPC = nil
			rig.tab.mu.Unlock()

			if err := rig.syncer.SyncNow(ctx); err != nil {
				t.Fatalf("recovery SyncNow after %s: %v", tc.name, err)
			}
			after, err := rig.syncer.SyncStatus(ctx)
			if err != nil {
				t.Fatal(err)
			}
			if after.State != settings.SyncDone || after.Waiting != 0 {
				t.Fatalf("after recovery status = %+v, want SyncDone with Waiting=0", after)
			}
			rig.assertAllLocalDataIntact()
			rig.verifyPeerSeesAllExpected(ctx)
		})
	}
}

// ---------------------------------------------------------------------------
// 4. Refused DeleteServerCopy with real KeepUnsent + concurrent in-flight edits
// ---------------------------------------------------------------------------

func TestHouseholdSyncRefusedDeleteWithConcurrentEdits(t *testing.T) {
	for _, tc := range []struct {
		name string
		err  error
	}{
		{"500_internal", &rpcprotocol.Error{Code: "Internal", Message: "server refused delete"}},
		{"403_forbidden", &rpcprotocol.Error{Code: "PermissionDenied", Message: "access denied"}},
		{"409_conflict", &rpcprotocol.Error{Code: "Aborted", Message: "conflict"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := t.Context()
			rig := newModelRig(t, "My Family")
			rig.addLocalEdit(ctx, "initial")
			st1 := rig.startSync(ctx)

			// Edit 2 queued BEFORE DeleteServerCopy starts.
			rig.addLocalEdit(ctx, "pre-delete")
			if !rig.hasQueuedOnDisk() {
				t.Fatal("expected pre-delete edit in unsent on disk")
			}

			var sawLocalDisabled, sawQueueIntact, injected bool
			rig.tab.mu.Lock()
			rig.tab.deleteRefuse = tc.err
			rig.tab.onRPC = func(method string) {
				if method == backendrpc.MethodBlobSyncDelete && !injected {
					injected = true
					sawLocalDisabled = !rig.persistedEnabled()
					sawQueueIntact = rig.hasQueuedOnDisk()
					// Concurrent edit saved through device.Save -> KeepUnsent while DeleteServerCopy is in flight.
					rig.addLocalEdit(ctx, "during-delete")
				}
			}
			rig.tab.mu.Unlock()

			if err := rig.syncer.DeleteServerCopy(ctx, "My Family"); err == nil {
				t.Fatalf("DeleteServerCopy succeeded despite %s", tc.name)
			}
			if !injected {
				t.Fatal("DeleteServerCopy RPC hook did not run")
			}
			if !sawLocalDisabled {
				t.Fatal("CheckDisableBeforeDelete violated: sync was still enabled on disk during DeleteServerCopy RPC")
			}
			if !sawQueueIntact {
				t.Fatal("CheckKeepQueueUntilDeleteAccepted violated: queue was cleared before server accepted delete")
			}
			waitFor(t, "previous watch stream closed during delete", func() bool {
				return st1.closed.Load()
			})

			// After refusal: sync state restored, listener restarted, concurrent edit queued, local data intact.
			if !rig.syncer.Syncing() || !rig.persistedEnabled() {
				t.Fatal("CheckRestoreOnDeleteRefusal violated: sync was not restored after delete refusal")
			}
			_ = waitStream(t, rig.openCh) // ensureListening restarted watch stream cleanly

			st, err := rig.syncer.SyncStatus(ctx)
			if err != nil {
				t.Fatal(err)
			}
			if st.Waiting == 0 {
				t.Fatalf("CheckQueueInFlightEditsOnDeleteRefusal violated: Waiting=0 (%+v)", st)
			}
			rig.assertAllLocalDataIntact()

			// Clear refusal and sync: all 3 edits (initial, pre-delete, during-delete) must reach peer!
			rig.tab.mu.Lock()
			rig.tab.deleteRefuse = nil
			rig.tab.onRPC = nil
			rig.tab.mu.Unlock()

			if err := rig.syncer.SyncNow(ctx); err != nil {
				t.Fatalf("SyncNow after refused delete: %v", err)
			}
			rig.verifyPeerSeesAllExpected(ctx)
		})
	}
}

// ---------------------------------------------------------------------------
// 5. WORKSPACE_DELETED lifecycle (via SyncNow/background AND via Watch stream)
// ---------------------------------------------------------------------------

func TestHouseholdSyncWorkspaceDeletedLifecycleAndWatch(t *testing.T) {
	t.Run("via SyncNow halts auto-sync, cancels timers, blocks listener restart, keeps data after StopSync", func(t *testing.T) {
		ctx := t.Context()
		rig := newModelRig(t, "My Family")
		rig.addLocalEdit(ctx, "base")
		watchStream := rig.startSync(ctx)

		// Queue an edit so a debounced timer is armed AND outbox/unsent is non-empty.
		rig.addLocalEdit(ctx, "before-delete")
		if rig.sched.count() == 0 {
			t.Fatal("expected debounced sync timer to be armed before delete")
		}

		// Remote server deletes the workspace.
		rig.tab.mu.Lock()
		rig.tab.deleted = true
		rig.tab.mu.Unlock()

		if err := rig.syncer.SyncNow(ctx); !errors.Is(err, syncengine.ErrWorkspaceDeleted) {
			t.Fatalf("SyncNow err = %v, want ErrWorkspaceDeleted", err)
		}

		// Watch stream must stop immediately.
		waitFor(t, "watch stream stopped on WORKSPACE_DELETED", func() bool {
			return watchStream.closed.Load() && rig.activeW.Load() == 0
		})

		// SyncStatus shows SyncFailed + ProblemWorkspaceDeleted and preserves queued Waiting count.
		st, err := rig.syncer.SyncStatus(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if st.State != settings.SyncFailed || st.Reason != settings.ProblemWorkspaceDeleted {
			t.Fatalf("SyncStatus = %+v, want SyncFailed with ProblemWorkspaceDeleted", st)
		}
		if st.Waiting == 0 {
			t.Fatalf("WORKSPACE_DELETED silently dropped waiting queue: %+v", st)
		}

		// Record RPC & Watch counts: subsequent timers, edits, and resume triggers must cause ZERO retry storm!
		rpcsBefore := rig.tab.rpcCalls.Load()
		opensBefore := rig.openCount.Load()

		// Draining any previously-armed timer must NOT issue an RPC.
		rig.sched.drain()
		// New local edit must persist locally but NOT schedule auto-sync or call server.
		rig.addLocalEdit(ctx, "while-deleted")
		// Every lifecycle resume trigger must NOT schedule auto-sync or re-open Watch!
		rig.syncer.NotifyOffline()
		rig.syncer.NotifyOnline()
		rig.syncer.NotifyVisible()
		rig.syncer.NotifyUnlocked()
		rig.syncer.NotifyAuthChanged()
		rig.sched.drain()

		if got := rig.tab.rpcCalls.Load(); got != rpcsBefore {
			t.Fatalf("retry storm after WORKSPACE_DELETED: RPC calls %d -> %d", rpcsBefore, got)
		}
		if got := rig.openCount.Load(); got != opensBefore {
			t.Fatalf("watch stream reopened after WORKSPACE_DELETED: opens %d -> %d", opensBefore, got)
		}
		if rig.sched.count() != 0 {
			t.Fatalf("new background sync scheduled after WORKSPACE_DELETED: %d", rig.sched.count())
		}

		// Turn Off Sync (StopSync): sync stops, reason clears, ALL local data stays intact and editable.
		if err := rig.syncer.StopSync(ctx); err != nil {
			t.Fatalf("StopSync after WORKSPACE_DELETED: %v", err)
		}
		if rig.syncer.Syncing() {
			t.Fatal("Syncing() = true after StopSync")
		}
		afterStop, err := rig.syncer.SyncStatus(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if afterStop.State == settings.SyncFailed || afterStop.Reason != "" {
			t.Fatalf("after StopSync status = %+v, want cleared failure/reason", afterStop)
		}
		rig.assertAllLocalDataIntact()

		// User can continue editing locally after Turn Off Sync.
		rig.addLocalEdit(ctx, "after-stop")
		rig.assertAllLocalDataIntact()
	})

	t.Run("via Watch stream immediately halts auto-sync and surfaces reason", func(t *testing.T) {
		ctx := t.Context()
		rig := newModelRig(t, "My Family")
		rig.addLocalEdit(ctx, "base")
		watchStream := rig.startSync(ctx)

		// Server deletes workspace and pushes WORKSPACE_DELETED on the active Watch stream.
		rig.tab.mu.Lock()
		rig.tab.deleted = true
		rig.tab.mu.Unlock()
		watchStream.Fail(&rpcprotocol.Error{
			Code:    "FailedPrecondition",
			Reason:  "WORKSPACE_DELETED",
			Message: "workspace has been deleted",
		})

		waitFor(t, "watch closed and status notified on WORKSPACE_DELETED", func() bool {
			return rig.activeW.Load() == 0 && rig.obs.has("sync.status")
		})

		st, err := rig.syncer.SyncStatus(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if st.State != settings.SyncFailed || st.Reason != settings.ProblemWorkspaceDeleted {
			t.Fatalf("SyncStatus after watch WORKSPACE_DELETED = %+v, want SyncFailed + ProblemWorkspaceDeleted", st)
		}

		// Edits and lifecycle resume triggers must cause ZERO RPCs and ZERO Watch re-opens.
		rpcsBefore := rig.tab.rpcCalls.Load()
		opensBefore := rig.openCount.Load()

		rig.addLocalEdit(ctx, "after-watch-delete")
		rig.syncer.NotifyOffline()
		rig.syncer.NotifyOnline()
		rig.syncer.NotifyVisible()
		rig.syncer.NotifyUnlocked()
		rig.syncer.NotifyAuthChanged()
		rig.sched.drain()

		if got := rig.tab.rpcCalls.Load(); got != rpcsBefore {
			t.Fatalf("RPC fired after watch WORKSPACE_DELETED: %d -> %d", rpcsBefore, got)
		}
		if got := rig.openCount.Load(); got != opensBefore {
			t.Fatalf("watch reopened after watch WORKSPACE_DELETED: %d -> %d", opensBefore, got)
		}

		// Turn Off Sync leaves all local data intact.
		if err := rig.syncer.StopSync(ctx); err != nil {
			t.Fatalf("StopSync: %v", err)
		}
		rig.assertAllLocalDataIntact()
	})
}

// ---------------------------------------------------------------------------
// 6. Randomized model-walking interleavings against real internal/websync/
// ---------------------------------------------------------------------------

func TestHouseholdSyncModelWalkRandomInterleavings(t *testing.T) {
	writeErrs := []error{
		&rpcprotocol.Error{Code: "Aborted", Message: "conflict"},
		&rpcprotocol.Error{Code: "FailedPrecondition", Message: "precondition failed"},
		&rpcprotocol.Error{Code: "PermissionDenied", Message: "access denied"},
		&rpcprotocol.Error{Code: "Internal", Message: "internal error"},
		&rpcprotocol.Error{Code: "Unavailable", Message: "unavailable", MayHaveApplied: true},
	}

	for seed := uint64(1); seed <= 24; seed++ {
		t.Run(fmt.Sprintf("seed-%02d", seed), func(t *testing.T) {
			ctx := t.Context()
			rng := rand.New(rand.NewPCG(seed, seed*7919+13))
			rig := newModelRig(t, "Family")
			rig.addLocalEdit(ctx, "seed")
			curWatch := rig.startSync(ctx)

			var (
				syncEnabled   = true
				stoppedByUser = false
				serverDeleted = false
				haltedDeleted = false
			)

			checkModelInvariants := func(step int, action string) {
				t.Helper()
				// 1. LocalDataAlwaysIntact
				rig.assertAllLocalDataIntact()

				// 2. SyncStateConsistent
				if rig.syncer.Syncing() != syncEnabled {
					t.Fatalf("step %d (%s): Syncing()=%v, want %v", step, action, rig.syncer.Syncing(), syncEnabled)
				}

				// 3. DeletedReasonShown & NoRetryStormAfterDeleted & NoListenerAfterDeleted
				st, err := rig.syncer.SyncStatus(ctx)
				if err != nil {
					t.Fatalf("step %d (%s): SyncStatus: %v", step, action, err)
				}
				if haltedDeleted && !stoppedByUser {
					if st.State != settings.SyncFailed || st.Reason != settings.ProblemWorkspaceDeleted {
						t.Fatalf("step %d (%s): status=%+v, want SyncFailed + ProblemWorkspaceDeleted", step, action, st)
					}
					if rig.activeW.Load() != 0 {
						t.Fatalf("step %d (%s): active watch count=%d while haltedDeleted", step, action, rig.activeW.Load())
					}
					if rig.sched.count() != 0 {
						t.Fatalf("step %d (%s): scheduled sync count=%d while haltedDeleted", step, action, rig.sched.count())
					}
				}
				if stoppedByUser && st.Reason == settings.ProblemWorkspaceDeleted {
					t.Fatalf("step %d (%s): stale ProblemWorkspaceDeleted after StopSync/Delete", step, action)
				}
			}

			for step := range 22 {
				var action string
				switch rng.IntN(8) {
				case 0, 1: // LocalEdit
					action = "LocalEdit"
					rpcsBefore := rig.tab.rpcCalls.Load()
					rig.addLocalEdit(ctx, fmt.Sprintf("s%d", step))
					if haltedDeleted && rig.tab.rpcCalls.Load() != rpcsBefore {
						t.Fatalf("step %d: LocalEdit caused RPC while haltedDeleted", step)
					}

				case 2: // SyncNow with optional write refusal and optional concurrent edit
					if !syncEnabled || haltedDeleted {
						continue
					}
					refuse := !serverDeleted && rng.IntN(2) == 0
					concurrent := rng.IntN(2) == 0
					action = fmt.Sprintf("SyncNow(refuse=%v,concurrent=%v)", refuse, concurrent)
					if refuse {
						rig.tab.mu.Lock()
						rig.tab.writeRefuse = writeErrs[rng.IntN(len(writeErrs))]
						rig.tab.mu.Unlock()
					}
					var fired atomic.Bool
					if concurrent {
						rig.tab.mu.Lock()
						rig.tab.onRPC = func(method string) {
							if method == backendrpc.MethodBlobSyncAppendChanges && fired.CompareAndSwap(false, true) {
								rig.addLocalEdit(ctx, fmt.Sprintf("cw%d", step))
							}
						}
						rig.tab.mu.Unlock()
					}
					err := rig.syncer.SyncNow(ctx)
					rig.tab.mu.Lock()
					rig.tab.writeRefuse = nil
					rig.tab.onRPC = nil
					rig.tab.mu.Unlock()

					if serverDeleted {
						if !errors.Is(err, syncengine.ErrWorkspaceDeleted) {
							t.Fatalf("step %d: SyncNow on deleted server err=%v, want ErrWorkspaceDeleted", step, err)
						}
						haltedDeleted = true
						waitFor(t, "watch closed after SyncNow WORKSPACE_DELETED", func() bool {
							return rig.activeW.Load() == 0
						})
						// Any timer queued before WORKSPACE_DELETED must be inert (0 RPCs) when drained.
						rpcsAtHalt := rig.tab.rpcCalls.Load()
						rig.sched.drain()
						if rig.tab.rpcCalls.Load() != rpcsAtHalt {
							t.Fatalf("step %d: pre-delete timer fired RPC after SyncNow WORKSPACE_DELETED", step)
						}
					} else if refuse && err != nil {
						// Refused write must preserve outbox.
						st, sErr := rig.syncer.SyncStatus(ctx)
						if sErr != nil || st.Waiting == 0 {
							t.Fatalf("step %d: refused write dropped waiting queue: status=%+v err=%v", step, st, sErr)
						}
					} else if !refuse && err != nil {
						t.Fatalf("step %d: unexpected SyncNow err=%v", step, err)
					}

				case 3: // Drain scheduled background sync
					action = "BackgroundSync"
					rpcsBefore := rig.tab.rpcCalls.Load()
					rig.sched.drain()
					if haltedDeleted && rig.tab.rpcCalls.Load() != rpcsBefore {
						t.Fatalf("step %d: background sync fired RPC after haltedDeleted", step)
					}
					if serverDeleted && !haltedDeleted && syncEnabled && rig.tab.rpcCalls.Load() > rpcsBefore {
						// Background sync hit WORKSPACE_DELETED.
						st, _ := rig.syncer.SyncStatus(ctx)
						if st.Reason == settings.ProblemWorkspaceDeleted {
							haltedDeleted = true
							waitFor(t, "watch closed after bg WORKSPACE_DELETED", func() bool {
								return rig.activeW.Load() == 0
							})
						}
					}

				case 4: // DeleteServerCopy (refused with concurrent edit, OR accepted)
					if !syncEnabled || haltedDeleted || serverDeleted {
						continue
					}
					refuseDel := rng.IntN(3) != 0 // 2/3 refused, 1/3 accepted
					action = fmt.Sprintf("DeleteServerCopy(refuse=%v)", refuseDel)
					var fired atomic.Bool
					rig.tab.mu.Lock()
					if refuseDel {
						rig.tab.deleteRefuse = writeErrs[rng.IntN(len(writeErrs))]
					}
					rig.tab.onRPC = func(method string) {
						if method == backendrpc.MethodBlobSyncDelete && fired.CompareAndSwap(false, true) {
							if rig.persistedEnabled() {
								t.Errorf("step %d: sync still enabled on disk during DeleteServerCopy", step)
							}
							if refuseDel {
								rig.addLocalEdit(ctx, fmt.Sprintf("cd%d", step))
							}
						}
					}
					rig.tab.mu.Unlock()

					err := rig.syncer.DeleteServerCopy(ctx, "Family")
					rig.tab.mu.Lock()
					rig.tab.deleteRefuse = nil
					rig.tab.onRPC = nil
					rig.tab.mu.Unlock()

					if refuseDel {
						if err == nil {
							t.Fatalf("step %d: refused DeleteServerCopy succeeded", step)
						}
						// Must roll back and keep concurrent edit queued.
						if !rig.syncer.Syncing() {
							t.Fatalf("step %d: DeleteServerCopy did not restore Syncing()", step)
						}
						st, _ := rig.syncer.SyncStatus(ctx)
						if st.Waiting == 0 {
							t.Fatalf("step %d: refused DeleteServerCopy lost in-flight edit (Waiting=0)", step)
						}
						curWatch = waitStream(t, rig.openCh)
					} else {
						if err != nil {
							t.Fatalf("step %d: accepted DeleteServerCopy err=%v", step, err)
						}
						syncEnabled = false
						stoppedByUser = true
						serverDeleted = true
					}

				case 5: // RemoteDeleteWorkspace (optionally via Watch stream)
					if serverDeleted || stoppedByUser {
						continue
					}
					action = "RemoteDeleteWorkspace"
					serverDeleted = true
					rig.tab.mu.Lock()
					rig.tab.deleted = true
					rig.tab.mu.Unlock()
					if rng.IntN(2) == 0 && curWatch != nil && !curWatch.closed.Load() {
						curWatch.Fail(&rpcprotocol.Error{
							Code:    "FailedPrecondition",
							Reason:  "WORKSPACE_DELETED",
							Message: "workspace has been deleted",
						})
						haltedDeleted = true
						waitFor(t, "watch closed on remote delete", func() bool {
							return rig.activeW.Load() == 0
						})
						waitFor(t, "status marked WORKSPACE_DELETED from watch", func() bool {
							st, err := rig.syncer.SyncStatus(ctx)
							return err == nil && st.Reason == settings.ProblemWorkspaceDeleted
						})
						// Any timer queued before watch WORKSPACE_DELETED must be inert (0 RPCs) when drained.
						rpcsAtHalt := rig.tab.rpcCalls.Load()
						rig.sched.drain()
						if rig.tab.rpcCalls.Load() != rpcsAtHalt {
							t.Fatalf("step %d: pre-delete timer fired RPC after watch WORKSPACE_DELETED", step)
						}
					}

				case 6: // Lifecycle triggers (Offline/Online, Visible, Unlocked, AuthChanged)
					action = "LifecycleTriggers"
					rpcsBefore := rig.tab.rpcCalls.Load()
					opensBefore := rig.openCount.Load()
					rig.syncer.NotifyOffline()
					rig.syncer.NotifyOnline()
					rig.syncer.NotifyVisible()
					rig.syncer.NotifyUnlocked()
					rig.syncer.NotifyAuthChanged()
					if haltedDeleted {
						if rig.openCount.Load() != opensBefore {
							t.Fatalf("step %d: lifecycle triggers reopened watch while haltedDeleted", step)
						}
						if rig.tab.rpcCalls.Load() != rpcsBefore {
							t.Fatalf("step %d: lifecycle triggers fired RPC while haltedDeleted", step)
						}
					}

				case 7: // StopSync ("Turn Off Sync")
					if !syncEnabled {
						continue
					}
					// Only stop early if already haltedDeleted or near end of walk.
					if !haltedDeleted && step < 14 {
						continue
					}
					action = "StopSync"
					if err := rig.syncer.StopSync(ctx); err != nil {
						t.Fatalf("step %d: StopSync: %v", step, err)
					}
					syncEnabled = false
					stoppedByUser = true
					haltedDeleted = false
				}

				checkModelInvariants(step, action)
			}

			// Final convergence check: if sync is still active and server was not deleted,
			// SyncNow must converge every single local edit onto a joining peer!
			if syncEnabled && !serverDeleted && !stoppedByUser {
				if err := rig.syncer.SyncNow(ctx); err != nil {
					t.Fatalf("final SyncNow: %v", err)
				}
				rig.verifyPeerSeesAllExpected(ctx)
			}
		})
	}
}
