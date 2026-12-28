// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package server

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/backendrpc"
	"google.golang.org/grpc/metadata"
)

// auditActions returns what the audit log holds, in order.
func auditActions(t *testing.T, store *Store) []string {
	t.Helper()
	events, err := store.ListAuditEvents(0, 500)
	if err != nil {
		t.Fatal(err)
	}
	var actions []string
	for _, event := range events {
		actions = append(actions, event.Action)
	}
	return actions
}

// Without a place to go on from, the log gives its latest events; with one, those that follow it.
func TestTheAuditLogGivesItsLatestEvents(t *testing.T) {
	store := openTestStore(t)
	member := createAdminSessionUser(t, store, "member", "a-long-enough-password", RoleMember)
	cfg := Config{AuthMode: "token", Token: "break-glass", SessionKey: "admin-session-test-key", Metrics: NewMetrics()}
	h := NewMux(cfg, store)
	for i, action := range []string{"m1", "x1", "m2", "x2", "m3", "x3"} {
		actor := member.ID
		if i%2 == 1 {
			actor = "somebody-else"
		}
		if _, err := store.AppendAuditEvent(AuditEvent{ActorID: actor, Action: action, TargetType: "user"}); err != nil {
			t.Fatal(err)
		}
	}
	for _, test := range []struct{ name, query, operator, member string }{
		{"the latest", "?limit=2", "m3 x3", "m2 m3"},
		{"no limit", "", "m1 x1 m2 x2 m3 x3", "m1 m2 m3"},
		{"from the start", "?limit=2&afterId=0", "m1 x1", "m1 m2"},
		{"the next page", "?limit=2&afterId=2", "m2 x2", "m2 m3"},
		{"past the end", "?afterId=6", "", ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			for _, reader := range []struct {
				name, want string
				answer     *httptest.ResponseRecorder
			}{
				{"operator", test.operator, adminReq(t, h, http.MethodGet, "/v1/audit"+test.query, "break-glass", "")},
				{"member", test.member, operatorRequest(t, cfg, store, h, member.ID, http.MethodGet, "/v1/audit"+test.query, "")},
			} {
				var got []string
				for dec := json.NewDecoder(reader.answer.Body); dec.More(); {
					var event AuditEvent
					if err := dec.Decode(&event); err != nil {
						t.Fatal(err)
					}
					got = append(got, event.Action)
				}
				if strings.Join(got, " ") != reader.want {
					t.Errorf("%s reads %q, want %q", reader.name, got, reader.want)
				}
			}
		})
	}
	if events, err := store.LatestAuditEventsForActor(" ", 10); err != nil || len(events) != 0 {
		t.Errorf("without an actor: %v, %v", events, err)
	}
}

// The log gives the address of the connection, and one a request names only where a trusted proxy sent it.
func TestTheAuditLogGivesTheRealAddress(t *testing.T) {
	_, proxies, err := net.ParseCIDR("10.0.0.0/8")
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		name, peer, forwarded, real string
		trusted                     []*net.IPNet
		want                        string
	}{
		{"no headers", "198.51.100.5:1234", "", "", nil, "198.51.100.5"},
		{"headers, no proxy set up", "198.51.100.5:1234", "203.0.113.7", "203.0.113.8", nil, "198.51.100.5"},
		{"headers from somebody else", "198.51.100.5:1234", "203.0.113.7", "", []*net.IPNet{proxies}, "198.51.100.5"},
		{"headers from the proxy", "10.1.1.1:1234", "203.0.113.7", "", []*net.IPNet{proxies}, "203.0.113.7"},
		{"an address put before that of the proxy", "10.1.1.1:1234", "192.0.2.1, 203.0.113.7", "", []*net.IPNet{proxies}, "203.0.113.7"},
		{"the other header from the proxy", "10.1.1.1:1234", "", "203.0.113.8", []*net.IPNet{proxies}, "203.0.113.8"},
	} {
		t.Run(test.name, func(t *testing.T) {
			store := openTestStore(t)
			member := createAdminSessionUser(t, store, "member", "a-long-enough-password", RoleMember)
			h := NewMux(Config{AuthMode: "token", Token: "break-glass", TrustedProxies: test.trusted, Metrics: NewMetrics()}, store)
			req := httptest.NewRequest(http.MethodPost, "/v1/admin/users/"+member.ID+"/revoke-sessions", nil)
			req.RemoteAddr = test.peer
			req.Header.Set("Authorization", "Bearer break-glass")
			if test.forwarded != "" {
				req.Header.Set("X-Forwarded-For", test.forwarded)
			}
			if test.real != "" {
				req.Header.Set("X-Real-IP", test.real)
			}
			w := httptest.NewRecorder()
			h.ServeHTTP(w, req)
			if w.Code != http.StatusOK {
				t.Fatalf("revoke: %d %s", w.Code, w.Body)
			}
			events, err := store.ListAuditEvents(0, 10)
			if err != nil || len(events) != 1 || events[0].IP != test.want {
				t.Errorf("the log has %+v, %v, want the address %s", events, err, test.want)
			}
		})
	}
}

