// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package websync_test

import (
	"context"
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
	"github.com/monstercameron/CashFlux/internal/device"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/keep"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/connection"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/lock"
	"github.com/monstercameron/CashFlux/internal/rpcprotocol"
	"github.com/monstercameron/CashFlux/internal/server"
	"github.com/monstercameron/CashFlux/internal/serverlink"
	"github.com/monstercameron/CashFlux/internal/syncbridge"
	"github.com/monstercameron/CashFlux/internal/websync"
)

const (
	r2Password = "a-very-long-review2-password-839201"
	r2Passcode = "amber river 9"
)

// r2WithTimeout runs fn with a hard wall-clock deadline so any lock-up fails the test
// instead of hanging the CI runner.
func r2WithTimeout(t *testing.T, limit time.Duration, fn func(ctx context.Context)) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), limit)
	defer cancel()
	done := make(chan struct{})
	go func() {
		defer close(done)
		fn(ctx)
	}()
	select {
	case <-done:
	case <-time.After(limit + 500*time.Millisecond):
		t.Fatalf("test timed out after %v (lock-up detected)", limit)
	}
}

type r2Server struct {
	store  *server.Store
	secure *httptest.Server
	plain  *httptest.Server
	wire   bool
}

func newR2Server(t *testing.T) *r2Server {
	t.Helper()
	return newR2ServerWay(t, false)
}

func newR2ServerWay(t *testing.T, useWire bool) *r2Server {
	t.Helper()
	st, err := server.OpenStore(filepath.Join(t.TempDir(), "r2-server.db"))
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	cfg := server.Config{
		AuthMode:         "token",
		Token:            "r2-static-token",
		SessionKey:       "r2-websync-test-session-key",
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
		secure := httptest.NewTLSServer(handler)
		t.Cleanup(secure.Close)
		return &r2Server{store: st, secure: secure, wire: true}
	}
	secure := httptest.NewUnstartedServer(server.NewMux(cfg, st))
	secure.StartTLS()
	t.Cleanup(secure.Close)

	plain := httptest.NewServer(server.NewMux(cfg, st))
	t.Cleanup(plain.Close)

	return &r2Server{store: st, secure: secure, plain: plain}
}

type r2Caller struct {
	dial       string
	devID      string
	wire       serverlink.Caller
	mu         sync.Mutex
	conn       *grpc.ClientConn
	calls      []string
	beforeCall func(ctx context.Context, method string) error
}

func newR2Caller(t *testing.T, srv *r2Server, devID string) *r2Caller {
	t.Helper()
	c := &r2Caller{devID: devID}
	if srv.wire {
		c.wire = serverlink.Wire(serverlink.WithTransport(originRT{
			page: "https://app.example",
			next: srv.secure.Client().Transport,
		}), serverlink.WithDeviceID(func() string { return devID })) // as the app does
	} else {
		c.dial = srv.plain.URL
	}
	t.Cleanup(c.close)
	return c
}

func (c *r2Caller) close() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.conn != nil {
		_ = c.conn.Close()
		c.conn = nil
	}
}

func (c *r2Caller) setHook(fn func(ctx context.Context, method string) error) {
	c.mu.Lock()
	c.beforeCall = fn
	c.mu.Unlock()
}

func (c *r2Caller) resetCalls() {
	c.mu.Lock()
	c.calls = nil
	c.mu.Unlock()
}

func (c *r2Caller) recordedCalls() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]string(nil), c.calls...)
}

func (c *r2Caller) Invoke(ctx context.Context, endpoint, token, method string, request, response any) error {
	c.mu.Lock()
	c.calls = append(c.calls, method)
	hook := c.beforeCall
	c.mu.Unlock()

	if hook != nil {
		if err := hook(ctx, method); err != nil {
			return err
		}
	}
	if c.wire != nil {
		return c.wire.Invoke(ctx, endpoint, token, method, request, response)
	}

	if method == backendrpc.MethodBlobSyncListWorkspaces {
		var v1 backendrpc.ListWorkspacesResponse
		if err := c.Invoke(ctx, "", token, backendrpc.MethodSyncListWorkspaces, backendrpc.ListWorkspacesRequest{}, &v1); err != nil {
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
		err := c.Invoke(ctx, "", token, backendrpc.MethodSyncPutWorkspace, backendrpc.PutWorkspaceRequest{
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

	callCtx := syncbridge.WithDeviceID(syncbridge.WithBearerToken(ctx, token), c.devID)
	in, err := json.Marshal(request)
	if err != nil {
		return err
	}
	var out json.RawMessage
	if err := conn.Invoke(callCtx, method, json.RawMessage(in), &out, grpccodec.CallOptions()...); err != nil {
		if err == io.EOF {
			return err
		}
		return &rpcprotocol.Error{Code: status.Code(err).String(), Message: status.Convert(err).Message()}
	}
	if response == nil {
		return nil
	}
	return json.Unmarshal(out, response)
}

var r2FileField = map[string]string{
	backendrpc.MethodSyncPutWorkspace:    "dataset",
	backendrpc.MethodSyncGetWorkspace:    "dataset",
	backendrpc.MethodBlobSyncPutSnapshot: "blob",
	backendrpc.MethodBlobSyncGetSnapshot: "blob",
}

func (c *r2Caller) InvokeWithBinaryRequest(ctx context.Context, endpoint, token, method string, request, response any, file []byte) error {
	if c.wire != nil {
		c.mu.Lock()
		c.calls = append(c.calls, method)
		hook := c.beforeCall
		c.mu.Unlock()
		if hook != nil {
			if err := hook(ctx, method); err != nil {
				return err
			}
		}
		return c.wire.InvokeWithBinaryRequest(ctx, endpoint, token, method, request, response, file)
	}
	var in map[string]any
	raw, err := json.Marshal(request)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(raw, &in); err != nil {
		return err
	}
	if in == nil {
		in = map[string]any{}
	}
	if field := r2FileField[method]; field != "" {
		in[field] = file
	}
	return c.Invoke(ctx, endpoint, token, method, in, response)
}

func (c *r2Caller) InvokeWithBinaryResponse(ctx context.Context, endpoint, token, method string, request, response any) ([]byte, error) {
	if c.wire != nil {
		c.mu.Lock()
		c.calls = append(c.calls, method)
		hook := c.beforeCall
		c.mu.Unlock()
		if hook != nil {
			if err := hook(ctx, method); err != nil {
				return nil, err
			}
		}
		return c.wire.InvokeWithBinaryResponse(ctx, endpoint, token, method, request, response)
	}
	var out map[string]json.RawMessage
	if err := c.Invoke(ctx, endpoint, token, method, request, &out); err != nil {
		return nil, err
	}
	var file []byte
	field := r2FileField[method]
	if field != "" {
		if raw := out[field]; raw != nil {
			if err := json.Unmarshal(raw, &file); err != nil {
				return nil, err
			}
		}
		delete(out, field)
	}
	if response == nil {
		return file, nil
	}
	rest, err := json.Marshal(out)
	if err != nil {
		return nil, err
	}
	return file, json.Unmarshal(rest, response)
}

func (*r2Caller) UploadBlob(context.Context, string, string, string, any, any, []byte) error {
	return errors.New("r2Caller: UploadBlob unimplemented")
}

func (*r2Caller) DownloadBlob(context.Context, string, string, string, any) ([]byte, error) {
	return nil, errors.New("r2Caller: DownloadBlob unimplemented")
}

func (*r2Caller) Stream(context.Context, string, string, string, any) (serverlink.Events, error) {
	// Return Unimplemented so review2/3/4 tests that exercise unary RPCs do not
	// flip connection.Tab to Unreachable when StartSync starts its background listener.
	return nil, &rpcprotocol.Error{Code: "Unimplemented", Message: "watch not implemented"}
}

type r2OriginRT struct {
	page string
	next http.RoundTripper
}

func (o r2OriginRT) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.Method != http.MethodGet {
		r = r.Clone(r.Context())
		r.Header.Set("Origin", o.page)
	}
	return o.next.RoundTrip(r)
}

type r2ConnKeeper struct {
	mu  sync.Mutex
	rec connection.Record
}

// Take lets everybody go on at once, as a browser without locks does.
func (m *r2ConnKeeper) Take(context.Context) (func(), error) { return func() {}, nil }
func (m *r2ConnKeeper) Read(context.Context) (connection.Record, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.rec, nil
}
func (m *r2ConnKeeper) Replace(_ context.Context, n uint64, next connection.Record) (connection.Record, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if n != m.rec.N {
		return connection.Record{}, connection.ErrMoved
	}
	next.N = n + 1
	m.rec = next
	return next, nil
}

// r2Disk implements keep.Disk, lock.Vault, and lock.Tries with lockable, slow, and
// fault-injectable storage that survives simulated window close and reopen.
type r2Disk struct {
	mu            sync.Mutex
	values        map[string]string
	passcode      string
	changed       int
	at            int
	open          bool
	tries         string
	slowWrite     time.Duration
	failWriteWhen func(values map[string]string) error
}

func newR2Disk() *r2Disk {
	return &r2Disk{values: map[string]string{}, open: true}
}

func (b *r2Disk) usableLocked() bool { return b.open && b.at == b.changed }

func (b *r2Disk) setFailWrite(fn func(values map[string]string) error) {
	b.mu.Lock()
	b.failWriteWhen = fn
	b.mu.Unlock()
}

func (b *r2Disk) setSlowWrite(d time.Duration) {
	b.mu.Lock()
	b.slowWrite = d
	b.mu.Unlock()
}

func (b *r2Disk) Read(_ context.Context, names, prefixes []string) (keep.Contents, error) {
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

func (b *r2Disk) Write(ctx context.Context, values, expected map[string]string) error {
	b.mu.Lock()
	slow := b.slowWrite
	b.mu.Unlock()
	if slow > 0 {
		select {
		case <-time.After(slow):
		case <-ctx.Done():
			return ctx.Err()
		}
	}

	b.mu.Lock()
	defer b.mu.Unlock()
	if !b.usableLocked() {
		return keep.ErrLocked
	}
	if b.failWriteWhen != nil {
		if err := b.failWriteWhen(values); err != nil {
			return err
		}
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

func (b *r2Disk) Repair(ctx context.Context, values map[string]string, _ keep.Contents, _ []string) error {
	return b.Write(ctx, values, nil)
}

func (b *r2Disk) Set(_ context.Context, passcode string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.passcode = passcode
	b.changed++
	b.at = b.changed
	return nil
}

func (b *r2Disk) Reopen(context.Context) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.at, b.open = b.changed, b.passcode == ""
	return nil
}

func (b *r2Disk) On() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.passcode != ""
}

func (b *r2Disk) Locked() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return !b.open
}

func (b *r2Disk) Plain() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.open && b.passcode == ""
}

func (b *r2Disk) Unlock(_ context.Context, passcode string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if passcode != b.passcode {
		return lock.ErrWrong
	}
	b.open = true
	return nil
}

func (b *r2Disk) Lock(context.Context) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.open = false
	return nil
}

func (b *r2Disk) Tries() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.tries
}

