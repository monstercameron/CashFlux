// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package server

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const oauthStateCookie = "cashflux_oauth_state"
const sessionDeviceBindingCookie = "cashflux_device_binding"
const oauthIDTokenClockSkew = 5 * time.Minute

// oauthHTTPClient bounds every outbound OAuth provider call (token exchange, userinfo)
// with an explicit timeout, so that a hung provider cannot pin the request goroutine.
var oauthHTTPClient = newOutboundClient(15 * time.Second)

type oauthStateData struct {
	State           string
	Verifier        string
	Nonce           string
	ReturnTo        string
	ClientChallenge string
}

func handleOAuthStart(cfg Config) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		providerName := strings.TrimSpace(r.PathValue("provider"))
		provider, ok := cfg.OAuthProviders[providerName]
		if !ok {
			writeErrorJSON(w, ErrorReasonNotFound, "oauth provider is not configured")
			return
		}
		authURL := oauthAuthURL(providerName, provider)
		if authURL == "" {
			writeErrorJSON(w, ErrorReasonNotFound, "oauth provider is not supported")
			return
		}
		state, err := randomURLToken(32)
		if err != nil {
			writeErrorJSON(w, ErrorReasonInternal, "build oauth state")
			return
		}
		verifier, err := randomURLToken(48)
		if err != nil {
			writeErrorJSON(w, ErrorReasonInternal, "build oauth verifier")
			return
		}
		nonce, err := randomURLToken(32)
		if err != nil {
			writeErrorJSON(w, ErrorReasonInternal, "build oauth nonce")
			return
		}
		returnTo := validatedOAuthReturnTo(r, cfg)
		if returnTo == "" && strings.TrimSpace(r.URL.Query().Get("returnTo")) != "" {
			writeErrorJSON(w, ErrorReasonInvalidArgument, "This server is not set up for the address you opened CashFlux at. Open CashFlux at the address in CASHFLUX_SERVER_APP_ORIGIN, or have whoever runs the server change that setting.")
			return
		}
		clientChallenge := r.URL.Query().Get("code_challenge")
		if returnTo != "" && !sameSessionOrigin(returnTo, r) {
			if !validOAuthCodeReturnTo(returnTo, cfg) || !validPKCEChallenge(clientChallenge) || r.URL.Query().Get("code_challenge_method") != "S256" {
				writeErrorJSON(w, ErrorReasonInvalidArgument, "cross-origin sign-in requires S256 PKCE")
				return
			}
		}
		challenge := pkceChallenge(verifier)
		cookieValue := state + "." + verifier + "." + nonce
		if returnTo != "" {
			cookieValue += "." + base64.RawURLEncoding.EncodeToString([]byte(returnTo))
			if clientChallenge != "" {
				cookieValue += "." + clientChallenge
			}
		}
		http.SetCookie(w, &http.Cookie{
			Name:     oauthStateCookie,
			Value:    cookieValue,
			Path:     "/v1/auth/" + providerName + "/callback",
			HttpOnly: true,
			Secure:   sessionCookieSecure(cfg, r),
			SameSite: http.SameSiteLaxMode,
			Expires:  time.Now().Add(10 * time.Minute),
		})
		u, _ := url.Parse(authURL)
		q := u.Query()
		q.Set("client_id", provider.ClientID)
		q.Set("redirect_uri", provider.RedirectURL)
		q.Set("response_type", "code")
		q.Set("state", state)
		q.Set("code_challenge", challenge)
		q.Set("code_challenge_method", "S256")
		q.Set("scope", oauthScope(providerName))
		if providerName == "google" {
			q.Set("nonce", nonce)
		}
		u.RawQuery = q.Encode()
		http.Redirect(w, r, u.String(), http.StatusFound)
	}
}

type oauthSessionResponse struct {
	AccessToken string `json:"accessToken"`
	TokenType   string `json:"tokenType"`
	ExpiresIn   int64  `json:"expiresIn"`
	UserID      string `json:"userId"`
}

type oauthSessionsResponse struct {
	Sessions []RefreshSessionFamily `json:"sessions"`
}

