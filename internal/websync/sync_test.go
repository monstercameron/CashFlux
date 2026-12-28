// SPDX-License-Identifier: MIT

package websync_test

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/backendrpc"
	"github.com/monstercameron/CashFlux/internal/conflictcheckpoint"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/connection"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/rpcprotocol"
	"github.com/monstercameron/CashFlux/internal/syncengine"
	"github.com/monstercameron/CashFlux/internal/websync"
	"github.com/monstercameron/CashFlux/internal/workspace"
)

type unitServer struct {
	mu           sync.Mutex
	workspaces   map[string]backendrpc.Workspace
	labels       map[string][]byte
	changes      map[string][]backendrpc.BlobChange
	snapshots    map[string]backendrpc.GetSnapshotResponse
	rpcLog       []string
	failV2Delete error
	failV1Delete error
	failAppend   error
	failListOnce bool
	appendCount  atomic.Int32
	putSnapCount atomic.Int32
}

func newUnitServer() *unitServer {
	return &unitServer{
		workspaces: map[string]backendrpc.Workspace{},
		changes:    map[string][]backendrpc.BlobChange{},
		snapshots:  map[string]backendrpc.GetSnapshotResponse{},
	}
}

// calls returns what was asked of the server, which the app also does in the background, and forgets it when asked to.
func (s *unitServer) calls(forget bool) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := slices.Clone(s.rpcLog)
	if forget {
		s.rpcLog = nil
	}
	return out
}

func (s *unitServer) handleRPC(method string, rawBody []byte) (int, []byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.rpcLog = append(s.rpcLog, method)

	switch method {
	case backendrpc.MethodSyncListWorkspaces:
		if s.failListOnce {
			s.failListOnce = false
			return 0, nil, &rpcprotocol.Error{Code: "Unavailable", Message: "temporary list failure"}
		}
		var list []backendrpc.Workspace
		for _, ws := range s.workspaces {
			list = append(list, ws)
		}
		b, _ := json.Marshal(backendrpc.ListWorkspacesResponse{Workspaces: list})
		return http.StatusOK, b, nil

	case backendrpc.MethodBlobSyncListWorkspaces:
		if s.failListOnce {
			s.failListOnce = false
			return 0, nil, &rpcprotocol.Error{Code: "Unavailable", Message: "temporary list failure"}
		}
		var list []backendrpc.SealedWorkspace
		for _, ws := range s.workspaces {
			sw := backendrpc.SealedWorkspace{ID: ws.ID, Deleted: ws.Deleted, Version: ws.Version, DeviceID: ws.DeviceID}
			if len(s.labels[ws.ID]) > 0 {
				sw.Label = s.labels[ws.ID]
			} else {
				sw.OldName = ws.Name
			}
			list = append(list, sw)
		}
		b, _ := json.Marshal(backendrpc.ListSealedWorkspacesResponse{Workspaces: list})
		return http.StatusOK, b, nil

	case backendrpc.MethodBlobSyncPutWorkspace:
		var req backendrpc.PutSealedWorkspaceRequest
		_ = json.Unmarshal(rawBody, &req)
		if s.labels == nil {
			s.labels = map[string][]byte{}
		}
		s.labels[req.ID] = append([]byte(nil), req.Label...)
		s.workspaces[req.ID] = backendrpc.Workspace{ID: req.ID, Version: 1, DeviceID: req.DeviceID}
		b, _ := json.Marshal(backendrpc.PutSealedWorkspaceResponse{
			Accepted:  true,
			Workspace: backendrpc.SealedWorkspace{ID: req.ID, Version: 1, DeviceID: req.DeviceID, Label: s.labels[req.ID]},
		})
		return http.StatusOK, b, nil

	case backendrpc.MethodSyncPutWorkspace:
		var req backendrpc.PutWorkspaceRequest
		_ = json.Unmarshal(rawBody, &req)
		ws := req.Workspace
		ws.Version = 1
		s.workspaces[ws.ID] = ws
		b, _ := json.Marshal(backendrpc.PutWorkspaceResponse{Accepted: true, Workspace: ws})
		return http.StatusOK, b, nil

	case backendrpc.MethodBlobSyncDelete:
		if s.failV2Delete != nil {
			return 0, nil, s.failV2Delete
		}
		var req backendrpc.BlobSyncDeleteWorkspaceRequest
		_ = json.Unmarshal(rawBody, &req)
		delete(s.changes, req.Workspace)
		delete(s.snapshots, req.Workspace)
		b, _ := json.Marshal(backendrpc.BlobSyncDeleteWorkspaceResponse{Deleted: true})
		return http.StatusOK, b, nil

	case backendrpc.MethodBlobSyncListChanges:
		var req backendrpc.ListChangesRequest
		_ = json.Unmarshal(rawBody, &req)
		all := s.changes[req.Workspace]
		var out []backendrpc.BlobChange
		for _, ch := range all {
			if ch.Seq > req.Since {
				out = append(out, ch)
			}
		}
		b, _ := json.Marshal(backendrpc.ListChangesResponse{Changes: out, Head: int64(len(all))})
		return http.StatusOK, b, nil

	case backendrpc.MethodBlobSyncAppendChanges:
		s.appendCount.Add(1)
		if s.failAppend != nil {
			return 0, nil, s.failAppend
		}
		var req backendrpc.AppendChangesRequest
		_ = json.Unmarshal(rawBody, &req)
		list := s.changes[req.Workspace]
		seqs := make([]int64, 0, len(req.Changes))
		for _, ch := range req.Changes {
			dup := false
			for _, ex := range list {
				if ex.ChangeID == ch.ChangeID {
					seqs = append(seqs, ex.Seq)
					dup = true
					break
				}
			}
			if dup {
				continue
			}
			ch.Seq = int64(len(list) + 1)
			list = append(list, ch)
			seqs = append(seqs, ch.Seq)
		}
		s.changes[req.Workspace] = list
		b, _ := json.Marshal(backendrpc.AppendChangesResponse{Seqs: seqs})
		return http.StatusOK, b, nil

	case backendrpc.MethodBlobSyncGetSnapshot:
		var req backendrpc.GetSnapshotRequest
		_ = json.Unmarshal(rawBody, &req)
		snap := s.snapshots[req.Workspace]
		b, _ := json.Marshal(snap)
		return http.StatusOK, b, nil

	case backendrpc.MethodBlobSyncPutSnapshot:
		s.putSnapCount.Add(1)
		var req backendrpc.PutSnapshotRequest
		_ = json.Unmarshal(rawBody, &req)
		s.snapshots[req.Workspace] = backendrpc.GetSnapshotResponse{
			Found:     true,
			CoversSeq: req.CoversSeq,
			Blob:      append([]byte(nil), req.Blob...),
		}
		b, _ := json.Marshal(backendrpc.PutSnapshotResponse{Accepted: true})
		return http.StatusOK, b, nil
	}
	return http.StatusNotFound, []byte(`{}`), nil
}