func (b *r2Disk) KeepTries(raw string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.tries = raw
	return nil
}

type r2Cipher struct{ realBoxCipher }

type r2ObsFunc func(context.Context, kernel.Receipt)

func (f r2ObsFunc) Committed(ctx context.Context, r kernel.Receipt) { f(ctx, r) }

type r2LateCopies struct{ dev **device.Device }

func (c r2LateCopies) KeepSample(ctx context.Context, sampleJSON []byte) error {
	return (*c.dev).KeepSample(ctx, sampleJSON)
}

func (c r2LateCopies) KeepSyncCopies(ctx context.Context, localJSON, serverJSON []byte) error {
	return (*c.dev).KeepSyncCopies(ctx, localJSON, serverJSON)
}

type r2LateHousehold struct{ dev **device.Device }

func (h r2LateHousehold) ExportForSync(expectedBookID string) ([]byte, error) {
	return (*h.dev).ExportForSync(expectedBookID)
}

var _ websync.SyncHousehold = r2LateHousehold{}

func (h r2LateHousehold) ApplySyncAt(ctx context.Context, expectedBookID string, checkWaiting func() bool, apply func(base uint64) (uint64, error)) error {
	return (*h.dev).ApplySyncAt(ctx, expectedBookID, checkWaiting, apply)
}

type r2FaultDrawer struct {
	base    device.Drawer
	mu      sync.Mutex
	failGet func(name string) error
	failSet func(values map[string]string) error
}

func (d *r2FaultDrawer) setFailGet(fn func(name string) error) {
	d.mu.Lock()
	d.failGet = fn
	d.mu.Unlock()
}

func (d *r2FaultDrawer) setFailSet(fn func(values map[string]string) error) {
	d.mu.Lock()
	d.failSet = fn
	d.mu.Unlock()
}

func (d *r2FaultDrawer) Get(name string) (string, error) {
	d.mu.Lock()
	fn := d.failGet
	d.mu.Unlock()
	if fn != nil {
		if err := fn(name); err != nil {
			return "", err
		}
	}
	return d.base.Get(name)
}

func (d *r2FaultDrawer) Set(values map[string]string) error {
	d.mu.Lock()
	fn := d.failSet
	d.mu.Unlock()
	if fn != nil {
		if err := fn(values); err != nil {
			return err
		}
	}
	return d.base.Set(values)
}

type r2Device struct {
	t      *testing.T
	devID  string
	app    *appstate.App
	disk   *r2Disk
	drawer *r2FaultDrawer
	ck     *r2ConnKeeper
	jar    *cookiejar.Jar
	caller *r2Caller
	place  *keep.Place
	keeper *keep.Keeper
	lck    *lock.Lock
	dev    *device.Device
	tab    connection.Tab
	syncer *websync.Sync
}

type r2BootOpts struct {
	disk        *r2Disk
	ck          *r2ConnKeeper
	jar         *cookiejar.Jar
	canEdit     *atomic.Bool
	autoSync    bool // when true, After schedules real background runs
	startLocked bool // when true, simulate restart with locked disk before keeper.Open
	setPasscode bool // when true, initialize a fresh passcode on the lock
}

