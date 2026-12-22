// SPDX-License-Identifier: MIT

package adminclient

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel/admin"
)

const secret = "very-secret-token"

type doer func(*http.Request) (*http.Response, error)

func (d doer) Do(r *http.Request) (*http.Response, error) { return d(r) }

func signedIn(address, token string) Credential {
	return func() (string, string) { return address, token }
}

func TestGetSendsTheCredentialOfTheSignIn(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.RequestURI() != "/v1/admin/users?limit=50" || r.Header.Get("Authorization") != "Bearer "+secret {
			t.Errorf("request = %s %s, %q", r.Method, r.URL.RequestURI(), r.Header.Get("Authorization"))
		}
		w.WriteHeader(http.StatusForbidden)
		_, _ = io.WriteString(w, "no")
	}))
	defer server.Close()
	s := New(server.Client(), signedIn(" "+server.URL+"/ ", " "+secret+" "))
	on := s.Connection()
	if on.Address != server.URL {
		t.Errorf("address = %q, want %q", on.Address, server.URL)
	}
	status, body, err := s.Get(context.Background(), on, "/v1/admin/users?limit=50")
	if status != http.StatusForbidden || string(body) != "no" || err != nil {
		t.Errorf("Get = %d, %q, %v; want the answer whatever its status", status, body, err)
	}
}

func TestConnectionTellsSignInsApartWithoutTheirCredential(t *testing.T) {
	const at = "https://money.example"
	first, second := New(nil, signedIn(at, secret)).Connection(), New(nil, signedIn(at, "other")).Connection()
	if first.SignIn == "" || first == second || strings.Contains(first.SignIn, secret) {
		t.Errorf("connections = %+v and %+v", first, second)
	}
	if out := New(nil, signedIn(at, "  ")).Connection(); out != (admin.Connection{Address: at}) {
		t.Errorf("signed out = %+v", out)
	}
}

// A credential goes to the server it was given for, and only where nobody can read it on the way.
func TestTheCredentialStaysHome(t *testing.T) {
	never := doer(func(r *http.Request) (*http.Response, error) {
		t.Errorf("sent a request to %s", r.URL.Host)
		return nil, errors.New("no")
	})
	for name, tc := range map[string]struct {
		address, token string
		on             func(admin.Connection) admin.Connection
		want           error
	}{
		"another server":  {"https://money.example", secret, func(on admin.Connection) admin.Connection { on.Address = "https://other.example"; return on }, ErrChanged},
		"another sign-in": {"https://money.example", secret, func(on admin.Connection) admin.Connection { on.SignIn = "other"; return on }, ErrChanged},
		"signed out":      {"https://money.example", "", nil, ErrChanged},
		"not encrypted":   {"http://money.example", secret, nil, ErrAddress},
		"password inside": {"https://me:pass@money.example", secret, nil, ErrAddress},
		"no address":      {"", secret, nil, ErrAddress},
	} {
		t.Run(name, func(t *testing.T) {
			s := New(never, signedIn(tc.address, tc.token))
			on := s.Connection()
			if tc.on != nil {
				on = tc.on(on)
			}
			if _, _, err := s.Get(context.Background(), on, "/v1/admin/overview"); !errors.Is(err, tc.want) {
				t.Errorf("error = %v, want %v", err, tc.want)
			}
		})
	}
}

type torn struct{}

func (torn) Read([]byte) (int, error) { return 0, errors.New("torn off near " + secret) }

func TestNoAnswer(t *testing.T) {
	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	answer := func(body io.Reader) doer {
		return func(*http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(body)}, nil
		}
	}
	fails := doer(func(r *http.Request) (*http.Response, error) {
		return nil, errors.New("dial " + r.URL.Host + " with " + r.Header.Get("Authorization"))
	})
	for name, tc := range map[string]struct {
		ctx  context.Context
		doer doer
		path string
		want error
	}{
		"offline":     {context.Background(), fails, "/x", ErrNoAnswer},
		"canceled":    {canceled, fails, "/x", context.Canceled},
		"half":        {context.Background(), answer(torn{}), "/x", ErrNoAnswer},
		"far too big": {context.Background(), answer(strings.NewReader(strings.Repeat("x", maxAnswer+1))), "/x", ErrTooLong},
		"bad path":    {context.Background(), fails, "/\x00", ErrAddress},
	} {
		t.Run(name, func(t *testing.T) {
			s := New(tc.doer, signedIn("https://money.example", secret))
			_, body, err := s.Get(tc.ctx, s.Connection(), tc.path)
			if !errors.Is(err, tc.want) || body != nil {
				t.Errorf("Get = %q, %v; want %v", body, err, tc.want)
			}
			if err != nil && (strings.Contains(err.Error(), secret) || strings.Contains(err.Error(), "money.example")) {
				t.Errorf("the error tells a secret: %v", err)
			}
		})
	}
}
