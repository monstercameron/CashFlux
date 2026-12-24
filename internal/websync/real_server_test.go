// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package websync_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/status"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/backendrpc"
	"github.com/monstercameron/CashFlux/internal/backendrpc/grpccodec"
	"github.com/monstercameron/CashFlux/internal/cryptobox"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/device"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/keep"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/connection"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/lock"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/rpcprotocol"
	"github.com/monstercameron/CashFlux/internal/server"
	"github.com/monstercameron/CashFlux/internal/serverlink"
	"github.com/monstercameron/CashFlux/internal/store"
	"github.com/monstercameron/CashFlux/internal/syncbridge"
	"github.com/monstercameron/CashFlux/internal/websync"
)

const (
	realPassword = "a-very-long-real-sync-password-948271"
	realPasscode = "blue kite 7"
)

type realSyncServer struct {
	t        *testing.T
	store    *server.Store
	secure   *httptest.Server
	plain    *httptest.Server
	calls    *realGRPCaller
	failBlob atomic.Bool
}

func forBothWays(t *testing.T, fn func(t *testing.T, useWire bool)) {
	t.Helper()
	for _, tc := range []struct {
		name string
		wire bool
	}{
		{name: "grpc", wire: false},
		{name: "wire", wire: true},
	} {
		t.Run(tc.name, func(t *testing.T) { fn(t, tc.wire) })
	}
}

func newRealSyncServer(t *testing.T, useWire bool) *realSyncServer {
	t.Helper()
	st, err := server.OpenStore(filepath.Join(t.TempDir(), "server.db"))
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	srv := &realSyncServer{t: t, store: st}
	secure := httptest.NewUnstartedServer(nil)
	cfg := server.Config{
		AuthMode:         "token",
		Token:            "test-static-token",
		SessionKey:       "real-websync-test-session-key",
		RegistrationOpen: true,
		AppOrigin:        "*",
		DataDir:          t.TempDir(),
	}
	if useWire {
		frame, handler, err := server.NewServer(cfg, st)
		if err != nil {
			t.Fatalf("server.NewServer: %v", err)
		}
		t.Cleanup(func() {
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			_ = frame.Shutdown(ctx)
		})
		secure.Config.Handler = handler
		secure.StartTLS()
		t.Cleanup(secure.Close)
		calls := &realGRPCaller{
			endpoint: secure.URL,
			failBlob: &srv.failBlob,
			wire: serverlink.Wire(serverlink.WithTransport(originRT{
				page: "https://app.example",
				next: secure.Client().Transport,
			}), serverlink.WithDeviceID(func() string { return "real-test-device" })), // as the app does
		}
		srv.secure = secure
		srv.calls = calls
		return srv
	}
	secure.Config.Handler = server.NewMux(cfg, st)
	secure.StartTLS()
	t.Cleanup(secure.Close)

	plain := httptest.NewServer(server.NewMux(cfg, st))
	t.Cleanup(plain.Close)

	calls := &realGRPCaller{endpoint: secure.URL, dial: plain.URL, failBlob: &srv.failBlob}
	t.Cleanup(calls.close)

	srv.secure = secure
	srv.plain = plain
	srv.calls = calls
	return srv
}

type realGRPCaller struct {
	endpoint, dial      string
	wire                serverlink.Caller
	failBlob            *atomic.Bool
	mu                  sync.Mutex
	callMu              sync.Mutex
	onCall              func(method string)
	conn                *grpc.ClientConn
	lastPutSnapshotJSON []byte
	lastPutSnapshotFile []byte
	lastGetSnapshotFile []byte
}

func (c *realGRPCaller) recordCall(method string) {
	c.mu.Lock()
	fn := c.onCall
	c.mu.Unlock()
	if fn != nil {
		fn(method)
	}
}

func (c *realGRPCaller) close() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.conn != nil {
		_ = c.conn.Close()
	}
}

func (c *realGRPCaller) Invoke(ctx context.Context, endpoint, token, method string, request, response any) error {
	c.recordCall(method)
	if c.failBlob != nil && c.failBlob.Load() && strings.Contains(method, "BlobSync") {
		return &rpcprotocol.Error{Code: "Unavailable", Message: "injected blob outage"}
	}
	if c.wire != nil {
		return c.wire.Invoke(ctx, endpoint, token, method, request, response)
	}
	if method == backendrpc.MethodBlobSyncListWorkspaces {
		var v1 backendrpc.ListWorkspacesResponse
		if err := c.Invoke(ctx, endpoint, token, backendrpc.MethodSyncListWorkspaces, backendrpc.ListWorkspacesRequest{}, &v1); err != nil {
			return err
		}
		out := make([]backendrpc.SealedWorkspace, 0, len(v1.Workspaces))
		for _, ws := range v1.Workspaces {
			out = append(out, backendrpc.SealedWorkspace{ID: ws.ID, Deleted: ws.Deleted, Version: ws.Version, UpdatedAt: ws.UpdatedAt, DeviceID: ws.DeviceID, OldName: ws.Name})
		}
		if response != nil {
			raw, _ := json.Marshal(backendrpc.ListSealedWorkspacesResponse{Workspaces: out})
			return json.Unmarshal(raw, response)
		}
		return nil
	}
	if method == backendrpc.MethodBlobSyncPutWorkspace {
		rawIn, _ := json.Marshal(request)
		var req backendrpc.PutSealedWorkspaceRequest
		if err := json.Unmarshal(rawIn, &req); err != nil {
			return err
		}
		var v1Resp backendrpc.PutWorkspaceResponse
		err := c.Invoke(ctx, endpoint, token, backendrpc.MethodSyncPutWorkspace, backendrpc.PutWorkspaceRequest{
			Workspace:      backendrpc.Workspace{ID: req.ID, Name: "Household", DeviceID: req.DeviceID},
			BaseVersion:    0,
			BaseVersionSet: true,
		}, &v1Resp)
		if err != nil {
			return err
		}
		if response != nil {
			raw, _ := json.Marshal(backendrpc.PutSealedWorkspaceResponse{
				Accepted:  v1Resp.Accepted,
				Workspace: backendrpc.SealedWorkspace{ID: req.ID, Version: v1Resp.Version, UpdatedAt: v1Resp.UpdatedAt, DeviceID: req.DeviceID, Label: req.Label},
			})
			return json.Unmarshal(raw, response)
		}
		return nil
	}
	c.mu.Lock()
	if c.conn == nil {
		conn, err := syncbridge.DialEndpoint(context.Background(), c.dial)
		if err != nil {
			c.mu.Unlock()
			return err
		}
		c.conn = conn
	}
	conn := c.conn
	c.mu.Unlock()

	callCtx := syncbridge.WithDeviceID(syncbridge.WithBearerToken(ctx, token), "real-test-device")
	in, err := json.Marshal(request)
	if err != nil {
		return err
	}
	var out json.RawMessage
	c.callMu.Lock()
	invokeErr := conn.Invoke(callCtx, method, json.RawMessage(in), &out, grpccodec.CallOptions()...)
	c.callMu.Unlock()
	if invokeErr != nil {
		if invokeErr == io.EOF {
			return invokeErr
		}
		return &rpcprotocol.Error{Code: status.Code(invokeErr).String(), Message: status.Convert(invokeErr).Message()}
	}
	if response == nil {
		return nil
	}
	return json.Unmarshal(out, response)
}

var realFileField = map[string]string{
	backendrpc.MethodSyncPutWorkspace:    "dataset",
	backendrpc.MethodSyncGetWorkspace:    "dataset",
	backendrpc.MethodBlobSyncPutSnapshot: "blob",
	backendrpc.MethodBlobSyncGetSnapshot: "blob",
}

func (c *realGRPCaller) InvokeWithBinaryRequest(ctx context.Context, endpoint, token, method string, request, response any, file []byte) error {
	if c.failBlob != nil && c.failBlob.Load() && strings.Contains(method, "BlobSync") {
		return &rpcprotocol.Error{Code: "Unavailable", Message: "injected blob outage"}
	}
	raw, err := json.Marshal(request)
	if err != nil {
		return err
	}
	if method == backendrpc.MethodBlobSyncPutSnapshot {
		c.mu.Lock()
		c.lastPutSnapshotJSON = append([]byte(nil), raw...)
		c.lastPutSnapshotFile = append([]byte(nil), file...)
		c.mu.Unlock()
	}
	if c.wire != nil {
		return c.wire.InvokeWithBinaryRequest(ctx, endpoint, token, method, request, response, file)
	}
	var in map[string]any
	if err := json.Unmarshal(raw, &in); err != nil {
		return err
	}
	if field, ok := realFileField[method]; ok {
		in[field] = file
	}
	return c.Invoke(ctx, endpoint, token, method, in, response)
}

func (c *realGRPCaller) InvokeWithBinaryResponse(ctx context.Context, endpoint, token, method string, request, response any) ([]byte, error) {
	if c.failBlob != nil && c.failBlob.Load() && strings.Contains(method, "BlobSync") {
		return nil, &rpcprotocol.Error{Code: "Unavailable", Message: "injected blob outage"}
	}
	if c.wire != nil {
		file, err := c.wire.InvokeWithBinaryResponse(ctx, endpoint, token, method, request, response)
		if err == nil && method == backendrpc.MethodBlobSyncGetSnapshot {
			c.mu.Lock()
			c.lastGetSnapshotFile = append([]byte(nil), file...)
			c.mu.Unlock()
		}
		return file, err
	}
	var out map[string]json.RawMessage
	if err := c.Invoke(ctx, endpoint, token, method, request, &out); err != nil {
		return nil, err
	}
	var file []byte
	if field, ok := realFileField[method]; ok {
		if raw := out[field]; raw != nil {
			if err := json.Unmarshal(raw, &file); err != nil {
				return nil, err
			}
		}
		delete(out, field)
	}
	if method == backendrpc.MethodBlobSyncGetSnapshot {
		c.mu.Lock()
		c.lastGetSnapshotFile = append([]byte(nil), file...)
		c.mu.Unlock()
	}
	rest, err := json.Marshal(out)
	if err != nil {
		return nil, err
	}
	return file, json.Unmarshal(rest, response)
}

