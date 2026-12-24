// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package websync_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/backendrpc"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/server"
	"github.com/monstercameron/CashFlux/internal/serverlink"
	"github.com/monstercameron/CashFlux/internal/websync"
)

type stubLock struct {
	locked   atomic.Bool
	passcode string
}

func (l *stubLock) LockStatus(context.Context) (settings.LockStatus, error) {
	return settings.LockStatus{On: true}, nil
}
func (l *stubLock) Locked() bool { return l.locked.Load() }
func (l *stubLock) Unlock(_ context.Context, code string) error {
	if code != l.passcode {
		return errors.New("wrong")
	}
	l.locked.Store(false)
	return nil
}
func (l *stubLock) Verify(_ context.Context, code string) error {
	if code != l.passcode {
		return errors.New("wrong")
	}
	return nil
}
func (l *stubLock) Open([]byte) ([]byte, error) { return nil, errors.New("unused") }

type countingBoxCipher struct {
	realBoxCipher
	opens atomic.Int32
}

func (c *countingBoxCipher) Open(closed []byte, passcode string) ([]byte, error) {
	c.opens.Add(1)
	return c.realBoxCipher.Open(closed, passcode)
}

type spyWireCaller struct {
	next        serverlink.Caller
	listCalls   atomic.Int32
	putCalls    atomic.Int32
	deleteCalls atomic.Int32
	failNextPut atomic.Bool
}

func (s *spyWireCaller) Invoke(ctx context.Context, endpoint, token, method string, req, resp any) error {
	switch method {
	case backendrpc.MethodBlobSyncListWorkspaces:
		s.listCalls.Add(1)
	case backendrpc.MethodBlobSyncPutWorkspace:
		s.putCalls.Add(1)
		if s.failNextPut.CompareAndSwap(true, false) {
			return errors.New("injected put failure")
		}
	case backendrpc.MethodSyncDeleteWorkspace:
		s.deleteCalls.Add(1)
	}
	return s.next.Invoke(ctx, endpoint, token, method, req, resp)
}

func (s *spyWireCaller) InvokeWithBinaryRequest(ctx context.Context, e, t, m string, req, resp any, f []byte) error {
	return s.next.InvokeWithBinaryRequest(ctx, e, t, m, req, resp, f)
}
func (s *spyWireCaller) InvokeWithBinaryResponse(ctx context.Context, e, t, m string, req, resp any) ([]byte, error) {
	return s.next.InvokeWithBinaryResponse(ctx, e, t, m, req, resp)
}
func (s *spyWireCaller) UploadBlob(ctx context.Context, e, t, m string, h, resp any, f []byte) error {
	return s.next.UploadBlob(ctx, e, t, m, h, resp, f)
}
func (s *spyWireCaller) DownloadBlob(ctx context.Context, e, t, m string, req any) ([]byte, error) {
	return s.next.DownloadBlob(ctx, e, t, m, req)
}
func (s *spyWireCaller) Stream(ctx context.Context, e, t, m string, req any) (serverlink.Events, error) {
	return s.next.Stream(ctx, e, t, m, req)
}

func newWireLabelServer(t *testing.T) (*realSyncServer, *spyWireCaller) {
	t.Helper()
	st, err := server.OpenStore(filepath.Join(t.TempDir(), "labels.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	cfg := server.Config{
		AuthMode:         "token",
		Token:            "label-rules-tok",
		SessionKey:       "label-rules-session-key-0123456789",
		RegistrationOpen: true,
		AppOrigin:        "*",
		DataDir:          t.TempDir(),
	}
	frame, handler, err := server.NewServer(cfg, st)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = frame.Shutdown(ctx)
	})
	secure := httptest.NewTLSServer(handler)
	t.Cleanup(secure.Close)
	spy := &spyWireCaller{
		next: serverlink.Wire(serverlink.WithTransport(originRT{
			page: "https://app.example",
			next: secure.Client().Transport,
		})),
	}
	return &realSyncServer{
		t:      t,
		store:  st,
		secure: secure,
		calls:  &realGRPCaller{endpoint: secure.URL, wire: spy},
	}, spy
}

