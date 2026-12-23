// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package serverlink

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel/connection"
	"github.com/monstercameron/CashFlux/internal/server"
)

const landing = "/signed-in.html?for=this+try"

func (d *device) Open() (connection.Opened, error) {
	if d.window == nil {
		return nil, errors.New("no window")
	}
	return d, nil
}

func (d *device) Back() string { return d.back }

func (d *device) Visit(ctx context.Context, address string) (string, error) {
	return d.window(ctx, address)
}

func (d *device) Close() {}

// github is a server with GitHub, and with an app at page, or at its own address when that is empty.
// What stands in for GitHub asks nothing.
func github(t *testing.T, page string) *world {
	t.Helper()
	hub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/login":
			q := r.URL.Query()
			http.Redirect(w, r, q.Get("redirect_uri")+"?code=hub-code&state="+url.QueryEscape(q.Get("state")), http.StatusFound)
		case "/token":
			_, _ = io.WriteString(w, `{"access_token":"hub-access"}`)
		default:
			_, _ = io.WriteString(w, `{"id":42,"email":"somebody@example.com"}`)
		}
	}))
	t.Cleanup(hub.Close)
	return newWorldWith(t, func(address string) server.Config {
		if page == "" {
			page = address
		}
		return server.Config{AuthMode: "oauth", SessionKey: "a made-up key", AppOrigin: page, OAuthProviders: map[string]server.OAuthProviderConfig{
			"github": {ClientID: "client", ClientSecret: "secret", RedirectURL: address + "/v1/auth/github/callback", AuthURL: hub.URL + "/login", TokenURL: hub.URL + "/token", UserURL: hub.URL + "/user"},
		}}
	})
}

var goesTo = regexp.MustCompile(`location\.replace\((".*?")\);`)

// browse does what a window without a tie to the app does, up to the page that it ends on.
func (w *world) browse(d *device) func(context.Context, string) (string, error) {
	return func(ctx context.Context, address string) (string, error) {
		request, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
		if err != nil {
			return "", err
		}
		answer, err := (&http.Client{Transport: w.trusts, Jar: d.jar}).Do(request)
		if err != nil {
			return "", err
		}
		defer answer.Body.Close()
		page, err := io.ReadAll(answer.Body)
		if err != nil {
			return "", err
		}
		var to string
		if m := goesTo.FindSubmatch(page); m == nil || json.Unmarshal(m[1], &to) != nil {
			w.t.Fatalf("the window ends with %d %s", answer.StatusCode, page)
		}
		back, code, _ := strings.Cut(to, "#oauthCode=")
		if back != d.back {
			w.t.Errorf("the window ends at %s, want %s", back, d.back)
		}
		return code, nil
	}
}

func (w *world) visitor(page string) *device {
	d := w.device(page)
	d.back = page + landing
	d.window = w.browse(d)
	return d
}

// With the server that people use, once where the app comes from another address, and once where the
// browser keeps the sign-in in a cookie.
func TestGitHubWithTheRealServer(t *testing.T) {
	for _, page := range []string{"https://app.example", ""} {
		w, kind := github(t, page), connection.Saved
		if page == "" {
			page, kind = w.address, connection.Cookie
		}
		d := w.visitor(page)
		found, err := d.Find(t.Context(), w.address, false)
		if err != nil || !slices.Contains(found.Ways, connection.WithGitHub) || slices.Contains(found.Ways, connection.WithGoogle) {
			t.Fatalf("%+v, %v", found, err)
		}
		entry, err := d.signIn(w.address, connection.Way{Kind: connection.WithGitHub})
		if err != nil || entry.State.Account.ID != "github:42" || entry.State.Kind != connection.SignedIn {
			t.Fatalf("%s: %+v, %v", kind, entry, err)
		}
		if d.rec.Credential != kind || d.rec.Secret.Empty() != (kind == connection.Cookie) {
			t.Fatalf("the record is %+v", d.rec)
		}
		d.asks("github:42")
		d.renews()
		was := d.rec
		if exit, err := d.SignOut(t.Context()); err != nil || !exit.Deleted || !exit.Told {
			t.Errorf("%s: %+v, %v", kind, exit, err)
		}
		if _, err := d.link.Renew(t.Context(), was); err != connection.ErrRefused {
			t.Errorf("%s, after signing out: %v", kind, err)
		}
	}
}