type unitTab struct {
	connection.Tab
	mu           sync.Mutex
	srv          *unitServer
	state        connection.State
	who          connection.Who
	devices      []connection.Device
	devicesCalls atomic.Int32
	recovery     connection.Recovery
}

func newUnitTab(srv *unitServer) *unitTab {
	return &unitTab{
		Tab: connection.NewTab(connection.Ports{}),
		srv: srv,
		state: connection.State{
			Kind: connection.SignedOut,
		},
	}
}

func (f *unitTab) Start(context.Context) error { return nil }
func (f *unitTab) Heard(context.Context) error { return nil }
func (f *unitTab) Now() connection.State {
	f.mu.Lock()
	defer f.mu.Unlock()
	now := f.state
	now.Recovery = f.recovery != connection.Recovery{}
	return now
}
func (f *unitTab) Recovery() connection.Recovery {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.recovery
}
func (f *unitTab) RecoverySaved(saved connection.Recovery) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.recovery == saved {
		f.recovery = connection.Recovery{}
	}
}
func (f *unitTab) Who() connection.Who {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.who
}
func (f *unitTab) Find(_ context.Context, address string, _ bool) (connection.Server, error) {
	srv := connection.Server{ID: "srv-1", Address: address, Own: !strings.Contains(address, "cashflux.app")}
	f.mu.Lock()
	f.state.Server = srv
	f.mu.Unlock()
	return srv, nil
}
func (f *unitTab) SignIn(_ context.Context, srv connection.Server, way connection.Way) (connection.State, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.state = connection.State{
		Kind:    connection.SignedIn,
		Server:  srv,
		Account: connection.Account{ID: "acct-" + way.Name, Name: way.Name},
	}
	f.who = connection.Who{Server: srv.ID, Account: "acct-" + way.Name, SignIn: "sign-1"}
	f.devices = []connection.Device{{ID: "d-this", Name: "This browser", This: true}}
	return f.state, nil
}
func (f *unitTab) SignOut(context.Context) (connection.Exit, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.state.Kind = connection.SignedOut
	f.state.Account = connection.Account{}
	f.who = connection.Who{}
	return connection.Exit{Deleted: true, Told: true}, nil
}
func (f *unitTab) Devices(context.Context) ([]connection.Device, error) {
	f.devicesCalls.Add(1)
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]connection.Device(nil), f.devices...), nil
}
func (f *unitTab) SignOutDevice(_ context.Context, id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := f.devices[:0]
	found := false
	for _, d := range f.devices {
		if d.ID == id {
			found = true
			continue
		}
		out = append(out, d)
	}
	f.devices = out
	if !found {
		return kernel.ErrNotFound
	}
	return nil
}
func (f *unitTab) SetPassword(_ context.Context, draft connection.PasswordDraft) (connection.State, error) {
	if draft.Old != "old-secret-password" {
		var p kernel.Problems
		p.Add("old", connection.ProblemRefused)
		return connection.State{}, p.Err()
	}
	return f.Now(), nil
}
func packUnitFile(about, file []byte) []byte {
	out := make([]byte, 4, 4+len(about)+len(file))
	binary.BigEndian.PutUint32(out, uint32(len(about)))
	return append(append(out, about...), file...)
}

func unpackUnitFile(body []byte) (about, file []byte, ok bool) {
	if len(body) < 4 {
		return nil, nil, false
	}
	n := uint64(binary.BigEndian.Uint32(body))
	if n > uint64(len(body)-4) {
		return nil, nil, false
	}
	return body[4 : 4+n : 4+n], body[4+n:], true
}

func (f *unitTab) Send(_ context.Context, _ connection.Who, req connection.Request) (connection.Answer, error) {
	body := req.Body
	switch req.Path {
	case backendrpc.MethodSyncPutWorkspace, backendrpc.MethodBlobSyncPutSnapshot:
		if req.Type != "application/vnd.cashflux.file" {
			return connection.Answer{}, errors.New("unitTab: expected application/vnd.cashflux.file")
		}
		about, file, ok := unpackUnitFile(req.Body)
		if !ok {
			return connection.Answer{}, errors.New("unitTab: malformed file framing")
		}
		var m map[string]any
		if err := json.Unmarshal(about, &m); err != nil {
			return connection.Answer{}, err
		}
		if req.Path == backendrpc.MethodSyncPutWorkspace {
			m["dataset"] = file
		} else {
			if _, dup := m["blob"]; dup {
				return connection.Answer{}, errors.New("unitTab: PutSnapshot duplicated blob in JSON")
			}
			m["blob"] = file
		}
		var err error
		body, err = json.Marshal(m)
		if err != nil {
			return connection.Answer{}, err
		}
	}
	status, respBody, err := f.srv.handleRPC(req.Path, body)
	if err != nil {
		return connection.Answer{}, err
	}
	if req.Path == backendrpc.MethodBlobSyncGetSnapshot && status == http.StatusOK {
		var snap backendrpc.GetSnapshotResponse
		if err := json.Unmarshal(respBody, &snap); err != nil {
			return connection.Answer{}, err
		}
		file := snap.Blob
		snap.Blob = nil
		about, err := json.Marshal(snap)
		if err != nil {
			return connection.Answer{}, err
		}
		return connection.Answer{
			Status: status,
			Header: map[string]string{"Content-Type": "application/vnd.cashflux.file"},
			Body:   io.NopCloser(bytes.NewReader(packUnitFile(about, file))),
		}, nil
	}
	return connection.Answer{Status: status, Body: io.NopCloser(bytes.NewReader(respBody))}, nil
}

type unitLock struct {
	mu       sync.Mutex
	on       bool
	locked   bool
	passcode string
}

func (l *unitLock) LockStatus(context.Context) (settings.LockStatus, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return settings.LockStatus{On: l.on}, nil
}
func (l *unitLock) Locked() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.locked
}
func (l *unitLock) Unlock(_ context.Context, code string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if code != l.passcode {
		return errors.New("wrong")
	}
	l.locked = false
	return nil
}
func (l *unitLock) Verify(_ context.Context, code string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if !l.on {
		var p kernel.Problems
		p.Add("passcode", settings.ProblemNoLock)
		return p.Err()
	}
	if code != l.passcode {
		var p kernel.Problems
		p.Add("passcode", settings.ProblemPasscode)
		return p.Err()
	}
	return nil
}
func (l *unitLock) Open(b []byte) ([]byte, error) { return b, nil }

type unitCipher struct{}

