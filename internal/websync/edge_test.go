// SPDX-License-Identifier: MIT

package websync_test

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/backendrpc"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/connection"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/rpcprotocol"
	"github.com/monstercameron/CashFlux/internal/websync"
)

const edgeWorkspacesJSON = `{"workspaces":[{"id":"default","name":"Household"}],"activeId":"default"}`

// edgeServer is a self-contained in-memory fake server for testing all 14 settings.Sync
// methods across edge cases (not configured, signed out, offline, viewer, failure half way).
type edgeServer struct {
	mu            sync.Mutex
	server        connection.Server
	accounts      map[string]string
	devices       []connection.Device
	workspaces    map[string]backendrpc.Workspace
	logs          map[string][]backendrpc.BlobChange
	snapshots     map[string]backendrpc.GetSnapshotResponse
	nextSeq       map[string]int64
	offline       bool
	findErr       error
	signInErr     error
	signOutErr    error
	devicesErr    error
	signOutDevErr error
	setPassErr    error
	failMethod    map[string]error
	calls         []string
}

func newEdgeServer() *edgeServer {
	return &edgeServer{
		server:   connection.Server{ID: "srv-edge", Address: "https://sync.example", Own: true},
		accounts: map[string]string{"ana": "correct-horse-battery"},
		devices: []connection.Device{
			{ID: "dev-this", Name: "This browser", This: true, Last: time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)},
			{ID: "dev-phone", Name: "Phone", Last: time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)},
		},
		workspaces: map[string]backendrpc.Workspace{},
		logs:       map[string][]backendrpc.BlobChange{},
		snapshots:  map[string]backendrpc.GetSnapshotResponse{},
		nextSeq:    map[string]int64{},
		failMethod: map[string]error{},
	}
}

func (s *edgeServer) callCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.calls)
}

func (s *edgeServer) hasCall(method string) bool {
	return s.methodCount(method) > 0
}

func (s *edgeServer) methodCount(method string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for _, c := range s.calls {
		if c == method {
			n++
		}
	}
	return n
}

func (s *edgeServer) resetCalls() {
	s.mu.Lock()
	s.calls = nil
	s.mu.Unlock()
}

func (s *edgeServer) callsSnapshot() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.calls...)
}

func (s *edgeServer) setFailMethod(method string, err error) {
	s.mu.Lock()
	if err == nil {
		delete(s.failMethod, method)
	} else {
		s.failMethod[method] = err
	}
	s.mu.Unlock()
}

func (s *edgeServer) onlyWorkspaceID(t *testing.T) string {
	t.Helper()
	s.mu.Lock()
	defer s.mu.Unlock()
	for id := range s.workspaces {
		return id
	}
	t.Fatal("no workspace created on fake server")
	return ""
}

func (s *edgeServer) handleRPC(method string, body []byte) (int, []byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls = append(s.calls, method)
	if s.offline {
		return 0, nil, errors.New("network offline")
	}
	if err := s.failMethod[method]; err != nil {
		return 0, nil, err
	}
	switch method {
	case backendrpc.MethodBlobSyncWatch:
		return 0, nil, &rpcprotocol.Error{Code: "Unimplemented", Message: "watch not implemented"}
	case backendrpc.MethodBlobSyncListWorkspaces:
		var list []backendrpc.SealedWorkspace
		for _, ws := range s.workspaces {
			list = append(list, backendrpc.SealedWorkspace{ID: ws.ID, Deleted: ws.Deleted, Version: ws.Version, DeviceID: ws.DeviceID, OldName: ws.Name})
		}
		raw, _ := json.Marshal(backendrpc.ListSealedWorkspacesResponse{Workspaces: list})
		return http.StatusOK, raw, nil
	case backendrpc.MethodBlobSyncPutWorkspace:
		var req backendrpc.PutSealedWorkspaceRequest
		_ = json.Unmarshal(body, &req)
		s.workspaces[req.ID] = backendrpc.Workspace{ID: req.ID, DeviceID: req.DeviceID, Version: 1}
		raw, _ := json.Marshal(backendrpc.PutSealedWorkspaceResponse{
			Accepted:  true,
			Workspace: backendrpc.SealedWorkspace{ID: req.ID, DeviceID: req.DeviceID, Version: 1, Label: req.Label},
		})
		return http.StatusOK, raw, nil
	case backendrpc.MethodSyncListWorkspaces:
		var list []backendrpc.Workspace
		for _, ws := range s.workspaces {
			list = append(list, ws)
		}
		raw, _ := json.Marshal(backendrpc.ListWorkspacesResponse{Workspaces: list})
		return http.StatusOK, raw, nil
	case backendrpc.MethodSyncPutWorkspace:
		about, dataset := edgeUnpackFile(body)
		var req backendrpc.PutWorkspaceRequest
		_ = json.Unmarshal(about, &req)
		if len(dataset) > 0 {
			req.Dataset = dataset
		}
		s.workspaces[req.Workspace.ID] = req.Workspace
		raw, _ := json.Marshal(backendrpc.PutWorkspaceResponse{Accepted: true, Workspace: req.Workspace, Version: 1})
		return http.StatusOK, raw, nil
	case backendrpc.MethodBlobSyncDelete:
		var req backendrpc.BlobSyncDeleteWorkspaceRequest
		_ = json.Unmarshal(body, &req)
		delete(s.logs, req.Workspace)
		delete(s.snapshots, req.Workspace)
		raw, _ := json.Marshal(backendrpc.BlobSyncDeleteWorkspaceResponse{Deleted: true})
		return http.StatusOK, raw, nil
	case backendrpc.MethodBlobSyncAppendChanges:
		var req backendrpc.AppendChangesRequest
		_ = json.Unmarshal(body, &req)
		seqs := make([]int64, len(req.Changes))
		for i, ch := range req.Changes {
			s.nextSeq[req.Workspace]++
			ch.Seq = s.nextSeq[req.Workspace]
			seqs[i] = ch.Seq
			s.logs[req.Workspace] = append(s.logs[req.Workspace], ch)
		}
		raw, _ := json.Marshal(backendrpc.AppendChangesResponse{Seqs: seqs})
		return http.StatusOK, raw, nil
	case backendrpc.MethodBlobSyncListChanges:
		var req backendrpc.ListChangesRequest
		_ = json.Unmarshal(body, &req)
		var out []backendrpc.BlobChange
		for _, ch := range s.logs[req.Workspace] {
			if ch.Seq > req.Since {
				out = append(out, ch)
			}
		}
		raw, _ := json.Marshal(backendrpc.ListChangesResponse{Changes: out, Head: s.nextSeq[req.Workspace]})
		return http.StatusOK, raw, nil
	case backendrpc.MethodBlobSyncPutSnapshot:
		about, blob := edgeUnpackFile(body)
		var req backendrpc.PutSnapshotRequest
		_ = json.Unmarshal(about, &req)
		if len(blob) > 0 {
			req.Blob = blob
		}
		s.snapshots[req.Workspace] = backendrpc.GetSnapshotResponse{Found: true, CoversSeq: req.CoversSeq, Blob: append([]byte(nil), req.Blob...)}
		raw, _ := json.Marshal(backendrpc.PutSnapshotResponse{Accepted: true})
		return http.StatusOK, raw, nil
	case backendrpc.MethodBlobSyncGetSnapshot:
		var req backendrpc.GetSnapshotRequest
		_ = json.Unmarshal(body, &req)
		snap := s.snapshots[req.Workspace]
		blob := snap.Blob
		snap.Blob = nil
		about, _ := json.Marshal(snap)
		return http.StatusOK, edgePackFile(about, blob), nil
	default:
		return http.StatusNotFound, []byte(`{"code":"Unimplemented","message":"unknown method"}`), nil
	}
}