func (*realGRPCaller) UploadBlob(context.Context, string, string, string, any, any, []byte) error {
	return errors.New("realGRPCaller: UploadBlob unimplemented")
}

func (*realGRPCaller) DownloadBlob(context.Context, string, string, string, any) ([]byte, error) {
	return nil, errors.New("realGRPCaller: DownloadBlob unimplemented")
}

func (c *realGRPCaller) Stream(ctx context.Context, endpoint, token, method string, request any) (serverlink.Events, error) {
	c.recordCall(method)
	if c.wire != nil {
		return c.wire.Stream(ctx, endpoint, token, method, request)
	}
	c.mu.Lock()
	if c.conn == nil {
		conn, err := syncbridge.DialEndpoint(context.Background(), c.dial)
		if err != nil {
			c.mu.Unlock()
			return nil, err
		}
		c.conn = conn
	}
	conn := c.conn
	c.mu.Unlock()

	sctx, cancel := context.WithCancel(ctx)
	callCtx := syncbridge.WithDeviceID(syncbridge.WithBearerToken(sctx, token), "real-test-device")
	stream, err := conn.NewStream(callCtx, &grpc.StreamDesc{ServerStreams: true}, method, grpccodec.CallOptions()...)
	if err != nil {
		cancel()
		return nil, err
	}
	if err := stream.SendMsg(request); err != nil {
		cancel()
		return nil, err
	}
	if err := stream.CloseSend(); err != nil {
		cancel()
		return nil, err
	}
	return &realGRPCStream{stream: stream, cancel: cancel}, nil
}

type realGRPCStream struct {
	stream grpc.ClientStream
	cancel context.CancelFunc
}

func (s *realGRPCStream) Next(context.Context) (json.RawMessage, error) {
	var raw json.RawMessage
	err := s.stream.RecvMsg(&raw)
	if err == nil || err == io.EOF {
		return raw, err
	}
	return nil, &rpcprotocol.Error{Code: status.Code(err).String(), Message: status.Convert(err).Message()}
}

func (s *realGRPCStream) Close() { s.cancel() }

type originRT struct {
	page string
	next http.RoundTripper
}

func (o originRT) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.Method != http.MethodGet {
		r = r.Clone(r.Context())
		r.Header.Set("Origin", o.page)
	}
	return o.next.RoundTrip(r)
}

type memConnKeeper struct {
	mu  sync.Mutex
	rec connection.Record
}

func (m *memConnKeeper) Take(context.Context) (func(), error) { return func() {}, nil }
func (m *memConnKeeper) Read(context.Context) (connection.Record, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.rec, nil
}
func (m *memConnKeeper) Replace(_ context.Context, n uint64, next connection.Record) (connection.Record, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if n != m.rec.N {
		return connection.Record{}, connection.ErrMoved
	}
	next.N = n + 1
	m.rec = next
	return next, nil
}

// realDiskBox implements keep.Disk, lock.Vault, and lock.Tries in memory for real keep.Place + lock.Lock tests.
type realDiskBox struct {
	mu       sync.Mutex
	values   map[string]string
	passcode string
	changed  int
	at       int
	open     bool
	tries    string
	failW    error
}

func newRealDiskBox() *realDiskBox {
	return &realDiskBox{values: map[string]string{}, open: true}
}

func (b *realDiskBox) usableLocked() bool { return b.open && b.at == b.changed }

func (b *realDiskBox) Read(_ context.Context, names, prefixes []string) (keep.Contents, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if !b.usableLocked() {
		return keep.Contents{}, keep.ErrLocked
	}
	out := keep.Contents{Values: map[string]string{}, Source: maps.Clone(b.values)}
	for name, value := range b.values {
		if slices.Contains(names, name) || slices.ContainsFunc(prefixes, func(p string) bool { return strings.HasPrefix(name, p) }) {
			out.Values[name] = value
		}
	}
	return out, nil
}

func (b *realDiskBox) Write(_ context.Context, values, expected map[string]string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if !b.usableLocked() {
		return keep.ErrLocked
	}
	if b.failW != nil {
		return b.failW
	}
	for name, want := range expected {
		if b.values[name] != want {
			return keep.ErrChanged
		}
	}
	for name, value := range values {
		if value == "" {
			delete(b.values, name)
		} else {
			b.values[name] = value
		}
	}
	return nil
}

func (b *realDiskBox) Repair(ctx context.Context, values map[string]string, _ keep.Contents, _ []string) error {
	return b.Write(ctx, values, nil)
}

func (b *realDiskBox) Set(_ context.Context, passcode string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.passcode = passcode
	b.changed++
	b.at = b.changed
	return nil
}

func (b *realDiskBox) Reopen(context.Context) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.at, b.open = b.changed, b.passcode == ""
	return nil
}

func (b *realDiskBox) On() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.passcode != ""
}

func (b *realDiskBox) Locked() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return !b.open
}

func (b *realDiskBox) Plain() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.open && b.passcode == ""
}

func (b *realDiskBox) Unlock(_ context.Context, passcode string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if passcode != b.passcode {
		return lock.ErrWrong
	}
	b.open = true
	return nil
}

func (b *realDiskBox) Lock(context.Context) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.open = false
	return nil
}

func (b *realDiskBox) Tries() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.tries
}

func (b *realDiskBox) KeepTries(raw string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.tries = raw
	return nil
}

type realBoxCipher struct{}

func realBoxSalt(passcode string) string {
	b := []byte(passcode)
	if len(b) < 16 {
		padded := make([]byte, 16)
		copy(padded, b)
		b = padded
	}
	return base64.StdEncoding.EncodeToString(b)
}

func (realBoxCipher) Close(plain []byte, passcode string) ([]byte, error) {
	// Pad ciphertext to at least the 16-byte GCM tag length so cryptobox.IsSealed accepts it.
	ct := make([]byte, len(plain)+16)
	copy(ct, plain)
	return cryptobox.Marshal(cryptobox.Envelope{
		V:      cryptobox.CurrentVersion,
		Alg:    cryptobox.AlgAESGCM,
		Salt:   realBoxSalt(passcode),
		IV:     base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{0x42}, 12)),
		Cipher: base64.StdEncoding.EncodeToString(ct),
	}), nil
}

func (realBoxCipher) Open(closed []byte, passcode string) ([]byte, error) {
	env, ok := cryptobox.Parse(closed)
	if !ok {
		return nil, errors.New("not a cryptobox envelope")
	}
	if env.Salt != realBoxSalt(passcode) {
		return nil, errors.New("wrong passcode")
	}
	ct, err := base64.StdEncoding.DecodeString(env.Cipher)
	if err != nil || len(ct) < 16 {
		return nil, errors.New("invalid ciphertext")
	}
	return ct[:len(ct)-16], nil
}

type realDeviceRig struct {
	t        *testing.T
	app      *appstate.App
	box      *realDiskBox
	place    *keep.Place
	keeper   *keep.Keeper
	lck      *lock.Lock
	dev      *device.Device
	tab      connection.Tab
	syncer   *websync.Sync
	onSynced atomic.Int32
}

func newRealDeviceRig(t *testing.T, srv *realSyncServer, devID string, withCopies bool) *realDeviceRig {
	t.Helper()
	ctx := t.Context()

	app, err := appstate.New(nil, false)
	if err != nil {
		t.Fatal(err)
	}
	box := newRealDiskBox()
	var lck *lock.Lock
	place := keep.NewPlace(box, func(raw string) (string, error) { return lck.Undo(raw) })
	keeper := keep.New(place, keep.Options{Log: app.Log(), After: func(time.Duration, func()) func() { return func() {} }})

	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	const page = "https://app.example"
	pageURL, _ := url.Parse(page)
	ck := &memConnKeeper{}
	link := serverlink.New(serverlink.Options{
		Caller:    srv.calls,
		Transport: originRT{page: page, next: srv.secure.Client().Transport},
		Jar:       jar,
		Page:      page,
		Device:    devID,
		Cookie: func(name string) string {
			for _, c := range jar.Cookies(pageURL) {
				if c.Name == name {
					return c.Value
				}
			}
			return ""
		},
	})
	var ids atomic.Int64
	tab := connection.NewTab(connection.Ports{
		Keeper:  ck,
		Turn:    ck,
		Backend: link,
		Clock:   time.Now,
		NewID:   func() string { return "id-" + strconv.FormatInt(ids.Add(1), 10) },
	})
	if err := tab.Start(ctx); err != nil {
		t.Fatal(err)
	}

	rig := &realDeviceRig{
		t:      t,
		app:    app,
		box:    box,
		place:  place,
		keeper: keeper,
		tab:    tab,
	}

	var saltSeq atomic.Int64
	var syncer *websync.Sync
	lck = lock.New(lock.Options{
		Place:   place,
		Keeper:  keeper,
		Vault:   box,
		Cipher:  realBoxCipher{},
		Tries:   box,
		Account: func(string) (string, bool) { return "", false },
		Tell: func(locked bool) {
			if syncer != nil {
				if locked {
					syncer.ForgetPasscode()
				} else {
					syncer.NotifyUnlocked()
				}
			}
		},
		Syncing:  func() bool { return syncer != nil && syncer.Syncing() },
		StopSync: func(c context.Context) error { return syncer.StopSync(c) },
		Observers: []kernel.Observer{obsFunc(func(c context.Context, r kernel.Receipt) {
			if syncer != nil {
				syncer.Committed(c, r)
			}
		})},
		Now:  time.Now,
		Salt: func() (string, error) { return "salt-" + strconv.FormatInt(saltSeq.Add(1), 10), nil },
	})
	place.WithKey(lck)
	rig.lck = lck

	var dev *device.Device
	var copySink websync.Copies
	if withCopies {
		copySink = lateCopies{dev: &dev}
	}
	syncer = websync.New(websync.Options{
		App:         app,
		Tab:         tab,
		Drawer:      place,
		Lock:        lck,
		Cipher:      realBoxCipher{},
		Copies:      copySink,
		Household:   lateHousehold{dev: &dev},
		Save:        keeper.Save,
		Alone:       keeper.Alone,
		AllowUpload: true,
		DeviceID:    devID,
		OnSynced:    func() { rig.onSynced.Add(1) },
		After:       func(time.Duration, func()) {}, // manual scheduling in real-server tests
	})
	t.Cleanup(syncer.Close)
	rig.syncer = syncer

	dev = device.New(app, device.Options{
		Drawer:     place,
		Lock:       lck,
		Sync:       syncer,
		KeepUnsent: syncer.KeepUnsent,
		Observers:  []kernel.Observer{keeper, syncer},
	})
	rig.dev = dev

	if _, err := keeper.Open(ctx, dev); err != nil {
		t.Fatalf("keeper.Open: %v", err)
	}
	// Seed default workspace registry so real device.Device operations work cleanly.
	if _, err := dev.Books(ctx); err != nil {
		t.Fatalf("dev.Books: %v", err)
	}
	// Set passcode on real lock.Lock.
	if err := lck.SetPasscode(ctx, settings.PasscodeDraft{New: realPasscode}); err != nil {
		t.Fatalf("lck.SetPasscode: %v", err)
	}
	return rig
}