func bootR2Device(t *testing.T, ctx context.Context, srv *r2Server, devID string, opts r2BootOpts) *r2Device {
	t.Helper()
	app, err := appstate.New(io.Discard, false)
	if err != nil {
		t.Fatal(err)
	}
	disk := opts.disk
	if disk == nil {
		disk = newR2Disk()
	}
	if opts.startLocked {
		_ = disk.Reopen(ctx)
	}
	ck := opts.ck
	if ck == nil {
		ck = &r2ConnKeeper{}
	}
	jar := opts.jar
	if jar == nil {
		var err error
		jar, err = cookiejar.New(nil)
		if err != nil {
			t.Fatal(err)
		}
	}

	caller := newR2Caller(t, srv, devID)
	const page = "https://app.example"
	pageURL, _ := url.Parse(page)
	link := serverlink.New(serverlink.Options{
		Caller:    caller,
		Transport: r2OriginRT{page: page, next: srv.secure.Client().Transport},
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
		NewID:   func() string { return devID + "-" + strconv.FormatInt(ids.Add(1), 10) },
	})

	var lck *lock.Lock
	place := keep.NewPlace(disk, func(raw string) (string, error) { return lck.Undo(raw) })
	keeper := keep.New(place, keep.Options{
		Log:   app.Log(),
		After: func(time.Duration, func()) func() { return func() {} },
	})

	var saltSeq atomic.Int64
	var syncer *websync.Sync
	var dev *device.Device
	lck = lock.New(lock.Options{
		Place:   place,
		Keeper:  keeper,
		Vault:   disk,
		Cipher:  r2Cipher{},
		Tries:   disk,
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
		Observers: []kernel.Observer{r2ObsFunc(func(c context.Context, r kernel.Receipt) {
			if syncer != nil {
				syncer.Committed(c, r)
			}
		})},
		Now:  time.Now,
		Salt: func() (string, error) { return devID + "-salt-" + strconv.FormatInt(saltSeq.Add(1), 10), nil },
	})
	place.WithKey(lck)

	afterFn := func(time.Duration, func()) {}
	if opts.autoSync {
		afterFn = func(wait time.Duration, f func()) {
			if wait > 50*time.Millisecond {
				wait = 50 * time.Millisecond
			}
			time.AfterFunc(wait, f)
		}
	}

	drawer := &r2FaultDrawer{base: place}
	var canEditFn func() bool
	if opts.canEdit != nil {
		canEditFn = opts.canEdit.Load
	}

	// Build websync BEFORE keeper.Open, matching main.go's exact startup order.
	syncer = websync.New(websync.Options{
		App:         app,
		Tab:         tab,
		Drawer:      drawer,
		Lock:        lck,
		Cipher:      r2Cipher{},
		Copies:      r2LateCopies{dev: &dev},
		Household:   r2LateHousehold{dev: &dev},
		Save:        keeper.Save,
		Alone:       keeper.Alone,
		CanEdit:     canEditFn,
		AllowUpload: true,
		DeviceID:    devID,
		After:       afterFn,
	})
	t.Cleanup(syncer.Close)

	dev = device.New(app, device.Options{
		Drawer:     drawer,
		Lock:       lck,
		Sync:       syncer,
		KeepUnsent: syncer.KeepUnsent,
		Observers:  []kernel.Observer{keeper, syncer},
	})

	if !opts.startLocked {
		if _, err := keeper.Open(ctx, dev); err != nil {
			t.Fatalf("%s keeper.Open: %v", devID, err)
		}
		if err := syncer.Start(ctx); err != nil {
			t.Fatalf("%s syncer.Start: %v", devID, err)
		}
		if _, err := dev.Books(ctx); err != nil {
			t.Fatalf("%s dev.Books: %v", devID, err)
		}
		if opts.setPasscode {
			if err := lck.SetPasscode(ctx, settings.PasscodeDraft{New: r2Passcode}); err != nil {
				t.Fatalf("%s SetPasscode: %v", devID, err)
			}
		}
	}

	return &r2Device{
		t: t, devID: devID, app: app, disk: disk, drawer: drawer, ck: ck, jar: jar,
		caller: caller, place: place, keeper: keeper, lck: lck, dev: dev, tab: tab, syncer: syncer,
	}
}

func (d *r2Device) signInAndStart(ctx context.Context, srv *r2Server, user string, register bool, wsID string) {
	d.t.Helper()
	if err := d.syncer.FindServer(ctx, srv.secure.URL); err != nil {
		d.t.Fatalf("%s FindServer: %v", d.devID, err)
	}
	if err := d.syncer.SignIn(ctx, settings.SignInDraft{Name: user, Password: r2Password, New: register}); err != nil {
		d.t.Fatalf("%s SignIn: %v", d.devID, err)
	}
	if err := d.syncer.Unlock(ctx, r2Passcode); err != nil {
		d.t.Fatalf("%s Unlock: %v", d.devID, err)
	}
	if err := d.syncer.StartSync(ctx, wsID); err != nil {
		d.t.Fatalf("%s StartSync(%q): %v", d.devID, wsID, err)
	}
	if err := d.keeper.Save(ctx); err != nil {
		d.t.Fatalf("%s keeper.Save: %v", d.devID, err)
	}
}

func r2ServerWorkspaceID(t *testing.T, ctx context.Context, d *r2Device) string {
	t.Helper()
	st, err := d.syncer.SyncStatus(ctx)
	if err != nil {
		t.Fatalf("SyncStatus: %v", err)
	}
	if len(st.Households) > 0 {
		return st.Households[0].ID
	}
	var resp backendrpc.ListSealedWorkspacesResponse
	if err := (serverlink.Calls{Door: d.tab}).Invoke(ctx, d.tab.Who(), backendrpc.MethodBlobSyncListWorkspaces, backendrpc.ListSealedWorkspacesRequest{}, &resp); err != nil {
		t.Fatalf("ListWorkspaces: %v", err)
	}
	for _, ws := range resp.Workspaces {
		if !ws.Deleted {
			return ws.ID
		}
	}
	t.Fatal("no server workspace found")
	return ""
}

// Test 1 (A1, B): a change made during a slow receive must not lock up or block waiting for
// the network, and both the incoming and local changes must arrive on both devices.
func TestReview2ChangeDuringSlowReceive(t *testing.T) {
	forBothWays(t, testReview2ChangeDuringSlowReceive)
}