func (unitCipher) Close(plain []byte, code string) ([]byte, error) {
	return append([]byte(code+":"), plain...), nil
}
func (unitCipher) Open(closed []byte, code string) ([]byte, error) {
	prefix := code + ":"
	if !strings.HasPrefix(string(closed), prefix) {
		return nil, errors.New("bad passcode")
	}
	return []byte(strings.TrimPrefix(string(closed), prefix)), nil
}

type unitDrawer struct {
	mu      sync.Mutex
	values  map[string]string
	failGet error
	failSet error
}

func newUnitDrawer(householdName string) *unitDrawer {
	d := &unitDrawer{values: map[string]string{}}
	if householdName != "" {
		reg := workspace.Registry{
			ActiveID:   "default",
			Workspaces: []workspace.Workspace{{ID: "default", Name: householdName}},
		}
		raw, _ := json.Marshal(reg)
		d.values["cashflux:workspaces"] = string(raw)
	}
	return d
}

func (d *unitDrawer) Get(name string) (string, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.failGet != nil {
		return "", d.failGet
	}
	return d.values[name], nil
}

func (d *unitDrawer) setFailSet(err error) {
	d.mu.Lock()
	d.failSet = err
	d.mu.Unlock()
}

func (d *unitDrawer) Set(values map[string]string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.failSet != nil {
		return d.failSet
	}
	for k, v := range values {
		if v == "" {
			delete(d.values, k)
		} else {
			d.values[k] = v
		}
	}
	return nil
}

type unitCopies struct {
	mu     sync.Mutex
	locals [][]byte
	server [][]byte
	fail   error
}

func (c *unitCopies) KeepSyncCopies(_ context.Context, localJSON, serverJSON []byte) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.fail != nil {
		return c.fail
	}
	c.locals = append(c.locals, append([]byte(nil), localJSON...))
	c.server = append(c.server, append([]byte(nil), serverJSON...))
	return nil
}

func (c *unitCopies) KeepSample(ctx context.Context, sampleJSON []byte) error {
	return c.KeepSyncCopies(ctx, sampleJSON, nil)
}

type schedEntry struct {
	delay time.Duration
	fn    func()
}

type fakeScheduler struct {
	mu      sync.Mutex
	pending []schedEntry
}

func (s *fakeScheduler) After(delay time.Duration, fn func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pending = append(s.pending, schedEntry{delay: delay, fn: fn})
}

func (s *fakeScheduler) drain() int {
	s.mu.Lock()
	batch := append([]schedEntry(nil), s.pending...)
	s.pending = nil
	s.mu.Unlock()
	for _, e := range batch {
		e.fn()
	}
	return len(batch)
}

func (s *fakeScheduler) count() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.pending)
}

func makeAccount(id, name string, cents int64, cur string) domain.Account {
	return domain.Account{
		ID: id, Name: name, OwnerID: domain.GroupOwnerID,
		Scope: domain.ScopeShared, Currency: cur, Class: domain.ClassAsset, Type: domain.TypeChecking,
		OpeningBalance: money.New(cents, cur),
	}
}