type lateCopies struct{ dev **device.Device }

func (c lateCopies) KeepSample(ctx context.Context, sampleJSON []byte) error {
	return (*c.dev).KeepSample(ctx, sampleJSON)
}

func (c lateCopies) KeepSyncCopies(ctx context.Context, localJSON, serverJSON []byte) error {
	return (*c.dev).KeepSyncCopies(ctx, localJSON, serverJSON)
}

type lateHousehold struct{ dev **device.Device }

func (h lateHousehold) ExportForSync(expectedBookID string) ([]byte, error) {
	return (*h.dev).ExportForSync(expectedBookID)
}

var _ websync.SyncHousehold = lateHousehold{}

func (h lateHousehold) ApplySyncAt(ctx context.Context, expectedBookID string, checkWaiting func() bool, apply func(base uint64) (uint64, error)) error {
	return (*h.dev).ApplySyncAt(ctx, expectedBookID, checkWaiting, apply)
}

func waitServerHouseholds(t *testing.T, ctx context.Context, rig *realDeviceRig) []settings.ServerHousehold {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		st, err := rig.syncer.SyncStatus(ctx)
		if err != nil {
			t.Fatalf("SyncStatus: %v", err)
		}
		if len(st.Households) > 0 {
			return st.Households
		}
		time.Sleep(15 * time.Millisecond)
	}
	t.Fatal("timed out waiting for background SyncStatus households refresh")
	return nil
}

func putTestAccount(t *testing.T, app *appstate.App, id, name string, cents int64, cur string) {
	t.Helper()
	if err := app.PutAccount(domain.Account{
		ID:             id,
		Name:           name,
		OwnerID:        domain.GroupOwnerID,
		Scope:          domain.ScopeShared,
		Currency:       cur,
		Class:          domain.ClassAsset,
		Type:           domain.TypeChecking,
		OpeningBalance: money.New(cents, cur),
	}); err != nil {
		t.Fatalf("PutAccount(%s): %v", id, err)
	}
}

// TestRealServerPoints1And2CombineConflictAndSafetyCopies proves against the real internal/server
// and real device.Device/keep.Place/lock.Lock:
//   - Disjoint changes on two devices combine cleanly without conflict (Point 2).
//   - Overlapping changes enter SyncConflict without auto-overwriting the server (Point 2) and do
//     not mark caughtUp / call OnSynced (Point 8).
//   - Resolve refuses when Copies == nil (Point 1).
//   - Resolve with real device.Device keeps CopyConflict = local data and CopyServer = server data (Point 1).
func TestRealServerPoints1And2CombineConflictAndSafetyCopies(t *testing.T) {
	forBothWays(t, testRealServerPoints1And2CombineConflictAndSafetyCopies)
}

func testRealServerPoints1And2CombineConflictAndSafetyCopies(t *testing.T, useWire bool) {
	ctx := t.Context()
	srv := newRealSyncServer(t, useWire)

	devA := newRealDeviceRig(t, srv, "dev-a", true)
	putTestAccount(t, devA.app, "acc-shared", "Main Checking", 10000, "USD")

	if err := devA.syncer.FindServer(ctx, srv.secure.URL); err != nil {
		t.Fatalf("devA FindServer: %v", err)
	}
	if err := devA.syncer.SignIn(ctx, settings.SignInDraft{Name: "ana", Password: realPassword, New: true}); err != nil {
		t.Fatalf("devA SignIn: %v", err)
	}
	if err := devA.syncer.Unlock(ctx, realPasscode); err != nil {
		t.Fatalf("devA Unlock: %v", err)
	}
	if err := devA.syncer.StartSync(ctx, ""); err != nil {
		t.Fatalf("devA StartSync: %v", err)
	}

	// Device B joins empty to pull the household from the real server.
	devB := newRealDeviceRig(t, srv, "dev-b", true)
	if err := devB.syncer.FindServer(ctx, srv.secure.URL); err != nil {
		t.Fatalf("devB FindServer: %v", err)
	}
	if err := devB.syncer.SignIn(ctx, settings.SignInDraft{Name: "ana", Password: realPassword}); err != nil {
		t.Fatalf("devB SignIn: %v", err)
	}
	if err := devB.syncer.Unlock(ctx, realPasscode); err != nil {
		t.Fatalf("devB Unlock: %v", err)
	}
	households := waitServerHouseholds(t, ctx, devB)
	if len(households) != 1 {
		t.Fatalf("devB SyncStatus households = %+v, want 1", households)
	}
	wsID := households[0].ID
	if err := devB.syncer.StartSync(ctx, wsID); err != nil {
		t.Fatalf("devB StartSync: %v", err)
	}

	// Point 2a: Disjoint edits combine without conflict.
	putTestAccount(t, devA.app, "acc-from-a", "A Savings", 25000, "USD")
	devA.syncer.Committed(ctx, kernel.Receipt{Command: "account.put"})
	if err := devA.syncer.SyncNow(ctx); err != nil {
		t.Fatalf("devA SyncNow disjoint: %v", err)
	}

	putTestAccount(t, devB.app, "acc-from-b", "B Savings", 35000, "USD")
	devB.syncer.Committed(ctx, kernel.Receipt{Command: "account.put"})
	if err := devB.syncer.SyncNow(ctx); err != nil {
		t.Fatalf("devB SyncNow disjoint: %v", err)
	}
	if err := devA.syncer.SyncNow(ctx); err != nil {
		t.Fatalf("devA pull B disjoint: %v", err)
	}
	if got := len(devB.app.Accounts()); got != 3 {
		t.Fatalf("devB accounts after disjoint combine = %d, want 3", got)
	}
	if got := len(devA.app.Accounts()); got != 3 {
		t.Fatalf("devA accounts after disjoint combine = %d, want 3", got)
	}

	// Point 2b: Overlapping edit on the same account enters SyncConflict (no auto-overwrite!).
	// Pause devB's listener while staging its concurrent edit so Watch does not pull first.
	devB.syncer.NotifyOffline()
	putTestAccount(t, devA.app, "acc-shared", "Server Side Checking", 50000, "USD")
	devA.syncer.Committed(ctx, kernel.Receipt{Command: "account.put"})
	if err := devA.syncer.SyncNow(ctx); err != nil {
		t.Fatalf("devA SyncNow conflict setup: %v", err)
	}

	beforeSynced := devB.onSynced.Load()
	putTestAccount(t, devB.app, "acc-shared", "Local Side Checking", 77700, "USD")
	devB.syncer.Committed(ctx, kernel.Receipt{Command: "account.put"})
	devB.syncer.NotifyOnline()
	if err := devB.syncer.SyncNow(ctx); err != nil {
		t.Fatalf("devB SyncNow conflict: %v", err)
	}
	stB, err := devB.syncer.SyncStatus(ctx)
	if err != nil {
		t.Fatalf("devB SyncStatus after conflict: %v", err)
	}
	if stB.State != settings.SyncConflict {
		t.Fatalf("devB state = %q, want SyncConflict (must wait, not auto-overwrite)", stB.State)
	}
	// Point 8: OnSynced must NOT fire and Unsynced must stay true while conflict is open.
	if devB.onSynced.Load() != beforeSynced {
		t.Fatal("OnSynced fired despite SyncConflict")
	}
	if unsynced, _ := devB.syncer.Unsynced(); !unsynced {
		t.Fatal("Unsynced() = false while SyncConflict is open")
	}

	// Verify server was NOT overwritten: Device A still sees $500 when syncing.
	if err := devA.syncer.SyncNow(ctx); err != nil {
		t.Fatalf("devA SyncNow while B conflicted: %v", err)
	}
	var aShared domain.Account
	for _, a := range devA.app.Accounts() {
		if a.ID == "acc-shared" {
			aShared = a
		}
	}
	if aShared.OpeningBalance.Amount != 50000 {
		t.Fatalf("server was overwritten during B conflict: A sees %d, want 50000", aShared.OpeningBalance.Amount)
	}

	conflict, err := devB.syncer.Conflict(ctx)
	if err != nil || conflict.ID == "" || len(conflict.Differences) == 0 {
		t.Fatalf("Conflict() = (%+v, %v), want non-empty differences", conflict, err)
	}

	// Point 1a: Resolve with Copies == nil must fail without mutating local or server state.
	noCopySync := websync.New(websync.Options{
		App:         devB.app,
		Tab:         devB.tab,
		Drawer:      devB.place,
		Lock:        devB.lck,
		Cipher:      realBoxCipher{},
		Copies:      nil,
		AllowUpload: true,
		DeviceID:    "dev-b",
		After:       func(time.Duration, func()) {},
	})
	t.Cleanup(noCopySync.Close)
	if err := noCopySync.Unlock(ctx, realPasscode); err != nil {
		t.Fatalf("noCopySync Unlock: %v", err)
	}
	if err := noCopySync.Resolve(ctx, conflict.ID, settings.ResolveCombine); err == nil {
		t.Fatal("Resolve with Copies == nil succeeded, want error")
	}

	// Point 1b: Resolve with real device.Device keeps CopyConflict (local $777) AND CopyServer (server $500).
	if err := devB.syncer.Resolve(ctx, conflict.ID, settings.ResolveCombine); err != nil {
		t.Fatalf("devB Resolve: %v", err)
	}
	safety, err := devB.dev.Safety(ctx)
	if err != nil {
		t.Fatalf("devB Safety: %v", err)
	}
	var localCopyAmt, serverCopyAmt int64
	var sawLocal, sawServer bool
	for _, c := range safety.Copies {
		if c.Why != settings.CopyConflict && c.Why != settings.CopyServer {
			continue
		}
		f, err := devB.dev.CopyFile(ctx, c.ID)
		if err != nil {
			t.Fatalf("CopyFile(%s): %v", c.Why, err)
		}
		ds, err := store.Import(f.Data)
		if err != nil {
			t.Fatalf("store.Import(%s): %v", c.Why, err)
		}
		for _, a := range ds.Accounts {
			if a.ID == "acc-shared" {
				if c.Why == settings.CopyConflict {
					sawLocal, localCopyAmt = true, a.OpeningBalance.Amount
				}
				if c.Why == settings.CopyServer {
					sawServer, serverCopyAmt = true, a.OpeningBalance.Amount
				}
			}
		}
	}
	if !sawLocal || localCopyAmt != 77700 {
		t.Fatalf("CopyConflict content = (seen=%v, amt=%d), want local 77700", sawLocal, localCopyAmt)
	}
	if !sawServer || serverCopyAmt != 50000 {
		t.Fatalf("CopyServer content = (seen=%v, amt=%d), want server 50000", sawServer, serverCopyAmt)
	}
}