func testReview2ChangeDuringSlowReceive(t *testing.T, useWire bool) {
	setupCtx := t.Context()
	srv := newR2ServerWay(t, useWire)
	devA := bootR2Device(t, setupCtx, srv, "r2-t1-a", r2BootOpts{setPasscode: true})
	if err := devA.app.PutAccount(edgeAccount("acc-base", "Base", 10000)); err != nil {
		t.Fatal(err)
	}
	devA.signInAndStart(setupCtx, srv, "t1user", true, "")
	wsID := r2ServerWorkspaceID(t, setupCtx, devA)

	devB := bootR2Device(t, setupCtx, srv, "r2-t1-b", r2BootOpts{setPasscode: true})
	devB.signInAndStart(setupCtx, srv, "t1user", false, wsID)

	r2WithTimeout(t, 10*time.Second, func(ctx context.Context) {
		// Device A creates a remote change and pushes it to the real server.
		if err := devA.app.PutAccount(edgeAccount("acc-from-a", "From A", 20000)); err != nil {
			t.Fatal(err)
		}
		devA.keeper.Committed(ctx, kernel.Receipt{Command: "accounts.add"})
		devA.syncer.Committed(ctx, kernel.Receipt{Command: "accounts.add"})
		if err := devA.keeper.Save(ctx); err != nil {
			t.Fatal(err)
		}
		if err := devA.syncer.SyncNow(ctx); err != nil {
			t.Fatalf("devA SyncNow: %v", err)
		}

		// Pause Device B inside its slow network receive (ListChanges).
		entered := make(chan struct{})
		release := make(chan struct{})
		var once sync.Once
		devB.caller.setHook(func(callCtx context.Context, method string) error {
			if method == backendrpc.MethodBlobSyncListChanges {
				once.Do(func() { close(entered) })
				select {
				case <-release:
				case <-callCtx.Done():
					return callCtx.Err()
				}
			}
			return nil
		})

		syncDone := make(chan error, 1)
		go func() {
			syncDone <- devB.syncer.SyncNow(ctx)
		}()

		select {
		case <-entered:
		case <-ctx.Done():
			t.Fatal("slow receive never reached ListChanges")
		}

		// While receive is waiting on the network, make a local change on Device B.
		// Committed MUST NOT block waiting for the slow network call.
		if err := devB.app.Store().PutAccount(edgeAccount("acc-from-b", "From B", 30000)); err != nil {
			t.Fatal(err)
		}
		commitDone := make(chan struct{})
		go func() {
			devB.keeper.Committed(ctx, kernel.Receipt{Command: "accounts.add"})
			devB.syncer.Committed(ctx, kernel.Receipt{Command: "accounts.add"})
			close(commitDone)
		}()

		select {
		case <-commitDone:
		case <-time.After(1 * time.Second):
			close(release)
			t.Fatal("Committed blocked waiting for a slow network receive (A1)")
		}

		close(release)
		devB.caller.setHook(nil)

		select {
		case err := <-syncDone:
			if err != nil {
				t.Fatalf("devB SyncNow during concurrent local edit: %v", err)
			}
		case <-time.After(3 * time.Second):
			t.Fatal("devB SyncNow deadlocked during concurrent local edit (A1)")
		}

		// Converge both devices and verify BOTH acc-from-a and acc-from-b arrived.
		if err := devB.keeper.Save(ctx); err != nil {
			t.Fatal(err)
		}
		if err := devB.syncer.SyncNow(ctx); err != nil {
			t.Fatalf("devB follow-up SyncNow: %v", err)
		}
		if err := devA.syncer.SyncNow(ctx); err != nil {
			t.Fatalf("devA follow-up SyncNow: %v", err)
		}
		for label, app := range map[string]*appstate.App{"devA": devA.app, "devB": devB.app} {
			got := accountIDsAndBalances(app)
			if got["acc-from-a"] != 20000 || got["acc-from-b"] != 30000 {
				t.Errorf("%s missing accounts after slow receive + local edit: %v", label, got)
			}
		}
	})
}

// Test 2 (A4, A5, B): closing the window abruptly after each single step of receiving and of
// sending, then reopening from disk, must leave both devices equal and never lose received
// changes or publish unsaved changes.
func TestReview2CloseAfterEachStepBothDevicesEndEqual(t *testing.T) {
	forBothWays(t, testReview2CloseAfterEachStepBothDevicesEndEqual)
}

func testReview2CloseAfterEachStepBothDevicesEndEqual(t *testing.T, useWire bool) {
	t.Run("close right after receive never loses received changes (A4)", func(t *testing.T) {
		r2WithTimeout(t, 10*time.Second, func(ctx context.Context) {
			srv := newR2ServerWay(t, useWire)
			devA := bootR2Device(t, ctx, srv, "r2-t2a-a", r2BootOpts{setPasscode: true})
			if err := devA.app.PutAccount(edgeAccount("acc-1", "Base", 10000)); err != nil {
				t.Fatal(err)
			}
			devA.signInAndStart(ctx, srv, "t2auser", true, "")
			wsID := r2ServerWorkspaceID(t, ctx, devA)

			devB := bootR2Device(t, ctx, srv, "r2-t2a-b", r2BootOpts{setPasscode: true})
			devB.signInAndStart(ctx, srv, "t2auser", false, wsID)

			// Device A pushes acc-recv.
			if err := devA.app.PutAccount(edgeAccount("acc-recv", "Received Before Close", 55500)); err != nil {
				t.Fatal(err)
			}
			devA.keeper.Committed(ctx, kernel.Receipt{Command: "accounts.add"})
			devA.syncer.Committed(ctx, kernel.Receipt{Command: "accounts.add"})
			if err := devA.keeper.Save(ctx); err != nil {
				t.Fatal(err)
			}
			if err := devA.syncer.SyncNow(ctx); err != nil {
				t.Fatalf("devA SyncNow: %v", err)
			}

			// Device B receives acc-recv, then closes immediately WITHOUT running keeper.Save.
			if err := devB.syncer.SyncNow(ctx); err != nil {
				t.Fatalf("devB SyncNow: %v", err)
			}
			devB.syncer.Close()

			// Reopen Device B fresh from the same persistent disk and sync again.
			reopenedB := bootR2Device(t, ctx, srv, "r2-t2a-b", r2BootOpts{
				disk: devB.disk,
				ck:   devB.ck,
				jar:  devB.jar,
			})
			_ = reopenedB.syncer.Unlock(ctx, r2Passcode)
			_ = reopenedB.syncer.SyncNow(ctx)

			gotA := accountIDsAndBalances(devA.app)
			gotB := accountIDsAndBalances(reopenedB.app)
			if gotB["acc-recv"] != 55500 || !maps.Equal(gotA, gotB) {
				t.Fatalf("after close right after receive: devA=%v reopenedB=%v (A4: cursor advanced without saving household)", gotA, gotB)
			}
		})
	})

	t.Run("household write failure on receive keeps cursor behind so retry recovers (A4)", func(t *testing.T) {
		r2WithTimeout(t, 10*time.Second, func(ctx context.Context) {
			srv := newR2ServerWay(t, useWire)
			devA := bootR2Device(t, ctx, srv, "r2-t2b-a", r2BootOpts{setPasscode: true})
			if err := devA.app.PutAccount(edgeAccount("acc-1", "Base", 10000)); err != nil {
				t.Fatal(err)
			}
			devA.signInAndStart(ctx, srv, "t2buser", true, "")
			wsID := r2ServerWorkspaceID(t, ctx, devA)

			devB := bootR2Device(t, ctx, srv, "r2-t2b-b", r2BootOpts{setPasscode: true})
			devB.signInAndStart(ctx, srv, "t2buser", false, wsID)

			if err := devA.app.PutAccount(edgeAccount("acc-diskfail", "Must Survive Disk Error", 66600)); err != nil {
				t.Fatal(err)
			}
			devA.keeper.Committed(ctx, kernel.Receipt{Command: "accounts.add"})
			devA.syncer.Committed(ctx, kernel.Receipt{Command: "accounts.add"})
			if err := devA.keeper.Save(ctx); err != nil {
				t.Fatal(err)
			}
			if err := devA.syncer.SyncNow(ctx); err != nil {
				t.Fatalf("devA SyncNow: %v", err)
			}

			// Fail writes to the household dataset on Device B during receive.
			devB.disk.setFailWrite(func(values map[string]string) error {
				for k := range values {
					if k == "cashflux:dataset" || strings.HasPrefix(k, "cashflux:ws-data:") {
						return errors.New("injected household save failure")
					}
				}
				return nil
			})
			_ = devB.syncer.SyncNow(ctx)
			devB.disk.setFailWrite(nil)
			devB.syncer.Close()

			// Reopen Device B and sync cleanly; acc-diskfail must arrive.
			reopenedB := bootR2Device(t, ctx, srv, "r2-t2b-b", r2BootOpts{
				disk: devB.disk,
				ck:   devB.ck,
				jar:  devB.jar,
			})
			_ = reopenedB.syncer.Unlock(ctx, r2Passcode)
			if err := reopenedB.syncer.SyncNow(ctx); err != nil {
				t.Fatalf("reopenedB SyncNow: %v", err)
			}
			gotB := accountIDsAndBalances(reopenedB.app)
			if gotB["acc-diskfail"] != 66600 {
				t.Fatalf("reopenedB lost acc-diskfail after household save error: %v", gotB)
			}
		})
	})

	t.Run("close right after local commit before durable save never splits brain (A5)", func(t *testing.T) {
		r2WithTimeout(t, 10*time.Second, func(ctx context.Context) {
			srv := newR2ServerWay(t, useWire)
			devA := bootR2Device(t, ctx, srv, "r2-t2c-a", r2BootOpts{setPasscode: true})
			if err := devA.app.PutAccount(edgeAccount("acc-1", "Base", 10000)); err != nil {
				t.Fatal(err)
			}
			devA.signInAndStart(ctx, srv, "t2cuser", true, "")
			wsID := r2ServerWorkspaceID(t, ctx, devA)

			devB := bootR2Device(t, ctx, srv, "r2-t2c-b", r2BootOpts{setPasscode: true})
			devB.signInAndStart(ctx, srv, "t2cuser", false, wsID)

			// Device A mutates in memory and calls Committed, then closes BEFORE keeper.Save runs.
			if err := devA.app.PutAccount(edgeAccount("acc-unsaved", "Unsaved Commit", 77700)); err != nil {
				t.Fatal(err)
			}
			devA.syncer.Committed(ctx, kernel.Receipt{Command: "accounts.add"})
			devA.syncer.Close()

			// Reopen Device A fresh from disk, sync both devices, and require equality.
			reopenedA := bootR2Device(t, ctx, srv, "r2-t2c-a", r2BootOpts{
				disk: devA.disk,
				ck:   devA.ck,
				jar:  devA.jar,
			})
			_ = reopenedA.syncer.Unlock(ctx, r2Passcode)
			if err := reopenedA.syncer.SyncNow(ctx); err != nil {
				t.Fatalf("reopenedA SyncNow: %v", err)
			}
			if err := devB.syncer.SyncNow(ctx); err != nil {
				t.Fatalf("devB SyncNow: %v", err)
			}
			if err := reopenedA.syncer.SyncNow(ctx); err != nil {
				t.Fatalf("reopenedA follow-up SyncNow: %v", err)
			}

			gotA := accountIDsAndBalances(reopenedA.app)
			gotB := accountIDsAndBalances(devB.app)
			if !maps.Equal(gotA, gotB) {
				t.Fatalf("split brain after close before save: reopenedA=%v devB=%v (A5)", gotA, gotB)
			}
		})
	})
}

