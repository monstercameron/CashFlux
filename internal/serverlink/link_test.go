// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package serverlink

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/monstercameron/CashFlux/internal/backendrpc"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/connection"
	"github.com/monstercameron/CashFlux/internal/rpcprotocol"
)

const secret = "a-made-up-credential"

// requests are all the kinds of request that this package makes over HTTP.
func requests(address string) map[string]func(ctx context.Context, l *Link) error {
	server := connection.Server{ID: "s", Address: address}
	short := connection.NewSecret(secret)
	send := func(method string) func(ctx context.Context, l *Link) error {
		return func(ctx context.Context, l *Link) error {
			answer, err := l.Send(ctx, server, short, connection.Request{Method: method, Path: "/v1/files", Body: []byte(`{"a":1}`)})
			if err == nil {
				_ = answer.Body.Close()
			}
			return err
		}
	}
	return map[string]func(ctx context.Context, l *Link) error{
		"looking": func(ctx context.Context, l *Link) error { _, err := l.Look(ctx, address); return err },
		"signing in": func(ctx context.Context, l *Link) error {
			_, err := l.SignIn(ctx, server, connection.Way{Kind: connection.WithAccessCode, Code: secret})
			return err
		},
		"renewing": func(ctx context.Context, l *Link) error {
			_, err := l.Renew(ctx, connection.Record{Server: server, Credential: connection.Cookie})
			return err
		},
		"signing out": func(ctx context.Context, l *Link) error {
			return l.End(ctx, connection.Record{Server: server, Credential: connection.Cookie}, short)
		},
		"reading": send(http.MethodGet), "writing": send(http.MethodPost), "deleting": send(http.MethodDelete),
	}
}

func TestARedirectIsNotFollowed(t *testing.T) {
	var arrived atomic.Int32
	elsewhere := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		arrived.Add(1)
		_, _ = io.WriteString(w, `{"serverId":"s","apiVersion":"1","userId":"u","accessToken":"x","expiresIn":900}`)
	}))
	defer elsewhere.Close()
	var status, asked atomic.Int32
	first := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked.Add(1)
		w.Header().Set("Location", elsewhere.URL+r.URL.Path)
		w.WriteHeader(int(status.Load()))
	}))
	defer first.Close()
	at, _ := url.Parse(first.URL)
	jar, _ := cookiejar.New(nil)
	jar.SetCookies(at, []*http.Cookie{{Name: markCookie, Value: "mark", Path: "/"}})
	link := New(Options{Transport: first.Client().Transport, Jar: jar, Page: first.URL, Cookie: func(string) string { return "mark" }})
	for _, code := range []int32{301, 302, 303, 307, 308} {
		status.Store(code)
		for name, request := range requests(first.URL) {
			asked.Store(0)
			if err := request(t.Context(), link); !errors.Is(err, ErrRedirect) || asked.Load() != 1 {
				t.Errorf("%s with %d: %v after %d requests", name, code, err, asked.Load())
			}
		}
	}
	if n := arrived.Load(); n != 0 {
		t.Errorf("%d requests arrived at the other address", n)
	}
}

// tripper answers without a network.
type tripper func(*http.Request) (*http.Response, error)

func (f tripper) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func says(status int, body string) *http.Response {
	return &http.Response{StatusCode: status, Header: http.Header{"Content-Type": {"text/x"}}, Body: io.NopCloser(strings.NewReader(body))}
}

func TestACredentialGoesOnlyToASafeAddress(t *testing.T) {
	sent := 0
	link := New(Options{Transport: tripper(func(*http.Request) (*http.Response, error) { sent++; return says(200, "{}"), nil })})
	short := connection.NewSecret(secret)
	for address, want := range map[string]bool{
		"https://one.example": true, "http://localhost:8080": true, "http://127.0.0.1:1": true, "http://[::1]:1": true,
		"http://one.example": false, "http://192.168.1.4": false, "ftp://one.example": false, "": false, "https://a:b@one.example": false, "https://one.example/x": false, "https://ONE.example ": false,
	} {
		sent = 0
		_, err := link.Send(t.Context(), connection.Server{Address: address}, short, connection.Request{Method: "GET", Path: "/x"})
		if (err == nil) != want || (sent == 1) != want {
			t.Errorf("%q: %v, sent %d", address, err, sent)
		}
		if _, err := link.Send(t.Context(), connection.Server{Address: address}, short, connection.Request{Method: "POST", Path: backendrpc.MethodSyncListWorkspaces}); !want && address != "https://one.example/x" && address != "https://ONE.example " && !errors.Is(err, ErrUnsafe) {
			t.Errorf("a call to %q: %v", address, err)
		}
	}
	if _, err := link.Send(t.Context(), connection.Server{Address: "http://192.168.1.4", Plain: true}, short, connection.Request{Method: "GET", Path: "/x"}); err != nil {
		t.Errorf("when the person agreed: %v", err)
	}
}