func handleOAuthCallback(cfg Config, store *Store) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		providerName := strings.TrimSpace(r.PathValue("provider"))
		provider, ok := cfg.OAuthProviders[providerName]
		if !ok {
			writeErrorJSON(w, ErrorReasonNotFound, "oauth provider is not configured")
			return
		}
		code := strings.TrimSpace(r.URL.Query().Get("code"))
		state := strings.TrimSpace(r.URL.Query().Get("state"))
		if code == "" || state == "" {
			writeErrorJSON(w, ErrorReasonInvalidArgument, "oauth code and state are required")
			return
		}
		cookie, err := r.Cookie(oauthStateCookie)
		if err != nil {
			writeErrorJSON(w, ErrorReasonInvalidArgument, "oauth state cookie is missing")
			return
		}
		stateData, ok := parseOAuthStateCookie(cookie.Value)
		if !ok || stateData.State != state {
			writeErrorJSON(w, ErrorReasonInvalidArgument, "oauth state mismatch")
			return
		}
		token, err := exchangeOAuthCode(r, providerName, provider, code, stateData.Verifier)
		if err != nil {
			writeErrorJSON(w, ErrorReasonUpstreamUnavailable, whyNoAnswer(err, saysNotSignedIn, err.Error()))
			return
		}
		if err := validateOAuthIDToken(providerName, provider, token.IDToken, stateData.Nonce); err != nil {
			writeErrorJSON(w, ErrorReasonUpstreamUnavailable, err.Error())
			return
		}
		user, err := fetchOAuthUser(r, providerName, provider, token.AccessToken)
		if err != nil {
			writeErrorJSON(w, ErrorReasonUpstreamUnavailable, whyNoAnswer(err, saysNotSignedIn, err.Error()))
			return
		}
		if store == nil {
			writeErrorJSON(w, ErrorReasonFailedPrecondition, "store is not configured")
			return
		}
		// A provider account maps to a stable id, so somebody who deleted their
		// account and later signs in again with the same Google/GitHub identity
		// arrives at the id their old account had. That is a person deliberately
		// enrolling, having just proved who they are to the provider — not the
		// stale credential the tombstone exists to stop — so the tombstone is
		// lifted before the row is written, or they could never come back.
		if err := store.ClearAccountTombstone(user.ID); err != nil {
			writeErrorJSON(w, ErrorReasonInternal, "user upsert failed")
			return
		}
		if err := store.UpsertUser(user); err != nil {
			writeErrorJSON(w, ErrorReasonInternal, "user upsert failed")
			return
		}
		// A suspended account cannot obtain a new session — the operator's block holds
		// even against a fresh OAuth login.
		if suspended, err := store.IsUserSuspended(user.ID); err != nil {
			writeErrorJSON(w, ErrorReasonInternal, "suspension check failed")
			return
		} else if suspended {
			auditFromRequest(r, store, AuthUser{ID: user.ID}, "auth.login.suspended", "user", user.ID)
			writeErrorJSON(w, ErrorReasonPermissionDenied, "account is suspended")
			return
		}
		now := time.Now().UTC()
		w.Header().Set("Cache-Control", "no-store")
		if stateData.ReturnTo != "" && !sameSessionOrigin(stateData.ReturnTo, r) {
			if !validOAuthCodeReturnTo(stateData.ReturnTo, cfg) || !validPKCEChallenge(stateData.ClientChallenge) {
				writeErrorJSON(w, ErrorReasonInvalidArgument, "oauth return destination or PKCE challenge is invalid")
				return
			}
			code, err := store.issueOAuthSessionCode(user.ID, stateData.ReturnTo, stateData.ClientChallenge, now)
			if err != nil {
				writeErrorJSON(w, ErrorReasonInternal, "authorization code issue failed")
				return
			}
			auditFromRequest(r, store, AuthUser{ID: user.ID}, "auth.login", "user", user.ID)
			clearOAuthStateCookie(w, providerName, sessionCookieSecure(cfg, r))
			writeOAuthCodeHTML(w, stateData.ReturnTo, code)
			return
		}
		if _, err := oauthDeviceBindingCookie(w, r, sessionCookieSecure(cfg, r), now.Add(sessionRefreshTTL)); err != nil {
			writeErrorJSON(w, ErrorReasonInternal, "device binding issue failed")
			return
		}
		access, refresh, err := issueStoredSessionPair(cfg, store, user.ID, now, "", "")
		if err != nil {
			writeErrorJSON(w, ErrorReasonInternal, "session issue failed")
			return
		}
		auditFromRequest(r, store, AuthUser{ID: user.ID}, "auth.login", "user", user.ID)
		clearOAuthStateCookie(w, providerName, sessionCookieSecure(cfg, r))
		setRefreshCookie(w, refresh, sessionCookieSecure(cfg, r), now.Add(sessionRefreshTTL))
		csrf, err := setCSRFCookie(w, sessionCookieSecure(cfg, r), now.Add(sessionRefreshTTL))
		if err != nil {
			writeErrorJSON(w, ErrorReasonInternal, "csrf cookie issue failed")
			return
		}
		resp := oauthSessionResponse{AccessToken: access, TokenType: "Bearer", ExpiresIn: int64(sessionAccessTTL.Seconds()), UserID: user.ID}
		w.Header().Set(sessionCSRFHeader, csrf)
		if stateData.ReturnTo != "" {
			writeOAuthCallbackHTML(w, stateData.ReturnTo, resp, csrf)
			return
		}
		writeJSON(w, resp)
	}
}