func waitForHouseholdName(t *testing.T, ctx context.Context, syncer *websync.Sync, want string) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		st, _ := syncer.SyncStatus(ctx)
		if len(st.Households) == 1 && st.Households[0].Name == want {
			return
		}
		time.Sleep(15 * time.Millisecond)
	}
	st, _ := syncer.SyncStatus(ctx)
	t.Fatalf("timed out waiting for household %q, got %+v", want, st.Households)
}

func TestLabelRulesMultiDeviceRenameAndNoChurn(t *testing.T) {
	ctx := t.Context()
	srv, spy := newWireLabelServer(t)

	devA := newRealDeviceRig(t, srv, "dev-lbl-a", true)
	renameActiveBook(t, devA, "Smiths")
	putTestAccount(t, devA.app, "acc-1", "Main", 10000, "USD")
	if err := devA.syncer.FindServer(ctx, srv.secure.URL); err != nil {
		t.Fatal(err)
	}
	if err := devA.syncer.SignIn(ctx, settings.SignInDraft{Name: "smith", Password: realPassword, New: true}); err != nil {
		t.Fatal(err)
	}
	if err := devA.syncer.Unlock(ctx, realPasscode); err != nil {
		t.Fatal(err)
	}
	if err := devA.syncer.StartSync(ctx, ""); err != nil {
		t.Fatal(err)
	}

	// Device B has a different local name ("Casa") and joins "Smiths".
	devB := newRealDeviceRig(t, srv, "dev-lbl-b", true)
	renameActiveBook(t, devB, "Casa")
	if err := devB.syncer.FindServer(ctx, srv.secure.URL); err != nil {
		t.Fatal(err)
	}
	if err := devB.syncer.SignIn(ctx, settings.SignInDraft{Name: "smith", Password: realPassword}); err != nil {
		t.Fatal(err)
	}
	if err := devB.syncer.Unlock(ctx, realPasscode); err != nil {
		t.Fatal(err)
	}
	list := waitServerHouseholds(t, ctx, devB)
	if len(list) != 1 || list[0].Name != "Smiths" {
		t.Fatalf("before join list = %+v, want Smiths", list)
	}
	if err := devB.syncer.StartSync(ctx, list[0].ID); err != nil {
		t.Fatal(err)
	}

	// Ten syncs on each device must leave the server name "Smiths" and not call ListWorkspaces.
	putsBefore := spy.putCalls.Load()
	listsBefore := spy.listCalls.Load()
	for range 10 {
		if err := devA.syncer.SyncNow(ctx); err != nil {
			t.Fatal(err)
		}
		if err := devB.syncer.SyncNow(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if got := spy.putCalls.Load() - putsBefore; got != 0 {
		t.Errorf("10 syncs each sent %d PutWorkspace calls, want 0", got)
	}
	if got := spy.listCalls.Load() - listsBefore; got != 0 {
		t.Errorf("10 syncs each with agreed names sent %d ListWorkspaces calls, want 0", got)
	}

	// Verify server still opens to "Smiths" on a fresh device C.
	devC := newRealDeviceRig(t, srv, "dev-lbl-c", true)
	if err := devC.syncer.FindServer(ctx, srv.secure.URL); err != nil {
		t.Fatal(err)
	}
	if err := devC.syncer.SignIn(ctx, settings.SignInDraft{Name: "smith", Password: realPassword}); err != nil {
		t.Fatal(err)
	}
	if err := devC.syncer.Unlock(ctx, realPasscode); err != nil {
		t.Fatal(err)
	}
	gotC := waitServerHouseholds(t, ctx, devC)
	if len(gotC) != 1 || gotC[0].Name != "Smiths" {
		t.Fatalf("after 10 syncs each, devC saw %+v, want Smiths", gotC)
	}

	// Rename on A, fail the first put, restart A's Sync before syncing, then sync: rename arrives on C.
	renameActiveBook(t, devA, "Smiths New")
	devA.syncer.Close()
	restartedA := websync.New(websync.Options{
		App: devA.app, Tab: devA.tab, Drawer: devA.place, Lock: devA.lck, Cipher: realBoxCipher{},
		Household: devA.dev, Save: devA.keeper.Save, Alone: devA.keeper.Alone,
		AllowUpload: true, DeviceID: "dev-lbl-a", After: func(time.Duration, func()) {},
	})
	defer restartedA.Close()
	if err := restartedA.Unlock(ctx, realPasscode); err != nil {
		t.Fatal(err)
	}
	spy.failNextPut.Store(true)
	if err := restartedA.SyncNow(ctx); err != nil {
		t.Fatal(err)
	}
	// Retry on next sync must succeed.
	if err := restartedA.SyncNow(ctx); err != nil {
		t.Fatal(err)
	}
	devC.syncer.Close()
	devC2 := websync.New(websync.Options{
		App: devC.app, Tab: devC.tab, Drawer: devC.place, Lock: devC.lck, Cipher: realBoxCipher{},
		AllowUpload: true, DeviceID: "dev-lbl-c", After: func(time.Duration, func()) {},
	})
	defer devC2.Close()
	if err := devC2.Unlock(ctx, realPasscode); err != nil {
		t.Fatal(err)
	}
	waitForHouseholdName(t, ctx, devC2, "Smiths New")

	// DeleteServerCopy must not call MethodSyncDeleteWorkspace and must remove household from list.
	delBefore := spy.deleteCalls.Load()
	if err := restartedA.DeleteServerCopy(ctx, "Smiths New"); err != nil {
		t.Fatalf("DeleteServerCopy: %v", err)
	}
	if spy.deleteCalls.Load() != delBefore {
		t.Errorf("DeleteServerCopy called deprecated MethodSyncDeleteWorkspace")
	}
	var lr backendrpc.ListSealedWorkspacesResponse
	if err := (serverlink.Calls{Door: devC.tab}).Invoke(ctx, devC.tab.Who(), backendrpc.MethodBlobSyncListWorkspaces, backendrpc.ListSealedWorkspacesRequest{}, &lr); err != nil {
		t.Fatal(err)
	}
	if len(lr.Workspaces) != 0 {
		t.Fatalf("after DeleteServerCopy, ListWorkspaces = %+v, want empty", lr.Workspaces)
	}
}

func TestLabelRulesLegacyAndUpgradeAndWrongPasscode(t *testing.T) {
	ctx := t.Context()
	srv, spy := newWireLabelServer(t)

	// 1. Legacy state with no agreedLabelName must adopt current local name and write nothing.
	devA := newRealDeviceRig(t, srv, "dev-leg-a", true)
	renameActiveBook(t, devA, "Original")
	if err := devA.syncer.FindServer(ctx, srv.secure.URL); err != nil {
		t.Fatal(err)
	}
	if err := devA.syncer.SignIn(ctx, settings.SignInDraft{Name: "legacyuser", Password: realPassword, New: true}); err != nil {
		t.Fatal(err)
	}
	if err := devA.syncer.Unlock(ctx, realPasscode); err != nil {
		t.Fatal(err)
	}
	if err := devA.syncer.StartSync(ctx, ""); err != nil {
		t.Fatal(err)
	}

	// Simulate an upgraded client whose persisted state lacks agreedLabelName.
	rawState, err := devA.place.Get("cashflux:websync-state:default")
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal([]byte(rawState), &m); err != nil {
		t.Fatal(err)
	}
	delete(m, "agreedLabelName")
	wsID := m["workspaceId"].(string)
	cleaned, _ := json.Marshal(m)
	if err := devA.place.Set(map[string]string{"cashflux:websync-state:default": string(cleaned)}); err != nil {
		t.Fatal(err)
	}
	renameActiveBook(t, devA, "DifferentLocal")
	devA.syncer.Close()

	putsBefore := spy.putCalls.Load()
	upgraded := websync.New(websync.Options{
		App: devA.app, Tab: devA.tab, Drawer: devA.place, Lock: devA.lck, Cipher: realBoxCipher{},
		Household: devA.dev, Save: devA.keeper.Save, Alone: devA.keeper.Alone,
		AllowUpload: true, DeviceID: "dev-leg-a", After: func(time.Duration, func()) {},
	})
	defer upgraded.Close()
	if err := upgraded.Unlock(ctx, realPasscode); err != nil {
		t.Fatal(err)
	}
	if err := upgraded.SyncNow(ctx); err != nil {
		t.Fatal(err)
	}
	if spy.putCalls.Load() != putsBefore {
		t.Fatalf("upgraded state without agreedLabelName wrote %d PutWorkspace calls, want 0", spy.putCalls.Load()-putsBefore)
	}

	// 2. Legacy server row with oldName is sealed using oldName even when local name != "Household".
	user, _, ok, err := srv.store.GetLocalUserByUsername("legacyuser")
	if err != nil || !ok {
		t.Fatalf("GetLocalUserByUsername: ok=%v err=%v", ok, err)
	}
	if err := srv.store.PutWorkspace(server.Workspace{
		ID: "ws-old", UserID: user.ID, Name: "PreSealName", Color: "#334455", Version: 1, UpdatedAt: time.Now().UTC(),
	}); err != nil {
		t.Fatal(err)
	}
	devOld := newRealDeviceRig(t, srv, "dev-old", true)
	renameActiveBook(t, devOld, "NonDefaultLocal")
	if err := devOld.syncer.FindServer(ctx, srv.secure.URL); err != nil {
		t.Fatal(err)
	}
	if err := devOld.syncer.SignIn(ctx, settings.SignInDraft{Name: "legacyuser", Password: realPassword}); err != nil {
		t.Fatal(err)
	}
	if err := devOld.syncer.Unlock(ctx, realPasscode); err != nil {
		t.Fatal(err)
	}
	if err := devOld.syncer.StartSync(ctx, "ws-old"); err != nil {
		t.Fatal(err)
	}
	wsRow, ok, err := srv.store.GetWorkspace(user.ID, "ws-old")
	if err != nil || !ok || wsRow.Name != "" || wsRow.Color != "" || len(wsRow.Label) == 0 {
		t.Fatalf("legacy row was not sealed and blanked: %+v ok=%v err=%v", wsRow, ok, err)
	}
	openedPlain, err := (realBoxCipher{}).Open(wsRow.Label, realPasscode)
	if err != nil || !strings.Contains(string(openedPlain), `"PreSealName"`) {
		t.Fatalf("legacy oldName was not preserved when sealing: %q err=%v", openedPlain, err)
	}

	// 3. Wrong passcode writes nothing.
	devWrong := newRealDeviceRig(t, srv, "dev-wrong-code", true)
	renameActiveBook(t, devWrong, "WrongOverwrite")
	if err := devWrong.lck.SetPasscode(ctx, settings.PasscodeDraft{Old: realPasscode, New: "wrong code 123"}); err != nil {
		t.Fatal(err)
	}
	if err := devWrong.syncer.FindServer(ctx, srv.secure.URL); err != nil {
		t.Fatal(err)
	}
	if err := devWrong.syncer.SignIn(ctx, settings.SignInDraft{Name: "legacyuser", Password: realPassword}); err != nil {
		t.Fatal(err)
	}
	putsBeforeWrong := spy.putCalls.Load()
	_ = devWrong.syncer.StartSync(ctx, wsID)
	if spy.putCalls.Load() != putsBeforeWrong {
		t.Fatalf("wrong passcode wrote %d PutWorkspace calls, want 0", spy.putCalls.Load()-putsBeforeWrong)
	}

	// 4. Passcode changed: label sealed with earlier passcode cannot be opened;
	// after sync succeeds with new passcode, non-default local name replaces it.
	oldSealed, _ := (realBoxCipher{}).Close([]byte(`{"name":"OldCodeHome"}`), "earlier passcode")
	if _, err := srv.store.PutSealedWorkspace(user.ID, "ws-old", "dev-old", oldSealed, time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	devOld.syncer.ForgetPasscode()
	if err := devOld.syncer.Unlock(ctx, realPasscode); err != nil {
		t.Fatal(err)
	}
	if err := devOld.syncer.SyncNow(ctx); err != nil {
		t.Fatal(err)
	}
	wsRowAfter, _, _ := srv.store.GetWorkspace(user.ID, "ws-old")
	plainAfter, err := (realBoxCipher{}).Open(wsRowAfter.Label, realPasscode)
	if err != nil || !strings.Contains(string(plainAfter), `"NonDefaultLocal"`) {
		t.Fatalf("expected unreadable label to be re-sealed with NonDefaultLocal after successful sync, got %q err=%v", plainAfter, err)
	}
}

// newSyncOver is a Sync over the parts of a rig with another lock.
func newSyncOver(rig *realDeviceRig, lck *stubLock) *websync.Sync {
	return websync.New(websync.Options{
		App: rig.app, Tab: rig.tab, Drawer: rig.place, Lock: lck, Cipher: &countingBoxCipher{},
		AllowUpload: true, DeviceID: "dev-other-lock", After: func(time.Duration, func()) {},
	})
}

func TestLabelCacheCountsCipherCallsAndClearsOnLock(t *testing.T) {
	ctx := t.Context()
	srv, _ := newWireLabelServer(t)

	devA := newRealDeviceRig(t, srv, "dev-cache-a", true)
	renameActiveBook(t, devA, "Cached Home")
	if err := devA.syncer.FindServer(ctx, srv.secure.URL); err != nil {
		t.Fatal(err)
	}
	if err := devA.syncer.SignIn(ctx, settings.SignInDraft{Name: "cacher", Password: realPassword, New: true}); err != nil {
		t.Fatal(err)
	}
	if err := devA.syncer.Unlock(ctx, realPasscode); err != nil {
		t.Fatal(err)
	}
	if err := devA.syncer.StartSync(ctx, ""); err != nil {
		t.Fatal(err)
	}

	devB := newRealDeviceRig(t, srv, "dev-cache-b", true)
	lck := &stubLock{passcode: realPasscode}
	counter := &countingBoxCipher{}
	cacheSync := websync.New(websync.Options{
		App: devB.app, Tab: devB.tab, Drawer: devB.place, Lock: lck, Cipher: counter,
		AllowUpload: true, DeviceID: "dev-cache-b", After: func(time.Duration, func()) {},
	})
	defer cacheSync.Close()
	if err := cacheSync.FindServer(ctx, srv.secure.URL); err != nil {
		t.Fatal(err)
	}
	if err := cacheSync.SignIn(ctx, settings.SignInDraft{Name: "cacher", Password: realPassword}); err != nil {
		t.Fatal(err)
	}
	if err := cacheSync.Unlock(ctx, realPasscode); err != nil {
		t.Fatal(err)
	}
	// First listing decrypts once.
	waitForHouseholdName(t, ctx, cacheSync, "Cached Home")
	if got := counter.opens.Load(); got != 1 {
		t.Fatalf("first open count = %d, want 1", got)
	}
	// Repeated SyncStatus does not re-open.
	for range 3 {
		st, _ := cacheSync.SyncStatus(ctx)
		if len(st.Households) != 1 || st.Households[0].Name != "Cached Home" {
			t.Fatalf("cached status = %+v", st.Households)
		}
	}
	if got := counter.opens.Load(); got != 1 {
		t.Fatalf("repeated SyncStatus opened label %d times, want 1", got)
	}

	// Unreadable label is also cached (1 Decrypt call) until passcode changes.
	user, _, _, _ := srv.store.GetLocalUserByUsername("cacher")
	badLabel, _ := (realBoxCipher{}).Close([]byte(`{"name":"Other"}`), "different-passcode")
	if _, err := srv.store.PutSealedWorkspace(user.ID, "ws-unreadable", "dev", badLabel, time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	// Trigger fresh Unlock with same passcode -> clears cache once, opens both once.
	cacheSync.ForgetPasscode()
	if err := cacheSync.Unlock(ctx, realPasscode); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		st, _ := cacheSync.SyncStatus(ctx)
		if len(st.Households) == 2 {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	// 1 (earlier) + 2 (both labels once after ForgetPasscode+Unlock) = 3.
	if got := counter.opens.Load(); got != 3 {
		t.Fatalf("after refresh with readable+unreadable, open count = %d, want 3", got)
	}

	// Locking clears cached names immediately and hides them while locked.
	lck.locked.Store(true)
	cacheSync.ForgetPasscode()
	stLocked, _ := cacheSync.SyncStatus(ctx)
	for _, h := range stLocked.Households {
		if strings.TrimSpace(h.Name) != "" {
			t.Fatalf("locked SyncStatus leaked cached name %q", h.Name)
		}
	}
}
