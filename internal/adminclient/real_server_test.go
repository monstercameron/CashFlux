// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package adminclient_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/status"

	"github.com/monstercameron/CashFlux/internal/adminclient"
	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/backendrpc/grpccodec"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/admin"
	"github.com/monstercameron/CashFlux/internal/kernel/apphost"
	"github.com/monstercameron/CashFlux/internal/kernel/connection"
	"github.com/monstercameron/CashFlux/internal/rpcprotocol"
	"github.com/monstercameron/CashFlux/internal/server"
	"github.com/monstercameron/CashFlux/internal/serverlink"
	"github.com/monstercameron/CashFlux/internal/syncbridge"
)

const (
	testStaticToken = "cf-secret-static-operator-token-948271"
	testPassword    = "a-very-long-secret-password-948271"
)

type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

type realWorld struct {
	t          *testing.T
	store      *server.Store
	secure     *httptest.Server
	plain      *httptest.Server
	calls      *testCaller
	hits       atomic.Int64
	injectCode atomic.Int32
	injectBody atomic.Value // string
}

func newRealWorld(t *testing.T) *realWorld {
	t.Helper()
	store, err := server.OpenStore(filepath.Join(t.TempDir(), "server.db"))
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })

	w := &realWorld{t: t, store: store}
	secure := httptest.NewUnstartedServer(nil)
	cfg := server.Config{
		AuthMode:         "token",
		Token:            testStaticToken,
		SessionKey:       "admin-real-server-test-session-key",
		RegistrationOpen: true,
		Billing:          true,
		AppOrigin:        "*",
		DataDir:          t.TempDir(),
	}
	mux := server.NewMux(cfg, store)
	secure.Config.Handler = http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/v1/admin/") {
			w.hits.Add(1)
			if code := int(w.injectCode.Load()); code != 0 {
				rw.WriteHeader(code)
				if body, _ := w.injectBody.Load().(string); body != "" {
					_, _ = io.WriteString(rw, body)
				}
				return
			}
		}
		mux.ServeHTTP(rw, r)
	})
	secure.StartTLS()
	t.Cleanup(secure.Close)

	plain := httptest.NewServer(server.NewMux(cfg, store))
	t.Cleanup(plain.Close)

	calls := &testCaller{endpoint: secure.URL, dial: plain.URL}
	t.Cleanup(calls.close)

	w.secure = secure
	w.plain = plain
	w.calls = calls
	return w
}

func (w *realWorld) seedData() {
	w.t.Helper()
	now := time.Now().UTC()
	users := []server.User{
		{ID: "u-bob", Provider: "github", Subject: "bob", Email: "bob@example.com", CreatedAt: now.Add(-4 * time.Hour)},
		{ID: "u-carol", Provider: "google", Subject: "carol", Email: "carol@example.com", CreatedAt: now.Add(-3 * time.Hour)},
		{ID: "u-dave", Provider: "google", Subject: "dave", Email: "dave@example.com", CreatedAt: now.Add(-2 * time.Hour)},
		{ID: "u-erin", Provider: "github", Subject: "erin", Email: "erin@example.com", CreatedAt: now.Add(-1 * time.Hour)},
	}
	for _, u := range users {
		if err := w.store.UpsertUser(u); err != nil {
			w.t.Fatalf("UpsertUser %s: %v", u.ID, err)
		}
	}
	subs := []server.Subscription{
		{UserID: "u-bob", ProviderCustomer: "cus_1", ProviderSubscription: "sub_1", Status: "active", Plan: "personal_monthly", UpdatedAt: now},
		{UserID: "u-carol", ProviderCustomer: "cus_2", ProviderSubscription: "sub_2", Status: "trialing", Plan: "personal_annual", UpdatedAt: now},
		{UserID: "u-dave", ProviderCustomer: "cus_3", ProviderSubscription: "sub_3", Status: "past_due", Plan: "personal_monthly", UpdatedAt: now},
		{UserID: "u-erin", ProviderCustomer: "cus_4", ProviderSubscription: "sub_4", Status: "canceled", Plan: "personal_monthly", UpdatedAt: now},
	}
	for _, sub := range subs {
		if err := w.store.PutSubscription(sub); err != nil {
			w.t.Fatalf("PutSubscription %s: %v", sub.UserID, err)
		}
	}
	today := now.Truncate(24 * time.Hour)
	if _, err := w.store.AddUsage("u-bob", today, 5, 100); err != nil {
		w.t.Fatalf("AddUsage u-bob: %v", err)
	}
	if _, err := w.store.AddUsage("u-carol", today, 3, 50); err != nil {
		w.t.Fatalf("AddUsage u-carol: %v", err)
	}
	if _, _, err := w.store.MintPendingDevice("Cam's browser", now); err != nil {
		w.t.Fatalf("MintPendingDevice: %v", err)
	}
}