// What the network layer says can hold the address and the credential, so it goes no further.
func TestAnErrorSaysNothingSecret(t *testing.T) {
	link := New(Options{
		Transport: tripper(func(r *http.Request) (*http.Response, error) {
			return nil, errors.New("cannot reach " + r.URL.String() + " with " + r.Header.Get("Authorization"))
		}),
		Caller: fails{errors.New("cannot reach https://one.example with " + secret)},
		Page:   "https://one.example", Cookie: func(string) string { return "mark" },
	})
	all := requests("https://one.example")
	server := connection.Server{Address: "https://one.example"}
	all["a call"] = func(ctx context.Context, l *Link) error {
		_, err := l.Send(ctx, server, connection.NewSecret(secret), connection.Request{Method: "POST", Path: backendrpc.MethodSyncListWorkspaces})
		return err
	}
	all["renewing with a call"] = func(ctx context.Context, l *Link) error {
		_, err := l.Renew(ctx, connection.Record{Server: server, Credential: connection.Saved, Secret: connection.NewSecret(secret)})
		return err
	}
	for name, request := range all {
		if err := request(t.Context(), link); !errors.Is(err, ErrNoAnswer) || mentions(err.Error(), secret, "one.example") {
			t.Errorf("%s: %v", name, err)
		}
		over, cancel := context.WithCancel(t.Context())
		cancel()
		if err := request(over, link); !errors.Is(err, context.Canceled) || mentions(err.Error(), secret, "one.example") {
			t.Errorf("%s that nobody waits for: %v", name, err)
		}
	}
}

type fails struct{ err error }

func (f fails) Invoke(context.Context, string, string, string, any, any) error { return f.err }

func (f fails) InvokeWithBinaryRequest(context.Context, string, string, string, any, any, []byte) error {
	return f.err
}

func (f fails) InvokeWithBinaryResponse(context.Context, string, string, string, any, any) ([]byte, error) {
	return nil, f.err
}

func (f fails) UploadBlob(context.Context, string, string, string, any, any, []byte) error {
	return f.err
}

func (f fails) DownloadBlob(context.Context, string, string, string, any) ([]byte, error) {
	return nil, f.err
}

func (f fails) Stream(context.Context, string, string, string, any) (Events, error) {
	return nil, f.err
}

func TestWhatACallAnswers(t *testing.T) {
	server, short := connection.Server{Address: "https://one.example"}, connection.NewSecret(secret)
	for code, want := range map[string]struct {
		err    error
		status int
	}{
		"Unauthenticated": {connection.ErrRefused, 401}, "AlreadyExists": {connection.ErrTaken, 409}, "NotFound": {kernel.ErrNotFound, 404},
		"ResourceExhausted": {connection.ErrBusy, 429}, "PermissionDenied": {connection.ErrSuspended, 403}, "Internal": {ErrAnswer, 500},
		"Unavailable": {ErrNoAnswer, 0}, "Unknown": {ErrNoAnswer, 0},
	} {
		said := &rpcprotocol.Error{Code: code, Message: "words of the server", Reason: "WHY", MayHaveApplied: true}
		link := New(Options{Caller: fails{said}})
		if err := link.SignOutDevice(t.Context(), server, short, "d"); !errors.Is(err, want.err) {
			t.Errorf("%s: %v", code, err)
		}
		answer, err := link.Send(t.Context(), server, short, connection.Request{Method: "POST", Path: backendrpc.MethodBlobSyncListChanges})
		if want.status == 0 {
			var kept *rpcprotocol.Error
			if !errors.Is(err, ErrNoAnswer) || !errors.As(err, &kept) || !kept.MayHaveApplied {
				t.Errorf("%s: %v", code, err)
			}
			continue
		}
		if err != nil || answer.Status != want.status {
			t.Errorf("%s: %d, %v", code, answer.Status, err)
			continue
		}
		if raw, _ := io.ReadAll(answer.Body); !strings.Contains(string(raw), `"reason":"WHY"`) {
			t.Errorf("%s: %s", code, raw)
		}
	}
	if _, err := New(Options{}).Send(t.Context(), server, short, connection.Request{Method: "POST", Path: backendrpc.MethodBlobSyncListChanges}); err != ErrNoAnswer {
		t.Errorf("without a worker: %v", err)
	}
}