type edgeTab struct {
	connection.Tab // for what the tests do not need
	mu             sync.Mutex
	srv            *edgeServer
	state          connection.State
	who            connection.Who
}

func newEdgeTab(srv *edgeServer) *edgeTab {
	return &edgeTab{Tab: connection.NewTab(connection.Ports{}), srv: srv, state: connection.State{Kind: connection.SignedOut}}
}

func (t *edgeTab) Start(context.Context) error { return nil }
func (t *edgeTab) Heard(context.Context) error { return nil }
func (t *edgeTab) Now() connection.State {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.state
}
func (t *edgeTab) Check(context.Context) (connection.State, error) { return t.Now(), nil }
func (t *edgeTab) Who() connection.Who {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.who
}

func (t *edgeTab) setSignedOut(kind connection.Kind) {
	t.mu.Lock()
	t.state.Kind = kind
	t.state.Account = connection.Account{}
	t.who = connection.Who{}
	t.mu.Unlock()
}

func (t *edgeTab) setOffline(offline bool) {
	t.srv.mu.Lock()
	t.srv.offline = offline
	t.srv.mu.Unlock()
	t.mu.Lock()
	if offline && t.state.Kind == connection.SignedIn {
		t.state.Kind = connection.Unreachable
	} else if !offline && t.state.Kind == connection.Unreachable {
		t.state.Kind = connection.SignedIn
	}
	t.mu.Unlock()
}

func edgeProblem(field, code string) error {
	var p kernel.Problems
	p.Add(field, code)
	return p.Err()
}

func edgeProblemCode(err error) string {
	var inv *kernel.InvalidError
	if errors.As(err, &inv) && len(inv.Problems) > 0 {
		return inv.Problems[0].Code
	}
	return ""
}

func (t *edgeTab) Find(_ context.Context, address string, _ bool) (connection.Server, error) {
	t.srv.mu.Lock()
	offline, err, srv := t.srv.offline, t.srv.findErr, t.srv.server
	t.srv.mu.Unlock()
	if offline {
		return connection.Server{}, edgeProblem("address", connection.ProblemUnreachable)
	}
	if err != nil {
		return connection.Server{}, err
	}
	srv.Address = strings.TrimRight(address, "/")
	return srv, nil
}

func (t *edgeTab) SignIn(_ context.Context, srv connection.Server, way connection.Way) (connection.State, error) {
	t.srv.mu.Lock()
	defer t.srv.mu.Unlock()
	if t.srv.offline {
		return connection.State{}, edgeProblem("password", connection.ProblemUnreachable)
	}
	if t.srv.signInErr != nil {
		return connection.State{}, t.srv.signInErr
	}
	if way.Kind == connection.WithNewAccount {
		if _, exists := t.srv.accounts[way.Name]; exists {
			return connection.State{}, edgeProblem("name", connection.ProblemTaken)
		}
		if len(way.Password) < 12 {
			return connection.State{}, edgeProblem("password", connection.ProblemPassword)
		}
		t.srv.accounts[way.Name] = way.Password
	} else {
		want, ok := t.srv.accounts[way.Name]
		if !ok || want != way.Password {
			return connection.State{}, edgeProblem("password", connection.ProblemRefused)
		}
	}
	t.mu.Lock()
	t.state = connection.State{
		Kind:    connection.SignedIn,
		Server:  srv,
		Account: connection.Account{ID: "acct-" + way.Name, Name: way.Name},
		Checked: time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC),
	}
	t.who = connection.Who{Server: srv.ID, Account: "acct-" + way.Name, SignIn: "sign-" + way.Name}
	st := t.state
	t.mu.Unlock()
	return st, nil
}

func (t *edgeTab) SignOut(context.Context) (connection.Exit, error) {
	t.srv.mu.Lock()
	offline, err := t.srv.offline, t.srv.signOutErr
	t.srv.mu.Unlock()
	t.mu.Lock()
	t.state.Kind = connection.SignedOut
	t.state.Account = connection.Account{}
	t.who = connection.Who{}
	t.mu.Unlock()
	if offline {
		return connection.Exit{Deleted: true, Told: false}, errors.New("offline")
	}
	if err != nil {
		return connection.Exit{Deleted: true, Told: false}, err
	}
	return connection.Exit{Deleted: true, Told: true}, nil
}

