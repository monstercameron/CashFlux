// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"
)

// Events are pruned in the order in which they happened, also within one second.
func TestAuditEventsArePrunedInOrder(t *testing.T) {
	second := time.Date(2026, time.June, 19, 3, 10, 5, 0, time.UTC)
	times := []time.Duration{0, 100 * time.Millisecond, 500 * time.Millisecond, 500*time.Millisecond + 1, 900 * time.Millisecond, time.Second}
	for _, cutoff := range append([]time.Duration{-time.Second, 300 * time.Millisecond, 2 * time.Second}, times...) {
		t.Run(cutoff.String(), func(t *testing.T) {
			store := openTestStore(t)
			var want []time.Time
			for _, after := range times {
				event, err := store.AppendAuditEvent(AuditEvent{Timestamp: second.Add(after), ActorID: "u1", Action: "test", TargetType: "user"})
				if err != nil {
					t.Fatal(err)
				}
				if after >= cutoff {
					want = append(want, event.Timestamp)
				}
			}
			if _, err := store.PruneAuditEventsBefore(context.Background(), second.Add(cutoff)); err != nil {
				t.Fatal(err)
			}
			events, err := store.ListAuditEvents(0, 100)
			if err != nil {
				t.Fatal(err)
			}
			var got []time.Time
			for _, event := range events {
				got = append(got, event.Timestamp)
				if event.Hash != auditEventHash(event) {
					t.Errorf("the hash of the event at %v does not fit it", event.Timestamp)
				}
			}
			if !slices.EqualFunc(got, want, time.Time.Equal) {
				t.Errorf("left are %v, want %v", got, want)
			}
		})
	}
}

// Somebody who comes back from a sign-in service is in the log once they have a session, or the code for
// one, and not when the server could not give it.
func TestTheAuditLogHasSignInsThatWorked(t *testing.T) {
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/token" {
			writeJSON(w, map[string]string{"access_token": "provider-access"})
			return
		}
		writeJSON(w, map[string]any{"id": 42, "email": "user@example.com"})
	}))
	defer provider.Close()
	for _, test := range []struct {
		name, broken, elsewhere string
		status                  int
		want                    []string
	}{
		{"a session", "", "", http.StatusOK, []string{"auth.login"}},
		{"no session", "refresh_tokens", "", http.StatusInternalServerError, nil},
		{"a code", "", testOAuthReturnTo, http.StatusOK, []string{"auth.login"}},
		{"no code", "oauth_session_codes", testOAuthReturnTo, http.StatusInternalServerError, nil},
	} {
		t.Run(test.name, func(t *testing.T) {
			store := openTestStore(t)
			cfg := Config{AuthMode: "oauth", SessionKey: "audit-sign-in-test-key", AppOrigin: "https://app.example", OAuthProviders: map[string]OAuthProviderConfig{
				"github": {ClientID: "client", ClientSecret: "secret", RedirectURL: "https://api.example/v1/auth/github/callback", TokenURL: provider.URL + "/token", UserURL: provider.URL + "/user"},
			}}
			h := NewMux(cfg, store)
			start := "https://api.example/v1/auth/github"
			if test.elsewhere != "" {
				start += "?returnTo=" + test.elsewhere + "&code_challenge=" + pkceChallenge(testOAuthVerifier) + "&code_challenge_method=S256"
			}
			w := httptest.NewRecorder()
			h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, start, nil))
			if w.Code != http.StatusFound {
				t.Fatalf("start: %d %s", w.Code, w.Body)
			}
			cookie := w.Result().Cookies()[0]
			state, ok := parseOAuthStateCookie(cookie.Value)
			if !ok {
				t.Fatal("the state cookie does not parse")
			}
			if test.broken != "" {
				if _, err := store.db.Exec(`ALTER TABLE ` + test.broken + ` RENAME TO away`); err != nil {
					t.Fatal(err)
				}
			}
			back := httptest.NewRequest(http.MethodGet, "https://api.example/v1/auth/github/callback?code=provider-code&state="+state.State, nil)
			back.AddCookie(cookie)
			w = httptest.NewRecorder()
			h.ServeHTTP(w, back)
			if w.Code != test.status {
				t.Fatalf("callback: %d %s, want %d", w.Code, w.Body, test.status)
			}
			if got := auditActions(t, store); !slices.Equal(got, test.want) {
				t.Errorf("the log has %q, want %q", got, test.want)
			}
		})
	}
}