// Every field is one line of text, so that an event reads as one and its hash stands for it alone.
func TestAuditFieldsHoldNoControlCharacters(t *testing.T) {
	for _, test := range []struct{ name, in, want string }{
		{"plain", "local:cam", "local:cam"},
		{"other scripts", "Zoë 東京", "Zoë 東京"},
		{"a line break", "one\r\ntwo", "onetwo"},
		{"the separator of the hash", "one\x00two", "onetwo"},
		{"an escape sequence", "\x1b[2Jone", "[2Jone"},
		{"space around", " \tone\n ", "one"},
	} {
		t.Run(test.name, func(t *testing.T) {
			store := openTestStore(t)
			if _, err := store.AppendAuditEvent(AuditEvent{ActorID: test.in, Action: test.in, TargetType: test.in, TargetID: test.in, IP: test.in, RequestID: test.in}); err != nil {
				t.Fatal(err)
			}
			events, err := store.ListAuditEvents(0, 10)
			if err != nil || len(events) != 1 {
				t.Fatalf("events are %v, %v", events, err)
			}
			event := events[0]
			for _, field := range []string{event.ActorID, event.Action, event.TargetType, event.TargetID, event.IP, event.RequestID} {
				if field != test.want {
					t.Errorf("a field is %q, want %q", field, test.want)
				}
			}
			if event.Hash != auditEventHash(event) {
				t.Error("the hash is not that of the event as stored")
			}
		})
	}
	if _, err := openTestStore(t).AppendAuditEvent(AuditEvent{ActorID: "\x00", Action: "test", TargetType: "user"}); err == nil {
		t.Error("an event without an actor was stored")
	}
}

// The console's log has what was done: nothing about accounts that are not there, and a suspension also
// when signing the account out fails after it.
func TestTheAuditLogHasWhatAnAdminDid(t *testing.T) {
	for _, test := range []struct {
		name, method, path, body string
		broken                   bool
		status                   int
		want                     []string
	}{
		{"sign out", http.MethodPost, "/v1/admin/users/local:member/revoke-sessions", "", false, http.StatusOK, []string{"admin.user.revokeSessions"}},
		{"sign out nobody", http.MethodPost, "/v1/admin/users/nobody/revoke-sessions", "", false, http.StatusNotFound, nil},
		{"suspend", http.MethodPost, "/v1/admin/users/local:member/suspend", `{"suspended":true}`, false, http.StatusOK, []string{"admin.user.suspend"}},
		{"suspend nobody", http.MethodPost, "/v1/admin/users/nobody/suspend", `{"suspended":true}`, false, http.StatusInternalServerError, nil},
		{"suspend, signing out fails", http.MethodPost, "/v1/admin/users/local:member/suspend", `{"suspended":true}`, true, http.StatusInternalServerError, []string{"admin.user.suspend"}},
		{"sign out, which fails", http.MethodPost, "/v1/admin/users/local:member/revoke-sessions", "", true, http.StatusInternalServerError, nil},
	} {
		t.Run(test.name, func(t *testing.T) {
			store := openTestStore(t)
			member := createAdminSessionUser(t, store, "member", "a-long-enough-password", RoleMember)
			h := NewMux(Config{AuthMode: "token", Token: "break-glass", Metrics: NewMetrics()}, store)
			if test.broken {
				if _, err := store.db.Exec(`ALTER TABLE refresh_tokens RENAME TO refresh_tokens_away`); err != nil {
					t.Fatal(err)
				}
			}
			if w := adminReq(t, h, test.method, test.path, "break-glass", test.body); w.Code != test.status {
				t.Fatalf("got %d %s, want %d", w.Code, w.Body, test.status)
			}
			if got := auditActions(t, store); !slices.Equal(got, test.want) {
				t.Errorf("the log has %q, want %q", got, test.want)
			}
			if suspended, err := store.IsUserSuspended(member.ID); err != nil || suspended != slices.Contains(test.want, "admin.user.suspend") {
				t.Errorf("suspended = %v, %v", suspended, err)
			}
		})
	}
}

// Signing out twice is one sign-out in the log.
func TestTheAuditLogHasOneSignOut(t *testing.T) {
	store := openTestStore(t)
	now := time.Now().UTC()
	member := createAdminSessionUser(t, store, "member", "a-long-enough-password", RoleMember)
	cfg := Config{AuthMode: "oauth", AppOrigin: "http://127.0.0.1:8080", MasterKey: "0123456789abcdef0123456789abcdef"}
	_, refresh, err := issueStoredSessionPair(cfg, store, member.ID, now, "", "browser")
	if err != nil {
		t.Fatal(err)
	}
	csrf, err := setCSRFCookie(httptest.NewRecorder(), false, now.Add(sessionRefreshTTL))
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		req := httptest.NewRequest(http.MethodPost, "/v1/auth/logout", nil)
		req.Header.Set("Origin", cfg.AppOrigin)
		req.Header.Set(sessionCSRFHeader, csrf)
		req.AddCookie(&http.Cookie{Name: sessionRefreshCookie, Value: refresh})
		req.AddCookie(&http.Cookie{Name: sessionCSRFCookie, Value: csrf})
		w := httptest.NewRecorder()
		handleOAuthLogout(cfg, store)(w, req)
		if w.Code != http.StatusNoContent {
			t.Fatalf("sign out: %d %s", w.Code, w.Body)
		}
	}
	if got := auditActions(t, store); !slices.Equal(got, []string{"auth.logout"}) {
		t.Errorf("the log has %q", got)
	}
}