func (t *edgeTab) Devices(context.Context) ([]connection.Device, error) {
	t.srv.mu.Lock()
	defer t.srv.mu.Unlock()
	if t.srv.offline {
		return nil, errors.New("offline")
	}
	if t.srv.devicesErr != nil {
		return nil, t.srv.devicesErr
	}
	if t.Who() == (connection.Who{}) {
		return nil, errors.New("signed out")
	}
	return append([]connection.Device(nil), t.srv.devices...), nil
}

func (t *edgeTab) SignOutDevice(_ context.Context, id string) error {
	t.srv.mu.Lock()
	defer t.srv.mu.Unlock()
	if t.srv.offline {
		return edgeProblem("", connection.ProblemUnreachable)
	}
	if t.srv.signOutDevErr != nil {
		return t.srv.signOutDevErr
	}
	if t.Who() == (connection.Who{}) {
		return errors.New("signed out")
	}
	for i, d := range t.srv.devices {
		if d.ID == id {
			t.srv.devices = append(t.srv.devices[:i], t.srv.devices[i+1:]...)
			return nil
		}
	}
	return kernel.ErrNotFound
}

func (t *edgeTab) SetPassword(_ context.Context, draft connection.PasswordDraft) (connection.State, error) {
	t.srv.mu.Lock()
	defer t.srv.mu.Unlock()
	if t.srv.offline {
		return connection.State{}, edgeProblem("", connection.ProblemUnreachable)
	}
	if t.srv.setPassErr != nil {
		return connection.State{}, t.srv.setPassErr
	}
	t.mu.Lock()
	name := t.state.Account.Name
	st := t.state
	who := t.who
	t.mu.Unlock()
	if who == (connection.Who{}) {
		return connection.State{}, errors.New("signed out")
	}
	if t.srv.accounts[name] != draft.Old {
		return connection.State{}, edgeProblem("old", connection.ProblemRefused)
	}
	t.srv.accounts[name] = draft.New
	return st, nil
}

func edgePackFile(about, file []byte) []byte {
	out := make([]byte, 4, 4+len(about)+len(file))
	binary.BigEndian.PutUint32(out, uint32(len(about)))
	return append(append(out, about...), file...)
}

func edgeUnpackFile(body []byte) (about, file []byte) {
	if len(body) >= 4 {
		n := uint64(binary.BigEndian.Uint32(body))
		if n <= uint64(len(body)-4) {
			return body[4 : 4+n], body[4+n:]
		}
	}
	return body, nil
}

func (t *edgeTab) Send(_ context.Context, _ connection.Who, req connection.Request) (connection.Answer, error) {
	status, body, err := t.srv.handleRPC(req.Path, req.Body)
	if err != nil {
		return connection.Answer{}, err
	}
	ans := connection.Answer{Status: status, Body: io.NopCloser(bytes.NewReader(body))}
	if req.Path == backendrpc.MethodBlobSyncGetSnapshot && status == http.StatusOK {
		ans.Header = map[string]string{"Content-Type": "application/vnd.cashflux.file"}
	}
	return ans, nil
}

type edgeLock struct {
	mu       sync.Mutex
	on       bool
	locked   bool
	passcode string
}

func (l *edgeLock) LockStatus(context.Context) (settings.LockStatus, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return settings.LockStatus{On: l.on}, nil
}
func (l *edgeLock) Locked() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.locked
}
func (l *edgeLock) setLocked(v bool) {
	l.mu.Lock()
	l.locked = v
	l.mu.Unlock()
}
func (l *edgeLock) Unlock(_ context.Context, passcode string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if passcode != l.passcode {
		return errors.New("wrong passcode")
	}
	l.locked = false
	return nil
}
func (l *edgeLock) Verify(_ context.Context, passcode string) error {
	if passcode != l.passcode {
		return errors.New("wrong passcode")
	}
	return nil
}
func (l *edgeLock) Open(closed []byte) ([]byte, error) {
	return edgeCipher{}.Open(closed, l.passcode)
}

type edgeCipher struct{}

func (edgeCipher) Close(plain []byte, passcode string) ([]byte, error) {
	return append([]byte("ENC:"+passcode+":"), plain...), nil
}
func (edgeCipher) Open(closed []byte, passcode string) ([]byte, error) {
	prefix := []byte("ENC:" + passcode + ":")
	if !bytes.HasPrefix(closed, prefix) {
		return nil, errors.New("wrong passcode")
	}
	return bytes.TrimPrefix(closed, prefix), nil
}

type edgeCopies struct {
	mu           sync.Mutex
	localCopies  [][]byte
	serverCopies [][]byte
	err          error
}

func (c *edgeCopies) setErr(err error) {
	c.mu.Lock()
	c.err = err
	c.mu.Unlock()
}

func (c *edgeCopies) KeepSyncCopies(_ context.Context, localJSON, serverJSON []byte) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.err != nil {
		return c.err
	}
	c.localCopies = append(c.localCopies, append([]byte(nil), localJSON...))
	c.serverCopies = append(c.serverCopies, append([]byte(nil), serverJSON...))
	return nil
}

func (c *edgeCopies) KeepSample(ctx context.Context, sampleJSON []byte) error {
	return c.KeepSyncCopies(ctx, sampleJSON, nil)
}

type edgeDrawer struct {
	mu     sync.Mutex
	values map[string]string
	getErr error
	setErr error
	failAt int // 1-indexed Set call to fail, 0 = every Set when setErr != nil
	sets   int
}

func newEdgeDrawer() *edgeDrawer {
	return &edgeDrawer{values: map[string]string{"cashflux:workspaces": edgeWorkspacesJSON}}
}

func (d *edgeDrawer) Get(name string) (string, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.getErr != nil {
		return "", d.getErr
	}
	return d.values[name], nil
}

func (d *edgeDrawer) setWriteErr(err error) {
	d.mu.Lock()
	d.setErr = err
	d.mu.Unlock()
}