func handleOAuthRefresh(cfg Config, store *Store) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if !writeCORS(w, r, cfg) {
			writeErrorJSON(w, ErrorReasonPermissionDenied, "origin not allowed")
			return
		}
		if !validCSRF(r) {
			writeErrorJSON(w, ErrorReasonPermissionDenied, "csrf token is invalid")
			return
		}
		cookie, err := r.Cookie(sessionRefreshCookie)
		if err != nil {
			writeErrorJSON(w, ErrorReasonUnauthenticated, "refresh token is missing")
			return
		}
		if store == nil {
			writeErrorJSON(w, ErrorReasonFailedPrecondition, "store is not configured")
			return
		}
		now := time.Now().UTC()
		claims, ok := verifySessionClaims(cfg, cookie.Value, "refresh", now)
		if !ok {
			writeErrorJSON(w, ErrorReasonUnauthenticated, "refresh token is invalid")
			return
		}
		if strings.TrimSpace(claims.JTI) == "" || strings.TrimSpace(claims.Family) == "" {
			writeErrorJSON(w, ErrorReasonUnauthenticated, "refresh token is invalid")
			return
		}
		successorJTI, err := randomURLToken(24)
		if err != nil {
			writeErrorJSON(w, ErrorReasonInternal, "session issue failed")
			return
		}
		successor, err := makeRefreshSuccessor(cfg, claims.Sub, claims.Family, successorJTI, now, "")
		if err != nil {
			writeErrorJSON(w, ErrorReasonInternal, "session issue failed")
			return
		}
		deviceBinding, err := oauthDeviceBindingCookie(w, r, sessionCookieSecure(cfg, r), now.Add(sessionRefreshTTL))
		if err != nil {
			writeErrorJSON(w, ErrorReasonInternal, "device binding issue failed")
			return
		}
		csrfCookie, _ := r.Cookie(sessionCSRFCookie)
		binding := oauthRefreshBinding(csrfCookie.Value, deviceBinding)
		presentedHash := sessionTokenHash(cookie.Value)
		session, rotated, err := store.RotateRefreshSessionBound(claims.JTI, presentedHash, binding, now, successor)
		if err != nil {
			writeErrorJSON(w, ErrorReasonInternal, "refresh token lookup failed")
			return
		}
		var access, refresh string
		if !rotated {
			if subtle.ConstantTimeCompare([]byte(session.TokenHash), []byte(presentedHash)) == 1 && subtle.ConstantTimeCompare([]byte(session.RotationBinding), []byte(binding)) == 1 && !session.UsedAt.IsZero() && session.SuccessorJTI != "" && now.Sub(session.UsedAt) >= 0 && now.Sub(session.UsedAt) <= refreshReuseGrace && session.RevokedAt.IsZero() {
				pair, ok, err := (&authServer{cfg: cfg, store: store}).refreshSuccessorPair(session, now)
				if err != nil {
					writeErrorJSON(w, ErrorReasonInternal, "refresh token lookup failed")
					return
				}
				if ok {
					if suspended, err := store.IsUserSuspended(session.UserID); err != nil {
						writeErrorJSON(w, ErrorReasonInternal, "suspension check failed")
						return
					} else if suspended {
						_ = store.RevokeRefreshSessionFamily(session.FamilyID, now)
						auditFromRequest(r, store, AuthUser{ID: session.UserID}, "auth.token.refresh.suspended", "user", session.UserID)
						writeErrorJSON(w, ErrorReasonPermissionDenied, "account is suspended")
						return
					}
					auditFromRequest(r, store, AuthUser{ID: session.UserID}, "auth.token.refresh.grace", "session_family", session.FamilyID)
					logRefreshGrace(cfg, session.FamilyID)
					access, refresh = pair.AccessToken, pair.RefreshToken
				}
			}
			if refresh == "" {
				if strings.TrimSpace(session.FamilyID) != "" {
					_ = store.RevokeRefreshSessionFamily(session.FamilyID, now)
					auditFromRequest(r, store, AuthUser{ID: session.UserID}, "auth.token.reuse", "session_family", session.FamilyID)
					logRefreshReuse(cfg, session.FamilyID)
				}
				writeErrorJSON(w, ErrorReasonUnauthenticated, "refresh token is invalid")
				return
			}
		}
		if rotated {
			if suspended, err := store.IsUserSuspended(session.UserID); err != nil {
				writeErrorJSON(w, ErrorReasonInternal, "suspension check failed")
				return
			} else if suspended {
				_ = store.RevokeRefreshSessionFamily(session.FamilyID, now)
				auditFromRequest(r, store, AuthUser{ID: session.UserID}, "auth.token.refresh.suspended", "user", session.UserID)
				writeErrorJSON(w, ErrorReasonPermissionDenied, "account is suspended")
				return
			}
			pair, err := tokenPairFromSuccessor(cfg, successor, now.UTC().Truncate(time.Second))
			if err != nil {
				writeErrorJSON(w, ErrorReasonInternal, "session issue failed")
				return
			}
			access, refresh = pair.AccessToken, pair.RefreshToken
		}
		if rotated {
			auditFromRequest(r, store, AuthUser{ID: session.UserID}, "auth.token.refresh", "user", session.UserID)
		}
		setRefreshCookie(w, refresh, sessionCookieSecure(cfg, r), now.Add(sessionRefreshTTL))
		setCSRFCookieValue(w, csrfCookie.Value, sessionCookieSecure(cfg, r), now.Add(sessionRefreshTTL))
		w.Header().Set(sessionCSRFHeader, csrfCookie.Value)
		writeJSON(w, oauthSessionResponse{AccessToken: access, TokenType: "Bearer", ExpiresIn: int64(sessionAccessTTL.Seconds()), UserID: session.UserID})
	}
}

