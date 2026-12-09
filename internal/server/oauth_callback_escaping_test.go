// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package server

import (
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
)

// TestOAuthCallbackPagesEscapeReturnTo proves an allowed-origin returnTo whose query
// string carries "</script>" cannot break out of the callback page's script and
// run attacker markup on the server's origin.
func TestOAuthCallbackPagesEscapeReturnTo(t *testing.T) {
	const injected = `</script><script>alert(document.cookie)</script>`
	raw := "https://cashflux.example/?x=" + injected
	req := httptest.NewRequest("GET", "/v1/auth/google?returnTo="+url.QueryEscape(raw), nil)
	returnTo := validatedOAuthReturnTo(req, Config{AppOrigin: "https://cashflux.example"})
	if !strings.Contains(returnTo, "</script>") {
		t.Fatalf("test precondition: returnTo %q should keep the raw query", returnTo)
	}

	pages := map[string]func() *httptest.ResponseRecorder{
		"session callback": func() *httptest.ResponseRecorder {
			rr := httptest.NewRecorder()
			writeOAuthCallbackHTML(rr, returnTo, oauthSessionResponse{AccessToken: "token", TokenType: "Bearer", ExpiresIn: 60, UserID: "user"}, "csrf")
			return rr
		},
		"code callback": func() *httptest.ResponseRecorder {
			rr := httptest.NewRecorder()
			writeOAuthCodeHTML(rr, returnTo, "code123")
			return rr
		},
	}
	nonceAttr := regexp.MustCompile(`<script nonce="([^"]+)">`)
	for name, render := range pages {
		t.Run(name, func(t *testing.T) {
			rr := render()
			body := rr.Body.String()
			if n := strings.Count(strings.ToLower(body), "<script"); n != 1 {
				t.Fatalf("page has %d <script> tags, want 1:\n%s", n, body)
			}
			if n := strings.Count(strings.ToLower(body), "</script>"); n != 1 {
				t.Fatalf("page has %d </script> tags, want 1:\n%s", n, body)
			}
			m := nonceAttr.FindStringSubmatch(body)
			if m == nil {
				t.Fatalf("callback script carries no nonce:\n%s", body)
			}
			csp := rr.Header().Get("Content-Security-Policy")
			if !strings.Contains(csp, "script-src 'nonce-"+m[1]+"'") || !strings.Contains(csp, "frame-ancestors 'none'") {
				t.Fatalf("Content-Security-Policy %q does not pin the script nonce %q", csp, m[1])
			}
		})
	}
}
