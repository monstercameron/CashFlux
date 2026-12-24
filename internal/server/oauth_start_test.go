// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package server

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

// A person can only come back to the address the server is set up for. An app at another one hears so
// before the visit to Google or GitHub, which would end nowhere.
func TestASignInFromAnotherAddressIsRefusedAtTheStart(t *testing.T) {
	const appOrigin = "https://cashflux.example"
	for _, tc := range []struct {
		name, origin, returnTo string
		starts                 bool
	}{
		{"the app at its address", appOrigin, appOrigin + "/settings", true},
		{"no address to come back to", appOrigin, "", true},
		{"another host", appOrigin, "https://budget.example/settings", false},
		{"another scheme", appOrigin, "http://cashflux.example/settings", false},
		{"only a path", appOrigin, "/settings", false},
		{"no address set up", "", "https://budget.example/settings", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mux := NewMux(Config{
				AuthMode: "oauth", AppOrigin: tc.origin, MasterKey: strings.Repeat("k", 32),
				OAuthProviders: map[string]OAuthProviderConfig{"github": {
					ClientID: "id", ClientSecret: "secret", RedirectURL: appOrigin + "/v1/auth/github/callback",
				}},
			}, openTestStore(t))
			target := appOrigin + "/v1/auth/github"
			if tc.returnTo != "" {
				target += "?returnTo=" + url.QueryEscape(tc.returnTo)
			}
			answer := httptest.NewRecorder()
			mux.ServeHTTP(answer, httptest.NewRequest(http.MethodGet, target, nil))
			if tc.starts {
				if answer.Code != http.StatusFound {
					t.Fatalf("status %d: %s", answer.Code, answer.Body)
				}
				return
			}
			if answer.Code != http.StatusBadRequest || !strings.Contains(answer.Body.String(), "CASHFLUX_SERVER_APP_ORIGIN") {
				t.Errorf("status %d: %s", answer.Code, answer.Body)
			}
			if len(answer.Result().Cookies()) != 0 || answer.Header().Get("Location") != "" {
				t.Error("the sign-in began all the same")
			}
		})
	}
}