func oauthDeviceBindingCookie(w http.ResponseWriter, r *http.Request, secure bool, expires time.Time) (string, error) {
	if cookie, err := r.Cookie(sessionDeviceBindingCookie); err == nil && strings.TrimSpace(cookie.Value) != "" {
		return cookie.Value, nil
	}
	value, err := randomURLToken(32)
	if err != nil {
		return "", fmt.Errorf("server session: generate device binding: %w", err)
	}
	http.SetCookie(w, &http.Cookie{
		Name: sessionDeviceBindingCookie, Value: value, Path: "/v1/auth",
		HttpOnly: true, Secure: secure, SameSite: http.SameSiteStrictMode, Expires: expires,
	})
	return value, nil
}

func oauthRefreshBinding(csrf, device string) string {
	hash := sha256.Sum256([]byte("oauth-refresh-binding-v1\x00" + csrf + "\x00" + device))
	return base64.RawURLEncoding.EncodeToString(hash[:])
}

func logRefreshGrace(cfg Config, familyID string) {
	logger := cfg.Logger
	if logger == nil {
		logger = slog.Default()
	}
	logger.Info("refresh token reuse grace granted", "transport", "oauth", "family_id", familyID)
}

func logRefreshReuse(cfg Config, familyID string) {
	logger := cfg.Logger
	if logger == nil {
		logger = slog.Default()
	}
	logger.Warn("refresh token reuse revoked session family", "transport", "oauth", "family_id", familyID)
}

func handleOAuthListSessions(cfg Config, store *Store) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !writeCORS(w, r, cfg) {
			writeErrorJSON(w, ErrorReasonPermissionDenied, "origin not allowed")
			return
		}
		user, ok := httpBearerUser(r, cfg, store)
		if !ok {
			writeErrorJSON(w, ErrorReasonUnauthenticated, "access token is missing or invalid")
			return
		}
		if store == nil {
			writeErrorJSON(w, ErrorReasonFailedPrecondition, "store is not configured")
			return
		}
		now := time.Now().UTC()
		sessions, err := store.ListRefreshSessionFamilies(user.ID, now)
		if err != nil {
			writeErrorJSON(w, ErrorReasonInternal, "session list failed")
			return
		}
		currentFamily := currentRefreshFamily(r, cfg, user.ID, now)
		for i := range sessions {
			sessions[i].Current = sessions[i].FamilyID == currentFamily
		}
		writeJSON(w, oauthSessionsResponse{Sessions: sessions})
	}
}

func handleOAuthRevokeSession(cfg Config, store *Store) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !writeCORS(w, r, cfg) {
			writeErrorJSON(w, ErrorReasonPermissionDenied, "origin not allowed")
			return
		}
		if !validCSRF(r) {
			writeErrorJSON(w, ErrorReasonPermissionDenied, "csrf token is invalid")
			return
		}
		user, ok := httpBearerUser(r, cfg, store)
		if !ok {
			writeErrorJSON(w, ErrorReasonUnauthenticated, "access token is missing or invalid")
			return
		}
		if store == nil {
			writeErrorJSON(w, ErrorReasonFailedPrecondition, "store is not configured")
			return
		}
		familyID := strings.TrimSpace(r.PathValue("family"))
		if familyID == "" {
			writeErrorJSON(w, ErrorReasonInvalidArgument, "session family is required")
			return
		}
		now := time.Now().UTC()
		revoked, err := store.RevokeRefreshSessionFamilyForUser(user.ID, familyID, now)
		if err != nil {
			writeErrorJSON(w, ErrorReasonInternal, "session revoke failed")
			return
		}
		if !revoked {
			writeErrorJSON(w, ErrorReasonNotFound, "session not found")
			return
		}
		auditFromRequest(r, store, user, "auth.session.revoke", "session_family", familyID)
		if currentRefreshFamily(r, cfg, user.ID, now) == familyID {
			setRefreshCookie(w, "", sessionCookieSecure(cfg, r), time.Unix(0, 0))
			setExpiredCSRFCookie(w, sessionCookieSecure(cfg, r))
		}
		w.WriteHeader(http.StatusNoContent)
	}
}

func handleOAuthLogout(cfg Config, store *Store) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !writeCORS(w, r, cfg) {
			writeErrorJSON(w, ErrorReasonPermissionDenied, "origin not allowed")
			return
		}
		if !validCSRF(r) {
			writeErrorJSON(w, ErrorReasonPermissionDenied, "csrf token is invalid")
			return
		}
		now := time.Now().UTC()
		if cookie, err := r.Cookie(sessionRefreshCookie); err == nil {
			if claims, ok := verifySessionClaims(cfg, cookie.Value, "refresh", now); ok {
				if store == nil {
					writeErrorJSON(w, ErrorReasonFailedPrecondition, "store is not configured")
					return
				}
				if strings.TrimSpace(claims.Family) != "" {
					revoked, err := store.RevokeRefreshSessionFamilyForUser(claims.Sub, claims.Family, now)
					if err != nil {
						writeErrorJSON(w, ErrorReasonInternal, "session revoke failed")
						return
					}
					if revoked {
						auditFromRequest(r, store, AuthUser{ID: claims.Sub}, "auth.logout", "user", claims.Sub)
					}
				}
			}
		}
		setRefreshCookie(w, "", sessionCookieSecure(cfg, r), time.Unix(0, 0))
		setExpiredCSRFCookie(w, sessionCookieSecure(cfg, r))
		w.WriteHeader(http.StatusNoContent)
	}
}

