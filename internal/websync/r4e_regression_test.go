// SPDX-License-Identifier: MIT

package websync_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/backendrpc"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/connection"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/rpcprotocol"
	"github.com/monstercameron/CashFlux/internal/syncengine"
	"github.com/monstercameron/CashFlux/internal/websync"
)

type hookDoor struct {
	connection.Tab
	onCall func(method string, body []byte)
}

func (h hookDoor) Send(ctx context.Context, who connection.Who, req connection.Request) (connection.Answer, error) {
	if h.onCall != nil {
		h.onCall(req.Path, req.Body)
	}
	return h.Tab.Send(ctx, who, req)
}

func TestRefusedDeleteServerCopyQueuesInFlightEdit(t *testing.T) {
	ctx := t.Context()
	srv := newUnitServer()
	baseTab := newUnitTab(srv)
	lck := &unitLock{on: true, passcode: "secret-pass"}
	drawer := newUnitDrawer("My Family")
	app, err := appstate.New(nil, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := app.PutAccount(makeAccount("acc-1", "Checking", 10000, "USD")); err != nil {
		t.Fatal(err)
	}
	editSaved := false
	tab := hookDoor{Tab: baseTab, onCall: func(method string, _ []byte) {
		if method == backendrpc.MethodBlobSyncDelete && !editSaved {
			editSaved = true
			// Simulate an edit saved while DeleteServerCopy is in flight (sync switched off locally).
			_ = app.PutAccount(makeAccount("acc-inflight", "In-Flight Savings", 55500, "USD"))
		}
	}}
	s := websync.New(websync.Options{
		App: app, Tab: tab, Drawer: drawer, Lock: lck, Cipher: unitCipher{},
		Copies: &unitCopies{}, AllowUpload: true, DeviceID: "dev-1",
		After: func(time.Duration, func()) {},
	})
	t.Cleanup(s.Close)

	_ = s.FindServer(ctx, "https://sync.example")
	_ = s.SignIn(ctx, settings.SignInDraft{Name: "ana", Password: "correct-horse-battery"})
	_ = s.Unlock(ctx, "secret-pass")
	if err := s.StartSync(ctx, ""); err != nil {
		t.Fatalf("StartSync: %v", err)
	}

	srv.failV2Delete = errors.New("server refused delete")
	if err := s.DeleteServerCopy(ctx, "My Family"); err == nil {
		t.Fatal("expected DeleteServerCopy to fail when server refuses")
	}
	if !editSaved {
		t.Fatal("in-flight edit hook never ran")
	}
	if !s.Syncing() {
		t.Fatal("expected sync to remain enabled after refused delete")
	}
	status, err := s.SyncStatus(ctx)
	if err != nil {
		t.Fatalf("SyncStatus: %v", err)
	}
	if status.Waiting == 0 {
		t.Fatalf("expected in-flight edit to be queued after refused delete, got Waiting=0 (%+v)", status)
	}

	appendsBefore := srv.appendCount.Load()
	if err := s.SyncNow(ctx); err != nil {
		t.Fatalf("SyncNow after refused delete: %v", err)
	}
	if srv.appendCount.Load() <= appendsBefore {
		t.Fatal("expected SyncNow to upload the queued in-flight edit")
	}
	afterStatus, err := s.SyncStatus(ctx)
	if err != nil {
		t.Fatalf("SyncStatus after SyncNow: %v", err)
	}
	if afterStatus.Waiting != 0 || afterStatus.State != settings.SyncDone {
		t.Fatalf("after SyncNow status = %+v, want SyncDone with 0 waiting", afterStatus)
	}
}

type deletingUnitTab struct {
	connection.Tab
	deleted bool
}

func (d *deletingUnitTab) Send(ctx context.Context, who connection.Who, req connection.Request) (connection.Answer, error) {
	if d.deleted && (req.Path == backendrpc.MethodBlobSyncListChanges || req.Path == backendrpc.MethodBlobSyncGetSnapshot || req.Path == backendrpc.MethodBlobSyncAppendChanges) {
		return connection.Answer{}, &rpcprotocol.Error{Code: "FailedPrecondition", Reason: "WORKSPACE_DELETED", Message: "workspace has been deleted"}
	}
	return d.Tab.Send(ctx, who, req)
}

func TestDeletedHouseholdStopsAutoSyncAndReportsReason(t *testing.T) {
	ctx := t.Context()
	srv := newUnitServer()
	delTab := &deletingUnitTab{Tab: newUnitTab(srv)}
	lck := &unitLock{on: true, passcode: "secret-pass"}
	drawer := newUnitDrawer("My Family")
	app, err := appstate.New(nil, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := app.PutAccount(makeAccount("acc-1", "Checking", 10000, "USD")); err != nil {
		t.Fatal(err)
	}
	s := websync.New(websync.Options{
		App: app, Tab: delTab, Drawer: drawer, Lock: lck, Cipher: unitCipher{},
		Copies: &unitCopies{}, AllowUpload: true, DeviceID: "dev-2",
		After: func(time.Duration, func()) {},
	})
	t.Cleanup(s.Close)

	_ = s.FindServer(ctx, "https://sync.example")
	_ = s.SignIn(ctx, settings.SignInDraft{Name: "ana", Password: "correct-horse-battery"})
	_ = s.Unlock(ctx, "secret-pass")
	if err := s.StartSync(ctx, ""); err != nil {
		t.Fatalf("StartSync: %v", err)
	}

	delTab.deleted = true
	if err := s.SyncNow(ctx); !errors.Is(err, syncengine.ErrWorkspaceDeleted) {
		t.Fatalf("SyncNow err = %v, want ErrWorkspaceDeleted", err)
	}
	st, err := s.SyncStatus(ctx)
	if err != nil {
		t.Fatalf("SyncStatus: %v", err)
	}
	if st.State != settings.SyncFailed || st.Reason != settings.ProblemWorkspaceDeleted {
		t.Fatalf("SyncStatus = %+v, want SyncFailed with Reason=%q", st, settings.ProblemWorkspaceDeleted)
	}
}

type signOutDeviceTab struct {
	connection.Tab
	lastRevoked string
	failErr     error
	devices     []connection.Device
}

func (s *signOutDeviceTab) SignOutDevice(_ context.Context, id string) error {
	if s.failErr != nil {
		return s.failErr
	}
	s.lastRevoked = id
	return nil
}

func (s *signOutDeviceTab) Devices(context.Context) ([]connection.Device, error) {
	return s.devices, nil
}

func TestSignOutDevice(t *testing.T) {
	ctx := t.Context()
	srv := newUnitServer()
	tab := &signOutDeviceTab{
		Tab:     newUnitTab(srv),
		devices: []connection.Device{{ID: "d1", Name: "Phone"}, {ID: "d2", Name: "Laptop"}},
	}
	s := websync.New(websync.Options{
		Tab: tab, Drawer: newUnitDrawer("Home"), AllowUpload: true, DeviceID: "d1",
		After: func(time.Duration, func()) {},
	})
	t.Cleanup(s.Close)

	if err := s.SignOutDevice(ctx, "  "); !errors.Is(err, kernel.ErrNotFound) {
		t.Fatalf("empty device id err = %v, want ErrNotFound", err)
	}
	tab.failErr = errors.New("revocation failed")
	if err := s.SignOutDevice(ctx, "d2"); err == nil {
		t.Fatal("expected error from SignOutDevice when tab fails")
	}
	tab.failErr = nil
	if err := s.SignOutDevice(ctx, "d2"); err != nil {
		t.Fatalf("SignOutDevice(d2): %v", err)
	}
	if tab.lastRevoked != "d2" {
		t.Fatalf("lastRevoked = %q, want d2", tab.lastRevoked)
	}
}