// Test 3 (A2, A3): start while locked -> status must not lie ("off" or "done") -> unlock via
// the lock screen alone (Lock.Unlock, NOT Sync.Unlock) -> syncs by itself and reports SyncDone.
func TestReview2StartLockScreenUnlockSyncsByItself(t *testing.T) {
	forBothWays(t, testReview2StartLockScreenUnlockSyncsByItself)
}

func testReview2StartLockScreenUnlockSyncsByItself(t *testing.T, useWire bool) {
	r2WithTimeout(t, 10*time.Second, func(ctx context.Context) {
		srv := newR2ServerWay(t, useWire)
		devA := bootR2Device(t, ctx, srv, "r2-t3-a", r2BootOpts{setPasscode: true})
		if err := devA.app.PutAccount(edgeAccount("acc-init", "Initial", 10000)); err != nil {
			t.Fatal(err)
		}
		devA.signInAndStart(ctx, srv, "t3user", true, "")
		wsID := r2ServerWorkspaceID(t, ctx, devA)

		devB := bootR2Device(t, ctx, srv, "r2-t3-b", r2BootOpts{setPasscode: true})
		devB.signInAndStart(ctx, srv, "t3user", false, wsID)
		devB.syncer.Close()

		// While Device B is closed, Device A pushes acc-while-locked.
		if err := devA.app.PutAccount(edgeAccount("acc-while-locked", "Arrived While Locked", 99900)); err != nil {
			t.Fatal(err)
		}
		devA.keeper.Committed(ctx, kernel.Receipt{Command: "accounts.add"})
		devA.syncer.Committed(ctx, kernel.Receipt{Command: "accounts.add"})
		if err := devA.keeper.Save(ctx); err != nil {
			t.Fatal(err)
		}
		if err := devA.syncer.SyncNow(ctx); err != nil {
			t.Fatalf("devA SyncNow: %v", err)
		}

		// Restart Device B with a LOCKED disk (exact main.go order: websync.New -> keeper.Open -> syncer.Start).
		restartedB := bootR2Device(t, ctx, srv, "r2-t3-b", r2BootOpts{
			disk:        devB.disk,
			ck:          devB.ck,
			jar:         devB.jar,
			autoSync:    true,
			startLocked: true,
		})
		_, _ = restartedB.keeper.Open(ctx, restartedB.dev)
		_ = restartedB.syncer.Start(ctx)

		// While locked, status MUST NOT falsely claim SyncOff or SyncDone.
		lockedSt, err := restartedB.syncer.SyncStatus(ctx)
		if err != nil {
			t.Fatalf("locked SyncStatus: %v", err)
		}
		if lockedSt.State == settings.SyncDone {
			t.Fatalf("while locked before any sync, status lied SyncDone: %+v (A3)", lockedSt)
		}

		// Unlock ONLY through the lock screen (Lock.Unlock), NEVER calling Sync.Unlock or SyncNow.
		if err := restartedB.lck.Unlock(ctx, r2Passcode); err != nil {
			t.Fatalf("lock screen Unlock: %v", err)
		}

		// Sync must recover from the locked start (A2) and run automatically using Lock's passcode (A3).
		deadline := time.Now().Add(4 * time.Second)
		for time.Now().Before(deadline) {
			got := accountIDsAndBalances(restartedB.app)
			st, _ := restartedB.syncer.SyncStatus(ctx)
			if got["acc-while-locked"] == 99900 && st.State == settings.SyncDone && restartedB.syncer.Syncing() {
				return
			}
			time.Sleep(50 * time.Millisecond)
		}
		st, _ := restartedB.syncer.SyncStatus(ctx)
		t.Fatalf("after lock screen unlock, sync did not run by itself: syncing=%v state=%q accounts=%v (A2/A3)",
			restartedB.syncer.Syncing(), st.State, accountIDsAndBalances(restartedB.app))
	})
}