func handleOAuthLogoutAll(cfg Config, store *Store) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !writeCORS(w, r, cfg) {
			writeErrorJSON(w, ErrorReasonPermissionDenied, "origin not allowed")
			return
		}
		if !validCSRF(r) {
			writeErrorJSON(w, ErrorReasonPermissionDenied, "csrf token is invalid")
			return
		}
		user, ok := httpBearerUser(r, cfg, store)
		if !ok {
			writeErrorJSON(w, ErrorReasonUnauthenticated, "access token is missing or invalid")
			return
		}
		if store == nil {
			writeErrorJSON(w, ErrorReasonFailedPrecondition, "store is not configured")
			return
		}
		now := time.Now().UTC()
		if err := store.RevokeRefreshSessionsForUser(user.ID, now); err != nil {
			writeErrorJSON(w, ErrorReasonInternal, "session revoke failed")
			return
		}
		auditFromRequest(r, store, user, "auth.logout_all", "user", user.ID)
		setRefreshCookie(w, "", sessionCookieSecure(cfg, r), time.Unix(0, 0))
		setExpiredCSRFCookie(w, sessionCookieSecure(cfg, r))
		w.WriteHeader(http.StatusNoContent)
	}
}

func currentRefreshFamily(r *http.Request, cfg Config, userID string, now time.Time) string {
	cookie, err := r.Cookie(sessionRefreshCookie)
	if err != nil {
		return ""
	}
	claims, ok := verifySessionClaims(cfg, cookie.Value, "refresh", now)
	if !ok || claims.Sub != userID {
		return ""
	}
	return strings.TrimSpace(claims.Family)
}

func oauthAuthURL(provider string, cfg OAuthProviderConfig) string {
	if strings.TrimSpace(cfg.AuthURL) != "" {
		return strings.TrimSpace(cfg.AuthURL)
	}
	switch provider {
	case "google":
		return "https://accounts.google.com/o/oauth2/v2/auth"
	case "github":
		return "https://github.com/login/oauth/authorize"
	default:
		return ""
	}
}

func oauthTokenURL(provider string, cfg OAuthProviderConfig) string {
	if strings.TrimSpace(cfg.TokenURL) != "" {
		return strings.TrimSpace(cfg.TokenURL)
	}
	switch provider {
	case "google":
		return "https://oauth2.googleapis.com/token"
	case "github":
		return "https://github.com/login/oauth/access_token"
	default:
		return ""
	}
}

func oauthUserURL(provider string, cfg OAuthProviderConfig) string {
	if strings.TrimSpace(cfg.UserURL) != "" {
		return strings.TrimSpace(cfg.UserURL)
	}
	switch provider {
	case "google":
		return "https://openidconnect.googleapis.com/v1/userinfo"
	case "github":
		return "https://api.github.com/user"
	default:
		return ""
	}
}

func oauthScope(provider string) string {
	switch provider {
	case "google":
		return "openid email profile"
	case "github":
		return "read:user user:email"
	default:
		return ""
	}
}

func randomURLToken(n int) (string, error) {
	buf := make([]byte, n)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}

