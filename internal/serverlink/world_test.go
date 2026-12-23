// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package serverlink

import (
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
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/status"

	"github.com/monstercameron/CashFlux/internal/backendrpc/grpccodec"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/connection"
	"github.com/monstercameron/CashFlux/internal/rpcprotocol"
	"github.com/monstercameron/CashFlux/internal/server"
	"github.com/monstercameron/CashFlux/internal/syncbridge"
)

const (
	typedCode = "a-made-up-code-of-an-own-server"
	password  = "a long made-up password"
)

// world is a real server, once with https for the requests and once without it for the calls, because
// nothing here can make the calls trust a made-up certificate.
type world struct {
	t       *testing.T
	address string
	trusts  http.RoundTripper
	calls   *caller
}

func newWorld(t *testing.T) *world {
	t.Helper()
	return newWorldWith(t, func(string) server.Config {
		return server.Config{AuthMode: "token", Token: typedCode, RegistrationOpen: true, AppOrigin: "*"}
	})
}

// newWorldWith is one with another configuration, which can hold the address of the server.
func newWorldWith(t *testing.T, config func(address string) server.Config) *world {
	t.Helper()
	store, err := server.OpenStore(filepath.Join(t.TempDir(), "server.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	secure := httptest.NewUnstartedServer(nil)
	c := config("https://" + secure.Listener.Addr().String())
	c.DataDir = t.TempDir()
	secure.Config.Handler = server.NewMux(c, store)
	secure.StartTLS()
	c.AppOrigin = "*" // the calls do not come from a browser here, which would say where the app is from
	plain := httptest.NewServer(server.NewMux(c, store))
	t.Cleanup(secure.Close)
	t.Cleanup(plain.Close)
	calls := &caller{t: t, endpoint: secure.URL, dial: plain.URL}
	t.Cleanup(calls.close)
	return &world{t: t, address: secure.URL, trusts: secure.Client().Transport, calls: calls}
}

// caller does what the services worker does.
type caller struct {
	t              *testing.T
	endpoint, dial string
	mu             sync.Mutex
	conn           *grpc.ClientConn
	// stale is how many of the next calls the server refuses as if the credential had run out.
	stale int
}

func (c *caller) close() {
	if c.conn != nil {
		_ = c.conn.Close()
	}
}

// to returns the connection to the server, and ctx with the credential.
func (c *caller) to(ctx context.Context, endpoint, token, method string) (context.Context, *grpc.ClientConn, error) {
	if endpoint != c.endpoint || token == "" {
		c.t.Errorf("%s goes to %q with a credential of %d characters", method, endpoint, len(token))
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.stale > 0 && !strings.Contains(method, "AuthService") {
		c.stale--
		return nil, nil, &rpcprotocol.Error{Code: "Unauthenticated", Message: "too old"}
	}
	if c.conn == nil {
		conn, err := syncbridge.DialEndpoint(context.Background(), c.dial)
		if err != nil {
			return nil, nil, err
		}
		c.conn = conn
	}
	return syncbridge.WithDeviceID(syncbridge.WithBearerToken(ctx, token), "a-device"), c.conn, nil
}

func said(err error) error {
	if err == nil || err == io.EOF {
		return err
	}
	return &rpcprotocol.Error{Code: status.Code(err).String(), Message: status.Convert(err).Message()}
}

func (c *caller) Invoke(ctx context.Context, endpoint, token, method string, request, response any) error {
	ctx, conn, err := c.to(ctx, endpoint, token, method)
	if err != nil {
		return err
	}
	in, err := json.Marshal(request)
	if err != nil {
		return err
	}
	var out json.RawMessage
	if err := conn.Invoke(ctx, method, json.RawMessage(in), &out, grpccodec.CallOptions()...); err != nil {
		return said(err)
	}
	return json.Unmarshal(out, response)
}

// device is one browser with one tab.
type device struct {
	connection.Tab
	t    *testing.T
	link *Link
	jar  http.CookieJar
	rec  connection.Record
	now  time.Time
	ids  int
	// window is what the person does in the window of Google or GitHub. Without it none opens.
	window func(ctx context.Context, address string) (string, error)
	back   string
}

// page is where the app of the device comes from; at the address of the server, cookies are used.
func (w *world) device(page string) *device {
	w.t.Helper()
	jar, err := cookiejar.New(nil)
	if err != nil {
		w.t.Fatal(err)
	}
	at, err := url.Parse(page)
	if err != nil {
		w.t.Fatal(err)
	}
	d := &device{t: w.t, jar: jar, now: time.Now()}
	d.link = New(Options{
		Caller: w.calls, Transport: origin{page, w.trusts}, Jar: jar, Page: page, Device: "a browser", Clock: func() time.Time { return d.now },
		Cookie: func(name string) string {
			for _, c := range jar.Cookies(at) {
				if c.Name == name {
					return c.Value
				}
			}
			return ""
		},
	})
	d.Tab = connection.NewTab(connection.Ports{Keeper: d, Turn: d, Backend: d.link, Window: d, Clock: func() time.Time { return d.now }, NewID: func() string { d.ids++; return strconv.Itoa(d.ids) }})
	if err := d.Start(w.t.Context()); err != nil {
		w.t.Fatal(err)
	}
	return d
}

// origin adds what a browser adds to each request that can change something.
type origin struct {
	page string
	next http.RoundTripper
}

func (o origin) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.Method != http.MethodGet {
		r = r.Clone(r.Context())
		r.Header.Set("Origin", o.page)
	}
	return o.next.RoundTrip(r)
}

func (d *device) Take(context.Context) (func(), error) { return func() {}, nil }

func (d *device) Read(context.Context) (connection.Record, error) { return d.rec, nil }

func (d *device) Replace(_ context.Context, n uint64, next connection.Record) (connection.Record, error) {
	if n != d.rec.N {
		return connection.Record{}, connection.ErrMoved
	}
	next.N = n + 1
	d.rec = next
	return next, nil
}

func (d *device) signIn(address string, way connection.Way) (connection.Entry, error) {
	d.t.Helper()
	found, err := d.Find(d.t.Context(), address, false)
	if err != nil {
		d.t.Fatal(err)
	}
	return d.SignIn(d.t.Context(), found, way)
}

// send asks for a path and returns the status and the body.
func (d *device) send(method, path string) (int, string) {
	d.t.Helper()
	answer, err := d.Send(d.t.Context(), d.Who(), connection.Request{Method: method, Path: path})
	if err != nil {
		d.t.Fatalf("%s: %v", path, err)
	}
	defer answer.Body.Close()
	raw, err := io.ReadAll(answer.Body)
	if err != nil {
		d.t.Fatalf("%s: %v", path, err)
	}
	return answer.Status, string(raw)
}

func (d *device) is(kind connection.Kind) {
	d.t.Helper()
	if state, err := d.Check(d.t.Context()); err != nil || state.Kind != kind {
		d.t.Fatalf("%+v, %v; want %s", state, err, kind)
	}
}

func problem(err error, field, code string) bool {
	var invalid *kernel.InvalidError
	return errors.As(err, &invalid) && len(invalid.Problems) == 1 && invalid.Problems[0].Field == field && invalid.Problems[0].Code == code
}

func mentions(text string, secrets ...string) bool {
	for _, s := range secrets {
		if s != "" && strings.Contains(text, s) {
			return true
		}
	}
	return false
}