// A suspended account that asks again for the session it was just given is refused, and the log says so.
func TestTheAuditLogHasTheRefusedRefresh(t *testing.T) {
	want := []string{"auth.token.refresh", "auth.token.refresh.suspended"}
	t.Run("browser", func(t *testing.T) {
		store := openTestStore(t)
		now := time.Now().UTC()
		member := createAdminSessionUser(t, store, "member", "a-long-enough-password", RoleMember)
		cfg := Config{AuthMode: "oauth", AppOrigin: "http://127.0.0.1:8080", MasterKey: "0123456789abcdef0123456789abcdef"}
		_, refresh, err := issueStoredSessionPair(cfg, store, member.ID, now, "", "browser")
		if err != nil {
			t.Fatal(err)
		}
		csrf, err := setCSRFCookie(httptest.NewRecorder(), false, now.Add(sessionRefreshTTL))
		if err != nil {
			t.Fatal(err)
		}
		device, err := oauthDeviceBindingCookie(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/v1/auth/refresh", nil), false, now.Add(sessionRefreshTTL))
		if err != nil {
			t.Fatal(err)
		}
		csrfCookie, deviceCookie := &http.Cookie{Name: sessionCSRFCookie, Value: csrf}, &http.Cookie{Name: sessionDeviceBindingCookie, Value: device}
		if w := oauthRefreshRequest(t, handleOAuthRefresh(cfg, store), refresh, csrfCookie, deviceCookie); w.Code != http.StatusOK {
			t.Fatalf("refresh: %d %s", w.Code, w.Body)
		}
		if err := store.SetUserSuspended(member.ID, true, now); err != nil {
			t.Fatal(err)
		}
		if w := oauthRefreshRequest(t, handleOAuthRefresh(cfg, store), refresh, csrfCookie, deviceCookie); w.Code != http.StatusForbidden {
			t.Errorf("again: %d %s", w.Code, w.Body)
		}
		if got := auditActions(t, store); !slices.Equal(got, want) {
			t.Errorf("the log has %q, want %q", got, want)
		}
	})
	t.Run("app", func(t *testing.T) {
		s := newTestAuthServer(t)
		registered, err := s.Register(context.Background(), backendrpc.RegisterRequest{Username: "member", Password: "a-long-enough-password"})
		if err != nil {
			t.Fatal(err)
		}
		before := len(auditActions(t, s.store))
		ctx := metadata.NewIncomingContext(context.Background(), metadata.Pairs("x-cashflux-device-id", "device-1"))
		ask := backendrpc.RefreshTokenRequest{RefreshToken: registered.RefreshToken}
		if _, err := s.RefreshToken(ctx, ask); err != nil {
			t.Fatal(err)
		}
		claims, ok := verifySessionClaims(s.cfg, registered.RefreshToken, "refresh", time.Now().UTC())
		if !ok {
			t.Fatal("the token does not verify")
		}
		if err := s.store.SetUserSuspended(claims.Sub, true, time.Now().UTC()); err != nil {
			t.Fatal(err)
		}
		if _, err := s.RefreshToken(ctx, ask); err == nil {
			t.Error("a suspended account got a session")
		}
		if got := auditActions(t, s.store)[before:]; !slices.Equal(got, want) {
			t.Errorf("the log has %q, want %q", got, want)
		}
	})
}

// The log has a deleted account once it is deleted, not when somebody only tried.
func TestTheAuditLogHasDeletedAccounts(t *testing.T) {
	for _, broken := range []bool{false, true} {
		store := openTestStore(t)
		member := createAdminSessionUser(t, store, "member", "a-long-enough-password", RoleMember)
		cfg := Config{AuthMode: "token", Token: "break-glass", SessionKey: "admin-session-test-key", DataDir: t.TempDir(), Metrics: NewMetrics()}
		h := NewMux(cfg, store)
		status, want := http.StatusNoContent, []string{"account.delete"}
		if broken {
			if _, err := store.db.Exec(`ALTER TABLE keyring RENAME TO keyring_away`); err != nil {
				t.Fatal(err)
			}
			status, want = http.StatusInternalServerError, nil
		}
		if w := operatorRequest(t, cfg, store, h, member.ID, http.MethodDelete, "/v1/account", ""); w.Code != status {
			t.Errorf("broken %v: got %d %s, want %d", broken, w.Code, w.Body, status)
		}
		if got := auditActions(t, store); !slices.Equal(got, want) {
			t.Errorf("broken %v: the log has %q, want %q", broken, got, want)
		}
	}
}