func (d *edgeDrawer) Set(values map[string]string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.sets++
	if d.setErr != nil && (d.failAt == 0 || d.sets == d.failAt) {
		return d.setErr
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

type edgeRig struct {
	app     *appstate.App
	srv     *edgeServer
	tab     *edgeTab
	lock    *edgeLock
	copies  *edgeCopies
	drawer  *edgeDrawer
	syncer  *websync.Sync
	api     settings.Sync
	canEdit atomic.Bool
}

func edgeAccount(id, name string, cents int64) domain.Account {
	return domain.Account{
		ID:             id,
		Name:           name,
		OwnerID:        domain.GroupOwnerID,
		Scope:          domain.ScopeShared,
		Currency:       "USD",
		Class:          domain.ClassAsset,
		Type:           domain.TypeChecking,
		OpeningBalance: money.New(cents, "USD"),
	}
}

func newEdgeRig(t *testing.T, srv *edgeServer, cents int64, deviceID string) *edgeRig {
	t.Helper()
	app, err := newTestApp(io.Discard, false)
	if err != nil {
		t.Fatal(err)
	}
	if cents >= 0 {
		if err := app.PutAccount(edgeAccount("acc-1", "Checking", cents)); err != nil {
			t.Fatal(err)
		}
	}
	if srv == nil {
		srv = newEdgeServer()
	}
	tab := newEdgeTab(srv)
	lck := &edgeLock{on: true, locked: false, passcode: "secret-pass"}
	copies := &edgeCopies{}
	drawer := newEdgeDrawer()
	rig := &edgeRig{app: app, srv: srv, tab: tab, lock: lck, copies: copies, drawer: drawer}
	rig.canEdit.Store(true)
	now := time.Date(2026, 12, 23, 14, 0, 0, 0, time.UTC)
	seq := 0
	rig.syncer = websync.New(websync.Options{
		App:         app,
		Tab:         tab,
		Drawer:      drawer,
		Lock:        lck,
		Cipher:      edgeCipher{},
		Copies:      copies,
		CanEdit:     func() bool { return rig.canEdit.Load() },
		AllowUpload: true,
		SameSite:    "https://sync.example",
		DeviceID:    deviceID,
		After:       func(time.Duration, func()) {},
		Now:         func() time.Time { return now },
		NewID:       func() string { seq++; return fmt.Sprintf("%s-id-%d", deviceID, seq) },
	})
	rig.api = rig.syncer
	t.Cleanup(rig.syncer.Close)
	return rig
}

func (r *edgeRig) startSync(t *testing.T, wsID string) {
	t.Helper()
	ctx := t.Context()
	if err := r.api.FindServer(ctx, "https://sync.example"); err != nil {
		t.Fatalf("FindServer: %v", err)
	}
	if err := r.api.SignIn(ctx, settings.SignInDraft{Name: "ana", Password: "correct-horse-battery"}); err != nil {
		t.Fatalf("SignIn: %v", err)
	}
	if err := r.api.Unlock(ctx, "secret-pass"); err != nil {
		t.Fatalf("Unlock: %v", err)
	}
	if err := r.api.StartSync(ctx, wsID); err != nil {
		t.Fatalf("StartSync(%q): %v", wsID, err)
	}
}

func TestSyncEdgeNotConfigured(t *testing.T) {
	ctx := t.Context()

	t.Run("fresh unconfigured device", func(t *testing.T) {
		r := newEdgeRig(t, nil, 10000, "dev-unconf")

		st, err := r.api.SyncStatus(ctx)
		if err != nil || st.State != settings.SyncOff || st.Step != settings.StepServer {
			t.Fatalf("SyncStatus = (%+v, %v), want SyncOff/StepServer", st, err)
		}
		if p, err := r.api.Plan(ctx); err != nil || p.State != settings.PlanNone {
			t.Fatalf("Plan = (%+v, %v), want PlanNone", p, err)
		}
		if c, err := r.api.Conflict(ctx); err != nil || c.ID != "" {
			t.Fatalf("Conflict = (%+v, %v), want empty", c, err)
		}
		if err := r.api.SyncNow(ctx); edgeProblemCode(err) != settings.ProblemOff {
			t.Fatalf("SyncNow while not configured = %v, want ProblemOff", err)
		}
		if err := r.api.FindServer(ctx, "http://insecure.example"); edgeProblemCode(err) != settings.ProblemAddress {
			t.Fatalf("FindServer(http) = %v, want ProblemAddress", err)
		}
		if err := r.api.SignIn(ctx, settings.SignInDraft{Name: "ana", Password: "correct-horse-battery"}); edgeProblemCode(err) != settings.ProblemNoServer {
			t.Fatalf("SignIn before FindServer = %v, want ProblemNoServer", err)
		}
		if err := r.api.StartSync(ctx, ""); edgeProblemCode(err) != settings.ProblemNoServer {
			t.Fatalf("StartSync before sign-in = %v, want ProblemNoServer", err)
		}
		if err := r.api.Unlock(ctx, ""); edgeProblemCode(err) != settings.ProblemPasscode {
			t.Fatalf("Unlock empty = %v, want ProblemPasscode", err)
		}
		if err := r.api.Unlock(ctx, "wrong-passcode"); edgeProblemCode(err) != settings.ProblemPasscode {
			t.Fatalf("Unlock wrong passcode = %v, want ProblemPasscode", err)
		}
		if err := r.api.Resolve(ctx, "c-1", settings.ResolveCombine); err == nil {
			t.Fatal("Resolve succeeded while not configured")
		}
		if err := r.api.SignOutDevice(ctx, "dev-phone"); err == nil {
			t.Fatal("SignOutDevice succeeded while not configured")
		}
		if err := r.api.SetPassword(ctx, settings.PasswordDraft{Old: "correct-horse-battery", New: "new-longer-passphrase"}); err == nil {
			t.Fatal("SetPassword succeeded while not configured")
		}
		if err := r.api.DeleteServerCopy(ctx, "Household"); edgeProblemCode(err) != settings.ProblemOff {
			t.Fatalf("DeleteServerCopy while not configured = %v, want ProblemOff", err)
		}
		if err := r.api.StopSync(ctx); err != nil {
			t.Fatalf("StopSync unconfigured: %v", err)
		}
		if _, err := r.api.SignOut(ctx); err != nil {
			t.Fatalf("SignOut unconfigured: %v", err)
		}
		if r.srv.callCount() != 0 {
			t.Fatalf("unconfigured calls contacted server: %v", r.srv.callsSnapshot())
		}
	})

	t.Run("zero options sync", func(t *testing.T) {
		var zero settings.Sync = websync.New(websync.Options{After: func(time.Duration, func()) {}})
		if st, err := zero.SyncStatus(ctx); err != nil || st.State != settings.SyncOff {
			t.Fatalf("zero SyncStatus = (%+v, %v)", st, err)
		}
		if p, err := zero.Plan(ctx); err != nil || p.State != settings.PlanNone {
			t.Fatalf("zero Plan = (%+v, %v)", p, err)
		}
		if c, err := zero.Conflict(ctx); err != nil || c.ID != "" {
			t.Fatalf("zero Conflict = (%+v, %v)", c, err)
		}
		if err := zero.StartSync(ctx, ""); edgeProblemCode(err) != settings.ProblemNoLock {
			t.Fatalf("zero StartSync = %v, want ProblemNoLock", err)
		}
		if err := zero.SyncNow(ctx); err == nil {
			t.Fatal("zero SyncNow succeeded")
		}
		if err := zero.Resolve(ctx, "c-1", settings.ResolveHere); err == nil {
			t.Fatal("zero Resolve succeeded")
		}
	})
}

func TestSyncEdgeSignedOut(t *testing.T) {
	ctx := t.Context()

	t.Run("configured server before sign-in", func(t *testing.T) {
		r := newEdgeRig(t, nil, 10000, "dev-so1")
		if err := r.api.FindServer(ctx, "https://sync.example"); err != nil {
			t.Fatalf("FindServer: %v", err)
		}
		st, err := r.api.SyncStatus(ctx)
		if err != nil || st.State != settings.SyncSetup || st.Step != settings.StepSignIn {
			t.Fatalf("SyncStatus = (%+v, %v), want SyncSetup/StepSignIn", st, err)
		}
		if p, err := r.api.Plan(ctx); err != nil || p.State != settings.PlanNone {
			t.Fatalf("Plan = (%+v, %v), want PlanNone", p, err)
		}
		if c, err := r.api.Conflict(ctx); err != nil || c.ID != "" {
			t.Fatalf("Conflict = (%+v, %v), want empty", c, err)
		}
		if err := r.api.StartSync(ctx, ""); edgeProblemCode(err) != settings.ProblemNoServer {
			t.Fatalf("StartSync signed out = %v, want ProblemNoServer", err)
		}
		if err := r.api.SyncNow(ctx); edgeProblemCode(err) != settings.ProblemOff {
			t.Fatalf("SyncNow signed out = %v, want ProblemOff", err)
		}
		if err := r.api.Resolve(ctx, "c-1", settings.ResolveCombine); err == nil {
			t.Fatal("Resolve signed out succeeded")
		}
		if err := r.api.SignOutDevice(ctx, "dev-phone"); err == nil {
			t.Fatal("SignOutDevice signed out succeeded")
		}
		if err := r.api.SetPassword(ctx, settings.PasswordDraft{Old: "correct-horse-battery", New: "new-longer-passphrase"}); err == nil {
			t.Fatal("SetPassword signed out succeeded")
		}
		if err := r.api.DeleteServerCopy(ctx, "Household"); edgeProblemCode(err) != settings.ProblemOff {
			t.Fatalf("DeleteServerCopy signed out = %v, want ProblemOff", err)
		}
		if err := r.api.StopSync(ctx); err != nil {
			t.Fatalf("StopSync signed out: %v", err)
		}
		if _, err := r.api.SignOut(ctx); err != nil {
			t.Fatalf("SignOut signed out: %v", err)
		}
	})

	t.Run("active sync after session expires", func(t *testing.T) {
		r := newEdgeRig(t, nil, 10000, "dev-so2")
		r.startSync(t, "")
		r.srv.resetCalls()
		r.tab.setSignedOut(connection.Expired)

		st, err := r.api.SyncStatus(ctx)
		if err != nil || st.State != settings.SyncSignedOut {
			t.Fatalf("SyncStatus expired = (%+v, %v), want SyncSignedOut", st, err)
		}
		if p, err := r.api.Plan(ctx); err != nil || p.Today.IsZero() {
			t.Fatalf("Plan expired = (%+v, %v)", p, err)
		}
		if _, err := r.api.Conflict(ctx); err != nil {
			t.Fatalf("Conflict expired: %v", err)
		}
		if err := r.api.SyncNow(ctx); edgeProblemCode(err) != settings.ProblemNoServer {
			t.Fatalf("SyncNow expired = %v, want ProblemNoServer", err)
		}
		if err := r.api.StartSync(ctx, ""); edgeProblemCode(err) != settings.ProblemNoServer {
			t.Fatalf("StartSync expired = %v, want ProblemNoServer", err)
		}
		if err := r.api.DeleteServerCopy(ctx, "Household"); edgeProblemCode(err) != settings.ProblemNoServer {
			t.Fatalf("DeleteServerCopy expired = %v, want ProblemNoServer", err)
		}
		if err := r.api.SignOutDevice(ctx, "dev-phone"); err == nil {
			t.Fatal("SignOutDevice expired succeeded")
		}
		if err := r.api.SetPassword(ctx, settings.PasswordDraft{Old: "correct-horse-battery", New: "new-longer-passphrase"}); err == nil {
			t.Fatal("SetPassword expired succeeded")
		}
		if r.srv.callCount() != 0 {
			t.Fatalf("expired session sent RPCs: %v", r.srv.callsSnapshot())
		}
		if !r.syncer.Syncing() {
			t.Fatal("expired refusals unexpectedly turned sync off")
		}
		if err := r.api.StopSync(ctx); err != nil || r.syncer.Syncing() {
			t.Fatalf("StopSync expired = %v, syncing=%v", err, r.syncer.Syncing())
		}
	})
}

func TestSyncEdgeOffline(t *testing.T) {
	ctx := t.Context()
	r := newEdgeRig(t, nil, 10000, "dev-off")
	r.startSync(t, "")
	deadline := time.Now().Add(2 * time.Second)
	var stOnline settings.SyncStatus
	for {
		var err error
		stOnline, err = r.api.SyncStatus(ctx)
		if err != nil {
			t.Fatalf("online SyncStatus = (%+v, %v)", stOnline, err)
		}
		if len(stOnline.Devices) == 2 || time.Now().After(deadline) {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if len(stOnline.Devices) != 2 {
		t.Fatalf("online SyncStatus did not populate devices: %+v", stOnline)
	}

	r.tab.setOffline(true)
	r.syncer.NotifyOffline()

	// Queries do not fail offline; Plan reports Reachable=false and SyncStatus keeps cached devices.
	if p, err := r.api.Plan(ctx); err != nil || p.Reachable {
		t.Fatalf("offline Plan = (%+v, %v), want Reachable=false", p, err)
	}
	if st, err := r.api.SyncStatus(ctx); err != nil || len(st.Devices) != 2 {
		t.Fatalf("offline SyncStatus = (%+v, %v), want cached 2 devices", st, err)
	}
	if _, err := r.api.Conflict(ctx); err != nil {
		t.Fatalf("offline Conflict: %v", err)
	}

	// Network-dependent writes fail cleanly offline and preserve local data and sync config.
	if err := r.api.FindServer(ctx, "https://other.example"); edgeProblemCode(err) != settings.ProblemUnreachable {
		t.Fatalf("offline FindServer = %v, want ProblemUnreachable", err)
	}
	if err := r.api.SignIn(ctx, settings.SignInDraft{Name: "ana", Password: "correct-horse-battery"}); edgeProblemCode(err) != settings.ProblemUnreachable {
		t.Fatalf("offline SignIn = %v, want ProblemUnreachable", err)
	}
	if err := r.api.StartSync(ctx, ""); err == nil {
		t.Fatal("offline StartSync succeeded")
	}
	if err := r.api.SyncNow(ctx); err == nil {
		t.Fatal("offline SyncNow succeeded")
	}
	if err := r.api.Unlock(ctx, "secret-pass"); err == nil {
		t.Fatal("offline Unlock while active succeeded")
	}
	if err := r.api.SignOutDevice(ctx, "dev-phone"); err == nil {
		t.Fatal("offline SignOutDevice succeeded")
	}
	if err := r.api.SetPassword(ctx, settings.PasswordDraft{Old: "correct-horse-battery", New: "new-longer-passphrase"}); err == nil {
		t.Fatal("offline SetPassword succeeded")
	}
	if err := r.api.DeleteServerCopy(ctx, "Household"); err == nil {
		t.Fatal("offline DeleteServerCopy succeeded")
	}
	if !r.syncer.Syncing() {
		t.Fatal("offline failures turned sync off")
	}
	if accs := r.app.Accounts(); len(accs) != 1 || accs[0].OpeningBalance.Amount != 10000 {
		t.Fatalf("local data damaged offline: %+v", accs)
	}

	// Local-only StopSync succeeds offline; SignOut clears local sync and surfaces offline server error.
	if err := r.api.StopSync(ctx); err != nil || r.syncer.Syncing() {
		t.Fatalf("offline StopSync = %v, syncing=%v", err, r.syncer.Syncing())
	}
	if _, err := r.api.SignOut(ctx); err == nil {
		t.Fatal("offline SignOut swallowed server error")
	}
}

func TestSyncEdgeViewer(t *testing.T) {
	ctx := t.Context()

	t.Run("viewer can unlock, receive via SyncNow without uploading, and sign out, while mutations are forbidden", func(t *testing.T) {
		r1 := newEdgeRig(t, nil, 10000, "dev-v1")
		r1.startSync(t, "")
		wsID := r1.srv.onlyWorkspaceID(t)

		// Device 2 starts bare and joins the workspace cleanly.
		r2 := newEdgeRig(t, r1.srv, -1, "dev-v2")
		r2.startSync(t, wsID)

		// Device 1 pushes a new account while Device 2 becomes a viewer.
		if err := r1.app.PutAccount(edgeAccount("acc-remote", "From Owner", 45000)); err != nil {
			t.Fatal(err)
		}
		r1.syncer.Committed(ctx, kernel.Receipt{Command: "accounts.add"})
		if err := r1.api.SyncNow(ctx); err != nil {
			t.Fatalf("owner SyncNow: %v", err)
		}

		r2.canEdit.Store(false)
		r2.lock.setLocked(true)
		r1.srv.resetCalls()

		// Read queries succeed.
		if _, err := r2.api.SyncStatus(ctx); err != nil {
			t.Fatalf("viewer SyncStatus: %v", err)
		}
		if _, err := r2.api.Conflict(ctx); err != nil {
			t.Fatalf("viewer Conflict: %v", err)
		}
		if _, err := r2.api.Plan(ctx); err != nil {
			t.Fatalf("viewer Plan: %v", err)
		}

		// Viewer CAN unlock and receive via SyncNow, with ZERO uploads to the server.
		if err := r2.api.Unlock(ctx, "secret-pass"); err != nil {
			t.Fatalf("viewer Unlock: %v", err)
		}
		if err := r2.api.SyncNow(ctx); err != nil {
			t.Fatalf("viewer SyncNow: %v", err)
		}
		if r1.srv.hasCall(backendrpc.MethodBlobSyncAppendChanges) || r1.srv.hasCall(backendrpc.MethodBlobSyncPutSnapshot) {
			t.Fatalf("viewer uploaded to server: %v", r1.srv.callsSnapshot())
		}
		if len(r2.app.Accounts()) != 2 {
			t.Fatalf("viewer did not receive owner's new account: %+v", r2.app.Accounts())
		}

		// Mutating sync commands are forbidden for viewers.
		forbidden := map[string]error{
			"FindServer":       r2.api.FindServer(ctx, "https://other.example"),
			"SignIn":           r2.api.SignIn(ctx, settings.SignInDraft{Name: "ana", Password: "correct-horse-battery"}),
			"StartSync":        r2.api.StartSync(ctx, wsID),
			"SignOutDevice":    r2.api.SignOutDevice(ctx, "dev-phone"),
			"SetPassword":      r2.api.SetPassword(ctx, settings.PasswordDraft{Old: "correct-horse-battery", New: "new-longer-passphrase"}),
			"StopSync":         r2.api.StopSync(ctx),
			"DeleteServerCopy": r2.api.DeleteServerCopy(ctx, "Household"),
		}
		for name, err := range forbidden {
			if !errors.Is(err, kernel.ErrForbidden) {
				t.Errorf("viewer %s = %v, want ErrForbidden", name, err)
			}
		}
		if !r2.syncer.Syncing() {
			t.Fatal("forbidden viewer calls turned sync off")
		}

		// Viewer CAN sign out on this device.
		if _, err := r2.api.SignOut(ctx); err != nil {
			t.Fatalf("viewer SignOut: %v", err)
		}
		if r2.syncer.Syncing() {
			t.Fatal("Syncing() = true after viewer SignOut")
		}
	})

	t.Run("viewer cannot resolve an active conflict", func(t *testing.T) {
		r1 := newEdgeRig(t, nil, 10000, "dev-vc1")
		r1.startSync(t, "")
		wsID := r1.srv.onlyWorkspaceID(t)

		r2 := newEdgeRig(t, r1.srv, 25000, "dev-vc2")
		r2.startSync(t, wsID)
		conflict, err := r2.api.Conflict(ctx)
		if err != nil || conflict.ID == "" {
			t.Fatalf("expected active conflict, got (%+v, %v)", conflict, err)
		}

		r2.canEdit.Store(false)
		waitFor(t, "both initial watches refused", func() bool { return r1.srv.methodCount(backendrpc.MethodBlobSyncWatch) >= 2 })
		r1.srv.resetCalls()
		if err := r2.api.Resolve(ctx, conflict.ID, settings.ResolveServer); !errors.Is(err, kernel.ErrForbidden) {
			t.Fatalf("viewer Resolve = %v, want ErrForbidden", err)
		}
		if still, _ := r2.api.Conflict(ctx); still.ID != conflict.ID {
			t.Fatalf("viewer Resolve altered conflict: %+v", still)
		}
		if r1.srv.callCount() != 0 {
			t.Fatalf("viewer Resolve contacted server: %v", r1.srv.callsSnapshot())
		}
	})
}

func TestSyncEdgeFailureHalfWay(t *testing.T) {
	ctx := t.Context()

	t.Run("FindServer drawer failure leaves server unchanged", func(t *testing.T) {
		r := newEdgeRig(t, nil, 10000, "dev-hf1")
		r.drawer.setWriteErr(errors.New("quota full"))
		if err := r.api.FindServer(ctx, "https://sync.example"); err == nil {
			t.Fatal("FindServer succeeded despite drawer error")
		}
		r.drawer.setWriteErr(nil)
		if st, _ := r.api.SyncStatus(ctx); st.Server != "" || st.State != settings.SyncOff {
			t.Fatalf("server mutated after failed FindServer: %+v", st)
		}
	})

	t.Run("StartSync failure after PutWorkspace rolls back", func(t *testing.T) {
		r := newEdgeRig(t, nil, 10000, "dev-hf2")
		_ = r.api.FindServer(ctx, "https://sync.example")
		_ = r.api.SignIn(ctx, settings.SignInDraft{Name: "ana", Password: "correct-horse-battery"})
		_ = r.api.Unlock(ctx, "secret-pass")
		r.srv.setFailMethod(backendrpc.MethodBlobSyncPutSnapshot, errors.New("snapshot upload failed"))
		r.srv.setFailMethod(backendrpc.MethodBlobSyncAppendChanges, errors.New("append failed"))
		if err := r.api.StartSync(ctx, ""); err == nil {
			t.Fatal("StartSync succeeded despite upload error")
		}
		if r.syncer.Syncing() {
			t.Fatal("failed StartSync left Syncing() == true")
		}
		r.srv.setFailMethod(backendrpc.MethodBlobSyncPutSnapshot, nil)
		r.srv.setFailMethod(backendrpc.MethodBlobSyncAppendChanges, nil)
	})

	t.Run("SyncNow failure after ListChanges preserves local data and retries cleanly", func(t *testing.T) {
		r := newEdgeRig(t, nil, 10000, "dev-hf3")
		r.startSync(t, "")
		if err := r.app.PutAccount(edgeAccount("acc-2", "Savings", 5000)); err != nil {
			t.Fatal(err)
		}
		r.syncer.Committed(ctx, kernel.Receipt{Command: "accounts.add"})
		r.srv.setFailMethod(backendrpc.MethodBlobSyncAppendChanges, errors.New("append failed"))
		if err := r.api.SyncNow(ctx); err == nil {
			t.Fatal("SyncNow succeeded despite AppendChanges error")
		}
		r.srv.setFailMethod(backendrpc.MethodBlobSyncAppendChanges, nil)
		if len(r.app.Accounts()) != 2 {
			t.Fatalf("local accounts lost after failed SyncNow: %+v", r.app.Accounts())
		}
		if err := r.api.SyncNow(ctx); err != nil {
			t.Fatalf("SyncNow retry after recovery: %v", err)
		}
	})

	t.Run("Resolve failure when KeepSyncCopies or server write fails preserves conflict", func(t *testing.T) {
		r1 := newEdgeRig(t, nil, 10000, "dev-hf4a")
		r1.startSync(t, "")
		wsID := r1.srv.onlyWorkspaceID(t)

		r2 := newEdgeRig(t, r1.srv, 25000, "dev-hf4b")
		r2.startSync(t, wsID)
		conflict, err := r2.api.Conflict(ctx)
		if err != nil || conflict.ID == "" {
			t.Fatalf("expected conflict, got (%+v, %v)", conflict, err)
		}

		r2.copies.setErr(errors.New("no room for conflict copies"))
		waitFor(t, "both initial watches refused", func() bool { return r1.srv.methodCount(backendrpc.MethodBlobSyncWatch) >= 2 })
		r1.srv.resetCalls()
		if err := r2.api.Resolve(ctx, conflict.ID, settings.ResolveCombine); err == nil {
			t.Fatal("Resolve succeeded despite KeepSyncCopies error")
		}
		r2.copies.setErr(nil)
		if still, _ := r2.api.Conflict(ctx); still.ID != conflict.ID {
			t.Fatalf("conflict lost after failed KeepSyncCopies: %+v", still)
		}
		if r1.srv.callCount() != 0 {
			t.Fatalf("failed KeepSyncCopies still touched server: %v", r1.srv.callsSnapshot())
		}

		r1.srv.setFailMethod(backendrpc.MethodBlobSyncPutSnapshot, errors.New("write dropped"))
		r1.srv.setFailMethod(backendrpc.MethodBlobSyncAppendChanges, errors.New("write dropped"))
		if err := r2.api.Resolve(ctx, conflict.ID, settings.ResolveHere); err == nil {
			t.Fatal("Resolve(ResolveHere) succeeded despite server write failure")
		}
		// SyncEngine keeps the user's answer in the durable outbox and clears the conflict
		// so nobody is asked again — even across closing and reopening before the network returns.
		if still, err := r2.api.Conflict(ctx); err != nil || still.ID != "" {
			t.Fatalf("Conflict after durable ResolveHere decision = (%+v, %v), want cleared so nobody is asked again", still, err)
		}

		// Close and reopen Device 2 on the same durable drawer BEFORE the network is back.
		r2.syncer.Close()
		reopenedSeq := 100
		reopenedNow := time.Date(2026, 12, 23, 14, 5, 0, 0, time.UTC)
		reopened := websync.New(websync.Options{
			App:         r2.app,
			Tab:         r2.tab,
			Drawer:      r2.drawer,
			Lock:        r2.lock,
			Cipher:      edgeCipher{},
			Copies:      r2.copies,
			CanEdit:     func() bool { return true },
			AllowUpload: true,
			SameSite:    "https://sync.example",
			DeviceID:    "dev-hf4b",
			After:       func(time.Duration, func()) {},
			Now:         func() time.Time { return reopenedNow },
			NewID:       func() string { reopenedSeq++; return fmt.Sprintf("dev-hf4b-reopen-%d", reopenedSeq) },
		})
		t.Cleanup(reopened.Close)
		if err := reopened.Unlock(ctx, "secret-pass"); err != nil {
			t.Logf("reopened Unlock while offline: %v", err)
		}
		if still, err := reopened.Conflict(ctx); err != nil || still.ID != "" {
			t.Fatalf("Conflict reappeared after close+reopen before network return: (%+v, %v)", still, err)
		}

		// Restore network: SyncNow delivers Device 2's chosen household exactly once,
		// and a second SyncNow sends zero duplicate mutations.
		r1.srv.setFailMethod(backendrpc.MethodBlobSyncPutSnapshot, nil)
		r1.srv.setFailMethod(backendrpc.MethodBlobSyncAppendChanges, nil)
		r1.srv.resetCalls()
		if err := reopened.SyncNow(ctx); err != nil {
			t.Fatalf("reopened SyncNow after network return: %v", err)
		}
		firstPushes := 0
		calls := r1.srv.callsSnapshot()
		for _, m := range calls {
			if m == backendrpc.MethodBlobSyncAppendChanges || m == backendrpc.MethodBlobSyncPutSnapshot {
				firstPushes++
			}
		}
		if firstPushes == 0 {
			t.Fatalf("reopened SyncNow did not deliver ResolveHere snapshot: calls=%v", calls)
		}
		r1.srv.resetCalls()
		if err := reopened.SyncNow(ctx); err != nil {
			t.Fatalf("second SyncNow after delivery: %v", err)
		}
		calls = r1.srv.callsSnapshot()
		for _, m := range calls {
			if m == backendrpc.MethodBlobSyncAppendChanges || m == backendrpc.MethodBlobSyncPutSnapshot {
				t.Fatalf("ResolveHere was sent more than once (duplicate %s): calls=%v", m, calls)
			}
		}
		if still, err := reopened.Conflict(ctx); err != nil || still.ID != "" {
			t.Fatalf("Conflict reappeared after delivery: (%+v, %v)", still, err)
		}
		if err := r1.api.SyncNow(ctx); err != nil {
			t.Fatalf("r1 SyncNow to receive ResolveHere: %v", err)
		}
		if got := r1.app.Accounts(); len(got) != 1 || got[0].OpeningBalance.Amount != 25000 {
			t.Fatalf("r1 did not receive Device 2's chosen ResolveHere household ($250): %+v", got)
		}
	})

	t.Run("StopSync, SignOut, and DeleteServerCopy failures preserve consistent state", func(t *testing.T) {
		r := newEdgeRig(t, nil, 10000, "dev-hf5")
		r.startSync(t, "")
		// Let the background watch that starting sync opens arrive first, so that the calls
		// counted below are only those of the action under test.
		waitFor(t, "initial watch refused", func() bool { return r.srv.methodCount(backendrpc.MethodBlobSyncWatch) >= 1 })

		r.drawer.setWriteErr(errors.New("drawer write failed"))
		if err := r.api.StopSync(ctx); err == nil || !r.syncer.Syncing() {
			t.Fatalf("StopSync drawer failure = %v, syncing=%v", err, r.syncer.Syncing())
		}
		if _, err := r.api.SignOut(ctx); err == nil {
			t.Fatal("SignOut succeeded despite drawer error")
		}
		r.srv.resetCalls()
		if err := r.api.DeleteServerCopy(ctx, "Household"); err == nil || !r.syncer.Syncing() {
			t.Fatalf("DeleteServerCopy drawer failure = %v, syncing=%v", err, r.syncer.Syncing())
		}
		if r.srv.callCount() != 0 {
			t.Fatalf("DeleteServerCopy called server despite local drawer failure: %v", r.srv.callsSnapshot())
		}
		r.drawer.setWriteErr(nil)

		// BlobSyncDelete server refusal rolls back local sync to enabled.
		r.srv.setFailMethod(backendrpc.MethodBlobSyncDelete, errors.New("delete refused"))
		if err := r.api.DeleteServerCopy(ctx, "Household"); err == nil {
			t.Fatal("DeleteServerCopy succeeded despite BlobSyncDelete error")
		}
		if !r.syncer.Syncing() {
			t.Fatal("DeleteServerCopy did not roll back local sync after server refusal")
		}
		r.srv.setFailMethod(backendrpc.MethodBlobSyncDelete, nil)
	})
}
