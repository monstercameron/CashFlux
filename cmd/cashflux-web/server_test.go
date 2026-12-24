// SPDX-License-Identifier: MIT

package main

import (
	"context"
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/kernel/admin"
	"github.com/monstercameron/CashFlux/internal/kernel/apphost"
	"github.com/monstercameron/CashFlux/internal/kernel/connection"
)

type stubTab struct {
	connection.Tab
	state   connection.State
	who     connection.Who
	answers map[string]string
	sent    []string
}

func (s *stubTab) Now() connection.State { return s.state }
func (s *stubTab) Who() connection.Who   { return s.who }
func (s *stubTab) Send(_ context.Context, _ connection.Who, req connection.Request) (connection.Answer, error) {
	s.sent = append(s.sent, req.Path)
	body, ok := s.answers[req.Path]
	if !ok {
		return connection.Answer{Status: http.StatusNotFound, Body: io.NopCloser(strings.NewReader(""))}, nil
	}
	return connection.Answer{Status: http.StatusOK, Body: io.NopCloser(strings.NewReader(body))}, nil
}

func TestAdminServerWithoutAServer(t *testing.T) {
	for name, tab := range map[string]connection.Tab{
		"nil tab":      nil,
		"unconfigured": connection.NewTab(connection.Ports{}),
	} {
		t.Run(name, func(t *testing.T) {
			st, err := appstate.New(nil, false)
			if err != nil {
				t.Fatal(err)
			}
			host, err := apphost.New(st, apphost.Options{Server: adminServer(tab)})
			if err != nil {
				t.Fatal(err)
			}
			if got, ask := host.Admin.Access(); got != admin.NoServer || ask {
				t.Fatalf("Access() = (%q, %v), want (%q, false)", got, ask, admin.NoServer)
			}
			out, err := host.Admin.Overview(t.Context())
			if err != nil {
				t.Fatalf("Overview(): %v", err)
			}
			if !reflect.DeepEqual(out, admin.Overview{Access: admin.NoServer}) {
				t.Fatalf("Overview() = %+v, want NoServer", out)
			}
		})
	}
}

func TestAdminServerThroughConnectionTab(t *testing.T) {
	st, err := appstate.New(nil, false)
	if err != nil {
		t.Fatal(err)
	}
	tab := &stubTab{
		Tab: connection.NewTab(connection.Ports{}),
		state: connection.State{
			Kind:   connection.SignedOut,
			Server: connection.Server{ID: "srv-1", Address: "https://money.example"},
		},
		answers: map[string]string{
			"/v1/admin/overview":        `{"totalUsers":7}`,
			"/v1/admin/pending-devices": `[]`,
		},
	}
	host, err := apphost.New(st, apphost.Options{Server: adminServer(tab)})
	if err != nil {
		t.Fatal(err)
	}

	// Signed out: Admin reports SignedOut without calling the backend.
	if got, ask := host.Admin.Access(); got != admin.SignedOut || ask {
		t.Fatalf("signed-out Access() = (%q, %v), want (%q, false)", got, ask, admin.SignedOut)
	}
	out, err := host.Admin.Overview(t.Context())
	if err != nil {
		t.Fatalf("signed-out Overview(): %v", err)
	}
	if out.Access != admin.SignedOut || len(tab.sent) != 0 {
		t.Fatalf("signed-out Overview = %+v, sent = %v", out, tab.sent)
	}

	// Signed in: Admin queries through connection.Door and reads the overview.
	tab.state.Kind = connection.SignedIn
	tab.who = connection.Who{Server: "srv-1", Account: "acct-1", SignIn: "sign-1"}
	out, err = host.Admin.Overview(t.Context())
	if err != nil {
		t.Fatalf("signed-in Overview(): %v", err)
	}
	if out.Access != admin.Granted || out.Users != 7 {
		t.Fatalf("signed-in Overview = %+v, want Granted with 7 users", out)
	}
	if len(tab.sent) < 1 || tab.sent[0] != "/v1/admin/overview" {
		t.Fatalf("sent paths = %v, want /v1/admin/overview first", tab.sent)
	}
}

func TestCookieValue(t *testing.T) {
	raw := "a=1; cf_csrf=tok=en; other=xyz"
	if got := cookieValue(raw, "cf_csrf"); got != "tok=en" {
		t.Fatalf("cookieValue(cf_csrf) = %q, want tok=en", got)
	}
	if got := cookieValue(raw, "missing"); got != "" {
		t.Fatalf("cookieValue(missing) = %q, want empty", got)
	}
	if got := cookieValue("", "cf_csrf"); got != "" {
		t.Fatalf("cookieValue(empty) = %q, want empty", got)
	}
}