// Test 4 (A6): opening the app (real reopen -> keeper.Open -> device.CommandEnter) and
// following a real second window's save (keeper.Elsewhere -> device.CommandFollow) must
// queue NOTHING so old records never upload over newer remote records and two windows
// never queue the same change twice.
func TestReview2OpenAndFollowQueueNothing(t *testing.T) {
	forBothWays(t, testReview2OpenAndFollowQueueNothing)
}

func testReview2OpenAndFollowQueueNothing(t *testing.T, useWire bool) {
	r2WithTimeout(t, 15*time.Second, func(ctx context.Context) {
		srv := newR2ServerWay(t, useWire)
		devA := bootR2Device(t, ctx, srv, "r2-t4-a", r2BootOpts{setPasscode: true})
		if err := devA.app.PutAccount(edgeAccount("acc-1", "Checking", 10000)); err != nil {
			t.Fatal(err)
		}
		devA.keeper.Committed(ctx, kernel.Receipt{Command: "accounts.add"})
		if err := devA.keeper.Save(ctx); err != nil {
			t.Fatal(err)
		}
		devA.signInAndStart(ctx, srv, "t4user", true, "")
		wsID := r2ServerWorkspaceID(t, ctx, devA)

		// Device B (Window 1) joins and saves the synced household to its durable disk.
		diskB := newR2Disk()
		ckB := &r2ConnKeeper{}
		jarB, err := cookiejar.New(nil)
		if err != nil {
			t.Fatal(err)
		}
		devB := bootR2Device(t, ctx, srv, "r2-t4-b", r2BootOpts{disk: diskB, ck: ckB, jar: jarB, setPasscode: true})
		devB.signInAndStart(ctx, srv, "t4user", false, wsID)
		devB.keeper.Committed(ctx, kernel.Receipt{Command: "accounts.sync"})
		if err := devB.keeper.Save(ctx); err != nil {
			t.Fatalf("devB initial Save: %v", err)
		}

		// Part 1: Real second window (Window 2) opens the SAME diskB, adds acc-win2,
		// saves to diskB, and pushes it to the server. Window 1 follows diskB via
		// keeper.Elsewhere (-> device.CommandFollow). Window 1 must queue NOTHING.
		devBWin2 := bootR2Device(t, ctx, srv, "r2-t4-b-win2", r2BootOpts{disk: diskB, ck: ckB, jar: jarB})
		if err := devBWin2.syncer.Unlock(ctx, r2Passcode); err != nil {
			// Unlocked disk may already allow SyncNow or require Unlock on 43dd6166f.
			t.Logf("devBWin2 Unlock: %v", err)
		}
		if err := devBWin2.app.PutAccount(edgeAccount("acc-win2", "Window 2 Savings", 22200)); err != nil {
			t.Fatal(err)
		}
		devBWin2.keeper.Committed(ctx, kernel.Receipt{Command: "accounts.add"})
		if err := devBWin2.keeper.Save(ctx); err != nil {
			t.Fatalf("devBWin2 Save: %v", err)
		}
		// If Window 2 is syncing (websync3), have it push its own change first so UnsentBook
		// is already drained; then Window 1 following diskB must queue NOTHING.
		if devBWin2.syncer.Syncing() {
			devBWin2.syncer.Committed(ctx, kernel.Receipt{Command: "accounts.add"})
			if err := devBWin2.syncer.SyncNow(ctx); err != nil {
				t.Fatalf("devBWin2 SyncNow: %v", err)
			}
		}

		// Window 1 follows Window 2's save from diskB (-> CommandFollow).
		devB.caller.resetCalls()
		if err := devB.keeper.Elsewhere(ctx); err != nil {
			t.Fatalf("devB keeper.Elsewhere: %v", err)
		}
		if got := accountIDsAndBalances(devB.app); got["acc-win2"] != 22200 {
			t.Fatalf("devB did not load Window 2's save via Elsewhere: %v", got)
		}
		if err := devB.syncer.SyncNow(ctx); err != nil {
			t.Fatalf("devB SyncNow after Elsewhere/CommandFollow: %v", err)
		}
		for _, m := range devB.caller.recordedCalls() {
			if m == backendrpc.MethodBlobSyncAppendChanges || m == backendrpc.MethodBlobSyncPutSnapshot {
				t.Fatalf("real second-window follow (CommandFollow) queued and uploaded duplicate data (%s): calls=%v (A6)", m, devB.caller.recordedCalls())
			}
		}
		if c, _ := devB.syncer.Conflict(ctx); c.ID != "" {
			t.Fatalf("real second-window follow caused spurious conflict: %+v (A6)", c)
		}

		// Part 2: Device A updates acc-1 to $500 and pushes. Then Device B closes and
		// REALLY reopens from diskB (websync.New -> keeper.Open -> device.CommandEnter).
		// Reopening must queue NOTHING and must cleanly receive Device A's newer $500.
		if err := devA.syncer.SyncNow(ctx); err != nil {
			t.Fatalf("devA SyncNow before $500 update: %v", err)
		}
		if err := devA.app.PutAccount(edgeAccount("acc-1", "Checking", 50000)); err != nil {
			t.Fatal(err)
		}
		devA.keeper.Committed(ctx, kernel.Receipt{Command: "accounts.edit"})
		devA.syncer.Committed(ctx, kernel.Receipt{Command: "accounts.edit"})
		if err := devA.keeper.Save(ctx); err != nil {
			t.Fatal(err)
		}
		if err := devA.syncer.SyncNow(ctx); err != nil {
			t.Fatalf("devA SyncNow ($500): %v", err)
		}

		devB.syncer.Close()
		devBWin2.syncer.Close()

		reopenedB := bootR2Device(t, ctx, srv, "r2-t4-b", r2BootOpts{disk: diskB, ck: ckB, jar: jarB})
		if err := reopenedB.syncer.Unlock(ctx, r2Passcode); err != nil {
			t.Fatalf("reopenedB Unlock: %v", err)
		}
		reopenedB.caller.resetCalls()
		if err := reopenedB.syncer.SyncNow(ctx); err != nil {
			t.Fatalf("reopenedB SyncNow after real reopen (CommandEnter): %v", err)
		}
		for _, m := range reopenedB.caller.recordedCalls() {
			if m == backendrpc.MethodBlobSyncAppendChanges || m == backendrpc.MethodBlobSyncPutSnapshot {
				t.Fatalf("real reopen (CommandEnter) queued and uploaded stale local data (%s): calls=%v (A6)", m, reopenedB.caller.recordedCalls())
			}
		}
		if c, _ := reopenedB.syncer.Conflict(ctx); c.ID != "" {
			t.Fatalf("real reopen (CommandEnter) caused spurious conflict: %+v (A6)", c)
		}
		if got := accountIDsAndBalances(reopenedB.app); got["acc-1"] != 50000 || got["acc-win2"] != 22200 {
			t.Fatalf("reopenedB did not cleanly receive newer $500 acc-1 + acc-win2: %v (A6)", got)
		}
	})
}

// Test A10: an error while capturing/queuing a local change (drawer failure) must NEVER be
// silently dropped or skipped past. The person must see that something is not saved/sent,
// and after the drawer recovers the next run must deliver the change to the other device.
func TestReview2CaptureErrorNeverDropsChanges(t *testing.T) {
	forBothWays(t, testReview2CaptureErrorNeverDropsChanges)
}