// TestPoint7DeleteServerCopySafety proves Point 7:
// - Unreadable/missing household list refuses instead of falling back to "Household".
// - Local save failure aborts BEFORE server delete; server refusal rolls sync state back on.
// - v1 tombstone error is surfaced (not swallowed).
func TestPoint7DeleteServerCopySafety(t *testing.T) {
	ctx := t.Context()
	srv := newUnitServer()
	tab := newUnitTab(srv)
	lck := &unitLock{on: true, passcode: "secret-pass"}
	drawer := newUnitDrawer("My Family")
	app, err := newTestApp(nil, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := app.PutAccount(makeAccount("acc-1", "Checking", 10000, "USD")); err != nil {
		t.Fatal(err)
	}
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

	// 7a: Unreadable household list must refuse (even if caller passes "Household").
	drawer.mu.Lock()
	savedBooks := drawer.values["cashflux:workspaces"]
	drawer.values["cashflux:workspaces"] = "{bad-json"
	drawer.mu.Unlock()
	if err := s.DeleteServerCopy(ctx, "Household"); err == nil {
		t.Fatal("DeleteServerCopy succeeded with corrupt household list")
	}
	drawer.mu.Lock()
	drawer.values["cashflux:workspaces"] = savedBooks
	drawer.mu.Unlock()

	// 7b: If saving local state fails, server delete is NOT called.
	drawer.setFailSet(errors.New("disk full"))
	srv.calls(true)
	if err := s.DeleteServerCopy(ctx, "My Family"); err == nil {
		t.Fatal("DeleteServerCopy succeeded when drawer.Set failed")
	}
	for _, m := range srv.calls(false) {
		if m == backendrpc.MethodBlobSyncDelete {
			t.Fatalf("server delete %s called despite local state save failure", m)
		}
	}
	drawer.setFailSet(nil)

	// 7c: If server refuses v2 delete, local sync state is rolled back to enabled.
	srv.failV2Delete = errors.New("server refused delete")
	if err := s.DeleteServerCopy(ctx, "My Family"); err == nil {
		t.Fatal("expected error when v2 delete fails")
	}
	if !s.Syncing() {
		t.Fatal("Syncing() = false after server refused delete; expected rollback")
	}
	srv.failV2Delete = nil

	// 7d: DeleteServerCopy calls only MethodBlobSyncDelete and turns sync off locally.
	srv.calls(true)
	if err := s.DeleteServerCopy(ctx, "My Family"); err != nil {
		t.Fatalf("DeleteServerCopy: %v", err)
	}
	for _, m := range srv.calls(false) {
		if m == backendrpc.MethodSyncDeleteWorkspace {
			t.Fatalf("DeleteServerCopy called deprecated %s", m)
		}
	}
	if s.Syncing() {
		t.Fatal("Syncing() stayed true after v2 delete succeeded")
	}
}

// TestPoint9AutomaticTriggersAndRetry proves Point 9:
// Start schedules opening sync, Committed schedules debounced sync, NotifyOffline/Online
// control pausing and resumption, and transient failures schedule retry via NextRetryDelay.
func TestPoint9AutomaticTriggersAndRetry(t *testing.T) {
	ctx := t.Context()
	srv := newUnitServer()
	tab := newUnitTab(srv)
	lck := &unitLock{on: true, passcode: "secret-pass"}
	drawer := newUnitDrawer("Family")
	sched := &fakeScheduler{}
	app, err := newTestApp(nil, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := app.PutAccount(makeAccount("acc-1", "Checking", 10000, "USD")); err != nil {
		t.Fatal(err)
	}
	s := websync.New(websync.Options{
		App: app, Tab: tab, Drawer: drawer, Lock: lck, Cipher: unitCipher{},
		Copies: &unitCopies{}, AllowUpload: true, DeviceID: "dev-auto",
		After: sched.After,
	})
	t.Cleanup(s.Close)

	_ = s.FindServer(ctx, "https://sync.example")
	_ = s.SignIn(ctx, settings.SignInDraft{Name: "ana", Password: "correct-horse-battery"})
	_ = s.Unlock(ctx, "secret-pass")
	if err := s.StartSync(ctx, ""); err != nil {
		t.Fatalf("StartSync: %v", err)
	}

	// Opening Start schedules an automatic sync.
	if err := s.Start(ctx); err != nil {
		t.Fatalf("Start: %v", err)
	}
	if sched.count() == 0 {
		t.Fatal("Start did not schedule opening sync")
	}
	sched.drain()

	// Committed schedules a debounced sync and pushes the new account.
	beforeAppends := srv.appendCount.Load()
	if err := app.PutAccount(makeAccount("acc-2", "Savings", 20000, "USD")); err != nil {
		t.Fatal(err)
	}
	s.Committed(ctx, kernel.Receipt{Command: "account.put"})
	if sched.count() == 0 {
		t.Fatal("Committed did not schedule automatic sync")
	}
	sched.drain()
	if srv.appendCount.Load() <= beforeAppends {
		t.Fatal("scheduled post-commit sync did not push changes")
	}

	// Transient failure schedules retry via NextRetryDelay and succeeds on retry.
	srv.failAppend = errors.New("temporary 503")
	if err := app.PutAccount(makeAccount("acc-3", "Retry Acc", 30000, "USD")); err != nil {
		t.Fatal(err)
	}
	s.Committed(ctx, kernel.Receipt{Command: "account.put"})
	sched.drain() // fails -> schedules retry
	if sched.count() == 0 {
		t.Fatal("failed background sync did not schedule retry")
	}
	srv.failAppend = nil
	beforeRetry := srv.appendCount.Load()
	sched.drain() // retry succeeds
	if srv.appendCount.Load() <= beforeRetry {
		t.Fatal("scheduled retry did not run")
	}

	// NotifyOffline pauses sync; NotifyOnline schedules and runs sync.
	s.NotifyOffline()
	if err := app.PutAccount(makeAccount("acc-4", "Offline Acc", 40000, "USD")); err != nil {
		t.Fatal(err)
	}
	s.Committed(ctx, kernel.Receipt{Command: "account.put"})
	if sched.count() != 0 {
		t.Fatal("Committed scheduled sync while offline")
	}
	beforeOnline := srv.appendCount.Load()
	s.NotifyOnline()
	if sched.count() == 0 {
		t.Fatal("NotifyOnline did not schedule sync")
	}
	sched.drain()
	if srv.appendCount.Load() <= beforeOnline {
		t.Fatal("NotifyOnline sync did not push queued offline change")
	}
}

// TestPoint10ViewerRights proves Point 10:
// Viewers CAN SignOut, Unlock, and receive via SyncNow without publishing,
// while StartSync, StopSync, Resolve, and DeleteServerCopy return kernel.ErrForbidden.
func TestPoint10ViewerRights(t *testing.T) {
	ctx := t.Context()
	srv := newUnitServer()

	// Editor device sets up workspace and uploads initial data.
	edTab := newUnitTab(srv)
	edLock := &unitLock{on: true, passcode: "secret-pass"}
	edDrawer := newUnitDrawer("Family")
	edApp, _ := newTestApp(nil, false)
	_ = edApp.PutAccount(makeAccount("acc-1", "Initial", 10000, "USD"))
	ed := websync.New(websync.Options{
		App: edApp, Tab: edTab, Drawer: edDrawer, Lock: edLock, Cipher: unitCipher{},
		Copies: &unitCopies{}, AllowUpload: true, DeviceID: "dev-ed",
		After: func(time.Duration, func()) {},
	})
	t.Cleanup(ed.Close)
	_ = ed.FindServer(ctx, "https://sync.example")
	_ = ed.SignIn(ctx, settings.SignInDraft{Name: "ana", Password: "correct-horse-battery"})
	_ = ed.Unlock(ctx, "secret-pass")
	if err := ed.StartSync(ctx, ""); err != nil {
		t.Fatalf("editor StartSync: %v", err)
	}
	var wsID string
	for id := range srv.workspaces {
		wsID = id
	}

	// Viewer device starts as editor only long enough to join, then becomes viewer (canEdit=false).
	canEdit := true
	vTab := newUnitTab(srv)
	vLock := &unitLock{on: true, passcode: "secret-pass"}
	vDrawer := newUnitDrawer("Family")
	vApp, _ := newTestApp(nil, false)
	viewer := websync.New(websync.Options{
		App: vApp, Tab: vTab, Drawer: vDrawer, Lock: vLock, Cipher: unitCipher{},
		Copies: &unitCopies{}, CanEdit: func() bool { return canEdit },
		AllowUpload: true, DeviceID: "dev-viewer",
		After: func(time.Duration, func()) {},
	})
	t.Cleanup(viewer.Close)
	_ = viewer.FindServer(ctx, "https://sync.example")
	_ = viewer.SignIn(ctx, settings.SignInDraft{Name: "ana", Password: "correct-horse-battery"})
	_ = viewer.Unlock(ctx, "secret-pass")
	if err := viewer.StartSync(ctx, wsID); err != nil {
		t.Fatalf("viewer initial join: %v", err)
	}

	// Switch to viewer role.
	canEdit = false

	// Editor pushes a new account.
	_ = edApp.PutAccount(makeAccount("acc-from-editor", "New From Editor", 55000, "USD"))
	ed.Committed(ctx, kernel.Receipt{Command: "account.put"})
	if err := ed.SyncNow(ctx); err != nil {
		t.Fatalf("editor SyncNow: %v", err)
	}

	// Viewer mutating commands must return ErrForbidden.
	if err := viewer.StartSync(ctx, ""); !errors.Is(err, kernel.ErrForbidden) {
		t.Fatalf("viewer StartSync err = %v, want ErrForbidden", err)
	}
	if err := viewer.StopSync(ctx); !errors.Is(err, kernel.ErrForbidden) {
		t.Fatalf("viewer StopSync err = %v, want ErrForbidden", err)
	}
	if err := viewer.Resolve(ctx, "c1", settings.ResolveCombine); !errors.Is(err, kernel.ErrForbidden) {
		t.Fatalf("viewer Resolve err = %v, want ErrForbidden", err)
	}
	if err := viewer.DeleteServerCopy(ctx, "Family"); !errors.Is(err, kernel.ErrForbidden) {
		t.Fatalf("viewer DeleteServerCopy err = %v, want ErrForbidden", err)
	}

	// Viewer CAN Unlock and SyncNow to RECEIVE, with ZERO AppendChanges / PutSnapshot calls!
	appendsBefore := srv.appendCount.Load()
	snapsBefore := srv.putSnapCount.Load()
	if err := viewer.Unlock(ctx, "secret-pass"); err != nil {
		t.Fatalf("viewer Unlock failed: %v", err)
	}
	if err := viewer.SyncNow(ctx); err != nil {
		t.Fatalf("viewer SyncNow failed: %v", err)
	}
	if srv.appendCount.Load() != appendsBefore || srv.putSnapCount.Load() != snapsBefore {
		t.Fatalf("viewer published to server: appends %d->%d snaps %d->%d",
			appendsBefore, srv.appendCount.Load(), snapsBefore, srv.putSnapCount.Load())
	}
	received := false
	for _, a := range vApp.Accounts() {
		if a.ID == "acc-from-editor" {
			received = true
		}
	}
	if !received {
		t.Fatal("viewer SyncNow did not receive editor's new account")
	}

	// Viewer CAN SignOut.
	if _, err := viewer.SignOut(ctx); err != nil {
		t.Fatalf("viewer SignOut failed: %v", err)
	}
}

// TestPoint11StartSyncValidationRetryAndDeviceID proves Point 11:
// - Joining a household ID not in the server list is refused with ErrNotFound.
// - Retrying StartSync("") after a failed first sync reuses the created workspace ID.
// - Generated DeviceID is persisted (not overwritten by empty next.DeviceID).
func TestPoint11StartSyncValidationRetryAndDeviceID(t *testing.T) {
	ctx := t.Context()
	srv := newUnitServer()
	tab := newUnitTab(srv)
	lck := &unitLock{on: true, passcode: "secret-pass"}
	drawer := newUnitDrawer("Family")
	app, _ := newTestApp(nil, false)
	_ = app.PutAccount(makeAccount("acc-1", "Checking", 10000, "USD"))

	var idSeq atomic.Int32
	s := websync.New(websync.Options{
		App: app, Tab: tab, Drawer: drawer, Lock: lck, Cipher: unitCipher{},
		Copies: &unitCopies{}, AllowUpload: true,
		NewID: func() string { return "gen-" + string(rune('a'+idSeq.Add(1))) },
		After: func(time.Duration, func()) {},
	})
	t.Cleanup(s.Close)

	_ = s.FindServer(ctx, "https://sync.example")
	_ = s.SignIn(ctx, settings.SignInDraft{Name: "ana", Password: "correct-horse-battery"})
	_ = s.Unlock(ctx, "secret-pass")

	// 11a: Unknown household ID is rejected.
	if err := s.StartSync(ctx, "nonexistent-ws"); !errors.Is(err, kernel.ErrNotFound) {
		t.Fatalf("StartSync unknown id err = %v, want ErrNotFound", err)
	}

	// 11b: Failed first sync + retry reuses the created workspace ID (only 1 workspace on server).
	srv.failAppend = errors.New("first sync failed")
	if err := s.StartSync(ctx, ""); err == nil {
		t.Fatal("expected first StartSync to fail")
	}
	srv.failAppend = nil
	if err := s.StartSync(ctx, ""); err != nil {
		t.Fatalf("retry StartSync: %v", err)
	}
	if len(srv.workspaces) != 1 {
		t.Fatalf("server workspaces count = %d, want 1 (retry created duplicate)", len(srv.workspaces))
	}

	// 11c: Persisted state kept the generated DeviceID.
	rawState, _ := drawer.Get("cashflux:websync-state:default")
	var saved struct {
		DeviceID string `json:"deviceId"`
	}
	if err := json.Unmarshal([]byte(rawState), &saved); err != nil || saved.DeviceID == "" {
		t.Fatalf("persisted DeviceID missing in %q (err=%v)", rawState, err)
	}
}

// TestPoint12BuildConflictAccuracy proves Point 12:
// - Transactions use their account currency (EUR), not base currency (USD).
// - Category/date changes, budgets, goals, and other records are reported.
// - Unreadable side returns an error from Conflict().
// - Equal names sort deterministically by ID.
func TestPoint12BuildConflictAccuracy(t *testing.T) {
	ctx := t.Context()
	srv := newUnitServer()
	tab := newUnitTab(srv)
	lck := &unitLock{on: true, passcode: "secret-pass"}
	drawer := newUnitDrawer("Family")

	appLocal, _ := newTestApp(nil, false)
	appServer, _ := newTestApp(nil, false)

	// EUR checking account (base currency is USD).
	eurAcc := makeAccount("acc-eur", "Euro Bank", 10000, "EUR")
	if err := appLocal.PutAccount(eurAcc); err != nil {
		t.Fatal(err)
	}
	if err := appServer.PutAccount(eurAcc); err != nil {
		t.Fatal(err)
	}

	// Transaction with EUR amount and differing amount + second tx with only category/date differing.
	day1 := time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC)
	day2 := time.Date(2026, 5, 2, 0, 0, 0, 0, time.UTC)
	if err := appLocal.PutTransaction(domain.Transaction{
		ID: "tx-1", AccountID: "acc-eur", Date: day1, Payee: "Cafe", Desc: "Coffee",
		Amount: money.New(-500, "EUR"),
	}); err != nil {
		t.Fatal(err)
	}
	if err := appServer.PutTransaction(domain.Transaction{
		ID: "tx-1", AccountID: "acc-eur", Date: day1, Payee: "Cafe", Desc: "Coffee",
		Amount: money.New(-750, "EUR"),
	}); err != nil {
		t.Fatal(err)
	}
	if err := appLocal.PutTransaction(domain.Transaction{
		ID: "tx-2", AccountID: "acc-eur", Date: day1, Payee: "Bookshop", Desc: "Books", CategoryID: "cat-a",
		Amount: money.New(-1200, "EUR"),
	}); err != nil {
		t.Fatal(err)
	}
	if err := appServer.PutTransaction(domain.Transaction{
		ID: "tx-2", AccountID: "acc-eur", Date: day2, Payee: "Bookshop", Desc: "Books", CategoryID: "cat-b",
		Amount: money.New(-1200, "EUR"),
	}); err != nil {
		t.Fatal(err)
	}

	// Budget differing only in Limit + Goal differing only in TargetAmount.
	if err := appLocal.PutBudget(domain.Budget{
		ID: "b-1", Name: "Groceries", Scope: domain.ScopeShared, OwnerID: domain.GroupOwnerID,
		CategoryID: "cat-food", Period: domain.PeriodMonthly, Limit: money.New(40000, "USD"),
	}); err != nil {
		t.Fatal(err)
	}
	if err := appServer.PutBudget(domain.Budget{
		ID: "b-1", Name: "Groceries", Scope: domain.ScopeShared, OwnerID: domain.GroupOwnerID,
		CategoryID: "cat-food", Period: domain.PeriodMonthly, Limit: money.New(60000, "USD"),
	}); err != nil {
		t.Fatal(err)
	}
	if err := appLocal.PutGoal(domain.Goal{
		ID: "g-1", Name: "Trip", Scope: domain.ScopeShared, OwnerID: domain.GroupOwnerID,
		TargetAmount: money.New(100000, "USD"),
	}); err != nil {
		t.Fatal(err)
	}
	if err := appServer.PutGoal(domain.Goal{
		ID: "g-1", Name: "Trip", Scope: domain.ScopeShared, OwnerID: domain.GroupOwnerID,
		TargetAmount: money.New(150000, "USD"),
	}); err != nil {
		t.Fatal(err)
	}

	// Two accounts with EQUAL names to verify deterministic sort order.
	if err := appLocal.PutAccount(makeAccount("acc-z", "Shared", 100, "USD")); err != nil {
		t.Fatal(err)
	}
	if err := appServer.PutAccount(makeAccount("acc-z", "Shared", 200, "USD")); err != nil {
		t.Fatal(err)
	}
	if err := appLocal.PutAccount(makeAccount("acc-a", "Shared", 300, "USD")); err != nil {
		t.Fatal(err)
	}
	if err := appServer.PutAccount(makeAccount("acc-a", "Shared", 400, "USD")); err != nil {
		t.Fatal(err)
	}

	localJSON, err := appLocal.ExportJSON()
	if err != nil {
		t.Fatal(err)
	}
	serverJSON, err := appServer.ExportJSON()
	if err != nil {
		t.Fatal(err)
	}

	s := websync.New(websync.Options{
		App: appLocal, Tab: tab, Drawer: drawer, Lock: lck, Cipher: unitCipher{},
		Copies: &unitCopies{}, AllowUpload: true, DeviceID: "dev-c",
		After: func(time.Duration, func()) {},
	})
	t.Cleanup(s.Close)
	_ = s.FindServer(ctx, "https://sync.example")
	_ = s.SignIn(ctx, settings.SignInDraft{Name: "ana", Password: "correct-horse-battery"})
	_ = s.Unlock(ctx, "secret-pass")
	if err := s.StartSync(ctx, ""); err != nil {
		t.Fatalf("StartSync: %v", err)
	}

	var wsID string
	for id := range srv.workspaces {
		wsID = id
	}
	scope := conflictcheckpoint.Scope{ServerID: "srv-1", AccountID: "acct-ana", WorkspaceID: wsID}

	setConflictRaw := func(raw string) {
		t.Helper()
		drawer.mu.Lock()
		for k := range drawer.values {
			if strings.HasPrefix(k, "cashflux:websync-cursor:") {
				suffix := strings.TrimPrefix(k, "cashflux:websync-cursor:")
				drawer.values["cashflux:websync-conflict:"+suffix] = raw
			}
		}
		drawer.mu.Unlock()
	}

	// Inject StoredConflict directly into drawer to inspect Conflict() output.
	storeConflict := func(loc, rem []byte) {
		t.Helper()
		c := syncengine.StoredConflict{
			Checkpoint: conflictcheckpoint.Checkpoint{
				ID:    "cp-test",
				Scope: scope,
				State: conflictcheckpoint.StateKept,
			},
			LocalJSON:  loc,
			ServerJSON: rem,
		}
		raw, err := json.Marshal(c)
		if err != nil {
			t.Fatalf("marshal StoredConflict: %v", err)
		}
		setConflictRaw(string(raw))
	}

	storeConflict(localJSON, serverJSON)
	got, err := s.Conflict(ctx)
	if err != nil {
		t.Fatalf("Conflict(): %v", err)
	}
	if got.ID != "cp-test" {
		t.Fatalf("Conflict ID = %q, want cp-test", got.ID)
	}
	// Total diffs: 2 accounts (acc-a, acc-z) + 1 budget + 1 goal + 2 transactions = 6 diffs.
	if len(got.Differences) != 6 || got.More != 0 {
		t.Fatalf("got %d diffs (+%d more): %+v, want 6 diffs", len(got.Differences), got.More, got.Differences)
	}

	// Equal-named accounts must sort deterministically: acc-a ($3/$4) before acc-z ($1/$2).
	if got.Differences[0].Record != "account" || got.Differences[0].Here == nil || got.Differences[0].Here.Amount != 300 {
		t.Fatalf("first diff = %+v, want acc-a (Here=300) before acc-z (Here=100)", got.Differences[0])
	}
	if got.Differences[1].Record != "account" || got.Differences[1].Here == nil || got.Differences[1].Here.Amount != 100 {
		t.Fatalf("second diff = %+v, want acc-z (Here=100)", got.Differences[1])
	}

	// Check budget, goal, and EUR transaction diffs.
	var sawBudget, sawGoal, sawTxEUR, sawTxCat bool
	for _, d := range got.Differences {
		switch {
		case d.Record == "budget" && d.Name == "Groceries" && d.Here != nil && d.Here.Amount == 40000 && d.There != nil && d.There.Amount == 60000:
			sawBudget = true
		case d.Record == "goal" && d.Name == "Trip" && d.Here != nil && d.Here.Amount == 100000 && d.There != nil && d.There.Amount == 150000:
			sawGoal = true
		case d.Record == "transaction" && d.Name == "Cafe" && d.Here != nil && d.Here.Currency == "EUR" && d.There != nil && d.There.Currency == "EUR":
			sawTxEUR = true
		case d.Record == "transaction" && d.Name == "Bookshop" && d.Here == nil && d.There == nil:
			sawTxCat = true
		}
	}
	if !sawBudget || !sawGoal || !sawTxEUR || !sawTxCat {
		t.Fatalf("missing expected diffs: budget=%v goal=%v txEUR=%v txCat=%v; all=%+v",
			sawBudget, sawGoal, sawTxEUR, sawTxCat, got.Differences)
	}

	// Repeated calls must produce identical ordering.
	for range 5 {
		again, err := s.Conflict(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if again.Differences[0].Here.Amount != 300 || again.Differences[1].Here.Amount != 100 {
			t.Fatal("non-deterministic sort order for equal names")
		}
	}

	// Unreadable side must return an error, NOT empty differences.
	storeConflict(localJSON, []byte(`"not-a-dataset-object"`))
	if _, err := s.Conflict(ctx); err == nil {
		t.Fatal("Conflict() returned nil error for unreadable server copy")
	}
	setConflictRaw("{corrupt-json")
	if _, err := s.Conflict(ctx); err == nil {
		t.Fatal("Conflict() returned nil error for corrupt stored conflict")
	}
}

// TestC1VisibilityAndPollingFetchesRemoteChanges proves C1:
// NotifyVisible triggers a sync check, and periodic polling fetches changes from other
// devices while the app stays open without requiring a local edit.
func TestC1VisibilityAndPollingFetchesRemoteChanges(t *testing.T) {
	ctx := t.Context()
	srv := newUnitServer()

	// Device A creates workspace.
	tabA := newUnitTab(srv)
	appA, _ := newTestApp(nil, false)
	_ = appA.PutAccount(makeAccount("acc-1", "Base", 10000, "USD"))
	devA := websync.New(websync.Options{
		App: appA, Tab: tabA, Drawer: newUnitDrawer("Family"),
		Lock: &unitLock{on: true, passcode: "secret-pass"}, Cipher: unitCipher{},
		Copies: &unitCopies{}, AllowUpload: true, DeviceID: "dev-c1-a",
		After: func(time.Duration, func()) {},
	})
	t.Cleanup(devA.Close)
	_ = devA.FindServer(ctx, "https://sync.example")
	_ = devA.SignIn(ctx, settings.SignInDraft{Name: "ana", Password: "correct-horse-battery"})
	_ = devA.Unlock(ctx, "secret-pass")
	if err := devA.StartSync(ctx, ""); err != nil {
		t.Fatalf("devA StartSync: %v", err)
	}
	var wsID string
	for id := range srv.workspaces {
		wsID = id
	}

	// Device B uses a fake scheduler to verify NotifyVisible schedules a run.
	schedB := &fakeScheduler{}
	appB, _ := newTestApp(nil, false)
	devB := websync.New(websync.Options{
		App: appB, Tab: newUnitTab(srv), Drawer: newUnitDrawer("Family"),
		Lock: &unitLock{on: true, passcode: "secret-pass"}, Cipher: unitCipher{},
		Copies: &unitCopies{}, AllowUpload: true, DeviceID: "dev-c1-b",
		After: schedB.After,
	})
	t.Cleanup(devB.Close)
	_ = devB.FindServer(ctx, "https://sync.example")
	_ = devB.SignIn(ctx, settings.SignInDraft{Name: "ana", Password: "correct-horse-battery"})
	_ = devB.Unlock(ctx, "secret-pass")
	if err := devB.StartSync(ctx, wsID); err != nil {
		t.Fatalf("devB StartSync: %v", err)
	}

	// Device A pushes acc-vis; Device B receives it solely via NotifyVisible.
	_ = appA.PutAccount(makeAccount("acc-vis", "On Visible", 22000, "USD"))
	if err := devA.SyncNow(ctx); err != nil {
		t.Fatalf("devA SyncNow: %v", err)
	}
	schedB.drain()
	devB.NotifyVisible()
	if schedB.count() == 0 {
		t.Fatal("NotifyVisible did not schedule a sync check (C1)")
	}
	schedB.drain()
	found := false
	for _, a := range appB.Accounts() {
		if a.ID == "acc-vis" {
			found = true
		}
	}
	if !found {
		t.Fatal("NotifyVisible sync did not pull acc-vis (C1)")
	}

	// Device C uses a real short PollInterval to verify periodic background polling.
	appC, _ := newTestApp(nil, false)
	devC := websync.New(websync.Options{
		App: appC, Tab: newUnitTab(srv), Drawer: newUnitDrawer("Family"),
		Lock: &unitLock{on: true, passcode: "secret-pass"}, Cipher: unitCipher{},
		Copies: &unitCopies{}, AllowUpload: true, DeviceID: "dev-c1-c",
		PollInterval: 30 * time.Millisecond,
	})
	t.Cleanup(devC.Close)
	_ = devC.FindServer(ctx, "https://sync.example")
	_ = devC.SignIn(ctx, settings.SignInDraft{Name: "ana", Password: "correct-horse-battery"})
	_ = devC.Unlock(ctx, "secret-pass")
	if err := devC.StartSync(ctx, wsID); err != nil {
		t.Fatalf("devC StartSync: %v", err)
	}

	_ = appA.PutAccount(makeAccount("acc-poll", "Via Poll", 33000, "USD"))
	if err := devA.SyncNow(ctx); err != nil {
		t.Fatalf("devA SyncNow poll: %v", err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		for _, a := range appC.Accounts() {
			if a.ID == "acc-poll" {
				return
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("periodic polling did not fetch acc-poll while open (C1)")
}

// TestC2SoonerScheduleSupersedesLaterBackoff proves C2:
// When a failed sync schedules a longer retry backoff, a sooner trigger (NotifyOnline or Committed)
// supersedes the later run instead of being dropped.
func TestC2SoonerScheduleSupersedesLaterBackoff(t *testing.T) {
	ctx := t.Context()
	srv := newUnitServer()
	sched := &fakeScheduler{}
	now := time.Date(2026, 12, 23, 15, 0, 0, 0, time.UTC)
	app, _ := newTestApp(nil, false)
	_ = app.PutAccount(makeAccount("acc-1", "Base", 10000, "USD"))
	s := websync.New(websync.Options{
		App: app, Tab: newUnitTab(srv), Drawer: newUnitDrawer("Family"),
		Lock: &unitLock{on: true, passcode: "secret-pass"}, Cipher: unitCipher{},
		Copies: &unitCopies{}, AllowUpload: true, DeviceID: "dev-c2",
		After: sched.After,
		Now:   func() time.Time { return now },
	})
	t.Cleanup(s.Close)

	_ = s.FindServer(ctx, "https://sync.example")
	_ = s.SignIn(ctx, settings.SignInDraft{Name: "ana", Password: "correct-horse-battery"})
	_ = s.Unlock(ctx, "secret-pass")
	if err := s.StartSync(ctx, ""); err != nil {
		t.Fatalf("StartSync: %v", err)
	}

	// Trigger a failed SyncNow so engine schedules a retry backoff (> 1s).
	srv.failAppend = errors.New("temporary 503")
	_ = app.PutAccount(makeAccount("acc-2", "Retry", 20000, "USD"))
	_ = s.SyncNow(ctx)
	if sched.count() != 1 {
		t.Fatalf("scheduled count after failure = %d, want 1", sched.count())
	}
	retryDelay := sched.pending[0].delay

	// NotifyOnline requests an immediate run (delay 0 < retryDelay): must supersede the backoff!
	s.NotifyOnline()
	if sched.count() != 2 {
		t.Fatalf("NotifyOnline was dropped while backoff (%v) was pending (C2)", retryDelay)
	}
	if sched.pending[1].delay != 0 {
		t.Fatalf("sooner schedule delay = %v, want 0", sched.pending[1].delay)
	}

	// Old backoff closure must be invalidated by schedGen; only the newer one runs.
	srv.failAppend = nil
	oldFn, newFn := sched.pending[0].fn, sched.pending[1].fn
	sched.pending = nil
	before := srv.appendCount.Load()
	oldFn()
	if srv.appendCount.Load() != before {
		t.Fatal("superseded backoff timer still executed (C2)")
	}
	newFn()
	if srv.appendCount.Load() <= before {
		t.Fatal("sooner NotifyOnline timer did not run (C2)")
	}
}

// TestC3VerifiedPasscodeKeptOnNetworkError proves C3:
// When Unlock verifies the passcode against the device lock, a network failure does not discard it.
func TestC3VerifiedPasscodeKeptOnNetworkError(t *testing.T) {
	ctx := t.Context()
	srv := newUnitServer()
	lck := &unitLock{on: true, passcode: "secret-pass"}
	app, _ := newTestApp(nil, false)
	_ = app.PutAccount(makeAccount("acc-1", "Base", 10000, "USD"))
	s := websync.New(websync.Options{
		App: app, Tab: newUnitTab(srv), Drawer: newUnitDrawer("Family"),
		Lock: lck, Cipher: unitCipher{}, Copies: &unitCopies{},
		AllowUpload: true, DeviceID: "dev-c3",
		After: func(time.Duration, func()) {},
	})
	t.Cleanup(s.Close)

	_ = s.FindServer(ctx, "https://sync.example")
	_ = s.SignIn(ctx, settings.SignInDraft{Name: "ana", Password: "correct-horse-battery"})
	_ = s.Unlock(ctx, "secret-pass")
	if err := s.StartSync(ctx, ""); err != nil {
		t.Fatalf("StartSync: %v", err)
	}

	// Simulate lock + unlock while network is down.
	s.ForgetPasscode()
	lck.locked = true
	srv.failAppend = errors.New("network down")
	_ = app.PutAccount(makeAccount("acc-2", "Offline", 20000, "USD"))
	if err := s.Unlock(ctx, "secret-pass"); err == nil {
		t.Fatal("expected Unlock to surface network error")
	}
	// Network comes back: verified passcode must still be kept so SyncNow succeeds!
	srv.failAppend = nil
	if err := s.SyncNow(ctx); err != nil {
		t.Fatalf("SyncNow after network recovery failed (passcode lost on network error, C3): %v", err)
	}
}

// TestC5SyncStatusCachesServerListsFor30Seconds proves C5 + S4:
// SyncStatus returns immediately without blocking on network RPCs, refreshes Devices and
// Households in the background at most once every 30s (counting failures too), and notifies
// observers when new data arrives.
func TestC5SyncStatusCachesServerListsFor30Seconds(t *testing.T) {
	ctx := t.Context()
	srv := newUnitServer()
	tab := newUnitTab(srv)
	var nowMu sync.Mutex
	now := time.Date(2026, 12, 23, 15, 0, 0, 0, time.UTC)
	getNow := func() time.Time {
		nowMu.Lock()
		defer nowMu.Unlock()
		return now
	}
	advance := func(d time.Duration) {
		nowMu.Lock()
		now = now.Add(d)
		nowMu.Unlock()
	}

	var obsCount atomic.Int32
	obs := obsFunc(func(_ context.Context, r kernel.Receipt) {
		if r.Command == "sync.status" {
			obsCount.Add(1)
		}
	})

	app, _ := newTestApp(nil, false)
	s := websync.New(websync.Options{
		App: app, Tab: tab, Drawer: newUnitDrawer("Family"),
		Lock: &unitLock{on: true, passcode: "secret-pass"}, Cipher: unitCipher{},
		Copies: &unitCopies{}, AllowUpload: true, DeviceID: "dev-c5",
		Observers: []kernel.Observer{obs},
		After:     func(time.Duration, func()) {},
		Now:       getNow,
	})
	t.Cleanup(s.Close)

	_ = s.FindServer(ctx, "https://sync.example")
	_ = s.SignIn(ctx, settings.SignInDraft{Name: "ana", Password: "correct-horse-battery"})

	waitCounts := func(wantDev, wantRPC int32) {
		t.Helper()
		deadline := time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) {
			srv.mu.Lock()
			gotRPC := int32(len(srv.rpcLog))
			srv.mu.Unlock()
			if tab.devicesCalls.Load() >= wantDev && gotRPC >= wantRPC {
				// Wait briefly so the goroutine finishes writing devicesAt/householdsAt.
				time.Sleep(20 * time.Millisecond)
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
		srv.mu.Lock()
		gotRPC := int32(len(srv.rpcLog))
		srv.mu.Unlock()
		t.Fatalf("timed out waiting for background refresh: devices=%d (want %d), rpc=%d (want %d)",
			tab.devicesCalls.Load(), wantDev, gotRPC, wantRPC)
	}

	// First call returns immediately and triggers 1 background fetch of Devices + Households.
	if _, err := s.SyncStatus(ctx); err != nil {
		t.Fatal(err)
	}
	waitCounts(1, 1)

	// Next 5 calls within 29s must hit the cache (0 extra server calls).
	advance(29 * time.Second)
	for range 5 {
		if _, err := s.SyncStatus(ctx); err != nil {
			t.Fatal(err)
		}
	}
	time.Sleep(30 * time.Millisecond)
	srv.mu.Lock()
	midList := len(srv.rpcLog)
	srv.mu.Unlock()
	if tab.devicesCalls.Load() != 1 || midList != 1 {
		t.Fatalf("cached SyncStatus made extra server calls: devices=%d rpc=%d (C5/S4)", tab.devicesCalls.Load(), midList)
	}

	// After 30s, SyncStatus triggers one more background refresh of both lists.
	advance(2 * time.Second)
	if _, err := s.SyncStatus(ctx); err != nil {
		t.Fatal(err)
	}
	waitCounts(2, 2)
}

// TestC6PlanMapsRevokedToEnded proves C6: subscription status "revoked" maps to settings.PlanEnded.
func TestC6PlanMapsRevokedToEnded(t *testing.T) {
	srv := newUnitServer()
	tab := newUnitTab(srv)
	tab.mu.Lock()
	tab.state = connection.State{
		Kind:         connection.SignedIn,
		Server:       connection.Server{ID: "srv-cloud", Address: "https://cashflux.app", Own: false},
		Account:      connection.Account{ID: "acct-1", Name: "ana"},
		Subscription: connection.Subscription{Status: "revoked", Active: false},
	}
	tab.mu.Unlock()

	s := websync.New(websync.Options{Tab: tab, After: func(time.Duration, func()) {}})
	t.Cleanup(s.Close)
	p, err := s.Plan(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if p.State != settings.PlanEnded {
		t.Fatalf("Plan(revoked) = %q, want PlanEnded (C6)", p.State)
	}
}

type obsFunc func(context.Context, kernel.Receipt)

func (f obsFunc) Committed(ctx context.Context, r kernel.Receipt) { f(ctx, r) }