func pkceChallenge(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

func requestIsSecure(r *http.Request) bool {
	return r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")
}

// validatedOAuthReturnTo resolves the ?returnTo= a sign-in should hand its
// session back to, or "" when it names none or one that is not allowed. A
// sign-in with one that is not allowed does not begin.
//
// The destination is entirely attacker-choosable — it is a query parameter on
// an unauthenticated GET — and writeOAuthCallbackHTML posts the ACCESS TOKEN and
// CSRF token to it. So it is checked against the configured app origin, and a
// wildcard app origin is explicitly NOT accepted here even though allowedOrigin
// honours one. "*" is a statement about who may CALL this API; it is not a
// statement that any site on the internet may be handed a user's session. Under
// a wildcard, `?returnTo=https://evil.example` would otherwise exfiltrate the
// token of anyone who could be induced to start a sign-in. Config.Validate
// rejects "*" today, so this is unreachable through env configuration — but the
// wildcard branch in allowedOrigin is real and reachable by an embedder that
// builds a Config directly, and this door must not be the one that trusts it.
func validatedOAuthReturnTo(r *http.Request, cfg Config) string {
	raw := strings.TrimSpace(r.URL.Query().Get("returnTo"))
	if raw == "" {
		return ""
	}
	if strings.TrimSpace(cfg.AppOrigin) == "*" {
		return ""
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return ""
	}
	origin := u.Scheme + "://" + u.Host
	if !allowedOrigin(origin, cfg.AppOrigin) {
		return ""
	}
	return u.String()
}

func parseOAuthStateCookie(value string) (oauthStateData, bool) {
	state, rest, ok := strings.Cut(value, ".")
	if !ok {
		return oauthStateData{}, false
	}
	verifier, nonce, ok := strings.Cut(rest, ".")
	if !ok || state == "" || verifier == "" || nonce == "" {
		return oauthStateData{}, false
	}
	out := oauthStateData{State: state, Verifier: verifier}
	nonceValue, encodedReturnTo, hasReturnTo := strings.Cut(nonce, ".")
	out.Nonce = nonceValue
	if out.Nonce == "" {
		return oauthStateData{}, false
	}
	if hasReturnTo && encodedReturnTo != "" {
		encodedReturnTo, out.ClientChallenge, _ = strings.Cut(encodedReturnTo, ".")
		data, err := base64.RawURLEncoding.DecodeString(encodedReturnTo)
		if err != nil {
			return oauthStateData{}, false
		}
		out.ReturnTo = string(data)
	}
	return out, true
}

func writeOAuthCallbackHTML(w http.ResponseWriter, returnTo string, resp oauthSessionResponse, csrf string) {
	target, err := url.Parse(returnTo)
	if err != nil {
		writeJSON(w, resp)
		return
	}
	payload, _ := json.Marshal(map[string]any{
		"type":        "cashflux.oauth",
		"accessToken": resp.AccessToken,
		"tokenType":   resp.TokenType,
		"expiresIn":   resp.ExpiresIn,
		"userId":      resp.UserID,
		"csrf":        csrf,
	})
	targetOrigin := target.Scheme + "://" + target.Host
	writeOAuthPayloadHTML(w, payload, targetOrigin, returnTo)
}

func writeOAuthCodeHTML(w http.ResponseWriter, returnTo, code string) {
	target, err := url.Parse(returnTo)
	if err != nil {
		writeErrorJSON(w, ErrorReasonInternal, "authorization code destination is invalid")
		return
	}
	payload, _ := json.Marshal(map[string]string{"type": "cashflux.oauth", "code": code})
	targetOrigin := target.Scheme + "://" + target.Host
	// A full-page flow returns the code in the fragment, which is never sent to
	// the app's HTTP server. The client retained the verifier before navigation.
	fragment := url.Values{}
	fragment.Set("oauthCode", code)
	target.Fragment = fragment.Encode()
	writeOAuthPayloadHTML(w, payload, targetOrigin, target.String())
}

func writeOAuthPayloadHTML(w http.ResponseWriter, payload []byte, targetOrigin, returnTo string) {
	nonce, err := randomURLToken(18)
	if err != nil {
		writeErrorJSON(w, ErrorReasonInternal, "could not finish sign-in")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	// Only this page's own inline script may run, so a value that slipped past
	// escaping still could not execute.
	w.Header().Set("Content-Security-Policy", "default-src 'none'; script-src 'nonce-"+nonce+"'; img-src 'self'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'")
	_, _ = fmt.Fprintf(w, `<!doctype html><html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1"><title>CashFlux signed in</title>
<link rel="icon" href="/favicon.ico" sizes="48x48"><link rel="icon" type="image/svg+xml" href="/favicon.svg"><link rel="icon" type="image/png" sizes="32x32" href="/favicon-32.png"><link rel="apple-touch-icon" href="/apple-touch-icon.png"><link rel="mask-icon" href="/favicon.svg" color="#2e8b57"><meta name="theme-color" content="#2e8b57"></head><body><script nonce="%s">
(function(){
  var payload = %s;
  if (window.opener && !window.opener.closed) {
    window.opener.postMessage(payload, %s);
    window.close();
  } else {
    location.replace(%s);
  }
}());
</script><p>%s</p></body></html>`, nonce, payload, scriptStringLiteral(targetOrigin), scriptStringLiteral(returnTo), html.EscapeString("Signed in to CashFlux. You can close this window."))
}

// scriptStringLiteral encodes s as a JavaScript string literal that is safe inside
// an HTML <script> element. Go's %q is not: it leaves "</script>" intact, so a
// returnTo query string could close the element and inject markup. encoding/json
// escapes <, > and & (and U+2028/U+2029) as \uXXXX, which the parser never reads
// as a closing tag.
func scriptStringLiteral(s string) string {
	b, err := json.Marshal(s)
	if err != nil {
		return `""`
	}
	return string(b)
}

type oauthToken struct {
	AccessToken string
	IDToken     string
}

func exchangeOAuthCode(r *http.Request, providerName string, provider OAuthProviderConfig, code, verifier string) (oauthToken, error) {
	endpoint := oauthTokenURL(providerName, provider)
	if endpoint == "" {
		return oauthToken{}, fmt.Errorf("oauth provider is not supported")
	}
	form := url.Values{}
	form.Set("client_id", provider.ClientID)
	form.Set("client_secret", provider.ClientSecret)
	form.Set("code", code)
	form.Set("code_verifier", verifier)
	form.Set("grant_type", "authorization_code")
	form.Set("redirect_uri", provider.RedirectURL)
	req, err := http.NewRequestWithContext(r.Context(), http.MethodPost, endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return oauthToken{}, fmt.Errorf("build oauth token request: %w", err)
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := oauthHTTPClient.Do(req)
	if err != nil {
		return oauthToken{}, fmt.Errorf("oauth token exchange failed: %w", err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode >= 300 {
		return oauthToken{}, fmt.Errorf("oauth token exchange failed with status %d", resp.StatusCode)
	}
	var body struct {
		AccessToken string `json:"access_token"`
		IDToken     string `json:"id_token"`
		TokenType   string `json:"token_type"`
		Error       string `json:"error"`
	}
	if err := json.Unmarshal(data, &body); err != nil {
		return oauthToken{}, fmt.Errorf("parse oauth token response: %w", err)
	}
	if body.Error != "" {
		return oauthToken{}, fmt.Errorf("oauth token exchange failed: %s", body.Error)
	}
	if strings.TrimSpace(body.AccessToken) == "" {
		return oauthToken{}, fmt.Errorf("oauth token response missing access token")
	}
	return oauthToken{AccessToken: strings.TrimSpace(body.AccessToken), IDToken: strings.TrimSpace(body.IDToken)}, nil
}

func validateOAuthIDToken(providerName string, provider OAuthProviderConfig, rawIDToken, nonce string) error {
	rawIDToken = strings.TrimSpace(rawIDToken)
	if rawIDToken == "" {
		if providerName == "google" {
			return fmt.Errorf("oauth id token is required")
		}
		return nil
	}
	parts := strings.Split(rawIDToken, ".")
	if len(parts) != 3 {
		return fmt.Errorf("oauth id token is malformed")
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return fmt.Errorf("oauth id token payload is malformed")
	}
	var claims struct {
		Issuer   string `json:"iss"`
		Audience any    `json:"aud"`
		Nonce    string `json:"nonce"`
		Expires  int64  `json:"exp"`
		IssuedAt int64  `json:"iat"`
	}
	if err := json.Unmarshal(payload, &claims); err != nil {
		return fmt.Errorf("parse oauth id token claims: %w", err)
	}
	if !validOAuthIssuer(providerName, claims.Issuer) {
		return fmt.Errorf("oauth id token issuer is invalid")
	}
	if !oauthAudienceContains(claims.Audience, provider.ClientID) {
		return fmt.Errorf("oauth id token audience is invalid")
	}
	if providerName == "google" && strings.TrimSpace(claims.Nonce) != nonce {
		return fmt.Errorf("oauth id token nonce is invalid")
	}
	now := time.Now().UTC()
	if claims.Expires <= 0 {
		return fmt.Errorf("oauth id token expiry is missing")
	}
	if now.After(time.Unix(claims.Expires, 0).Add(oauthIDTokenClockSkew)) {
		return fmt.Errorf("oauth id token is expired")
	}
	if claims.IssuedAt > 0 && time.Unix(claims.IssuedAt, 0).After(now.Add(oauthIDTokenClockSkew)) {
		return fmt.Errorf("oauth id token issued-at is invalid")
	}
	return nil
}

func validOAuthIssuer(providerName, issuer string) bool {
	issuer = strings.TrimSpace(issuer)
	switch providerName {
	case "google":
		return issuer == "https://accounts.google.com" || issuer == "accounts.google.com"
	default:
		return issuer != ""
	}
}

func oauthAudienceContains(raw any, clientID string) bool {
	clientID = strings.TrimSpace(clientID)
	switch aud := raw.(type) {
	case string:
		return strings.TrimSpace(aud) == clientID
	case []any:
		for _, v := range aud {
			if s, ok := v.(string); ok && strings.TrimSpace(s) == clientID {
				return true
			}
		}
	}
	return false
}

func fetchOAuthUser(r *http.Request, providerName string, provider OAuthProviderConfig, token string) (User, error) {
	endpoint := oauthUserURL(providerName, provider)
	if endpoint == "" {
		return User{}, fmt.Errorf("oauth provider is not supported")
	}
	req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, endpoint, nil)
	if err != nil {
		return User{}, fmt.Errorf("build oauth user request: %w", err)
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := oauthHTTPClient.Do(req)
	if err != nil {
		return User{}, fmt.Errorf("oauth user fetch failed: %w", err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode >= 300 {
		return User{}, fmt.Errorf("oauth user fetch failed with status %d", resp.StatusCode)
	}
	var profile struct {
		ID            any    `json:"id"`
		Sub           string `json:"sub"`
		Email         string `json:"email"`
		EmailVerified *bool  `json:"email_verified"`
		Verified      *bool  `json:"verified"`
	}
	if err := json.Unmarshal(data, &profile); err != nil {
		return User{}, fmt.Errorf("parse oauth user response: %w", err)
	}
	if err := validateOAuthEmailVerification(providerName, profile.Email, profile.EmailVerified, profile.Verified); err != nil {
		return User{}, err
	}
	subject := strings.TrimSpace(profile.Sub)
	if subject == "" {
		subject = strings.TrimSpace(fmt.Sprint(profile.ID))
	}
	if subject == "" || subject == "<nil>" {
		return User{}, fmt.Errorf("oauth user response missing subject")
	}
	return User{
		ID:        providerName + ":" + subject,
		Provider:  providerName,
		Subject:   subject,
		Email:     strings.TrimSpace(profile.Email),
		CreatedAt: time.Now().UTC(),
	}, nil
}

func validateOAuthEmailVerification(providerName, email string, emailVerified, verified *bool) error {
	if strings.TrimSpace(email) == "" {
		return nil
	}
	switch providerName {
	case "google":
		if emailVerified != nil && !*emailVerified {
			return fmt.Errorf("oauth user email is not verified")
		}
	case "github":
		if verified != nil && !*verified {
			return fmt.Errorf("oauth user email is not verified")
		}
	}
	return nil
}

func issueSessionPair(cfg Config, userID string, now time.Time) (string, string, error) {
	access, err := issueSessionToken(cfg, userID, "access", sessionAccessTTL, now)
	if err != nil {
		return "", "", err
	}
	refresh, err := issueSessionToken(cfg, userID, "refresh", sessionRefreshTTL, now)
	if err != nil {
		return "", "", err
	}
	return access, refresh, nil
}

func issueStoredSessionPair(cfg Config, store *Store, userID string, now time.Time, familyID, deviceLabel string) (string, string, error) {
	if store == nil {
		return "", "", fmt.Errorf("store is not configured")
	}
	familyID = strings.TrimSpace(familyID)
	if familyID == "" {
		var err error
		familyID, err = randomURLToken(24)
		if err != nil {
			return "", "", fmt.Errorf("server session: generate refresh family: %w", err)
		}
	}
	jti, err := randomURLToken(24)
	if err != nil {
		return "", "", fmt.Errorf("server session: generate refresh jti: %w", err)
	}
	access, err := issueSessionToken(cfg, userID, "access", sessionAccessTTL, now)
	if err != nil {
		return "", "", err
	}
	refresh, err := issueSessionTokenWithClaims(cfg, sessionClaims{
		Sub:    userID,
		Type:   "refresh",
		Exp:    now.Add(sessionRefreshTTL).Unix(),
		JTI:    jti,
		Family: familyID,
	})
	if err != nil {
		return "", "", err
	}
	if err := store.PutRefreshSession(RefreshSession{
		JTI:         jti,
		FamilyID:    familyID,
		UserID:      userID,
		TokenHash:   sessionTokenHash(refresh),
		DeviceLabel: strings.TrimSpace(deviceLabel),
		ExpiresAt:   now.Add(sessionRefreshTTL),
	}); err != nil {
		return "", "", err
	}
	return access, refresh, nil
}

func setRefreshCookie(w http.ResponseWriter, token string, secure bool, expires time.Time) {
	expireSessionCookie(w, sessionRefreshCookie, "/v1/auth", true, secure)
	maxAge := 0
	if token == "" {
		maxAge = -1
	}
	http.SetCookie(w, &http.Cookie{
		Name:     sessionRefreshCookie,
		Value:    token,
		Path:     "/v1/auth/refresh",
		HttpOnly: true,
		Secure:   secure,
		SameSite: http.SameSiteStrictMode,
		Expires:  expires,
		MaxAge:   maxAge,
	})
}

func setCSRFCookie(w http.ResponseWriter, secure bool, expires time.Time) (string, error) {
	token, err := randomURLToken(32)
	if err != nil {
		return "", fmt.Errorf("server session: generate csrf token: %w", err)
	}
	setCSRFCookieValue(w, token, secure, expires)
	return token, nil
}

func setCSRFCookieValue(w http.ResponseWriter, token string, secure bool, expires time.Time) {
	expireSessionCookie(w, sessionCSRFCookie, "/v1/auth", false, secure)
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCSRFCookie,
		Value:    token,
		Path:     "/",
		HttpOnly: false,
		Secure:   secure,
		SameSite: http.SameSiteStrictMode,
		Expires:  expires,
	})
}

func setExpiredCSRFCookie(w http.ResponseWriter, secure bool) {
	expireSessionCookie(w, sessionCSRFCookie, "/v1/auth", false, secure)
	expireSessionCookie(w, sessionCSRFCookie, "/", false, secure)
}

func expireSessionCookie(w http.ResponseWriter, name, path string, httpOnly, secure bool) {
	http.SetCookie(w, &http.Cookie{
		Name:     name,
		Value:    "",
		Path:     path,
		HttpOnly: httpOnly,
		Secure:   secure,
		SameSite: http.SameSiteStrictMode,
		Expires:  time.Unix(0, 0),
		MaxAge:   -1,
	})
}

func validCSRF(r *http.Request) bool {
	cookie, err := r.Cookie(sessionCSRFCookie)
	if err != nil || strings.TrimSpace(cookie.Value) == "" {
		return false
	}
	header := strings.TrimSpace(r.Header.Get(sessionCSRFHeader))
	if header == "" {
		return false
	}
	// Constant-time compare so a timing side-channel can't be used to recover the
	// double-submit token byte-by-byte.
	return subtle.ConstantTimeCompare([]byte(header), []byte(cookie.Value)) == 1
}

func clearOAuthStateCookie(w http.ResponseWriter, providerName string, secure bool) {
	http.SetCookie(w, &http.Cookie{
		Name:     oauthStateCookie,
		Value:    "",
		Path:     "/v1/auth/" + providerName + "/callback",
		HttpOnly: true,
		Secure:   secure,
		SameSite: http.SameSiteLaxMode,
		Expires:  time.Unix(0, 0),
	})
}
