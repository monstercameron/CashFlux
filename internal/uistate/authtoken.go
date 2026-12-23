// SPDX-License-Identifier: MIT

//go:build js && wasm

package uistate

import (
	"net"
	"net/url"
	"strings"

	"github.com/monstercameron/CashFlux/internal/browserstore"
)

// AuthAccessTokenKey holds this device's ROTATED access token for a Custom Sync
// session. It is the live credential: a hosted session rotates its bearer, and
// the rotated value lands here rather than in prefs, which keeps the static
// self-host token.
const AuthAccessTokenKey = "cashflux:auth:access-token"

// AuthAccessTokenOriginKey records the server origin (scheme, host, port) that
// AuthAccessTokenKey was issued for. EffectiveServerToken and Session only hand
// out the rotating token for requests to that same origin.
const AuthAccessTokenOriginKey = "cashflux:auth:access-token-origin"

// AuthRefreshTokenKey holds the rotating REFRESH token. Named here, beside the
// access token, so the cross-tab credential watch can name both without
// internal/app having to export its private copy of the string.
const AuthRefreshTokenKey = "cashflux:auth:refresh-token"

// SetAuthAccessToken stores the rotating access token in page memory bound to
// the origin of serverURL. Passing an empty token clears both token and origin.
func SetAuthAccessToken(serverURL, token string) {
	token = strings.TrimSpace(token)
	if token == "" {
		ClearAuthAccessToken()
		return
	}
	browserstore.SetMemory(AuthAccessTokenOriginKey, serverOrigin(serverURL))
	browserstore.SetMemory(AuthAccessTokenKey, token)
}

// ClearAuthAccessToken clears the rotating access token and its bound server origin.
func ClearAuthAccessToken() {
	browserstore.SetMemory(AuthAccessTokenKey, "")
	browserstore.SetMemory(AuthAccessTokenOriginKey, "")
}

// serverOrigin normalizes raw to "scheme://host[:port]" (omitting default ports
// 80 for http and 443 for https) and returns "" for invalid or non-HTTP URLs.
func serverOrigin(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return ""
	}
	host := strings.ToLower(u.Hostname())
	if host == "" {
		return ""
	}
	port := u.Port()
	if (scheme == "http" && port == "80") || (scheme == "https" && port == "443") {
		port = ""
	}
	if port != "" {
		return scheme + "://" + net.JoinHostPort(host, port)
	}
	if strings.Contains(host, ":") {
		return scheme + "://[" + host + "]"
	}
	return scheme + "://" + host
}

// rotatingTokenFor returns the rotating access token only when its stored origin
// matches endpoint's origin.
func rotatingTokenFor(endpoint string) string {
	t := strings.TrimSpace(browserstore.GetString(AuthAccessTokenKey))
	if t == "" {
		return ""
	}
	bound := serverOrigin(browserstore.GetString(AuthAccessTokenOriginKey))
	target := serverOrigin(endpoint)
	if bound == "" || target == "" || bound != target {
		return ""
	}
	return t
}

// EffectiveServerToken returns the bearer token a backend RPC to endpoint must send.
//
// The rotated access token wins when a Custom Sync session exists for endpoint's
// server origin; otherwise the caller's static token from prefs (self-host token
// mode, which never rotates).
func EffectiveServerToken(endpoint, staticToken string) string {
	if t := rotatingTokenFor(endpoint); t != "" {
		return t
	}
	return staticToken
}