func (w *realWorld) hostWithLogs(t *testing.T) (*apphost.Host, connection.Tab, *adminclient.DoorServer, *syncBuffer) {
	t.Helper()
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatalf("cookiejar: %v", err)
	}
	const page = "https://app.example"
	pageURL, _ := url.Parse(page)
	mem := &memKeeper{}
	link := serverlink.New(serverlink.Options{
		Caller:    w.calls,
		Transport: originTransport{page: page, next: w.secure.Client().Transport},
		Jar:       jar,
		Page:      page,
		Device:    "admin-test-browser",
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
		Keeper:  mem,
		Turn:    mem,
		Backend: link,
		Clock:   time.Now,
		NewID:   func() string { return strconv.FormatInt(ids.Add(1), 10) },
	})
	if err := tab.Start(t.Context()); err != nil {
		t.Fatalf("tab.Start: %v", err)
	}
	adapter := adminclient.Through(tab, tab)
	logs := &syncBuffer{}
	state, err := appstate.New(logs, false)
	if err != nil {
		t.Fatalf("appstate.New: %v", err)
	}
	host, err := apphost.New(state, apphost.Options{Server: adapter})
	if err != nil {
		t.Fatalf("apphost.New: %v", err)
	}
	return host, tab, adapter, logs
}

func signInTab(t *testing.T, tab connection.Tab, address string, way connection.Way) connection.Entry {
	t.Helper()
	srv, err := tab.Find(t.Context(), address, false)
	if err != nil {
		t.Fatalf("Find(%s): %v", address, err)
	}
	entry, err := tab.SignIn(t.Context(), srv, way)
	if err != nil {
		t.Fatalf("SignIn: %v", err)
	}
	return entry
}

type memKeeper struct {
	mu  sync.Mutex
	rec connection.Record
}

func (m *memKeeper) Take(context.Context) (func(), error) { return func() {}, nil }

func (m *memKeeper) Read(context.Context) (connection.Record, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.rec, nil
}

func (m *memKeeper) Replace(_ context.Context, n uint64, next connection.Record) (connection.Record, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if n != m.rec.N {
		return connection.Record{}, connection.ErrMoved
	}
	next.N = n + 1
	m.rec = next
	return next, nil
}

type originTransport struct {
	page string
	next http.RoundTripper
}

func (o originTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.Method != http.MethodGet {
		r = r.Clone(r.Context())
		r.Header.Set("Origin", o.page)
	}
	return o.next.RoundTrip(r)
}

type testCaller struct {
	endpoint, dial string
	mu             sync.Mutex
	conn           *grpc.ClientConn
}

func (c *testCaller) close() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.conn != nil {
		_ = c.conn.Close()
	}
}