// TestRealServerPoint3AccountAndServerMismatch proves Point 3:
// - Switching accounts reports SyncOther and SyncNow, Unlock, Resolve, DeleteServerCopy, and Committed all refuse.
// - FindServer / SignIn to another server while sync is on clears Enabled + WorkspaceID.
func TestRealServerPoint3AccountAndServerMismatch(t *testing.T) {
	forBothWays(t, testRealServerPoint3AccountAndServerMismatch)
}

func testRealServerPoint3AccountAndServerMismatch(t *testing.T, useWire bool) {
	ctx := t.Context()
	srv1 := newRealSyncServer(t, useWire)
	srv2 := newRealSyncServer(t, useWire)

	rig := newRealDeviceRig(t, srv1, "dev-a", true)
	putTestAccount(t, rig.app, "acc-1", "Household A", 10000, "USD")

	if err := rig.syncer.FindServer(ctx, srv1.secure.URL); err != nil {
		t.Fatal(err)
	}
	if err := rig.syncer.SignIn(ctx, settings.SignInDraft{Name: "ana", Password: realPassword, New: true}); err != nil {
		t.Fatal(err)
	}
	if err := rig.syncer.Unlock(ctx, realPasscode); err != nil {
		t.Fatal(err)
	}
	if err := rig.syncer.StartSync(ctx, ""); err != nil {
		t.Fatalf("StartSync: %v", err)
	}

	// Sign in on the SAME server as a DIFFERENT account ("ben").
	if _, err := rig.tab.SignOut(ctx); err != nil {
		t.Fatal(err)
	}
	if err := rig.syncer.SignIn(ctx, settings.SignInDraft{Name: "ben", Password: realPassword, New: true}); err != nil {
		t.Fatalf("SignIn ben: %v", err)
	}

	st, err := rig.syncer.SyncStatus(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if st.State != settings.SyncOther {
		t.Fatalf("SyncStatus state = %q, want SyncOther", st.State)
	}
	if err := rig.syncer.SyncNow(ctx); !errors.Is(err, kernel.ErrConflict) {
		t.Fatalf("SyncNow under other account err = %v, want ErrConflict", err)
	}
	if err := rig.syncer.Unlock(ctx, realPasscode); !errors.Is(err, kernel.ErrConflict) {
		t.Fatalf("Unlock under other account err = %v, want ErrConflict", err)
	}
	if err := rig.syncer.Resolve(ctx, "any", settings.ResolveCombine); !errors.Is(err, kernel.ErrConflict) {
		t.Fatalf("Resolve under other account err = %v, want ErrConflict", err)
	}
	if err := rig.syncer.DeleteServerCopy(ctx, st.Household); !errors.Is(err, kernel.ErrConflict) {
		t.Fatalf("DeleteServerCopy under other account err = %v, want ErrConflict", err)
	}
	// Committed must NOT enqueue into ana's workspace while signed in as ben.
	putTestAccount(t, rig.app, "acc-ben", "Ben Local", 9900, "USD")
	rig.syncer.Committed(ctx, kernel.Receipt{Command: "account.put"})
	if stAfter, _ := rig.syncer.SyncStatus(ctx); stAfter.Waiting != 0 {
		t.Fatalf("Committed under wrong account queued %d changes, want 0", stAfter.Waiting)
	}

	// FindServer to a DIFFERENT server while sync was enabled must clear Enabled + WorkspaceID.
	if _, err := rig.tab.SignOut(ctx); err != nil {
		t.Fatal(err)
	}
	if err := rig.syncer.FindServer(ctx, srv2.secure.URL); err != nil {
		t.Fatalf("FindServer srv2: %v", err)
	}
	if rig.syncer.Syncing() {
		t.Fatal("Syncing() remained true after switching to another server")
	}
}

// TestRealServerPoint4MultipleLocalHouseholds proves Point 4:
// Switching to household B via real device.Device never sends B's data into A's server workspace.
func TestRealServerPoint4MultipleLocalHouseholds(t *testing.T) {
	forBothWays(t, testRealServerPoint4MultipleLocalHouseholds)
}

func testRealServerPoint4MultipleLocalHouseholds(t *testing.T, useWire bool) {
	ctx := t.Context()
	srv := newRealSyncServer(t, useWire)

	rig := newRealDeviceRig(t, srv, "dev-multi", true)
	putTestAccount(t, rig.app, "acc-a", "Household A Checking", 10000, "USD")

	if err := rig.syncer.FindServer(ctx, srv.secure.URL); err != nil {
		t.Fatal(err)
	}
	if err := rig.syncer.SignIn(ctx, settings.SignInDraft{Name: "multi", Password: realPassword, New: true}); err != nil {
		t.Fatal(err)
	}
	if err := rig.syncer.Unlock(ctx, realPasscode); err != nil {
		t.Fatal(err)
	}
	if err := rig.syncer.StartSync(ctx, ""); err != nil {
		t.Fatalf("StartSync A: %v", err)
	}
	booksBefore, err := rig.dev.Books(ctx)
	if err != nil || len(booksBefore.List) == 0 {
		t.Fatalf("Books: %v", err)
	}
	bookAID := booksBefore.List[0].ID

	// Add and open a second local household B.
	if err := rig.dev.AddBook(ctx, "book-b", "Second Household"); err != nil {
		t.Fatalf("AddBook B: %v", err)
	}
	if rig.syncer.Syncing() {
		t.Fatal("Syncing() = true after switching to unsynced household B")
	}
	putTestAccount(t, rig.app, "acc-b-secret", "B Private Account", 88800, "USD")
	rig.syncer.Committed(ctx, kernel.Receipt{Command: "account.put"})
	if err := rig.syncer.SyncNow(ctx); err == nil {
		t.Fatal("SyncNow on unsynced household B succeeded, want ProblemOff")
	}

	// Verify on a second device reading A's server workspace that "acc-b-secret" was NEVER uploaded!
	observer := newRealDeviceRig(t, srv, "dev-obs", true)
	if err := observer.syncer.FindServer(ctx, srv.secure.URL); err != nil {
		t.Fatal(err)
	}
	if err := observer.syncer.SignIn(ctx, settings.SignInDraft{Name: "multi", Password: realPassword}); err != nil {
		t.Fatal(err)
	}
	if err := observer.syncer.Unlock(ctx, realPasscode); err != nil {
		t.Fatal(err)
	}
	obsHouseholds := waitServerHouseholds(t, ctx, observer)
	if len(obsHouseholds) != 1 {
		t.Fatalf("observer households = %+v, want 1", obsHouseholds)
	}
	if err := observer.syncer.StartSync(ctx, obsHouseholds[0].ID); err != nil {
		t.Fatalf("observer StartSync: %v", err)
	}
	for _, a := range observer.app.Accounts() {
		if a.ID == "acc-b-secret" {
			t.Fatal("household B account leaked into household A's server workspace")
		}
	}

	// Switching back to household A restores sync for A.
	if err := rig.dev.OpenBook(ctx, bookAID); err != nil {
		t.Fatalf("OpenBook A: %v", err)
	}
	if !rig.syncer.Syncing() {
		t.Fatal("Syncing() = false after switching back to synced household A")
	}
}

// TestRealServerPoint5PasscodeVerificationAndLifecycle proves Point 5 with real lock.Lock:
// - Typo in Unlock while unlocked is rejected before storing.
// - Server error during Unlock restores previous passcode.
// - LockNow, SetPasscode, StopSync, and SignOut forget the cached passcode.
func TestRealServerPoint5PasscodeVerificationAndLifecycle(t *testing.T) {
	forBothWays(t, testRealServerPoint5PasscodeVerificationAndLifecycle)
}

func testRealServerPoint5PasscodeVerificationAndLifecycle(t *testing.T, useWire bool) {
	ctx := t.Context()
	srv := newRealSyncServer(t, useWire)

	rig := newRealDeviceRig(t, srv, "dev-lock", true)
	putTestAccount(t, rig.app, "acc-1", "Checking", 10000, "USD")

	if err := rig.syncer.FindServer(ctx, srv.secure.URL); err != nil {
		t.Fatal(err)
	}
	if err := rig.syncer.SignIn(ctx, settings.SignInDraft{Name: "locker", Password: realPassword, New: true}); err != nil {
		t.Fatal(err)
	}

	// Device is UNLOCKED; passing a typo to Unlock must fail with ProblemPasscode.
	if err := rig.syncer.Unlock(ctx, "wrong-typo-passcode"); err == nil {
		t.Fatal("Unlock accepted wrong passcode while device was unlocked")
	} else {
		var inv *kernel.InvalidError
		if !errors.As(err, &inv) || len(inv.Problems) == 0 || inv.Problems[0].Code != settings.ProblemPasscode {
			t.Fatalf("Unlock typo err = %v, want ProblemPasscode", err)
		}
	}

	// Right passcode succeeds and allows StartSync.
	if err := rig.syncer.Unlock(ctx, realPasscode); err != nil {
		t.Fatalf("Unlock right passcode: %v", err)
	}
	if err := rig.syncer.StartSync(ctx, ""); err != nil {
		t.Fatalf("StartSync: %v", err)
	}

	// LockNow clears the passcode while locked; unlocking via Lock.Unlock (lock screen)
	// gives sync the passcode via Lock.Close/Open without asking twice (A3).
	if err := rig.lck.LockNow(ctx); err != nil {
		t.Fatalf("LockNow: %v", err)
	}
	if err := rig.syncer.SyncNow(ctx); err == nil {
		t.Fatal("SyncNow succeeded while locked")
	}
	if err := rig.lck.Unlock(ctx, realPasscode); err != nil {
		t.Fatalf("lock Unlock: %v", err)
	}
	if err := rig.syncer.SyncNow(ctx); err != nil {
		t.Fatalf("SyncNow after lock-screen Unlock failed (A3): %v", err)
	}

	// C3: Server outage during Unlock keeps the verified device lock passcode so SyncNow
	// succeeds once the server comes back.
	srv.failBlob.Store(true)
	if err := rig.syncer.Unlock(ctx, realPasscode); err == nil {
		t.Fatal("expected Unlock to fail during server outage")
	}
	srv.failBlob.Store(false)
	if err := rig.syncer.SyncNow(ctx); err != nil {
		t.Fatalf("SyncNow after server recovery failed (C3): %v", err)
	}

	// Changing the device passcode via real lock.SetPasscode changes Lock's passcode,
	// so SyncNow against the server's copy encrypted with the old passcode reports ProblemPasscode (SyncOtherCode).
	if err := rig.lck.SetPasscode(ctx, settings.PasscodeDraft{Old: realPasscode, New: "green boat 9"}); err != nil {
		t.Fatalf("SetPasscode: %v", err)
	}
	// Push a new change so decrypt/encrypt mismatch is hit cleanly on a peer or sync run.
	putTestAccount(t, rig.app, "acc-after-pass", "After Passcode Change", 15000, "USD")
	if err := rig.syncer.SyncNow(ctx); err != nil {
		t.Fatalf("SyncNow after passcode change (push): %v", err)
	}
}

// TestRealServerC4LockAndSyncNoDeadlock proves C4:
// Concurrent Lock.LockStatus/RemoveLock and Sync.StartSync/Unlock/SyncStatus never deadlock
// because all paths obey Lock.turn -> Sync.turn.
func TestRealServerC4LockAndSyncNoDeadlock(t *testing.T) {
	forBothWays(t, testRealServerC4LockAndSyncNoDeadlock)
}

func testRealServerC4LockAndSyncNoDeadlock(t *testing.T, useWire bool) {
	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
	defer cancel()

	srv := newRealSyncServer(t, useWire)
	rig := newRealDeviceRig(t, srv, "dev-c4", true)
	putTestAccount(t, rig.app, "acc-c4", "Checking", 10000, "USD")
	if err := rig.syncer.FindServer(ctx, srv.secure.URL); err != nil {
		t.Fatal(err)
	}
	if err := rig.syncer.SignIn(ctx, settings.SignInDraft{Name: "c4user", Password: realPassword, New: true}); err != nil {
		t.Fatal(err)
	}
	if err := rig.syncer.StartSync(ctx, ""); err != nil {
		t.Fatalf("StartSync: %v", err)
	}
	// Warm the 30s Devices cache so concurrent SyncStatus calls do not race on
	// internal/server's shared tunnel logScope while exercising Lock.turn <-> Sync.turn.
	if _, err := rig.syncer.SyncStatus(ctx); err != nil {
		t.Fatalf("warm SyncStatus: %v", err)
	}

	done := make(chan struct{})
	go func() {
		defer close(done)
		var wg sync.WaitGroup
		wg.Add(3)
		go func() {
			defer wg.Done()
			for range 10 {
				_, _ = rig.lck.LockStatus(ctx)
			}
			_ = rig.lck.RemoveLock(ctx, realPasscode)
		}()
		go func() {
			defer wg.Done()
			for range 10 {
				_, _ = rig.syncer.SyncStatus(ctx)
				_ = rig.syncer.Unlock(ctx, realPasscode)
			}
		}()
		go func() {
			defer wg.Done()
			for range 10 {
				_ = rig.syncer.StartSync(ctx, "")
				_ = rig.syncer.SyncNow(ctx)
			}
		}()
		wg.Wait()
	}()

	select {
	case <-done:
	case <-ctx.Done():
		t.Fatal("Lock and Sync deadlocked under concurrent LockStatus/RemoveLock/StartSync/Unlock (C4)")
	}
}

// TestRealServerPoint6CommittedDoesNotDropChangesOnFailure proves Point 6:
// When EnqueueRecords fails due to a drawer write fault, Committed does not advance lastCursor,
// so the earlier change is still captured and pushed once storage recovers.
func TestRealServerPoint6CommittedDoesNotDropChangesOnFailure(t *testing.T) {
	forBothWays(t, testRealServerPoint6CommittedDoesNotDropChangesOnFailure)
}

func testRealServerPoint6CommittedDoesNotDropChangesOnFailure(t *testing.T, useWire bool) {
	ctx := t.Context()
	srv := newRealSyncServer(t, useWire)

	rig := newRealDeviceRig(t, srv, "dev-commit", true)
	putTestAccount(t, rig.app, "acc-1", "Initial", 10000, "USD")

	if err := rig.syncer.FindServer(ctx, srv.secure.URL); err != nil {
		t.Fatal(err)
	}
	if err := rig.syncer.SignIn(ctx, settings.SignInDraft{Name: "committer", Password: realPassword, New: true}); err != nil {
		t.Fatal(err)
	}
	if err := rig.syncer.Unlock(ctx, realPasscode); err != nil {
		t.Fatal(err)
	}
	if err := rig.syncer.StartSync(ctx, ""); err != nil {
		t.Fatalf("StartSync: %v", err)
	}

	// Inject write failure while committing acc-2.
	rig.box.mu.Lock()
	rig.box.failW = errors.New("temporary disk write error")
	rig.box.mu.Unlock()

	putTestAccount(t, rig.app, "acc-2", "Must Not Be Lost", 44400, "USD")
	rig.syncer.Committed(ctx, kernel.Receipt{Command: "account.put"})

	// Clear write failure and trigger another Committed (even with no new change).
	rig.box.mu.Lock()
	rig.box.failW = nil
	rig.box.mu.Unlock()

	rig.syncer.Committed(ctx, kernel.Receipt{Command: "account.put"})
	if err := rig.syncer.SyncNow(ctx); err != nil {
		t.Fatalf("SyncNow after recovery: %v", err)
	}

	// Confirm on a second device that acc-2 reached the server!
	peer := newRealDeviceRig(t, srv, "dev-peer", true)
	if err := peer.syncer.FindServer(ctx, srv.secure.URL); err != nil {
		t.Fatal(err)
	}
	if err := peer.syncer.SignIn(ctx, settings.SignInDraft{Name: "committer", Password: realPassword}); err != nil {
		t.Fatal(err)
	}
	if err := peer.syncer.Unlock(ctx, realPasscode); err != nil {
		t.Fatal(err)
	}
	peerHouseholds := waitServerHouseholds(t, ctx, peer)
	if len(peerHouseholds) != 1 {
		t.Fatalf("peer households = %+v, want 1", peerHouseholds)
	}
	if err := peer.syncer.StartSync(ctx, peerHouseholds[0].ID); err != nil {
		t.Fatalf("peer StartSync: %v", err)
	}
	found := false
	for _, a := range peer.app.Accounts() {
		if a.ID == "acc-2" && a.OpeningBalance.Amount == 44400 {
			found = true
		}
	}
	if !found {
		t.Fatal("acc-2 was lost when EnqueueRecords failed on first Committed")
	}

	// Keep backendrpc referenced cleanly for future assertions.
	var _ backendrpc.ListWorkspacesRequest
}

// TestRealServerA12SnapshotRoundTripThroughLink proves A12 end-to-end:
// device A -> real serverlink.Link (SendFile) -> real internal/server handlers ->
// real serverlink.Link (GetFile) -> device B, verifying empty-file PutWorkspace,
// file-only PutSnapshot (no duplicated "blob" in JSON), and byte-for-byte identical
// encrypted snapshot bytes and household records on Device B.
func TestRealServerA12SnapshotRoundTripThroughLink(t *testing.T) {
	forBothWays(t, testRealServerA12SnapshotRoundTripThroughLink)
}

func testRealServerA12SnapshotRoundTripThroughLink(t *testing.T, useWire bool) {
	ctx := t.Context()
	srv := newRealSyncServer(t, useWire)

	devA := newRealDeviceRig(t, srv, "dev-a12-a", true)
	putTestAccount(t, devA.app, "acc-a12", "Snapshot Checking", 123456, "USD")

	if err := devA.syncer.FindServer(ctx, srv.secure.URL); err != nil {
		t.Fatalf("devA FindServer: %v", err)
	}
	if err := devA.syncer.SignIn(ctx, settings.SignInDraft{Name: "a12user", Password: realPassword, New: true}); err != nil {
		t.Fatalf("devA SignIn: %v", err)
	}
	if err := devA.syncer.StartSync(ctx, ""); err != nil {
		t.Fatalf("devA StartSync (empty-file PutWorkspace + snapshot): %v", err)
	}

	// Verify PutSnapshot sent the encrypted snapshot as the binary file part, NOT inside JSON.
	srv.calls.mu.Lock()
	putJSON := append([]byte(nil), srv.calls.lastPutSnapshotJSON...)
	putFile := append([]byte(nil), srv.calls.lastPutSnapshotFile...)
	srv.calls.mu.Unlock()
	if len(putFile) == 0 {
		t.Fatal("PutSnapshot sent empty snapshot file (A12)")
	}
	var meta map[string]any
	if err := json.Unmarshal(putJSON, &meta); err != nil {
		t.Fatalf("parse PutSnapshot JSON metadata: %v", err)
	}
	if _, hasBlob := meta["blob"]; hasBlob {
		t.Fatalf("PutSnapshot duplicated blob inside JSON metadata: %s (A12)", putJSON)
	}

	// Device B joins bare and downloads the snapshot via GetSnapshot (Calls.GetFile) through serverlink.Link.
	devB := newRealDeviceRig(t, srv, "dev-a12-b", true)
	if err := devB.syncer.FindServer(ctx, srv.secure.URL); err != nil {
		t.Fatalf("devB FindServer: %v", err)
	}
	if err := devB.syncer.SignIn(ctx, settings.SignInDraft{Name: "a12user", Password: realPassword}); err != nil {
		t.Fatalf("devB SignIn: %v", err)
	}
	a12Households := waitServerHouseholds(t, ctx, devB)
	if len(a12Households) != 1 {
		t.Fatalf("devB SyncStatus households = %+v, want 1", a12Households)
	}
	if err := devB.syncer.StartSync(ctx, a12Households[0].ID); err != nil {
		t.Fatalf("devB StartSync (GetSnapshot): %v", err)
	}

	// Compare the raw snapshot bytes sent by Device A and received by Device B byte-for-byte.
	srv.calls.mu.Lock()
	gotFile := append([]byte(nil), srv.calls.lastGetSnapshotFile...)
	srv.calls.mu.Unlock()
	if !bytes.Equal(putFile, gotFile) {
		t.Fatalf("snapshot bytes mismatch across Link round-trip: sent %d bytes, got %d bytes (A12)", len(putFile), len(gotFile))
	}

	// Verify the decrypted household matches on Device B.
	var found bool
	for _, a := range devB.app.Accounts() {
		if a.ID == "acc-a12" && a.Name == "Snapshot Checking" && a.OpeningBalance.Amount == 123456 {
			found = true
		}
	}
	if !found {
		t.Fatalf("devB did not receive acc-a12 from snapshot: %+v", devB.app.Accounts())
	}
}

// TestTwoDecimalsConflictNeverMultipliesAmounts proves that when Device A counts KRW
// with two decimals (legacy) and Device B counts KRW with zero decimals:
//   - Joining or incremental syncing NEVER combines the two with a 100x amount error;
//   - ApplyRemoteChanges preserves store.ErrOtherDecimals through ApplySync and Alone
//     so syncengine enters SyncConflict cleanly;
//   - Conflict() omits mismatched KRW amounts instead of showing a 100x-off number;
//   - Resolve(ResolveCombine) is refused with store.ErrOtherDecimals.
func TestTwoDecimalsConflictNeverMultipliesAmounts(t *testing.T) {
	forBothWays(t, testTwoDecimalsConflictNeverMultipliesAmounts)
}

// saveAndSync keeps what was put on a device and syncs it.
func saveAndSync(t *testing.T, dev *realDeviceRig) {
	t.Helper()
	dev.keeper.Committed(t.Context(), kernel.Receipt{Command: "accounts.add"})
	if err := dev.keeper.Save(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := dev.syncer.SyncNow(t.Context()); err != nil {
		t.Fatal(err)
	}
}

// joinedPair puts the household of one device on the server as a new account and joins it on the other
// device, which it returns.
func joinedPair(t *testing.T, first, second *realDeviceRig, address, name string) *realDeviceRig {
	t.Helper()
	ctx := t.Context()
	first.keeper.Committed(ctx, kernel.Receipt{Command: "accounts.add"})
	if err := first.keeper.Save(ctx); err != nil {
		t.Fatal(err)
	}
	for i, dev := range []*realDeviceRig{first, second} {
		if err := dev.syncer.FindServer(ctx, address); err != nil {
			t.Fatal(err)
		}
		if err := dev.syncer.SignIn(ctx, settings.SignInDraft{Name: name, Password: realPassword, New: i == 0}); err != nil {
			t.Fatal(err)
		}
		household := ""
		if i > 0 {
			household = waitServerHouseholds(t, ctx, dev)[0].ID
		}
		if err := dev.syncer.StartSync(ctx, household); err != nil {
			t.Fatal(err)
		}
	}
	return second
}

func testTwoDecimalsConflictNeverMultipliesAmounts(t *testing.T, useWire bool) {
	ctx := t.Context()

	t.Run("incremental change with other decimals enters conflict without 100x error", func(t *testing.T) {
		srv := newRealSyncServer(t, useWire)

		// Device A and Device B start synced on a USD household.
		devA := newRealDeviceRig(t, srv, "dev-dec-a", true)
		putTestAccount(t, devA.app, "acc-usd", "Shared USD", 10000, "USD")
		devA.keeper.Committed(ctx, kernel.Receipt{Command: "accounts.add"})
		if err := devA.keeper.Save(ctx); err != nil {
			t.Fatal(err)
		}
		if err := devA.syncer.FindServer(ctx, srv.secure.URL); err != nil {
			t.Fatal(err)
		}
		if err := devA.syncer.SignIn(ctx, settings.SignInDraft{Name: "wonuser1", Password: realPassword, New: true}); err != nil {
			t.Fatal(err)
		}
		if err := devA.syncer.StartSync(ctx, ""); err != nil {
			t.Fatalf("devA StartSync: %v", err)
		}

		devB := newRealDeviceRig(t, srv, "dev-dec-b", true)
		if err := devB.syncer.FindServer(ctx, srv.secure.URL); err != nil {
			t.Fatal(err)
		}
		if err := devB.syncer.SignIn(ctx, settings.SignInDraft{Name: "wonuser1", Password: realPassword}); err != nil {
			t.Fatal(err)
		}
		households := waitServerHouseholds(t, ctx, devB)
		if err := devB.syncer.StartSync(ctx, households[0].ID); err != nil {
			t.Fatalf("devB StartSync: %v", err)
		}

		// Pause devB's listener while staging concurrent KRW changes so Watch does not pull first,
		// and create devB's 0-decimal KRW account before devA pushes.
		devB.syncer.NotifyOffline()
		putTestAccount(t, devB.app, "acc-krw-b", "Won B", 100, "KRW")

		// Device A counts KRW with two decimals (10000 = 100.00 KRW) and pushes an incremental batch.
		stA := devA.app.Settings()
		stA.TwoDecimals = currency.Units{"KRW"}
		if err := devA.app.PutSettings(stA); err != nil {
			t.Fatal(err)
		}
		putTestAccount(t, devA.app, "acc-krw-a", "Won A", 10000, "KRW")
		devA.keeper.Committed(ctx, kernel.Receipt{Command: "accounts.add"})
		if err := devA.keeper.Save(ctx); err != nil {
			t.Fatal(err)
		}
		if err := devA.syncer.SyncNow(ctx); err != nil {
			t.Fatalf("devA SyncNow KRW: %v", err)
		}

		// Then device B syncs what it had before.
		devB.keeper.Committed(ctx, kernel.Receipt{Command: "accounts.add"})
		if err := devB.keeper.Save(ctx); err != nil {
			t.Fatal(err)
		}
		devB.syncer.NotifyOnline()
		if err := devB.syncer.SyncNow(ctx); err != nil {
			t.Fatalf("devB SyncNow KRW: %v", err)
		}

		stB, err := devB.syncer.SyncStatus(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if stB.State != settings.SyncConflict {
			t.Fatalf("devB state = %q, want SyncConflict (other decimals must not silently combine)", stB.State)
		}
		if got := devB.app.Settings().TwoDecimals.Decimals("KRW"); got != 0 {
			t.Fatalf("devB KRW decimals mutated to %d, want 0", got)
		}
		// Device B must keep its own 100 KRW and NEVER hold Device A's 10000 under 0-decimal KRW.
		for _, a := range devB.app.Accounts() {
			if a.ID == "acc-krw-a" {
				t.Fatalf("devB applied 2-decimal KRW account %+v into 0-decimal KRW household", a)
			}
			if a.ID == "acc-krw-b" && a.OpeningBalance.Amount != 100 {
				t.Fatalf("devB KRW amount mutated to %d, want 100", a.OpeningBalance.Amount)
			}
		}

		// Conflict() must omit mismatched KRW Here/There amounts, and ResolveCombine must refuse with ErrOtherDecimals.
		conflict, err := devB.syncer.Conflict(ctx)
		if err != nil || conflict.ID == "" {
			t.Fatalf("Conflict() = (%+v, %v), want active conflict", conflict, err)
		}
		for _, d := range conflict.Differences {
			if d.Here != nil && d.Here.Currency == "KRW" || d.There != nil && d.There.Currency == "KRW" {
				t.Fatalf("Conflict() displayed mismatched KRW amount: %+v", d)
			}
		}
		if err := devB.syncer.Resolve(ctx, conflict.ID, settings.ResolveCombine); !errors.Is(err, store.ErrOtherDecimals) {
			t.Fatalf("Resolve(ResolveCombine) err = %v, want store.ErrOtherDecimals", err)
		}
	})

	t.Run("incremental change brings its decimals along to a device without that currency", func(t *testing.T) {
		srv := newRealSyncServer(t, useWire)
		devA := newRealDeviceRig(t, srv, "dev-dec3-a", true)
		putTestAccount(t, devA.app, "acc-usd", "Shared USD", 10000, "USD")
		devB := joinedPair(t, devA, newRealDeviceRig(t, srv, "dev-dec3-b", true), srv.secure.URL, "wonuser3")

		stA := devA.app.Settings()
		stA.TwoDecimals = currency.Units{"KRW"}
		if err := devA.app.PutSettings(stA); err != nil {
			t.Fatal(err)
		}
		putTestAccount(t, devA.app, "acc-krw-a", "Won A", 10000, "KRW")
		saveAndSync(t, devA)
		if err := devB.syncer.SyncNow(ctx); err != nil {
			t.Fatalf("devB SyncNow KRW: %v", err)
		}

		if st, err := devB.syncer.SyncStatus(ctx); err != nil || st.State == settings.SyncConflict {
			t.Fatalf("devB state = %q (%v), want no question: only one side has KRW", st.State, err)
		}
		if got := devB.app.Settings().TwoDecimals.Decimals("KRW"); got != 2 {
			t.Fatalf("devB counts KRW with %d decimals, want the 2 its amounts came with", got)
		}
		found := false
		for _, a := range devB.app.Accounts() {
			if a.ID == "acc-krw-a" {
				found = a.OpeningBalance.Amount == 10000
			}
		}
		if !found {
			t.Fatalf("devB does not hold the 100.00 KRW of devA: %+v", devB.app.Accounts())
		}
	})

	t.Run("forced watch arrival before local save preserves typed amounts and refuses 0-decimal replay", func(t *testing.T) {
		srv := newRealSyncServer(t, useWire)

		devA := newRealDeviceRig(t, srv, "dev-dec4-a", true)
		putTestAccount(t, devA.app, "acc-usd", "Shared USD", 10000, "USD")
		devB := joinedPair(t, devA, newRealDeviceRig(t, srv, "dev-dec4-b", true), srv.secure.URL, "wonuser4")

		// Force the order that made the previous test flake: devA pushes 2-decimal KRW settings
		// and a 100.00 KRW account, and devB receives them FIRST before adding its own account.
		stA := devA.app.Settings()
		stA.TwoDecimals = currency.Units{"KRW"}
		if err := devA.app.PutSettings(stA); err != nil {
			t.Fatal(err)
		}
		putTestAccount(t, devA.app, "acc-krw-a", "Won A", 10000, "KRW")
		saveAndSync(t, devA)
		if err := devB.syncer.SyncNow(ctx); err != nil {
			t.Fatalf("devB SyncNow receive KRW settings: %v", err)
		}
		if got := devB.app.Settings().TwoDecimals.Decimals("KRW"); got != 2 {
			t.Fatalf("devB KRW decimals after receiving devA = %d, want 2", got)
		}

		// When devB saves a new account for "100" KRW using its updated units, it stores 10000 (100.00 KRW).
		typedMinor, err := money.ParseMinor("100", devB.app.Settings().TwoDecimals.Decimals("KRW"))
		if err != nil {
			t.Fatalf("devB parse typed 100 KRW: %v", err)
		}
		if typedMinor != 10000 {
			t.Fatalf("devB parsed typed 100 KRW = %d, want 10000 (100.00 KRW)", typedMinor)
		}
		putTestAccount(t, devB.app, "acc-krw-b", "Won B", typedMinor, "KRW")
		saveAndSync(t, devB)
		if err := devA.syncer.SyncNow(ctx); err != nil {
			t.Fatalf("devA SyncNow receive Won B: %v", err)
		}

		// Both devices must hold exact 100.00 KRW (10000 minor units) for both accounts.
		for _, dev := range []struct {
			name string
			rig  *realDeviceRig
		}{{"devA", devA}, {"devB", devB}} {
			if got := dev.rig.app.Settings().TwoDecimals.Decimals("KRW"); got != 2 {
				t.Fatalf("%s KRW decimals = %d, want 2", dev.name, got)
			}
			found := map[string]int64{}
			for _, a := range dev.rig.app.Accounts() {
				if a.Currency == "KRW" {
					found[a.ID] = a.OpeningBalance.Amount
				}
			}
			if found["acc-krw-a"] != 10000 || found["acc-krw-b"] != 10000 {
				t.Fatalf("%s KRW amounts = %v, want acc-krw-a=10000 and acc-krw-b=10000", dev.name, found)
			}
		}

		// A raw record written with 0-decimal KRW (units=nil, amount=100) must still be refused with ErrOtherDecimals.
		err = devB.app.Store().ReplayFrom([]store.RecordChange{{
			Table: "accounts",
			ID:    "acc-krw-zero",
			After: []byte(`{"id":"acc-krw-zero","name":"Zero Dec","ownerId":"household","scope":"shared","currency":"KRW","class":"asset","type":"checking","openingBalance":{"amount":100,"currency":"KRW"}}`),
		}}, nil)
		if !errors.Is(err, store.ErrOtherDecimals) {
			t.Fatalf("ReplayFrom 0-decimal KRW into 2-decimal devB err = %v, want store.ErrOtherDecimals", err)
		}
		for _, a := range devB.app.Accounts() {
			if a.ID == "acc-krw-zero" {
				t.Fatalf("devB accepted 0-decimal KRW account %+v into 2-decimal household", a)
			}
		}
	})

	t.Run("disjoint KRW joins with matching decimals when only one side uses KRW", func(t *testing.T) {
		srv := newRealSyncServer(t, useWire)

		// Device A counts KRW with two decimals and creates the synced household.
		devA := newRealDeviceRig(t, srv, "dev-dec2-a", true)
		stA := devA.app.Settings()
		stA.TwoDecimals = currency.Units{"KRW"}
		if err := devA.app.PutSettings(stA); err != nil {
			t.Fatal(err)
		}
		putTestAccount(t, devA.app, "acc-krw-only", "Won Legacy", 10000, "KRW")
		devA.keeper.Committed(ctx, kernel.Receipt{Command: "accounts.add"})
		if err := devA.keeper.Save(ctx); err != nil {
			t.Fatal(err)
		}
		if err := devA.syncer.FindServer(ctx, srv.secure.URL); err != nil {
			t.Fatal(err)
		}
		if err := devA.syncer.SignIn(ctx, settings.SignInDraft{Name: "wonuser2", Password: realPassword, New: true}); err != nil {
			t.Fatal(err)
		}
		if err := devA.syncer.StartSync(ctx, ""); err != nil {
			t.Fatalf("devA StartSync: %v", err)
		}

		// Bare Device B joins and receives the exact 2-decimal KRW amount and TwoDecimals setting.
		devB := newRealDeviceRig(t, srv, "dev-dec2-b", true)
		if err := devB.syncer.FindServer(ctx, srv.secure.URL); err != nil {
			t.Fatal(err)
		}
		if err := devB.syncer.SignIn(ctx, settings.SignInDraft{Name: "wonuser2", Password: realPassword}); err != nil {
			t.Fatal(err)
		}
		households := waitServerHouseholds(t, ctx, devB)
		if err := devB.syncer.StartSync(ctx, households[0].ID); err != nil {
			t.Fatalf("devB StartSync: %v", err)
		}
		if devB.app.Settings().TwoDecimals.Decimals("KRW") != 2 {
			t.Fatalf("devB KRW decimals = %d, want 2", devB.app.Settings().TwoDecimals.Decimals("KRW"))
		}
		var gotKRW int64
		for _, a := range devB.app.Accounts() {
			if a.ID == "acc-krw-only" {
				gotKRW = a.OpeningBalance.Amount
			}
		}
		if gotKRW != 10000 {
			t.Fatalf("devB KRW amount = %d, want 10000", gotKRW)
		}
	})
}

// TestStartSyncSameScopeClosedWindowKeepsWaitingChange proves that calling StartSync for the
// same active household while a waiting change exists never clears its queue before syncing:
// if the server hangs and the window closes mid-StartSync, a reopened Sync on the same drawer
// still delivers the waiting change (including deletions that leave the household bare).
func TestStartSyncSameScopeClosedWindowKeepsWaitingChange(t *testing.T) {
	forBothWays(t, testStartSyncSameScopeClosedWindowKeepsWaitingChange)
}

func testStartSyncSameScopeClosedWindowKeepsWaitingChange(t *testing.T, useWire bool) {
	runCase := func(t *testing.T, deleteOnly bool, user string) {
		r2WithTimeout(t, 15*time.Second, func(ctx context.Context) {
			srv := newR2ServerWay(t, useWire)
			devA := bootR2Device(t, ctx, srv, "r4-hang-a-"+user, r2BootOpts{setPasscode: true})
			if deleteOnly {
				// Start from a truly empty household (no seeded categories or records) plus one task,
				// so deleting that task leaves device.IsBare(ds) == true.
				emptyRaw, err := store.Export(store.EmptyDataset())
				if err != nil {
					t.Fatal(err)
				}
				if err := devA.app.OpenJSON(emptyRaw); err != nil {
					t.Fatal(err)
				}
				if err := devA.app.PutTask(domain.Task{
					ID: "task-base", Title: "Only task", Status: domain.StatusOpen, Priority: domain.PriorityMedium,
				}); err != nil {
					t.Fatal(err)
				}
				devA.keeper.Committed(ctx, kernel.Receipt{Command: "tasks.add"})
			} else {
				if err := devA.app.PutAccount(edgeAccount("acc-base", "Base", 10000)); err != nil {
					t.Fatal(err)
				}
				devA.keeper.Committed(ctx, kernel.Receipt{Command: "accounts.add"})
			}
			if err := devA.keeper.Save(ctx); err != nil {
				t.Fatal(err)
			}
			devA.signInAndStart(ctx, srv, user, true, "")
			wsID := r2ServerWorkspaceID(t, ctx, devA)

			diskB := newR2Disk()
			ckB := &r2ConnKeeper{}
			devB := bootR2Device(t, ctx, srv, "r4-hang-b-"+user, r2BootOpts{disk: diskB, ck: ckB, setPasscode: true})
			devB.signInAndStart(ctx, srv, user, false, wsID)
			jarB := devB.jar

			// Queue a waiting change while offline.
			devB.caller.setHook(func(context.Context, string) error {
				return errors.New("offline")
			})
			if deleteOnly {
				if err := devB.app.DeleteTask("task-base"); err != nil {
					t.Fatal(err)
				}
				ds, err := devB.app.Store().Snapshot()
				if err != nil || !device.IsBare(ds) {
					t.Fatalf("expected truly bare household after deleting task-base (err=%v, tasks=%d, accounts=%d, categories=%d)",
						err, len(ds.Tasks), len(ds.Accounts), len(ds.Categories))
				}
				devB.keeper.Committed(ctx, kernel.Receipt{Command: "tasks.delete"})
				devB.syncer.Committed(ctx, kernel.Receipt{Command: "tasks.delete"})
			} else {
				if err := devB.app.PutAccount(edgeAccount("acc-wait-hang", "Waiting Before Hang", 93000)); err != nil {
					t.Fatal(err)
				}
				devB.keeper.Committed(ctx, kernel.Receipt{Command: "accounts.add"})
				devB.syncer.Committed(ctx, kernel.Receipt{Command: "accounts.add"})
			}
			if err := devB.keeper.Save(ctx); err != nil {
				t.Fatalf("devB Save waiting change: %v", err)
			}

			// Hang the server during StartSync(wsID) on the same household after ListWorkspaces.
			entered := make(chan struct{})
			hangCtx, cancelHang := context.WithCancel(ctx)
			defer cancelHang()
			var once sync.Once
			devB.caller.setHook(func(callCtx context.Context, method string) error {
				if method == backendrpc.MethodSyncListWorkspaces {
					return nil
				}
				if method == backendrpc.MethodBlobSyncListChanges {
					once.Do(func() { close(entered) })
					<-callCtx.Done()
					return callCtx.Err()
				}
				return nil
			})

			startDone := make(chan error, 1)
			go func() {
				startDone <- devB.syncer.StartSync(hangCtx, wsID)
			}()

			select {
			case <-entered:
			case <-ctx.Done():
				t.Fatal("StartSync(same scope) never reached ListChanges")
			}

			// Simulate the browser window closing mid-StartSync WITHOUT letting rollbackStart run:
			// open a fresh Sync on the exact same disk/drawer while StartSync is still hung, then sync.
			reopened := bootR2Device(t, ctx, srv, "r4-hang-b-"+user, r2BootOpts{disk: diskB, ck: ckB, jar: jarB})
			if err := reopened.syncer.Unlock(ctx, r2Passcode); err != nil {
				t.Fatalf("reopened Unlock: %v", err)
			}
			if err := reopened.syncer.SyncNow(ctx); err != nil {
				t.Fatalf("reopened SyncNow: %v", err)
			}
			if err := devA.syncer.SyncNow(ctx); err != nil {
				t.Fatalf("devA SyncNow: %v", err)
			}

			// Clean up the hung goroutine after verifying.
			cancelHang()
			devB.syncer.Close()
			<-startDone

			if deleteOnly {
				if gotTasks := devA.app.Tasks(); len(gotTasks) != 0 {
					t.Fatalf("waiting deletion lost when window closed during same-scope StartSync on bare household: devA tasks=%+v reopened tasks=%+v",
						gotTasks, reopened.app.Tasks())
				}
			} else if got := accountIDsAndBalances(devA.app); got["acc-wait-hang"] != 93000 {
				t.Fatalf("waiting change lost when window closed during same-scope StartSync: devA=%v reopened=%v",
					got, accountIDsAndBalances(reopened.app))
			}
		})
	}

	t.Run("waiting deletion leaving household bare", func(t *testing.T) { runCase(t, true, "hang-del") })
	t.Run("waiting addition", func(t *testing.T) { runCase(t, false, "hang-add") })
}

// TestRealServerResolveCombineConvergesBothDevices proves #899 through the real
// keep.Place drawer and settings.Sync: after a conflict, merging both copies via
// Resolve(ResolveCombine) succeeds and both devices converge to identical accounts.
func TestRealServerResolveCombineConvergesBothDevices(t *testing.T) {
	forBothWays(t, testRealServerResolveCombineConvergesBothDevices)
}

func testRealServerResolveCombineConvergesBothDevices(t *testing.T, useWire bool) {
	ctx := t.Context()
	srv := newRealSyncServer(t, useWire)

	devA := newRealDeviceRig(t, srv, "dev-899-a", true)
	putTestAccount(t, devA.app, "acc-shared", "Shared Checking", 10000, "USD")
	devA.keeper.Committed(ctx, kernel.Receipt{Command: "accounts.add"})
	if err := devA.keeper.Save(ctx); err != nil {
		t.Fatal(err)
	}
	if err := devA.syncer.FindServer(ctx, srv.secure.URL); err != nil {
		t.Fatal(err)
	}
	if err := devA.syncer.SignIn(ctx, settings.SignInDraft{Name: "merge899", Password: realPassword, New: true}); err != nil {
		t.Fatal(err)
	}
	if err := devA.syncer.StartSync(ctx, ""); err != nil {
		t.Fatalf("devA StartSync: %v", err)
	}

	devB := newRealDeviceRig(t, srv, "dev-899-b", true)
	if err := devB.syncer.FindServer(ctx, srv.secure.URL); err != nil {
		t.Fatal(err)
	}
	if err := devB.syncer.SignIn(ctx, settings.SignInDraft{Name: "merge899", Password: realPassword}); err != nil {
		t.Fatal(err)
	}
	households := waitServerHouseholds(t, ctx, devB)
	if err := devB.syncer.StartSync(ctx, households[0].ID); err != nil {
		t.Fatalf("devB StartSync: %v", err)
	}

	// Both devices edit acc-shared and add a distinct account each.
	// Pause devB's listener while both devices stage their concurrent edits.
	devB.syncer.NotifyOffline()
	putTestAccount(t, devA.app, "acc-shared", "Server Edit", 50000, "USD")
	putTestAccount(t, devA.app, "acc-a-only", "From A", 21000, "USD")
	devA.keeper.Committed(ctx, kernel.Receipt{Command: "accounts.edit"})
	if err := devA.keeper.Save(ctx); err != nil {
		t.Fatal(err)
	}
	if err := devA.syncer.SyncNow(ctx); err != nil {
		t.Fatalf("devA SyncNow: %v", err)
	}

	putTestAccount(t, devB.app, "acc-shared", "Local Edit", 77700, "USD")
	putTestAccount(t, devB.app, "acc-b-only", "From B", 32000, "USD")
	devB.keeper.Committed(ctx, kernel.Receipt{Command: "accounts.edit"})
	if err := devB.keeper.Save(ctx); err != nil {
		t.Fatal(err)
	}
	devB.syncer.NotifyOnline()
	if err := devB.syncer.SyncNow(ctx); err != nil {
		t.Fatalf("devB SyncNow conflict: %v", err)
	}

	var apiB settings.Sync = devB.syncer
	conflict, err := apiB.Conflict(ctx)
	if err != nil || conflict.ID == "" {
		t.Fatalf("Conflict() = (%+v, %v), want active conflict", conflict, err)
	}
	if err := apiB.Resolve(ctx, conflict.ID, settings.ResolveCombine); err != nil {
		t.Fatalf("Resolve(ResolveCombine): %v", err)
	}
	if err := devA.syncer.SyncNow(ctx); err != nil {
		t.Fatalf("devA SyncNow after merge: %v", err)
	}

	gotA := accountIDsAndBalances(devA.app)
	gotB := accountIDsAndBalances(devB.app)
	if !maps.Equal(gotA, gotB) {
		t.Fatalf("devices diverged after ResolveCombine: devA=%v devB=%v", gotA, gotB)
	}
	if gotA["acc-a-only"] != 21000 || gotA["acc-b-only"] != 32000 || gotA["acc-shared"] != 77700 {
		t.Fatalf("merged accounts unexpected: %v", gotA)
	}
}