func TestLooking(t *testing.T) {
	const address = "https://one.example"
	for name, c := range map[string]struct {
		status int
		body   string
		id     string
		ways   []connection.WayKind
		err    error
	}{
		"cloud":             {200, `{"serverId":"s","apiVersion":"1","authMode":"oauth","billingEnabled":true,"customAuthEnabled":true}`, "s", []connection.WayKind{connection.WithPassword, connection.WithRecovery, connection.WithDeviceCode}, nil},
		"own":               {200, `{"serverId":"s","apiVersion":"1","authMode":"token"}`, "s", []connection.WayKind{connection.WithAccessCode}, nil},
		"in another site":   {200, `{"apiVersion":"1","authMode":"token"}`, "at " + address, []connection.WayKind{connection.WithAccessCode}, nil},
		"some JSON":         {200, `{"serverId":"s"}`, "", nil, connection.ErrNotServer},
		"a page":            {200, `<html>`, "", nil, connection.ErrNotServer},
		"nothing there":     {404, `no`, "", nil, connection.ErrNotServer},
		"wants a sign-in":   {401, `no`, "", nil, connection.ErrNotServer},
		"out of order":      {503, `no`, "", nil, ErrAnswer},
		"too many requests": {429, `no`, "", nil, ErrAnswer},
	} {
		link := New(Options{Transport: tripper(func(r *http.Request) (*http.Response, error) {
			if len(r.Header) != 0 || r.URL.String() != address+"/v1/version" {
				t.Errorf("%s: asked %s with %v", name, r.URL, r.Header)
			}
			return says(c.status, c.body), nil
		})})
		server, err := link.Look(t.Context(), address)
		if !errors.Is(err, c.err) || server.ID != c.id || !slices.Equal(server.Ways, c.ways) || err == nil && server.Own != (name != "cloud") {
			t.Errorf("%s: %+v, %v", name, server, err)
		}
	}
}

// cut is an answer that breaks off.
type cut struct{ closed chan struct{} }

func (c cut) Read(p []byte) (int, error) {
	if c.closed == nil {
		return copy(p, "part"), errors.New("reset by " + secret)
	}
	<-c.closed
	return 0, io.EOF // as a browser ends a body that is given up
}

func (c cut) Close() error {
	if c.closed != nil {
		close(c.closed)
	}
	return nil
}

func TestAnAnswerThatBreaksOffIsNoAnswer(t *testing.T) {
	answer := func(ctx context.Context, from io.ReadCloser) io.ReadCloser {
		link := New(Options{Transport: tripper(func(*http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: 200, Header: http.Header{"Etag": {"7"}}, Body: from}, nil
		})})
		a, err := link.Send(ctx, connection.Server{Address: "https://one.example"}, connection.NewSecret(secret), connection.Request{Method: "GET", Path: "/x"})
		if err != nil || a.Header["Etag"] != "7" {
			t.Fatalf("%+v, %v", a, err)
		}
		return a.Body
	}
	if raw, err := io.ReadAll(answer(t.Context(), cut{})); err != ErrNoAnswer || string(raw) != "part" {
		t.Errorf("%q, %v", raw, err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	body := answer(ctx, cut{closed: make(chan struct{})})
	cancel()
	if _, err := io.ReadAll(body); !errors.Is(err, context.Canceled) {
		t.Errorf("the sign-in ended: %v", err)
	}
}