// Whoever has only the code gets nothing for it.
func TestACodeIsWorthNothingWithoutItsProof(t *testing.T) {
	w := github(t, "https://app.example")
	other := w.visitor("https://app.example")
	var stolen string
	other.window = func(ctx context.Context, address string) (string, error) {
		var err error
		stolen, err = w.browse(other)(ctx, address)
		return "", errors.Join(err, errLostWindow)
	}
	if _, err := other.signIn(w.address, connection.Way{Kind: connection.WithGitHub}); err == nil || stolen == "" {
		t.Fatalf("%q, %v", stolen, err)
	}
	d := w.visitor("https://app.example")
	d.window = func(context.Context, string) (string, error) { return stolen, nil }
	if _, err := d.signIn(w.address, connection.Way{Kind: connection.WithGitHub}); !problem(err, "address", connection.ProblemUnreachable) || d.rec.SignIn != "" {
		t.Errorf("the code of somebody else: %v, %+v", err, d.rec)
	}
}

var errLostWindow = errors.New("the window is gone")

func TestAVisitThatComesToNothing(t *testing.T) {
	w := github(t, "https://app.example")
	for _, c := range []struct {
		name    string
		window  func(context.Context, string) (string, error)
		problem string
	}{
		{"late", func(context.Context, string) (string, error) { return "", context.DeadlineExceeded }, connection.ProblemLate},
		{"no code", func(context.Context, string) (string, error) { return "", nil }, connection.ProblemUnreachable},
		{"a made-up code", func(context.Context, string) (string, error) { return strings.Repeat("x", 43), nil }, connection.ProblemUnreachable},
	} {
		d := w.visitor("https://app.example")
		d.window = c.window
		field := "address"
		if c.problem == connection.ProblemLate {
			field = ""
		}
		if _, err := d.signIn(w.address, connection.Way{Kind: connection.WithGitHub}); !problem(err, field, c.problem) || d.rec.SignIn != "" {
			t.Errorf("%s: %v", c.name, err)
		}
	}
	// At its own address, a window that is back without the cookie signs nobody in.
	w = github(t, "")
	d := w.visitor(w.address)
	d.window = func(context.Context, string) (string, error) { return "", nil }
	if _, err := d.signIn(w.address, connection.Way{Kind: connection.WithGitHub}); !problem(err, "address", connection.ProblemUnreachable) || d.rec.SignIn != "" {
		t.Errorf("without a cookie: %v", err)
	}
	link, way := New(Options{}), connection.Way{Kind: connection.WithGitHub}
	if _, err := link.SignIn(t.Context(), connection.Server{Address: "http://one.example"}, way); err != ErrUnsafe {
		t.Errorf("an address without https: %v", err)
	}
	if _, err := link.SignIn(t.Context(), connection.Server{Address: "https://one.example"}, way); err != ErrAnswer {
		t.Errorf("without a window: %v", err)
	}
}

// The account is there with its recovery code, whatever the server says to the first question.
func TestARefusalAfterTheAccountWasMade(t *testing.T) {
	w := newWorld(t)
	next := w.trusts
	w.trusts = tripper(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path == "/v1/me" {
			return &http.Response{StatusCode: http.StatusUnauthorized, Body: http.NoBody, Request: r}, nil
		}
		return next.RoundTrip(r)
	})
	entry, err := w.device("https://app.example").signIn(w.address, connection.Way{Kind: connection.WithNewAccount, Name: "ana", Password: password})
	if !problem(err, "address", connection.ProblemUnreachable) || entry.RecoveryCode == "" {
		t.Errorf("%+v, %v", entry, err)
	}
}