func (c *testCaller) Invoke(ctx context.Context, endpoint, token, method string, request, response any) error {
	if endpoint != c.endpoint {
		return errors.New("unexpected endpoint")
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

	callCtx := syncbridge.WithDeviceID(ctx, "admin-test-device")
	if token != "" {
		callCtx = syncbridge.WithBearerToken(callCtx, token)
	}
	in, err := json.Marshal(request)
	if err != nil {
		return err
	}
	var out json.RawMessage
	if err := conn.Invoke(callCtx, method, json.RawMessage(in), &out, grpccodec.CallOptions()...); err != nil {
		return &rpcprotocol.Error{Code: status.Code(err).String(), Message: status.Convert(err).Message()}
	}
	return json.Unmarshal(out, response)
}

func (c *testCaller) InvokeWithBinaryRequest(context.Context, string, string, string, any, any, []byte) error {
	return errors.New("unused")
}

func (c *testCaller) InvokeWithBinaryResponse(context.Context, string, string, string, any, any) ([]byte, error) {
	return nil, errors.New("unused")
}

func (c *testCaller) UploadBlob(context.Context, string, string, string, any, any, []byte) error {
	return errors.New("unused")
}

func (c *testCaller) DownloadBlob(context.Context, string, string, string, any) ([]byte, error) {
	return nil, errors.New("unused")
}

func (c *testCaller) Stream(context.Context, string, string, string, any) (serverlink.Events, error) {
	return nil, errors.New("unused")
}

func assertNoSecretLeak(t *testing.T, where, text string, secrets ...string) {
	t.Helper()
	for _, s := range secrets {
		if s != "" && strings.Contains(text, s) {
			t.Errorf("%s leaked secret/address %q in %q", where, s, text)
		}
	}
}

func assertProblem(t *testing.T, err error, code string, wantArgs ...any) {
	t.Helper()
	var invalid *kernel.InvalidError
	if !errors.As(err, &invalid) || len(invalid.Problems) != 1 {
		t.Fatalf("err = %v, want single problem %s", err, code)
	}
	p := invalid.Problems[0]
	if p.Field != "" || p.Code != code {
		t.Fatalf("problem = %+v, want field=\"\" code=%s", p, code)
	}
	if len(wantArgs) > 0 {
		if len(p.Args) != len(wantArgs) {
			t.Fatalf("problem args = %v, want %v", p.Args, wantArgs)
		}
		for i := range wantArgs {
			if p.Args[i] != wantArgs[i] {
				t.Fatalf("problem arg[%d] = %v, want %v", i, p.Args[i], wantArgs[i])
			}
		}
	}
}

func TestRealServerNoServer(t *testing.T) {
	ctx := t.Context()
	for name, srv := range map[string]admin.Server{
		"nil server":       nil,
		"nil door adapter": adminclient.Through(nil, nil),
		"unconfigured tab": func() admin.Server {
			tab := connection.NewTab(connection.Ports{})
			return adminclient.Through(tab, tab)
		}(),
	} {
		t.Run(name, func(t *testing.T) {
			logs := &syncBuffer{}
			st, err := appstate.New(logs, false)
			if err != nil {
				t.Fatal(err)
			}
			host, err := apphost.New(st, apphost.Options{Server: srv})
			if err != nil {
				t.Fatal(err)
			}
			if got, ask := host.Admin.Access(); got != admin.NoServer || ask {
				t.Fatalf("Access() = (%q, %v), want (noServer, false)", got, ask)
			}
			ov, err := host.Admin.Overview(ctx)
			if err != nil || ov.Access != admin.NoServer || ov.Users != 0 || ov.ConsoleURL != "" {
				t.Fatalf("Overview() = %+v, %v", ov, err)
			}
			us, err := host.Admin.Users(ctx, admin.View{})
			if err != nil || us.Access != admin.NoServer || len(us.Rows) != 0 {
				t.Fatalf("Users() = %+v, %v", us, err)
			}
			host.Admin.Forget()
			if got, ask := host.Admin.Access(); got != admin.NoServer || ask {
				t.Fatalf("Access() after Forget = (%q, %v), want (noServer, false)", got, ask)
			}
		})
	}
}

func TestRealServerAdminAllQueriesAndCache(t *testing.T) {
	ctx := t.Context()
	for _, mode := range []string{"owner-account", "static-token"} {
		t.Run(mode, func(t *testing.T) {
			w := newRealWorld(t)
			w.seedData()
			host, tab, adapter, logs := w.hostWithLogs(t)

			// Before sign-in, no server address is known yet: NoServer, zero requests.
			if got, ask := host.Admin.Access(); got != admin.NoServer || ask {
				t.Fatalf("before sign-in Access() = (%q, %v), want (noServer, false)", got, ask)
			}
			if w.hits.Load() != 0 {
				t.Fatalf("requests before sign-in = %d, want 0", w.hits.Load())
			}

			wantUsers := 4
			if mode == "owner-account" {
				entry := signInTab(t, tab, w.secure.URL, connection.Way{
					Kind: connection.WithNewAccount, Name: "alice-admin", Password: testPassword,
				})
				if err := w.store.SetUserRole(entry.State.Account.ID, server.RoleOwner); err != nil {
					t.Fatalf("SetUserRole: %v", err)
				}
				wantUsers = 5
			} else {
				signInTab(t, tab, w.secure.URL, connection.Way{
					Kind: connection.WithAccessCode, Code: testStaticToken,
				})
			}

			// Connection.SignIn must never reveal credentials or server address.
			conn := adapter.Connection()
			assertNoSecretLeak(t, "Connection.SignIn", conn.SignIn, testStaticToken, testPassword, w.secure.URL, w.secure.Listener.Addr().String())

			// Access() before first admin query invites an Overview check.
			if got, ask := host.Admin.Access(); got != "" || !ask {
				t.Fatalf("Access() before query = (%q, %v), want (\"\", true)", got, ask)
			}

			// Overview hits real /v1/admin/overview and /v1/admin/pending-devices.
			ov, err := host.Admin.Overview(ctx)
			if err != nil {
				t.Fatalf("Overview(): %v", err)
			}
			if ov.Access != admin.Granted || ov.Users != wantUsers {
				t.Fatalf("Overview() = %+v, want Granted with %d users", ov, wantUsers)
			}
			if ov.ConsoleURL != w.secure.URL+"/console/" {
				t.Errorf("ConsoleURL = %q, want %q", ov.ConsoleURL, w.secure.URL+"/console/")
			}
			if ov.Waiting == nil || ov.Waiting.Count != 1 || len(ov.Waiting.Requests) != 1 || ov.Waiting.Requests[0].Name != "Cam's browser" {
				t.Errorf("Waiting = %+v", ov.Waiting)
			}
			if ov.Files == nil {
				t.Error("Files = nil")
			}
			if ov.AI == nil || ov.AI.Requests != 8 || ov.AI.Tokens != 150 {
				t.Errorf("AI = %+v, want 8 requests / 150 tokens", ov.AI)
			}
			if ov.Billing == nil || ov.Billing.Active != 1 || ov.Billing.Trial != 1 || ov.Billing.Late != 1 || ov.Billing.Canceled != 1 {
				t.Errorf("Billing = %+v", ov.Billing)
			}
			if got, ask := host.Admin.Access(); got != admin.Granted || ask {
				t.Fatalf("Access() after Overview = (%q, %v), want (granted, false)", got, ask)
			}

			// Cached within 30s: second Overview makes no additional requests.
			hitsAfterFirst := w.hits.Load()
			if hitsAfterFirst != 2 {
				t.Fatalf("hits after first Overview = %d, want 2", hitsAfterFirst)
			}
			if ov2, err := host.Admin.Overview(ctx); err != nil || ov2.Access != admin.Granted || w.hits.Load() != hitsAfterFirst {
				t.Fatalf("cached Overview = %+v, %v, hits=%d", ov2, err, w.hits.Load())
			}

			// Forget() drops cache so next Overview hits the server again.
			host.Admin.Forget()
			if ov3, err := host.Admin.Overview(ctx); err != nil || ov3.Access != admin.Granted || w.hits.Load() != hitsAfterFirst+2 {
				t.Fatalf("Overview after Forget = %+v, %v, hits=%d", ov3, err, w.hits.Load())
			}

			// Users(): full list, search filter, and pagination.
			all, err := host.Admin.Users(ctx, admin.View{})
			if err != nil || all.Access != admin.Granted || len(all.Rows) != wantUsers || all.More {
				t.Fatalf("Users(all) = %+v, %v", all, err)
			}
			carol, err := host.Admin.Users(ctx, admin.View{Search: "carol"})
			if err != nil || carol.Access != admin.Granted || len(carol.Rows) != 1 || carol.Rows[0].ID != "u-carol" || carol.Rows[0].Plan != admin.PlanTrial {
				t.Fatalf("Users(search=carol) = %+v, %v", carol, err)
			}
			paged, err := host.Admin.Users(ctx, admin.View{Count: 2})
			if err != nil || paged.Access != admin.Granted || len(paged.Rows) != 2 || !paged.More {
				t.Fatalf("Users(count=2) = %+v, %v", paged, err)
			}

			assertNoSecretLeak(t, "logs", logs.String(), testStaticToken, testPassword, w.secure.URL, w.secure.Listener.Addr().String())
		})
	}
}

func TestRealServerRefusedNotAdmin(t *testing.T) {
	ctx := t.Context()
	w := newRealWorld(t)
	w.seedData()
	host, tab, _, logs := w.hostWithLogs(t)

	// Regular member user is refused by the real server (HTTP 403 -> admin.Refused).
	entry := signInTab(t, tab, w.secure.URL, connection.Way{
		Kind: connection.WithNewAccount, Name: "regular-member", Password: testPassword,
	})
	ov, err := host.Admin.Overview(ctx)
	if err != nil || ov.Access != admin.Refused || ov.Users != 0 || ov.ConsoleURL != "" {
		t.Fatalf("member Overview() = %+v, %v; want Refused with no data", ov, err)
	}
	if got, ask := host.Admin.Access(); got != admin.Refused || ask {
		t.Fatalf("member Access() = (%q, %v), want (refused, false)", got, ask)
	}
	us, err := host.Admin.Users(ctx, admin.View{})
	if err != nil || us.Access != admin.Refused || len(us.Rows) != 0 {
		t.Fatalf("member Users() = %+v, %v; want Refused with no rows", us, err)
	}

	// Promote to owner -> Granted, then demote back -> Refused drops cached data.
	if err := w.store.SetUserRole(entry.State.Account.ID, server.RoleOwner); err != nil {
		t.Fatalf("promote: %v", err)
	}
	host.Admin.Forget()
	if ov, err := host.Admin.Overview(ctx); err != nil || ov.Access != admin.Granted {
		t.Fatalf("promoted Overview() = %+v, %v", ov, err)
	}
	if err := w.store.SetUserRole(entry.State.Account.ID, server.RoleMember); err != nil {
		t.Fatalf("demote: %v", err)
	}
	host.Admin.Forget()
	if ov, err := host.Admin.Overview(ctx); err != nil || ov.Access != admin.Refused || ov.Users != 0 {
		t.Fatalf("demoted Overview() = %+v, %v; want Refused", ov, err)
	}
	assertNoSecretLeak(t, "logs", logs.String(), testStaticToken, testPassword, w.secure.URL, w.secure.Listener.Addr().String())
}

func TestRealServerSignedOut(t *testing.T) {
	ctx := t.Context()

	t.Run("local sign-out sends no request", func(t *testing.T) {
		w := newRealWorld(t)
		w.seedData()
		host, tab, _, logs := w.hostWithLogs(t)

		signInTab(t, tab, w.secure.URL, connection.Way{Kind: connection.WithAccessCode, Code: testStaticToken})
		if ov, err := host.Admin.Overview(ctx); err != nil || ov.Access != admin.Granted {
			t.Fatalf("Overview before SignOut = %+v, %v", ov, err)
		}
		if _, err := tab.SignOut(ctx); err != nil {
			t.Fatalf("SignOut: %v", err)
		}
		hitsAfterSignOut := w.hits.Load()

		if got, ask := host.Admin.Access(); got != admin.SignedOut || ask {
			t.Fatalf("Access after SignOut = (%q, %v), want (signedOut, false)", got, ask)
		}
		if ov, err := host.Admin.Overview(ctx); err != nil || ov.Access != admin.SignedOut || ov.Users != 0 {
			t.Fatalf("Overview after SignOut = %+v, %v", ov, err)
		}
		if us, err := host.Admin.Users(ctx, admin.View{}); err != nil || us.Access != admin.SignedOut || len(us.Rows) != 0 {
			t.Fatalf("Users after SignOut = %+v, %v", us, err)
		}
		if w.hits.Load() != hitsAfterSignOut {
			t.Fatalf("signed-out queries sent %d requests, want 0", w.hits.Load()-hitsAfterSignOut)
		}
		assertNoSecretLeak(t, "logs", logs.String(), testStaticToken, w.secure.URL, w.secure.Listener.Addr().String())
	})

	t.Run("server rejects revoked account with 401", func(t *testing.T) {
		w := newRealWorld(t)
		w.seedData()
		host, tab, _, logs := w.hostWithLogs(t)

		entry := signInTab(t, tab, w.secure.URL, connection.Way{
			Kind: connection.WithNewAccount, Name: "ephemeral-owner", Password: testPassword,
		})
		if err := w.store.SetUserRole(entry.State.Account.ID, server.RoleOwner); err != nil {
			t.Fatalf("SetUserRole: %v", err)
		}
		if ov, err := host.Admin.Overview(ctx); err != nil || ov.Access != admin.Granted {
			t.Fatalf("Overview before revoke = %+v, %v", ov, err)
		}

		// Delete account on the real server so both bearer access and refresh fail with 401.
		if _, err := w.store.DeleteAccount(entry.State.Account.ID); err != nil {
			t.Fatalf("DeleteAccount: %v", err)
		}
		host.Admin.Forget()

		if ov, err := host.Admin.Overview(ctx); err != nil || ov.Access != admin.SignedOut || ov.Users != 0 {
			t.Fatalf("Overview after server 401 = %+v, %v; want SignedOut", ov, err)
		}
		if us, err := host.Admin.Users(ctx, admin.View{}); err != nil || us.Access != admin.SignedOut || len(us.Rows) != 0 {
			t.Fatalf("Users after server 401 = %+v, %v; want SignedOut", us, err)
		}
		assertNoSecretLeak(t, "logs", logs.String(), testPassword, w.secure.URL, w.secure.Listener.Addr().String())
	})
}

func TestRealServerUnreachableAndNoLeak(t *testing.T) {
	ctx := t.Context()
	w := newRealWorld(t)
	w.seedData()
	host, tab, _, logs := w.hostWithLogs(t)

	signInTab(t, tab, w.secure.URL, connection.Way{Kind: connection.WithAccessCode, Code: testStaticToken})
	addr, hostPort := w.secure.URL, w.secure.Listener.Addr().String()

	// Shut down the real TLS server so every admin request fails at the network layer.
	w.secure.Close()

	_, err := host.Admin.Overview(ctx)
	assertProblem(t, err, admin.ProblemUnreachable)
	assertNoSecretLeak(t, "Overview unreachable err", err.Error(), testStaticToken, addr, hostPort)

	_, err = host.Admin.Users(ctx, admin.View{})
	assertProblem(t, err, admin.ProblemUnreachable)
	assertNoSecretLeak(t, "Users unreachable err", err.Error(), testStaticToken, addr, hostPort)

	assertNoSecretLeak(t, "unreachable logs", logs.String(), testStaticToken, addr, hostPort)
}

func TestRealServerErrorResponsesAndNoLeak(t *testing.T) {
	ctx := t.Context()

	t.Run("real server HTTP 500 when store fails", func(t *testing.T) {
		w := newRealWorld(t)
		w.seedData()
		host, tab, _, logs := w.hostWithLogs(t)
		addr, hostPort := w.secure.URL, w.secure.Listener.Addr().String()

		signInTab(t, tab, addr, connection.Way{Kind: connection.WithAccessCode, Code: testStaticToken})

		// Close the real server's SQLite store so handleAdminOverview & handleAdminUsers return 500.
		if err := w.store.Close(); err != nil {
			t.Fatalf("store.Close: %v", err)
		}

		_, err := host.Admin.Overview(ctx)
		assertProblem(t, err, admin.ProblemFailed, http.StatusInternalServerError)
		assertNoSecretLeak(t, "Overview 500 err", err.Error(), testStaticToken, addr, hostPort)

		_, err = host.Admin.Users(ctx, admin.View{})
		assertProblem(t, err, admin.ProblemFailed, http.StatusInternalServerError)
		assertNoSecretLeak(t, "Users 500 err", err.Error(), testStaticToken, addr, hostPort)

		assertNoSecretLeak(t, "500 logs", logs.String(), testStaticToken, addr, hostPort)
	})

	t.Run("noisy 503 error body never leaks token or address, and 404 is Unsupported", func(t *testing.T) {
		w := newRealWorld(t)
		w.seedData()
		host, tab, _, logs := w.hostWithLogs(t)
		addr, hostPort := w.secure.URL, w.secure.Listener.Addr().String()

		signInTab(t, tab, addr, connection.Way{Kind: connection.WithAccessCode, Code: testStaticToken})

		w.injectBody.Store("upstream failure at " + addr + " bearer " + testStaticToken)
		w.injectCode.Store(http.StatusServiceUnavailable)

		_, err := host.Admin.Overview(ctx)
		assertProblem(t, err, admin.ProblemFailed, http.StatusServiceUnavailable)
		assertNoSecretLeak(t, "Overview 503 err", err.Error(), testStaticToken, addr, hostPort)

		_, err = host.Admin.Users(ctx, admin.View{})
		assertProblem(t, err, admin.ProblemFailed, http.StatusServiceUnavailable)
		assertNoSecretLeak(t, "Users 503 err", err.Error(), testStaticToken, addr, hostPort)

		// 404 on overview maps to Unsupported cleanly.
		w.injectCode.Store(http.StatusNotFound)
		w.injectBody.Store("not found")
		ov, err := host.Admin.Overview(ctx)
		if err != nil || ov.Access != admin.Unsupported {
			t.Fatalf("Overview 404 = %+v, %v; want Unsupported", ov, err)
		}

		assertNoSecretLeak(t, "503/404 logs", logs.String(), testStaticToken, addr, hostPort)
	})
}