func testReview2CaptureErrorNeverDropsChanges(t *testing.T, useWire bool) {
	r2WithTimeout(t, 15*time.Second, func(ctx context.Context) {
		srv := newR2ServerWay(t, useWire)
		devA := bootR2Device(t, ctx, srv, "r2-a10-a", r2BootOpts{setPasscode: true})
		if err := devA.app.PutAccount(edgeAccount("acc-1", "Checking", 10000)); err != nil {
			t.Fatal(err)
		}
		devA.keeper.Committed(ctx, kernel.Receipt{Command: "accounts.add"})
		if err := devA.keeper.Save(ctx); err != nil {
			t.Fatal(err)
		}
		devA.signInAndStart(ctx, srv, "a10user", true, "")
		wsID := r2ServerWorkspaceID(t, ctx, devA)

		devB := bootR2Device(t, ctx, srv, "r2-a10-b", r2BootOpts{setPasscode: true})
		devB.signInAndStart(ctx, srv, "a10user", false, wsID)
		devB.keeper.Committed(ctx, kernel.Receipt{Command: "accounts.sync"})
		if err := devB.keeper.Save(ctx); err != nil {
			t.Fatal(err)
		}

		// Device A creates a remote change and pushes it to the server.
		if err := devA.app.PutAccount(edgeAccount("acc-remote-a", "Remote A", 33300)); err != nil {
			t.Fatal(err)
		}
		devA.keeper.Committed(ctx, kernel.Receipt{Command: "accounts.add"})
		devA.syncer.Committed(ctx, kernel.Receipt{Command: "accounts.add"})
		if err := devA.keeper.Save(ctx); err != nil {
			t.Fatal(err)
		}
		if err := devA.syncer.SyncNow(ctx); err != nil {
			t.Fatalf("devA SyncNow: %v", err)
		}

		// Device B makes a local change while the drawer write fails (commit/capture failure).
		devB.disk.setFailWrite(func(map[string]string) error {
			return errors.New("drawer write failed on commit")
		})
		if err := devB.app.PutAccount(edgeAccount("acc-local-b", "Local B", 44400)); err != nil {
			t.Fatal(err)
		}
		devB.keeper.Committed(ctx, kernel.Receipt{Command: "accounts.add"})
		devB.syncer.Committed(ctx, kernel.Receipt{Command: "accounts.add"})
		_ = devB.keeper.Save(ctx) // expected to fail while drawer is broken

		// Now fail ONLY the first write to the sync outbox during SyncNow (simulating a
		// capture/queue error while receiving Device A's remote change).
		var outboxFailed atomic.Bool
		devB.disk.setFailWrite(func(values map[string]string) error {
			if _, hasOutbox := values["cashflux:websync-outbox"]; hasOutbox && outboxFailed.CompareAndSwap(false, true) {
				return errors.New("injected outbox capture error")
			}
			return nil
		})

		firstErr := devB.syncer.SyncNow(ctx)
		unsynced, _ := devB.syncer.Unsynced()
		st, _ := devB.syncer.SyncStatus(ctx)
		if firstErr == nil && !unsynced && st.State == settings.SyncDone {
			t.Fatalf("capture error during SyncNow was silently dropped (err=nil, unsynced=false, state=%q) (A10)", st.State)
		}

		// Drawer is healthy again: save and run the next sync on B and A.
		devB.disk.setFailWrite(nil)
		if err := devB.keeper.Save(ctx); err != nil {
			t.Fatalf("devB recovery Save: %v", err)
		}
		if err := devB.syncer.SyncNow(ctx); err != nil {
			t.Fatalf("devB recovery SyncNow: %v", err)
		}
		if err := devA.syncer.SyncNow(ctx); err != nil {
			t.Fatalf("devA recovery SyncNow: %v", err)
		}

		gotA := accountIDsAndBalances(devA.app)
		gotB := accountIDsAndBalances(devB.app)
		if gotA["acc-local-b"] != 44400 || gotA["acc-remote-a"] != 33300 {
			t.Fatalf("devA missing local change after capture error recovery: devA=%v devB=%v (A10)", gotA, gotB)
		}
		if gotB["acc-local-b"] != 44400 || gotB["acc-remote-a"] != 33300 {
			t.Fatalf("devB missing changes after capture error recovery: devA=%v devB=%v (A10)", gotA, gotB)
		}
	})
}

// Test 5 (A7): switching the open local household during a slow sync run must NEVER apply
// household A's incoming changes to household B or upload household B's data into A's server workspace.
func TestReview2SwitchHouseholdDuringSlowRun(t *testing.T) {
	forBothWays(t, testReview2SwitchHouseholdDuringSlowRun)
}

func testReview2SwitchHouseholdDuringSlowRun(t *testing.T, useWire bool) {
	r2WithTimeout(t, 12*time.Second, func(ctx context.Context) {
		srv := newR2ServerWay(t, useWire)
		devA := bootR2Device(t, ctx, srv, "r2-t5-a", r2BootOpts{setPasscode: true})
		if err := devA.app.PutAccount(edgeAccount("acc-a-base", "A Base", 10000)); err != nil {
			t.Fatal(err)
		}
		devA.signInAndStart(ctx, srv, "t5user", true, "")
		wsA := r2ServerWorkspaceID(t, ctx, devA)

		devB := bootR2Device(t, ctx, srv, "r2-t5-b", r2BootOpts{setPasscode: true})
		devB.signInAndStart(ctx, srv, "t5user", false, wsA)

		// Create a second local-only household (book-b) on Device B with its own account, then switch back to default (A).
		if err := devB.dev.AddBook(ctx, "book-b", "Business"); err != nil {
			t.Fatalf("AddBook: %v", err)
		}
		if err := devB.app.PutAccount(edgeAccount("acc-book-b", "Business Only", 88800)); err != nil {
			t.Fatal(err)
		}
		devB.keeper.Committed(ctx, kernel.Receipt{Command: "accounts.add"})
		if err := devB.keeper.Save(ctx); err != nil {
			t.Fatal(err)
		}
		if err := devB.dev.OpenBook(ctx, "default"); err != nil {
			t.Fatalf("OpenBook(default): %v", err)
		}

		// Direction 1: Device A pushes acc-for-a; start slow receive on Device B (while A is open),
		// switch Device B to book-b mid-flight, then release.
		if err := devA.app.PutAccount(edgeAccount("acc-for-a", "Only For A", 40000)); err != nil {
			t.Fatal(err)
		}
		devA.keeper.Committed(ctx, kernel.Receipt{Command: "accounts.add"})
		devA.syncer.Committed(ctx, kernel.Receipt{Command: "accounts.add"})
		if err := devA.keeper.Save(ctx); err != nil {
			t.Fatal(err)
		}
		if err := devA.syncer.SyncNow(ctx); err != nil {
			t.Fatalf("devA SyncNow: %v", err)
		}

		entered := make(chan struct{})
		release := make(chan struct{})
		var once sync.Once
		devB.caller.setHook(func(callCtx context.Context, method string) error {
			if method == backendrpc.MethodBlobSyncListChanges {
				once.Do(func() { close(entered) })
				select {
				case <-release:
				case <-callCtx.Done():
					return callCtx.Err()
				}
			}
			return nil
		})

		syncDone := make(chan error, 1)
		go func() {
			syncDone <- devB.syncer.SyncNow(ctx)
		}()

		select {
		case <-entered:
		case <-ctx.Done():
			t.Fatal("direction 1 never entered ListChanges")
		}

		// Switch to Business (book-b) while A's receive is still in flight.
		if err := devB.dev.OpenBook(ctx, "book-b"); err != nil {
			close(release)
			t.Fatalf("OpenBook(book-b) during slow receive: %v", err)
		}
		close(release)
		devB.caller.setHook(nil)
		<-syncDone

		// Household B must NOT have received household A's account.
		gotB := accountIDsAndBalances(devB.app)
		if _, leaked := gotB["acc-for-a"]; leaked {
			t.Fatalf("household A's incoming change leaked into household B: %v (A7)", gotB)
		}
		if gotB["acc-book-b"] != 88800 {
			t.Fatalf("household B lost its own account: %v (A7)", gotB)
		}

		// Direction 2: switch back to A, trigger a slow upload/sync of A, switch to B mid-flight,
		// and verify B's acc-book-b NEVER gets exported into A's server workspace.
		if err := devB.dev.OpenBook(ctx, "default"); err != nil {
			t.Fatalf("OpenBook(default) for direction 2: %v", err)
		}
		if err := devB.app.PutAccount(edgeAccount("acc-a-edit", "A Edit", 33300)); err != nil {
			t.Fatal(err)
		}
		devB.keeper.Committed(ctx, kernel.Receipt{Command: "accounts.add"})
		devB.syncer.Committed(ctx, kernel.Receipt{Command: "accounts.add"})

		entered2 := make(chan struct{})
		release2 := make(chan struct{})
		var once2 sync.Once
		devB.caller.setHook(func(callCtx context.Context, method string) error {
			if method == backendrpc.MethodBlobSyncListChanges {
				once2.Do(func() { close(entered2) })
				select {
				case <-release2:
				case <-callCtx.Done():
					return callCtx.Err()
				}
			}
			return nil
		})
		syncDone2 := make(chan error, 1)
		go func() {
			syncDone2 <- devB.syncer.SyncNow(ctx)
		}()

		select {
		case <-entered2:
		case <-ctx.Done():
			t.Fatal("direction 2 never entered ListChanges")
		}
		if err := devB.dev.OpenBook(ctx, "book-b"); err != nil {
			close(release2)
			t.Fatalf("OpenBook(book-b) during slow push: %v", err)
		}
		close(release2)
		devB.caller.setHook(nil)
		<-syncDone2

		if err := devA.syncer.SyncNow(ctx); err != nil {
			t.Fatalf("devA SyncNow after direction 2: %v", err)
		}
		gotA := accountIDsAndBalances(devA.app)
		if _, leaked := gotA["acc-book-b"]; leaked {
			t.Fatalf("household B's account leaked into household A on server: %v (A7)", gotA)
		}
	})
}

// Test 6 (A8, A9): stopping sync, making a change while off, and starting again must deliver
// that change; and a household with only non-5-table records (such as a task) must not be
// treated as bare and silently wiped when joining a server workspace.
func TestReview2StopChangeStartAgainArrives(t *testing.T) {
	forBothWays(t, testReview2StopChangeStartAgainArrives)
}

func testReview2StopChangeStartAgainArrives(t *testing.T, useWire bool) {
	t.Run("stop, change while off, start again delivers the change (A8)", func(t *testing.T) {
		r2WithTimeout(t, 10*time.Second, func(ctx context.Context) {
			srv := newR2ServerWay(t, useWire)
			devA := bootR2Device(t, ctx, srv, "r2-t6a-a", r2BootOpts{setPasscode: true})
			if err := devA.app.PutAccount(edgeAccount("acc-1", "Base", 10000)); err != nil {
				t.Fatal(err)
			}
			devA.signInAndStart(ctx, srv, "t6auser", true, "")
			wsID := r2ServerWorkspaceID(t, ctx, devA)

			devB := bootR2Device(t, ctx, srv, "r2-t6a-b", r2BootOpts{setPasscode: true})
			devB.signInAndStart(ctx, srv, "t6auser", false, wsID)

			// Stop sync on Device B, then add an account while sync is off.
			if err := devB.syncer.StopSync(ctx); err != nil {
				t.Fatalf("devB StopSync: %v", err)
			}
			if err := devB.app.PutAccount(edgeAccount("acc-while-off", "Entered While Stopped", 42000)); err != nil {
				t.Fatal(err)
			}
			devB.keeper.Committed(ctx, kernel.Receipt{Command: "accounts.add"})
			if err := devB.keeper.Save(ctx); err != nil {
				t.Fatal(err)
			}

			// Re-unlock and join the same workspace again.
			if err := devB.syncer.Unlock(ctx, r2Passcode); err != nil {
				t.Fatalf("devB Unlock: %v", err)
			}
			if err := devB.syncer.StartSync(ctx, wsID); err != nil {
				t.Fatalf("devB StartSync again: %v", err)
			}
			if c, err := devB.syncer.Conflict(ctx); err == nil && c.ID != "" {
				if err := devB.syncer.Resolve(ctx, c.ID, settings.ResolveCombine); err != nil {
					t.Fatalf("devB ResolveCombine: %v", err)
				}
			} else if err := devB.syncer.SyncNow(ctx); err != nil {
				t.Fatalf("devB SyncNow after restart: %v", err)
			}

			if err := devA.syncer.SyncNow(ctx); err != nil {
				t.Fatalf("devA SyncNow: %v", err)
			}
			gotA := accountIDsAndBalances(devA.app)
			if gotA["acc-while-off"] != 42000 {
				t.Fatalf("change entered while sync was stopped never arrived on devA: %v (A8)", gotA)
			}
		})
	})

	t.Run("household with only a task is not bare and is not wiped on join (A9)", func(t *testing.T) {
		r2WithTimeout(t, 10*time.Second, func(ctx context.Context) {
			srv := newR2ServerWay(t, useWire)
			devA := bootR2Device(t, ctx, srv, "r2-t6b-a", r2BootOpts{setPasscode: true})
			if err := devA.app.PutAccount(edgeAccount("acc-1", "Base", 10000)); err != nil {
				t.Fatal(err)
			}
			devA.signInAndStart(ctx, srv, "t6buser", true, "")
			wsID := r2ServerWorkspaceID(t, ctx, devA)

			// Device B has NO accounts/transactions/budgets/goals/files — ONLY a task.
			devB := bootR2Device(t, ctx, srv, "r2-t6b-b", r2BootOpts{setPasscode: true})
			if err := devB.app.PutTask(domain.Task{
				ID:       "task-only",
				Title:    "Pay property tax",
				Status:   domain.StatusOpen,
				Priority: domain.PriorityMedium,
			}); err != nil {
				t.Fatalf("PutTask: %v", err)
			}
			devB.signInAndStart(ctx, srv, "t6buser", false, wsID)

			// Either a reviewable conflict was raised OR the task was preserved by combining.
			c, err := devB.syncer.Conflict(ctx)
			if err != nil {
				t.Fatalf("Conflict: %v", err)
			}
			hasTask := false
			for _, task := range devB.app.Tasks() {
				if task.ID == "task-only" {
					hasTask = true
				}
			}
			if c.ID == "" && !hasTask {
				t.Fatalf("household with only a task was treated as bare and silently wiped on StartSync (A9)")
			}
		})
	})
}
