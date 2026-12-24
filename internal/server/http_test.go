// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package server

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestAPIResponsesAreNotHTTPCacheable(t *testing.T) {
	h := securityHeadersMiddleware(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	for _, tc := range []struct {
		path string
		want string
	}{
		{path: "/v1/account/export", want: "private, no-store"},
		{path: "/v1/me", want: "private, no-store"},
		{path: "/v1/version", want: "private, no-store"},
		{path: "/grpc", want: "private, no-store"},
		{path: "/legal/privacy", want: ""},
	} {
		t.Run(tc.path, func(t *testing.T) {
			rr := httptest.NewRecorder()
			h.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, tc.path, nil))
			if got := rr.Header().Get("Cache-Control"); got != tc.want {
				t.Fatalf("Cache-Control = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestConfigValidateRejectsPlaceholderSecrets(t *testing.T) {
	valid := Config{Addr: ":0", DataDir: t.TempDir(), AuthMode: "token"}
	cases := []struct {
		name string
		set  func(*Config)
	}{
		{"session key", func(c *Config) { c.SessionKey = "replace-with-random-session-signing-secret" }},
		{"previous session key", func(c *Config) { c.SessionKeyPrevious = "replace-with-random-session-signing-secret" }},
		{"master key", func(c *Config) { c.MasterKey = "replace-with-32-byte-secret-from-secret-manager" }},
		{"token with padding and case", func(c *Config) { c.Token = "  Replace-With-something " }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := valid
			tc.set(&cfg)
			if err := cfg.Validate(); err == nil {
				t.Fatal("placeholder secret accepted")
			}
		})
	}
	ok := valid
	ok.SessionKey = "a-real-random-session-signing-secret-value"
	ok.MasterKey = "0123456789abcdef0123456789abcdef"
	if err := ok.Validate(); err != nil {
		t.Fatalf("real secrets rejected: %v", err)
	}
}

func TestConfigValidate(t *testing.T) {
	valid := Config{Addr: ":0", DataDir: t.TempDir(), AuthMode: "token"}
	if err := valid.Validate(); err != nil {
		t.Fatalf("valid config rejected: %v", err)
	}
	invalid := valid
	invalid.AuthMode = "magic"
	if err := invalid.Validate(); err == nil {
		t.Fatal("unsupported auth mode accepted")
	}
	invalid = valid
	invalid.AppOrigin = "http://cashflux.example"
	if err := invalid.Validate(); err == nil {
		t.Fatal("non-tls app origin accepted")
	}
	invalid = valid
	invalid.AppOrigin = "*"
	if err := invalid.Validate(); err == nil {
		t.Fatal("wildcard app origin accepted")
	}
	invalid = valid
	invalid.MasterKey = "short"
	if err := invalid.Validate(); err == nil {
		t.Fatal("short master key accepted")
	}
	invalid = valid
	invalid.GRPCReadLimitBytes = -1
	if err := invalid.Validate(); err == nil {
		t.Fatal("negative grpc read limit accepted")
	}
	invalid = valid
	invalid.GRPCMaxStreamsPerUser = -1
	if err := invalid.Validate(); err == nil {
		t.Fatal("negative grpc stream limit accepted")
	}
	invalid = valid
	invalid.BlobMaxBytes = -1
	if err := invalid.Validate(); err == nil {
		t.Fatal("negative blob max bytes accepted")
	}
	invalid = valid
	invalid.BlobIOTimeout = -1
	if err := invalid.Validate(); err == nil {
		t.Fatal("negative blob io timeout accepted")
	}
	invalid = valid
	invalid.StorageMaxBytes = -1
	if err := invalid.Validate(); err == nil {
		t.Fatal("negative storage max bytes accepted")
	}
	invalid = valid
	invalid.StorageWarnBytes = -1
	if err := invalid.Validate(); err == nil {
		t.Fatal("negative storage warn bytes accepted")
	}
	invalid = valid
	invalid.AIUpstreamRetries = -1
	if err := invalid.Validate(); err == nil {
		t.Fatal("negative ai upstream retries accepted")
	}
	invalid = valid
	invalid.AIAnswerTimeout = -1
	if err := invalid.Validate(); err == nil {
		t.Fatal("a negative time for a whole answer was accepted")
	}
	invalid.AIAnswerTimeout = 0
	invalid.AIUpstreamTimeout = -1
	if err := invalid.Validate(); err == nil {
		t.Fatal("negative ai upstream timeout accepted")
	}
	invalid = valid
	invalid.AIAlertRequestsPerDay = -1
	if err := invalid.Validate(); err == nil {
		t.Fatal("negative ai alert requests accepted")
	}
	invalid = valid
	invalid.AIAlertTokensPerDay = -1
	if err := invalid.Validate(); err == nil {
		t.Fatal("negative ai alert tokens accepted")
	}
	invalid = valid
	invalid.HTTPReadTimeout = -1
	if err := invalid.Validate(); err == nil {
		t.Fatal("negative http read timeout accepted")
	}
	invalid = valid
	invalid.HTTPMaxInFlight = -1
	if err := invalid.Validate(); err == nil {
		t.Fatal("negative http max in-flight accepted")
	}
	invalid = valid
	invalid.HTTPRateLimitPerMinute = -1
	if err := invalid.Validate(); err == nil {
		t.Fatal("negative http rate limit accepted")
	}
	invalid = valid
	invalid.HTTPUserRateLimitPerMinute = -1
	if err := invalid.Validate(); err == nil {
		t.Fatal("negative http user rate limit accepted")
	}
	invalid = valid
	invalid.AuthRateLimitPerMinute = -1
	if err := invalid.Validate(); err == nil {
		t.Fatal("negative auth rate limit accepted")
	}
	invalid = valid
	invalid.AuditRetentionDays = -1
	if err := invalid.Validate(); err == nil {
		t.Fatal("negative audit retention accepted")
	}
	invalid = valid
	invalid.SnapshotHistoryRetentionDays = -1
	if err := invalid.Validate(); err == nil {
		t.Fatal("negative snapshot retention accepted")
	}
	invalid = valid
	invalid.BackupRetentionDays = -1
	if err := invalid.Validate(); err == nil {
		t.Fatal("negative backup retention accepted")
	}
	invalid = valid
	invalid.TokenSHA256 = "not-a-digest"
	if err := invalid.Validate(); err == nil {
		t.Fatal("bad token sha256 accepted")
	}
	invalid = valid
	invalid.GRPCKeepaliveInterval = 30
	invalid.GRPCIdleTimeout = 30
	if err := invalid.Validate(); err == nil {
		t.Fatal("grpc keepalive equal to idle timeout accepted")
	}
	invalid = valid
	invalid.AuthMode = "oauth"
	if err := invalid.Validate(); err == nil {
		t.Fatal("oauth mode without providers accepted")
	}
	invalid = valid
	invalid.OAuthProviders = map[string]OAuthProviderConfig{"github": {ClientID: "id"}}
	if err := invalid.Validate(); err == nil {
		t.Fatal("partial oauth provider accepted")
	}
	invalid = valid
	invalid.OAuthProviders = map[string]OAuthProviderConfig{"github": {
		ClientID: "id", ClientSecret: "secret", RedirectURL: "http://127.0.0.1/oauth/callback",
	}}
	if err := invalid.Validate(); err == nil {
		t.Fatal("bad oauth redirect accepted")
	}
	invalid = valid
	invalid.OAuthProviders = map[string]OAuthProviderConfig{"github": {
		ClientID: "id", ClientSecret: "secret", RedirectURL: "http://cashflux.example/v1/auth/github/callback",
	}}
	if err := invalid.Validate(); err == nil {
		t.Fatal("non-tls oauth redirect accepted")
	}
	valid.AuthMode = "oauth"
	valid.OAuthProviders = map[string]OAuthProviderConfig{"google": {ClientID: "id", ClientSecret: "secret", RedirectURL: "http://127.0.0.1/v1/auth/google/callback"}}
	if err := valid.Validate(); err != nil {
		t.Fatalf("oauth config rejected: %v", err)
	}
	valid.AppOrigin = "https://cashflux.example"
	if err := valid.Validate(); err != nil {
		t.Fatalf("https app origin rejected: %v", err)
	}
}

func TestFromEnvLoadsHTTPLimits(t *testing.T) {
	t.Setenv("CASHFLUX_SERVER_HTTP_READ_TIMEOUT", "5s")
	t.Setenv("CASHFLUX_SERVER_HTTP_WRITE_TIMEOUT", "7s")
	t.Setenv("CASHFLUX_SERVER_HTTP_MAX_IN_FLIGHT", "17")
	t.Setenv("CASHFLUX_SERVER_HTTP_RATE_LIMIT_PER_MINUTE", "19")
	t.Setenv("CASHFLUX_SERVER_HTTP_USER_RATE_LIMIT_PER_MINUTE", "23")
	t.Setenv("CASHFLUX_SERVER_AUTH_RATE_LIMIT_PER_MINUTE", "29")
	cfg, err := FromEnv()
	if err != nil {
		t.Fatalf("FromEnv: %v", err)
	}
	if cfg.HTTPReadTimeout != 5*time.Second || cfg.HTTPWriteTimeout != 7*time.Second ||
		cfg.HTTPMaxInFlight != 17 || cfg.HTTPRateLimitPerMinute != 19 || cfg.HTTPUserRateLimitPerMinute != 23 ||
		cfg.AuthRateLimitPerMinute != 29 {
		t.Fatalf("http limits = read %s write %s in-flight %d rate %d user rate %d auth rate %d",
			cfg.HTTPReadTimeout, cfg.HTTPWriteTimeout, cfg.HTTPMaxInFlight, cfg.HTTPRateLimitPerMinute,
			cfg.HTTPUserRateLimitPerMinute, cfg.AuthRateLimitPerMinute)
	}
}

func TestFromEnvLoadsOTLPEndpoint(t *testing.T) {
	t.Setenv("OTEL_EXPORTER_OTLP_ENDPOINT", "http://collector:4318")
	cfg, err := FromEnv()
	if err != nil {
		t.Fatalf("FromEnv standard otlp: %v", err)
	}
	if cfg.OTLPEndpoint != "http://collector:4318" {
		t.Fatalf("standard otlp endpoint = %q", cfg.OTLPEndpoint)
	}
	t.Setenv("CASHFLUX_SERVER_OTLP_ENDPOINT", "http://cashflux-collector:4318")
	cfg, err = FromEnv()
	if err != nil {
		t.Fatalf("FromEnv cashflux otlp: %v", err)
	}
	if cfg.OTLPEndpoint != "http://cashflux-collector:4318" {
		t.Fatalf("cashflux otlp endpoint = %q", cfg.OTLPEndpoint)
	}
}

func TestFromEnvLoadsAIProxyFlag(t *testing.T) {
	t.Setenv("CASHFLUX_SERVER_AI_PROXY_ENABLED", "false")
	cfg, err := FromEnv()
	if err != nil {
		t.Fatalf("FromEnv: %v", err)
	}
	if !cfg.AIProxyDisabled {
		t.Fatal("AIProxyDisabled = false, want true")
	}
}

func TestFromEnvLoadsAIBlockedUsers(t *testing.T) {
	t.Setenv("CASHFLUX_SERVER_AI_BLOCKED_USER_IDS", "u1, github:blocked , , token:abc")
	cfg, err := FromEnv()
	if err != nil {
		t.Fatalf("FromEnv: %v", err)
	}
	if len(cfg.AIBlockedUserIDs) != 3 || cfg.AIBlockedUserIDs[0] != "u1" ||
		cfg.AIBlockedUserIDs[1] != "github:blocked" || cfg.AIBlockedUserIDs[2] != "token:abc" {
		t.Fatalf("AIBlockedUserIDs = %+v", cfg.AIBlockedUserIDs)
	}
}

func TestFromEnvLoadsAIUsageAlerts(t *testing.T) {
	t.Setenv("CASHFLUX_SERVER_AI_ALERT_REQUESTS_PER_DAY", "25")
	t.Setenv("CASHFLUX_SERVER_AI_ALERT_TOKENS_PER_DAY", "5000")
	cfg, err := FromEnv()
	if err != nil {
		t.Fatalf("FromEnv: %v", err)
	}
	if cfg.AIAlertRequestsPerDay != 25 || cfg.AIAlertTokensPerDay != 5000 {
		t.Fatalf("ai alerts = requests %d tokens %d", cfg.AIAlertRequestsPerDay, cfg.AIAlertTokensPerDay)
	}
}

func TestFromEnvLoadsGRPCStreamLimit(t *testing.T) {
	t.Setenv("CASHFLUX_SERVER_GRPC_MAX_STREAMS_PER_USER", "3")
	cfg, err := FromEnv()
	if err != nil {
		t.Fatalf("FromEnv: %v", err)
	}
	if cfg.GRPCMaxStreamsPerUser != 3 {
		t.Fatalf("GRPCMaxStreamsPerUser = %d, want 3", cfg.GRPCMaxStreamsPerUser)
	}
}

func TestFromEnvLoadsStorageQuota(t *testing.T) {
	t.Setenv("CASHFLUX_SERVER_STORAGE_MAX_BYTES", "12345")
	t.Setenv("CASHFLUX_SERVER_STORAGE_WARN_BYTES", "10000")
	cfg, err := FromEnv()
	if err != nil {
		t.Fatalf("FromEnv: %v", err)
	}
	if cfg.StorageMaxBytes != 12345 || cfg.StorageWarnBytes != 10000 {
		t.Fatalf("storage quota = max %d warn %d", cfg.StorageMaxBytes, cfg.StorageWarnBytes)
	}
}

func TestFromEnvLoadsStripeBillingConfig(t *testing.T) {
	t.Setenv("CASHFLUX_SERVER_DEV_MODE", "true")
	t.Setenv("CASHFLUX_SERVER_STRIPE_API_BASE_URL", "http://127.0.0.1:1212/v1")
	t.Setenv("CASHFLUX_SERVER_STRIPE_SECRET_KEY", "sk_test")
	t.Setenv("CASHFLUX_SERVER_STRIPE_WEBHOOK_SECRET", "whsec_test")
	t.Setenv("CASHFLUX_SERVER_STRIPE_PRICE_ANNUAL", "price_annual")
	t.Setenv("CASHFLUX_SERVER_STRIPE_PRICE_MONTHLY", "price_monthly")
	t.Setenv("CASHFLUX_SERVER_STRIPE_SUCCESS_URL", "https://cashflux.example.com/success")
	t.Setenv("CASHFLUX_SERVER_STRIPE_CANCEL_URL", "https://cashflux.example.com/cancel")
	t.Setenv("CASHFLUX_SERVER_STRIPE_PORTAL_RETURN_URL", "https://cashflux.example.com/cloud")
	cfg, err := FromEnv()
	if err != nil {
		t.Fatalf("FromEnv: %v", err)
	}
	if cfg.StripeAPIBaseURL != "http://127.0.0.1:1212/v1" || cfg.StripeSecretKey != "sk_test" ||
		cfg.StripeWebhookSecret != "whsec_test" || cfg.StripePriceAnnual != "price_annual" ||
		cfg.StripePriceMonthly != "price_monthly" || cfg.StripeSuccessURL == "" ||
		cfg.StripeCancelURL == "" || cfg.StripePortalReturnURL == "" {
		t.Fatalf("stripe config = %+v", cfg)
	}
}

func TestFromEnvLoadsRetentionWindows(t *testing.T) {
	t.Setenv("CASHFLUX_SERVER_AUDIT_RETENTION_DAYS", "90")
	t.Setenv("CASHFLUX_SERVER_SNAPSHOT_HISTORY_RETENTION_DAYS", "45")
	t.Setenv("CASHFLUX_SERVER_BACKUP_RETENTION_DAYS", "14")
	cfg, err := FromEnv()
	if err != nil {
		t.Fatalf("FromEnv: %v", err)
	}
	if cfg.AuditRetentionDays != 90 || cfg.SnapshotHistoryRetentionDays != 45 || cfg.BackupRetentionDays != 14 {
		t.Fatalf("retention windows = audit %d snapshot %d backup %d", cfg.AuditRetentionDays, cfg.SnapshotHistoryRetentionDays, cfg.BackupRetentionDays)
	}
}

func TestFromEnvLoadsOAuthProviders(t *testing.T) {
	t.Setenv("CASHFLUX_SERVER_AUTH_MODE", "oauth")
	t.Setenv("CASHFLUX_SERVER_OAUTH_GOOGLE_CLIENT_ID", "google-id")
	t.Setenv("CASHFLUX_SERVER_OAUTH_GOOGLE_CLIENT_SECRET", "google-secret")
	t.Setenv("CASHFLUX_SERVER_OAUTH_GOOGLE_REDIRECT_URL", "http://127.0.0.1:8081/v1/auth/google/callback")
	t.Setenv("CASHFLUX_SERVER_OAUTH_GITHUB_CLIENT_ID", "github-id")
	t.Setenv("CASHFLUX_SERVER_OAUTH_GITHUB_CLIENT_SECRET", "github-secret")
	t.Setenv("CASHFLUX_SERVER_OAUTH_GITHUB_REDIRECT_URL", "http://127.0.0.1:8081/v1/auth/github/callback")

	cfg, err := FromEnv()
	if err != nil {
		t.Fatalf("FromEnv: %v", err)
	}
	if got := cfg.OAuthProviderNames(); len(got) != 2 || got[0] != "github" || got[1] != "google" {
		t.Fatalf("OAuthProviderNames = %+v", got)
	}
	if cfg.OAuthProviders["google"].ClientSecret != "google-secret" {
		t.Fatalf("google provider = %+v", cfg.OAuthProviders["google"])
	}
}

func TestFromEnvGeneratesTokenModeToken(t *testing.T) {
	t.Setenv("CASHFLUX_SERVER_AUTH_MODE", "token")
	t.Setenv("CASHFLUX_SERVER_TOKEN", "")
	t.Setenv("CASHFLUX_SERVER_TOKEN_SHA256", "")

	cfg, err := FromEnv()
	if err != nil {
		t.Fatalf("FromEnv: %v", err)
	}
	if !cfg.GeneratedToken || len(cfg.Token) < 32 || cfg.TokenForDisplay() != cfg.Token {
		t.Fatalf("generated token config = %+v", cfg)
	}
}

func TestHealthReadyAndVersionEndpoints(t *testing.T) {
	store := openTestStore(t)
	h := NewMux(Config{
		AuthMode: "oauth",
		Billing:  false,
		OAuthProviders: map[string]OAuthProviderConfig{
			"google": {ClientID: "id", ClientSecret: "secret", RedirectURL: "http://127.0.0.1/v1/auth/google/callback"},
		},
		AppOrigin: "http://127.0.0.1:8080",
	}, store)
	for _, path := range []string{"/healthz", "/readyz"} {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		rr := httptest.NewRecorder()
		h.ServeHTTP(rr, req)
		if rr.Code != http.StatusNoContent {
			t.Fatalf("%s status = %d, want 204", path, rr.Code)
		}
	}

	req := httptest.NewRequest(http.MethodGet, "/v1/version", nil)
	req.Header.Set("Origin", "http://127.0.0.1:8080")
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("version status = %d, want 200", rr.Code)
	}
	if got := rr.Header().Get("Content-Type"); got != "application/json" {
		t.Fatalf("content-type = %q, want application/json", got)
	}
	var body VersionResponse
	if err := json.NewDecoder(rr.Body).Decode(&body); err != nil {
		t.Fatalf("decode version: %v", err)
	}
	if body.APIVersion != APIVersion || body.MinClientAPIVersion != MinClientAPIVersion {
		t.Fatalf("version body = %+v", body)
	}
	if body.AuthMode != "oauth" || body.BillingEnabled {
		t.Fatalf("mode flags = %+v", body)
	}
	if len(body.AuthProviders) != 1 || body.AuthProviders[0] != "google" {
		t.Fatalf("auth providers = %+v", body.AuthProviders)
	}
	if got := rr.Header().Get("Access-Control-Allow-Origin"); got != "http://127.0.0.1:8080" {
		t.Fatalf("version CORS origin = %q", got)
	}
}

func TestRootEndpointAdvertisesBackend(t *testing.T) {
	h := NewMux(Config{AuthMode: "token"}, openTestStore(t))
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("root status = %d body %q", rr.Code, rr.Body.String())
	}
	var body RootResponse
	if err := json.NewDecoder(rr.Body).Decode(&body); err != nil {
		t.Fatalf("decode root response: %v", err)
	}
	if body.Service != "cashflux-server" || body.Status != "ok" {
		t.Fatalf("root response = %+v", body)
	}
	for _, endpoint := range []string{"/grpc", "/v1/version", "/legal/privacy", "/legal/terms"} {
		if !rootEndpointContains(body.Endpoints, endpoint) {
			t.Fatalf("root endpoints = %+v, missing %s", body.Endpoints, endpoint)
		}
	}

	req = httptest.NewRequest(http.MethodGet, "/missing", nil)
	rr = httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != http.StatusNotFound {
		t.Fatalf("missing route status = %d, want 404", rr.Code)
	}
}

func TestLegalEndpointsArePublicJSON(t *testing.T) {
	h := NewMux(Config{AuthMode: "token", Token: "dev-token"}, openTestStore(t))
	for _, tc := range []struct {
		path string
		slug string
	}{
		{path: "/legal/privacy", slug: "privacy"},
		{path: "/legal/terms", slug: "terms"},
	} {
		t.Run(tc.path, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, tc.path, nil)
			rr := httptest.NewRecorder()
			h.ServeHTTP(rr, req)
			if rr.Code != http.StatusOK {
				t.Fatalf("status = %d body %q", rr.Code, rr.Body.String())
			}
			if got := rr.Header().Get("Content-Type"); got != "application/json" {
				t.Fatalf("content-type = %q, want application/json", got)
			}
			var body LegalResponse
			if err := json.NewDecoder(rr.Body).Decode(&body); err != nil {
				t.Fatalf("decode legal response: %v", err)
			}
			if body.Slug != tc.slug || body.Title == "" || body.Version == "" || body.EffectiveAt == "" || len(body.Summary) == 0 {
				t.Fatalf("legal body = %+v", body)
			}
		})
	}
}

func TestLegalEndpointsRequireGET(t *testing.T) {
	h := NewMux(Config{AuthMode: "token"}, openTestStore(t))
	req := httptest.NewRequest(http.MethodPost, "/legal/privacy", nil)
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != http.StatusMethodNotAllowed {
		t.Fatalf("post legal status = %d, want 405", rr.Code)
	}
}

func TestStatusEndpointReportsComponents(t *testing.T) {
	store := openTestStore(t)
	h := NewMux(Config{AuthMode: "token"}, store)
	req := httptest.NewRequest(http.MethodGet, "/status", nil)
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("status code = %d body %q", rr.Code, rr.Body.String())
	}
	var body StatusResponse
	if err := json.NewDecoder(rr.Body).Decode(&body); err != nil {
		t.Fatalf("decode status: %v", err)
	}
	if body.Service != "cashflux-server" || body.Status != "ok" || body.Components["database"] != "ok" {
		t.Fatalf("status body = %+v", body)
	}
	if body.UpdatedAt.IsZero() {
		t.Fatalf("status updatedAt is zero: %+v", body)
	}

	if err := store.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	req = httptest.NewRequest(http.MethodGet, "/status", nil)
	rr = httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != http.StatusServiceUnavailable {
		t.Fatalf("degraded status code = %d body %q", rr.Code, rr.Body.String())
	}
	if err := json.NewDecoder(rr.Body).Decode(&body); err != nil {
		t.Fatalf("decode degraded status: %v", err)
	}
	if body.Status != "degraded" || body.Components["database"] != "unavailable" || body.Components["process"] != "ok" {
		t.Fatalf("degraded status body = %+v", body)
	}
}

func rootEndpointContains(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}

func TestSecurityHeaders(t *testing.T) {
	h := NewMux(Config{AuthMode: "token"}, openTestStore(t))
	req := httptest.NewRequest(http.MethodGet, "/v1/version", nil)
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	want := map[string]string{
		"Strict-Transport-Security":    "max-age=31536000; includeSubDomains",
		"X-Content-Type-Options":       "nosniff",
		"Referrer-Policy":              "no-referrer",
		"Cross-Origin-Opener-Policy":   "same-origin",
		"Cross-Origin-Embedder-Policy": "require-corp",
		"Content-Security-Policy":      apiCSP,
	}
	for name, value := range want {
		if got := rr.Header().Get(name); got != value {
			t.Fatalf("%s = %q, want %q", name, got, value)
		}
	}
}

func TestHTTPDataRoutesRequireAuthentication(t *testing.T) {
	store := openTestStore(t)
	h := NewMux(Config{AuthMode: "token", Token: "dev-token", DataDir: t.TempDir()}, store)
	hash := blobHash([]byte("abc"))
	for _, tc := range []struct {
		method string
		path   string
		body   string
	}{
		{method: http.MethodGet, path: "/metrics"},
		{method: http.MethodGet, path: "/v1/audit"},
		{method: http.MethodPut, path: "/v1/blobs/" + hash + "?workspaceId=w1", body: "abc"},
		{method: http.MethodGet, path: "/v1/blobs/" + hash + "?workspaceId=w1"},
		{method: http.MethodHead, path: "/v1/blobs/" + hash + "?workspaceId=w1"},
		{method: http.MethodGet, path: "/v1/account/export"},
		{method: http.MethodDelete, path: "/v1/account"},
		{method: http.MethodGet, path: "/v1/auth/sessions"},
	} {
		t.Run(tc.method+" "+tc.path, func(t *testing.T) {
			req := httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body))
			rr := httptest.NewRecorder()
			h.ServeHTTP(rr, req)
			if rr.Code != http.StatusUnauthorized {
				t.Fatalf("status = %d body %q, want 401", rr.Code, rr.Body.String())
			}
		})
	}
}

func TestAccountExportAndDeleteEndpoints(t *testing.T) {
	store := openTestStore(t)
	user := authUserFromToken("dev-token")
	other := authUserFromToken("other-token")
	now := time.Date(2026, time.June, 19, 9, 30, 0, 0, time.UTC)
	seedSyncUser(t, store, user.ID, now)
	seedSyncUser(t, store, other.ID, now)
	if err := store.PutWorkspace(Workspace{ID: "w-export", UserID: user.ID, Name: "Export", UpdatedAt: now}); err != nil {
		t.Fatalf("PutWorkspace: %v", err)
	}
	if err := store.PutWorkspace(Workspace{ID: "w-other", UserID: other.ID, Name: "Other", UpdatedAt: now}); err != nil {
		t.Fatalf("PutWorkspace other: %v", err)
	}
	if err := store.PutSnapshot(Snapshot{UserID: user.ID, WorkspaceID: "w-export", Dataset: []byte(`{"ok":true}`), Version: 2, UpdatedAt: now}, 1024, 3); err != nil {
		t.Fatalf("PutSnapshot: %v", err)
	}
	dataDir := t.TempDir()
	blob, err := store.PutBlob(blobRoot(Config{DataDir: dataDir}), []byte("receipt"), "text/plain", "receipt.txt", 1024)
	if err != nil {
		t.Fatalf("PutBlob: %v", err)
	}
	if err := store.LinkWorkspaceBlob(user.ID, "w-export", blob.Hash); err != nil {
		t.Fatalf("LinkWorkspaceBlob: %v", err)
	}
	if err := store.PutAIKey(user.ID, "openai", "sk-secret-export", []byte("0123456789abcdef0123456789abcdef")); err != nil {
		t.Fatalf("PutAIKey: %v", err)
	}
	if _, err := store.AddUsage(user.ID, now, 4, 120); err != nil {
		t.Fatalf("AddUsage: %v", err)
	}
	if err := store.PutSubscription(Subscription{
		UserID:               user.ID,
		ProviderCustomer:     "cus_export",
		ProviderSubscription: "sub_export",
		Status:               "active",
		Plan:                 "personal_annual",
		CurrentPeriodEnd:     now.Add(30 * 24 * time.Hour),
		UpdatedAt:            now,
	}); err != nil {
		t.Fatalf("PutSubscription: %v", err)
	}
	if err := store.PutSubscription(Subscription{
		UserID:               other.ID,
		ProviderCustomer:     "cus_other",
		ProviderSubscription: "sub_other",
		Status:               "active",
		Plan:                 "personal_annual",
		CurrentPeriodEnd:     now.Add(30 * 24 * time.Hour),
		UpdatedAt:            now,
	}); err != nil {
		t.Fatalf("PutSubscription other: %v", err)
	}
	if _, err := store.AppendAuditEvent(AuditEvent{Timestamp: now, ActorID: user.ID, Action: "workspace.put", TargetType: "workspace", TargetID: "w-export"}); err != nil {
		t.Fatalf("AppendAuditEvent: %v", err)
	}
	h := NewMux(Config{
		AuthMode:  "token",
		Token:     "dev-token",
		DataDir:   dataDir,
		MasterKey: "0123456789abcdef0123456789abcdef",
		AppOrigin: "http://127.0.0.1:8080",
	}, store)

	req := httptest.NewRequest(http.MethodGet, "/v1/account/export", nil)
	req.Header.Set("Authorization", "Bearer dev-token")
	req.Header.Set("Origin", "http://127.0.0.1:8080")
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("export status = %d body %q", rr.Code, rr.Body.String())
	}
	if got := rr.Header().Get("Cache-Control"); got != "private, no-store" {
		t.Fatalf("account export Cache-Control = %q", got)
	}
	var export AccountExport
	if err := json.Unmarshal(rr.Body.Bytes(), &export); err != nil {
		t.Fatalf("decode export: %v", err)
	}
	if export.User.ID != user.ID || len(export.Workspaces) != 1 || export.Workspaces[0].ID != "w-export" {
		t.Fatalf("export user/workspaces = %+v", export)
	}
	if len(export.Snapshots) != 1 || len(export.Blobs) != 1 || len(export.Usage) != 1 || len(export.AIKeyProviders) != 1 || len(export.AuditEvents) != 1 {
		t.Fatalf("export related rows = snapshots %d blobs %d usage %d providers %d audit %d",
			len(export.Snapshots), len(export.Blobs), len(export.Usage), len(export.AIKeyProviders), len(export.AuditEvents))
	}
	if export.Subscription == nil || export.Subscription.ProviderCustomer != "cus_export" || export.Subscription.ProviderSubscription != "sub_export" {
		t.Fatalf("export subscription = %+v", export.Subscription)
	}
	if strings.Contains(rr.Body.String(), "sk-secret-export") || strings.Contains(rr.Body.String(), "w-other") || strings.Contains(rr.Body.String(), "sub_other") {
		t.Fatalf("export leaked secret or other user data: %s", rr.Body.String())
	}

	req = httptest.NewRequest(http.MethodDelete, "/v1/account", nil)
	req.Header.Set("Authorization", "Bearer dev-token")
	rr = httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != http.StatusNoContent {
		t.Fatalf("delete status = %d body %q", rr.Code, rr.Body.String())
	}
	if _, ok, err := store.GetUserByID(user.ID); err != nil || ok {
		t.Fatalf("deleted user lookup = ok %v err %v", ok, err)
	}
	if _, ok, err := store.GetUserByID(other.ID); err != nil || !ok {
		t.Fatalf("other user lookup = ok %v err %v", ok, err)
	}
	if _, ok, err := store.GetBlob(blob.Hash); err != nil || ok {
		t.Fatalf("deleted user's blob metadata = ok %v err %v", ok, err)
	}
	if _, ok, err := store.GetSubscription(user.ID); err != nil || ok {
		t.Fatalf("deleted user's subscription = ok %v err %v", ok, err)
	}
	if _, ok, err := store.GetSubscription(other.ID); err != nil || !ok {
		t.Fatalf("other user's subscription = ok %v err %v", ok, err)
	}
}

// TestHandleMintPairingCode exercises the POST /v1/devices/pair route
// end-to-end through NewMux: an authenticated caller gets back a code that
// genuinely redeems (via Store.ConsumePairingCode) to their own account, and
// an unauthenticated caller is rejected outright (TODOS.md C421).
func TestHandleMintPairingCode(t *testing.T) {
	store := openTestStore(t)
	user := authUserFromToken("dev-token")
	seedSyncUser(t, store, user.ID, time.Now().UTC())
	h := NewMux(Config{AuthMode: "token", Token: "dev-token", AppOrigin: "http://127.0.0.1:8080"}, store)

	req := httptest.NewRequest(http.MethodPost, "/v1/devices/pair", nil)
	req.Header.Set("Authorization", "Bearer dev-token")
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("mint status = %d body %q", rr.Code, rr.Body.String())
	}
	var resp pairingCodeResponse
	if err := json.Unmarshal(rr.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode mint response: %v", err)
	}
	if resp.Code == "" || resp.ExpiresAt == "" {
		t.Fatalf("mint response = %+v, want a non-empty code and expiry", resp)
	}

	redeemedUserID, ok, err := store.ConsumePairingCode(resp.Code, time.Now().UTC())
	if err != nil || !ok {
		t.Fatalf("ConsumePairingCode(%q) = ok %v err %v, want a redeemable code", resp.Code, ok, err)
	}
	if redeemedUserID != user.ID {
		t.Fatalf("redeemed user id = %q, want %q", redeemedUserID, user.ID)
	}
}

func TestHandleMintPairingCodeRequiresAuthentication(t *testing.T) {
	h := NewMux(Config{AuthMode: "token", Token: "dev-token", AppOrigin: "http://127.0.0.1:8080"}, openTestStore(t))
	req := httptest.NewRequest(http.MethodPost, "/v1/devices/pair", nil)
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d body %q, want 401", rr.Code, rr.Body.String())
	}
}

func TestAccountAndAdminErrorsReturnMachineReadableReasons(t *testing.T) {
	h := NewMux(Config{AuthMode: "token", Token: "dev-token", AppOrigin: "http://127.0.0.1:8080"}, openTestStore(t))
	for _, tc := range []struct {
		name   string
		method string
		path   string
		status int
		reason ErrorReason
		auth   bool
	}{
		{name: "account export unauthenticated", method: http.MethodGet, path: "/v1/account/export", status: http.StatusUnauthorized, reason: ErrorReasonUnauthenticated},
		{name: "account delete unauthenticated", method: http.MethodDelete, path: "/v1/account", status: http.StatusUnauthorized, reason: ErrorReasonUnauthenticated},
		{name: "admin bad day", method: http.MethodGet, path: "/v1/admin/usage?day=2026-99-99", status: http.StatusBadRequest, reason: ErrorReasonInvalidArgument, auth: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(tc.method, tc.path, nil)
			req.Header.Set("Origin", "http://127.0.0.1:8080")
			if tc.auth {
				req.Header.Set("Authorization", "Bearer dev-token")
			}
			rr := httptest.NewRecorder()
			h.ServeHTTP(rr, req)
			if rr.Code != tc.status {
				t.Fatalf("status = %d body %q, want %d", rr.Code, rr.Body.String(), tc.status)
			}
			if rr.Header().Get("Content-Type") != "application/json" {
				t.Fatalf("content-type = %q", rr.Header().Get("Content-Type"))
			}
			var body ErrorResponse
			if err := json.Unmarshal(rr.Body.Bytes(), &body); err != nil {
				t.Fatalf("decode error: %v", err)
			}
			if body.Error.Reason != tc.reason || body.Error.Message == "" {
				t.Fatalf("error body = %+v, want reason %s", body, tc.reason)
			}
		})
	}
}

func TestMetricsEndpointRequiresAuth(t *testing.T) {
	metrics := NewMetrics()
	h := NewMux(Config{AuthMode: "token", Token: "dev-token", Metrics: metrics}, openTestStore(t))
	versionReq := httptest.NewRequest(http.MethodGet, "/v1/version", nil)
	h.ServeHTTP(httptest.NewRecorder(), versionReq)
	metrics.ObserveGRPC("/cashflux.v1.SyncService/ListWorkspaces", "OK", 2*time.Millisecond)
	metrics.ObserveStreamDuration("/cashflux.v1.SyncService/WatchWorkspaces", "OK", 3*time.Millisecond)
	req := httptest.NewRequest(http.MethodGet, "/metrics", nil)
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated metrics status = %d, want 401", rr.Code)
	}
	assertHTTPErrorReason(t, rr, ErrorReasonUnauthenticated)

	req = httptest.NewRequest(http.MethodGet, "/metrics", nil)
	req.Header.Set("Authorization", "Bearer dev-token")
	rr = httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("metrics status = %d body %q", rr.Code, rr.Body.String())
	}
	if got := rr.Header().Get("Content-Type"); got != "text/plain; version=0.0.4" {
		t.Fatalf("metrics content-type = %q", got)
	}
	if !strings.Contains(rr.Body.String(), "cashflux_server_up 1") {
		t.Fatalf("metrics body = %q", rr.Body.String())
	}
	for _, want := range []string{
		`cashflux_http_requests_total{route="/v1/version",status="200"} 1`,
		`cashflux_http_request_duration_seconds_bucket{route="/v1/version",status="200",le="+Inf"} 1`,
		`cashflux_grpc_requests_total{method="/cashflux.v1.SyncService/ListWorkspaces",status="OK"} 1`,
		`cashflux_grpc_stream_duration_seconds_sum{method="/cashflux.v1.SyncService/WatchWorkspaces",status="OK"} 0.003000`,
	} {
		if !strings.Contains(rr.Body.String(), want) {
			t.Fatalf("metrics body missing %q in %q", want, rr.Body.String())
		}
	}
}

// TestMetricsEndpointRequiresOperator locks in that /metrics is operator-only:
// a regular authenticated (non-admin, non-static-token) Cloud user is denied,
// while an admin user is served. Prometheus internals must not leak to tenants.
func TestMetricsEndpointRequiresOperator(t *testing.T) {
	cfg := Config{AuthMode: "oauth", MasterKey: "0123456789abcdef0123456789abcdef", AdminUserIDs: []string{"github:admin"}, Metrics: NewMetrics()}
	h := NewMux(cfg, openTestStore(t))
	now := time.Now().UTC()

	userToken, err := issueSessionToken(cfg, "github:1", "access", time.Hour, now)
	if err != nil {
		t.Fatalf("issue user token: %v", err)
	}
	req := httptest.NewRequest(http.MethodGet, "/metrics", nil)
	req.Header.Set("Authorization", "Bearer "+userToken)
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != http.StatusForbidden {
		t.Fatalf("non-operator metrics status = %d, want 403", rr.Code)
	}
	assertHTTPErrorReason(t, rr, ErrorReasonPermissionDenied)

	adminToken, err := issueSessionToken(cfg, "github:admin", "access", time.Hour, now)
	if err != nil {
		t.Fatalf("issue admin token: %v", err)
	}
	req = httptest.NewRequest(http.MethodGet, "/metrics", nil)
	req.Header.Set("Authorization", "Bearer "+adminToken)
	rr = httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("admin metrics status = %d body %q", rr.Code, rr.Body.String())
	}
}

// TestAuditEndpointIsolatesByActor locks in tenant isolation on /v1/audit: an
// operator/admin sees the GLOBAL log (all actor_ids), but a regular Cloud user
// sees ONLY their own actor-scoped events — the endpoint used to return the whole
// cross-tenant log to any authenticated bearer.
func TestAuditEndpointIsolatesByActor(t *testing.T) {
	store := openTestStore(t)
	for _, actor := range []string{"github:1", "github:2", "github:1"} {
		if _, err := store.AppendAuditEvent(AuditEvent{
			Timestamp: time.Date(2026, time.July, 18, 0, 0, 0, 0, time.UTC),
			ActorID:   actor, Action: "workspace.put", TargetType: "workspace", TargetID: "w",
		}); err != nil {
			t.Fatalf("AppendAuditEvent: %v", err)
		}
	}
	cfg := Config{AuthMode: "oauth", MasterKey: "0123456789abcdef0123456789abcdef", AdminUserIDs: []string{"github:admin"}, AppOrigin: "http://127.0.0.1:8080"}
	h := NewMux(cfg, store)
	now := time.Now().UTC()

	countEvents := func(token string) (int, map[string]int) {
		req := httptest.NewRequest(http.MethodGet, "/v1/audit", nil)
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Origin", "http://127.0.0.1:8080")
		rr := httptest.NewRecorder()
		h.ServeHTTP(rr, req)
		if rr.Code != http.StatusOK {
			t.Fatalf("audit status = %d body %q", rr.Code, rr.Body.String())
		}
		byActor := map[string]int{}
		total := 0
		dec := json.NewDecoder(strings.NewReader(rr.Body.String()))
		for {
			var ev AuditEvent
			if err := dec.Decode(&ev); err != nil {
				break
			}
			byActor[ev.ActorID]++
			total++
		}
		return total, byActor
	}

	userToken, err := issueSessionToken(cfg, "github:1", "access", time.Hour, now)
	if err != nil {
		t.Fatalf("issue user token: %v", err)
	}
	total, byActor := countEvents(userToken)
	if total != 2 || byActor["github:1"] != 2 || byActor["github:2"] != 0 {
		t.Fatalf("non-operator audit = %d events by-actor %v, want only own 2", total, byActor)
	}

	adminToken, err := issueSessionToken(cfg, "github:admin", "access", time.Hour, now)
	if err != nil {
		t.Fatalf("issue admin token: %v", err)
	}
	total, byActor = countEvents(adminToken)
	if total != 3 || byActor["github:1"] != 2 || byActor["github:2"] != 1 {
		t.Fatalf("admin audit = %d events by-actor %v, want global 3", total, byActor)
	}
}

func TestAuditEndpointStreamsNDJSON(t *testing.T) {
	store := openTestStore(t)
	event, err := store.AppendAuditEvent(AuditEvent{
		Timestamp:  time.Date(2026, time.June, 19, 2, 15, 0, 0, time.UTC),
		ActorID:    "token:abc",
		Action:     "workspace.put",
		TargetType: "workspace",
		TargetID:   "w1",
		RequestID:  "req-audit",
	})
	if err != nil {
		t.Fatalf("AppendAuditEvent: %v", err)
	}
	h := NewMux(Config{AuthMode: "token", Token: "dev-token", AppOrigin: "http://127.0.0.1:8080"}, store)
	req := httptest.NewRequest(http.MethodGet, "/v1/audit", nil)
	req.Header.Set("Authorization", "Bearer dev-token")
	req.Header.Set("Origin", "http://127.0.0.1:8080")
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("audit status = %d body %q", rr.Code, rr.Body.String())
	}
	if rr.Header().Get("Content-Type") != "application/x-ndjson" {
		t.Fatalf("audit content-type = %q", rr.Header().Get("Content-Type"))
	}
	var got AuditEvent
	if err := json.NewDecoder(strings.NewReader(rr.Body.String())).Decode(&got); err != nil {
		t.Fatalf("decode audit ndjson: %v", err)
	}
	if got.ID != event.ID || got.Action != "workspace.put" || got.Hash == "" {
		t.Fatalf("audit event = %+v, want %+v", got, event)
	}

	req = httptest.NewRequest(http.MethodGet, "/v1/audit", nil)
	rr = httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != http.StatusUnauthorized {
		t.Fatalf("unauthorized audit status = %d, want 401", rr.Code)
	}
	assertHTTPErrorReason(t, rr, ErrorReasonUnauthenticated)
}

func TestAdminUsageEndpointIsReadOnlyAndScopedToAuthenticatedUser(t *testing.T) {
	store := openTestStore(t)
	day := time.Date(2026, time.June, 19, 0, 0, 0, 0, time.UTC)
	user := authUserFromToken("dev-token")
	other := authUserFromToken("other-token")
	if err := store.UpsertUser(User{ID: user.ID, Provider: "token", Subject: user.ID, CreatedAt: day}); err != nil {
		t.Fatalf("upsert user: %v", err)
	}
	if err := store.UpsertUser(User{ID: other.ID, Provider: "token", Subject: other.ID, CreatedAt: day}); err != nil {
		t.Fatalf("upsert other user: %v", err)
	}
	if _, err := store.AddUsage(user.ID, day, 3, 90); err != nil {
		t.Fatalf("add user usage: %v", err)
	}
	if _, err := store.AddUsage(other.ID, day, 99, 9999); err != nil {
		t.Fatalf("add other usage: %v", err)
	}
	h := NewMux(Config{AuthMode: "token", Token: "dev-token", AppOrigin: "http://127.0.0.1:8080"}, store)

	req := httptest.NewRequest(http.MethodGet, "/v1/admin/usage?day=2026-06-19&userId="+other.ID, nil)
	req.Header.Set("Origin", "http://127.0.0.1:8080")
	req.Header.Set("Authorization", "Bearer dev-token")
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("usage status = %d body %q", rr.Code, rr.Body.String())
	}
	var body AdminUsageResponse
	if err := json.Unmarshal(rr.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode usage: %v", err)
	}
	if body.UserID != user.ID || body.Day != "2026-06-19" || body.Requests != 3 || body.Tokens != 90 {
		t.Fatalf("usage body = %+v, want only authenticated user's usage", body)
	}
	if body.UserID == other.ID || body.Requests == 99 || body.Tokens == 9999 {
		t.Fatalf("usage leaked other user: %+v", body)
	}

	req = httptest.NewRequest(http.MethodGet, "/v1/admin/usage?day=2026-06-19", nil)
	rr = httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != http.StatusUnauthorized {
		t.Fatalf("unauthorized usage status = %d, want 401", rr.Code)
	}

	req = httptest.NewRequest(http.MethodGet, "/v1/admin/usage?day=2026-99-99", nil)
	req.Header.Set("Authorization", "Bearer dev-token")
	rr = httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != http.StatusBadRequest {
		t.Fatalf("bad day status = %d, want 400", rr.Code)
	}
}

func TestMaxInFlightMiddlewareRejectsWhenBusy(t *testing.T) {
	entered := make(chan struct{})
	release := make(chan struct{})
	h := maxInFlightMiddleware(1, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		entered <- struct{}{}
		<-release
		w.WriteHeader(http.StatusNoContent)
	}))
	go h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/slow", nil))
	<-entered
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/second", nil))
	close(release)
	if rr.Code != http.StatusServiceUnavailable {
		t.Fatalf("busy status = %d, want 503", rr.Code)
	}
	assertHTTPErrorReason(t, rr, ErrorReasonServerUnavailable)
}

func TestRateLimitMiddlewareRejectsAfterLimit(t *testing.T) {
	var hits int
	h := rateLimitMiddleware(2, Config{}, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits++
		w.WriteHeader(http.StatusNoContent)
	}))
	for i := 0; i < 2; i++ {
		req := httptest.NewRequest(http.MethodGet, "/limited", nil)
		req.RemoteAddr = "198.51.100.8:1234"
		rr := httptest.NewRecorder()
		h.ServeHTTP(rr, req)
		if rr.Code != http.StatusNoContent {
			t.Fatalf("request %d status = %d, want 204", i+1, rr.Code)
		}
	}
	req := httptest.NewRequest(http.MethodGet, "/limited", nil)
	req.RemoteAddr = "198.51.100.8:4567"
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != http.StatusTooManyRequests {
		t.Fatalf("limited status = %d, want 429", rr.Code)
	}
	assertHTTPErrorReason(t, rr, ErrorReasonRateLimited)
	if got := rr.Header().Get("Retry-After"); got != "60" {
		t.Fatalf("retry-after = %q, want 60", got)
	}

	req = httptest.NewRequest(http.MethodGet, "/limited", nil)
	req.RemoteAddr = "198.51.100.9:1234"
	rr = httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != http.StatusNoContent {
		t.Fatalf("other client status = %d, want 204", rr.Code)
	}
	if hits != 3 {
		t.Fatalf("handler hits = %d, want 3", hits)
	}
}

// TestRateLimitMiddlewareIgnoresUntrustedForwardedClient locks in the fix for the
// X-Forwarded-For spoofing bypass: when no trusted proxy is configured (the default),
// the limiter MUST key on the real socket peer (RemoteAddr) and ignore the
// attacker-supplied X-Forwarded-For header. Otherwise a client could rotate spoofed
// forwarded values to mint unlimited fresh buckets and never get limited.
func TestRateLimitMiddlewareIgnoresUntrustedForwardedClient(t *testing.T) {
	var hits int
	h := rateLimitMiddleware(1, Config{}, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits++
		w.WriteHeader(http.StatusNoContent)
	}))
	// Same real peer, but a different spoofed X-Forwarded-For each time. The spoof must
	// NOT create separate buckets, so the second request is limited on the peer IP.
	first := httptest.NewRequest(http.MethodGet, "/limited", nil)
	first.RemoteAddr = "198.51.100.1:1234"
	first.Header.Set("X-Forwarded-For", "203.0.113.7")
	if rr := httptest.NewRecorder(); func() int { h.ServeHTTP(rr, first); return rr.Code }() != http.StatusNoContent {
		t.Fatalf("first request was not allowed")
	}
	second := httptest.NewRequest(http.MethodGet, "/limited", nil)
	second.RemoteAddr = "198.51.100.1:9999" // same host, different source port
	second.Header.Set("X-Forwarded-For", "203.0.113.8, 10.0.0.1")
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, second)
	if rr.Code != http.StatusTooManyRequests {
		t.Fatalf("spoofed-XFF second request status = %d, want 429 (peer-keyed, spoof ignored)", rr.Code)
	}
	assertHTTPErrorReason(t, rr, ErrorReasonRateLimited)

	// A genuinely different peer is a different bucket and is allowed.
	third := httptest.NewRequest(http.MethodGet, "/limited", nil)
	third.RemoteAddr = "198.51.100.2:1234"
	third.Header.Set("X-Forwarded-For", "203.0.113.7") // same spoof as the first request
	if rr := httptest.NewRecorder(); func() int { h.ServeHTTP(rr, third); return rr.Code }() != http.StatusNoContent {
		t.Fatalf("distinct peer was limited despite sharing a spoofed XFF")
	}
	if hits != 2 {
		t.Fatalf("handler hits = %d, want 2", hits)
	}
}

// TestRateLimitMiddlewareHonorsTrustedProxyForwardedClient verifies the intended
// reverse-proxy deployment: when the direct peer IS a configured trusted proxy, the
// limiter keys on the forwarded client address so two different real clients arriving
// through the same proxy get independent buckets, and one client's flood does not
// limit the other.
func TestRateLimitMiddlewareHonorsTrustedProxyForwardedClient(t *testing.T) {
	_, proxyNet, err := net.ParseCIDR("10.0.0.0/8")
	if err != nil {
		t.Fatalf("parse cidr: %v", err)
	}
	cfg := Config{TrustedProxies: []*net.IPNet{proxyNet}}
	var hits int
	h := rateLimitMiddleware(1, cfg, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits++
		w.WriteHeader(http.StatusNoContent)
	}))
	// Client A through the trusted proxy: allowed once, limited on the second.
	send := func(xff string) int {
		req := httptest.NewRequest(http.MethodGet, "/limited", nil)
		req.RemoteAddr = "10.1.2.3:4567" // trusted proxy peer
		req.Header.Set("X-Forwarded-For", xff)
		rr := httptest.NewRecorder()
		h.ServeHTTP(rr, req)
		return rr.Code
	}
	if code := send("203.0.113.7"); code != http.StatusNoContent {
		t.Fatalf("client A first status = %d, want 204", code)
	}
	if code := send("203.0.113.7, 10.1.2.3"); code != http.StatusTooManyRequests {
		t.Fatalf("client A second status = %d, want 429 (trusted XFF honored)", code)
	}
	// A different real client through the same proxy is a separate bucket → allowed.
	if code := send("203.0.113.8"); code != http.StatusNoContent {
		t.Fatalf("client B status = %d, want 204 (independent bucket)", code)
	}
	if hits != 2 {
		t.Fatalf("handler hits = %d, want 2", hits)
	}
}

func TestUserRateLimitMiddlewareRejectsAfterLimit(t *testing.T) {
	cfg := Config{AuthMode: "oauth", MasterKey: "0123456789abcdef0123456789abcdef"}
	now := time.Now().UTC()
	userA, err := issueSessionToken(cfg, "github:1", "access", time.Hour, now)
	if err != nil {
		t.Fatalf("issue user A token: %v", err)
	}
	userB, err := issueSessionToken(cfg, "github:2", "access", time.Hour, now)
	if err != nil {
		t.Fatalf("issue user B token: %v", err)
	}
	var hits int
	h := userRateLimitMiddleware(1, cfg, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits++
		w.WriteHeader(http.StatusNoContent)
	}))

	req := httptest.NewRequest(http.MethodGet, "/limited", nil)
	req.RemoteAddr = "198.51.100.1:1234"
	req.Header.Set("Authorization", "Bearer "+userA)
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != http.StatusNoContent {
		t.Fatalf("first user request status = %d, want 204", rr.Code)
	}

	req = httptest.NewRequest(http.MethodGet, "/limited", nil)
	req.RemoteAddr = "198.51.100.2:1234"
	req.Header.Set("Authorization", "Bearer "+userA)
	rr = httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != http.StatusTooManyRequests {
		t.Fatalf("limited user status = %d, want 429", rr.Code)
	}
	assertHTTPErrorReason(t, rr, ErrorReasonRateLimited)
	if got := rr.Header().Get("Retry-After"); got != "60" {
		t.Fatalf("retry-after = %q, want 60", got)
	}

	req = httptest.NewRequest(http.MethodGet, "/limited", nil)
	req.RemoteAddr = "198.51.100.3:1234"
	req.Header.Set("Authorization", "Bearer "+userB)
	rr = httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != http.StatusNoContent {
		t.Fatalf("other user status = %d, want 204", rr.Code)
	}
	if hits != 2 {
		t.Fatalf("handler hits = %d, want 2", hits)
	}
}

func TestAuthRateLimitMiddlewareRejectsAfterLimit(t *testing.T) {
	h := authRateLimitMiddleware(1, Config{})(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	req := httptest.NewRequest(http.MethodGet, "/v1/auth/github", nil)
	req.RemoteAddr = "198.51.100.55:1234"
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != http.StatusNoContent {
		t.Fatalf("first auth request status = %d, want 204", rr.Code)
	}

	req = httptest.NewRequest(http.MethodGet, "/v1/auth/github", nil)
	req.RemoteAddr = "198.51.100.55:5678"
	rr = httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != http.StatusTooManyRequests {
		t.Fatalf("limited auth status = %d, want 429", rr.Code)
	}
	if got := rr.Header().Get("Retry-After"); got != "60" {
		t.Fatalf("retry-after = %q, want 60", got)
	}
	assertHTTPErrorReason(t, rr, ErrorReasonRateLimited)
}

func TestOAuthStartRedirectsWithPKCEState(t *testing.T) {
	store := openTestStore(t)
	cfg := Config{
		AuthMode: "oauth",
		OAuthProviders: map[string]OAuthProviderConfig{
			"github": {
				ClientID:     "github-id",
				ClientSecret: "github-secret",
				RedirectURL:  "http://127.0.0.1:8081/v1/auth/github/callback",
			},
		},
	}
	h := NewMux(cfg, store)
	req := httptest.NewRequest(http.MethodGet, "/v1/auth/github", nil)
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != http.StatusFound {
		t.Fatalf("oauth start status = %d body %q", rr.Code, rr.Body.String())
	}
	loc, err := url.Parse(rr.Header().Get("Location"))
	if err != nil {
		t.Fatalf("parse redirect: %v", err)
	}
	if loc.Scheme != "https" || loc.Host != "github.com" || loc.Path != "/login/oauth/authorize" {
		t.Fatalf("redirect location = %s", loc.String())
	}
	q := loc.Query()
	if q.Get("client_id") != "github-id" || q.Get("redirect_uri") != "http://127.0.0.1:8081/v1/auth/github/callback" {
		t.Fatalf("redirect query = %s", loc.RawQuery)
	}
	if q.Get("response_type") != "code" || q.Get("code_challenge_method") != "S256" || q.Get("code_challenge") == "" || q.Get("state") == "" {
		t.Fatalf("missing pkce/state query = %s", loc.RawQuery)
	}
	cookies := rr.Result().Cookies()
	if len(cookies) != 1 || cookies[0].Name != oauthStateCookie || !cookies[0].HttpOnly || cookies[0].SameSite != http.SameSiteLaxMode {
		t.Fatalf("oauth cookies = %+v", cookies)
	}
	if !strings.HasPrefix(cookies[0].Value, q.Get("state")+".") {
		t.Fatalf("state cookie value does not match redirect state")
	}
	if parsed, ok := parseOAuthStateCookie(cookies[0].Value); !ok || parsed.Nonce == "" {
		t.Fatalf("state cookie missing nonce: %q", cookies[0].Value)
	}
}

func TestOAuthStartAddsGoogleNonce(t *testing.T) {
	h := NewMux(Config{AuthMode: "oauth", OAuthProviders: map[string]OAuthProviderConfig{
		"google": {
			ClientID:     "google-id",
			ClientSecret: "google-secret",
			RedirectURL:  "http://127.0.0.1:8081/v1/auth/google/callback",
		},
	}}, openTestStore(t))
	req := httptest.NewRequest(http.MethodGet, "/v1/auth/google", nil)
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != http.StatusFound {
		t.Fatalf("oauth start status = %d body %q", rr.Code, rr.Body.String())
	}
	loc, err := url.Parse(rr.Header().Get("Location"))
	if err != nil {
		t.Fatalf("parse redirect: %v", err)
	}
	q := loc.Query()
	if q.Get("nonce") == "" {
		t.Fatalf("google redirect missing nonce: %s", loc.RawQuery)
	}
	cookies := rr.Result().Cookies()
	if len(cookies) != 1 {
		t.Fatalf("oauth cookies = %+v", cookies)
	}
	parsed, ok := parseOAuthStateCookie(cookies[0].Value)
	if !ok || parsed.Nonce != q.Get("nonce") {
		t.Fatalf("nonce cookie/query mismatch cookie=%q query=%q", cookies[0].Value, q.Get("nonce"))
	}
}

func TestOAuthStartRejectsUnconfiguredProvider(t *testing.T) {
	h := NewMux(Config{AuthMode: "oauth", OAuthProviders: map[string]OAuthProviderConfig{
		"github": {ClientID: "id", ClientSecret: "secret", RedirectURL: "http://127.0.0.1/v1/auth/github/callback"},
	}}, openTestStore(t))
	req := httptest.NewRequest(http.MethodGet, "/v1/auth/google", nil)
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != http.StatusNotFound {
		t.Fatalf("unconfigured provider status = %d, want 404", rr.Code)
	}
	assertHTTPErrorReason(t, rr, ErrorReasonNotFound)
}

func TestOAuthCallbackIssuesSessionAndRefreshLogout(t *testing.T) {
	store := openTestStore(t)
	var sawVerifier bool
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/token":
			if err := r.ParseForm(); err != nil {
				t.Fatalf("ParseForm: %v", err)
			}
			if r.Form.Get("code") != "oauth-code" || r.Form.Get("code_verifier") != "verifier-123" {
				t.Fatalf("token form = %v", r.Form)
			}
			sawVerifier = true
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"access_token":"provider-token","token_type":"bearer"}`))
		case "/user":
			if r.Header.Get("Authorization") != "Bearer provider-token" {
				t.Fatalf("user authorization = %q", r.Header.Get("Authorization"))
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"id":42,"email":"alice@example.com"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer provider.Close()

	cfg := Config{
		AuthMode:  "oauth",
		AppOrigin: "http://127.0.0.1:8080",
		MasterKey: "0123456789abcdef0123456789abcdef",
		OAuthProviders: map[string]OAuthProviderConfig{
			"github": {
				ClientID:     "github-id",
				ClientSecret: "github-secret",
				RedirectURL:  "http://127.0.0.1:8081/v1/auth/github/callback",
				TokenURL:     provider.URL + "/token",
				UserURL:      provider.URL + "/user",
			},
		},
	}
	h := NewMux(cfg, store)
	req := httptest.NewRequest(http.MethodGet, "/v1/auth/github/callback?code=oauth-code&state=state-123", nil)
	req.AddCookie(&http.Cookie{Name: oauthStateCookie, Value: "state-123.verifier-123.nonce-123"})
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("callback status = %d body %q", rr.Code, rr.Body.String())
	}
	if !sawVerifier {
		t.Fatal("token exchange did not receive PKCE verifier")
	}
	var body oauthSessionResponse
	if err := json.Unmarshal(rr.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode callback: %v", err)
	}
	if body.TokenType != "Bearer" || body.AccessToken == "" || body.UserID != "github:42" {
		t.Fatalf("callback body = %+v", body)
	}
	if _, ok := authUserForToken(body.AccessToken, cfg, nil); !ok {
		t.Fatal("issued access token did not authenticate")
	}
	if _, ok, err := store.GetUserByID("github:42"); err != nil || !ok {
		t.Fatalf("stored oauth user = %v/%v", ok, err)
	}
	var refreshCookie *http.Cookie
	var csrfCookie *http.Cookie
	var deviceCookie *http.Cookie
	for _, cookie := range rr.Result().Cookies() {
		if cookie.Name == sessionRefreshCookie {
			refreshCookie = cookie
		}
		if cookie.Name == sessionCSRFCookie {
			csrfCookie = cookie
		}
		if cookie.Name == sessionDeviceBindingCookie {
			deviceCookie = cookie
		}
	}
	if refreshCookie == nil || !refreshCookie.HttpOnly || refreshCookie.SameSite != http.SameSiteStrictMode {
		t.Fatalf("refresh cookie = %+v", refreshCookie)
	}
	if csrfCookie == nil || csrfCookie.HttpOnly || csrfCookie.SameSite != http.SameSiteStrictMode {
		t.Fatalf("csrf cookie = %+v", csrfCookie)
	}
	if deviceCookie == nil || !deviceCookie.HttpOnly || deviceCookie.SameSite != http.SameSiteStrictMode {
		t.Fatalf("device binding cookie = %+v", deviceCookie)
	}
	if rr.Header().Get(sessionCSRFHeader) == "" {
		t.Fatal("callback csrf header missing")
	}

	refreshReq := httptest.NewRequest(http.MethodPost, "/v1/auth/refresh", nil)
	refreshReq.Header.Set("Origin", "http://127.0.0.1:8080")
	refreshReq.AddCookie(refreshCookie)
	refreshRR := httptest.NewRecorder()
	h.ServeHTTP(refreshRR, refreshReq)
	if refreshRR.Code != http.StatusForbidden {
		t.Fatalf("refresh without csrf status = %d, want 403", refreshRR.Code)
	}
	assertHTTPErrorReason(t, refreshRR, ErrorReasonPermissionDenied)

	refreshHandler := handleOAuthRefresh(cfg, store)
	refreshReq = httptest.NewRequest(http.MethodPost, "/v1/auth/refresh", nil)
	refreshReq.Header.Set("Origin", "http://127.0.0.1:8080")
	refreshReq.Header.Set(sessionCSRFHeader, csrfCookie.Value)
	refreshReq.AddCookie(refreshCookie)
	refreshReq.AddCookie(csrfCookie)
	refreshReq.AddCookie(deviceCookie)
	refreshRR = httptest.NewRecorder()
	refreshHandler.ServeHTTP(refreshRR, refreshReq)
	if refreshRR.Code != http.StatusOK {
		t.Fatalf("refresh status = %d body %q", refreshRR.Code, refreshRR.Body.String())
	}
	var refreshed oauthSessionResponse
	if err := json.Unmarshal(refreshRR.Body.Bytes(), &refreshed); err != nil {
		t.Fatalf("decode refresh: %v", err)
	}
	if refreshed.AccessToken == "" || refreshed.UserID != "github:42" {
		t.Fatalf("refresh body = %+v", refreshed)
	}
	oldRefreshCookie := refreshCookie
	for _, cookie := range refreshRR.Result().Cookies() {
		if cookie.Name == sessionRefreshCookie {
			refreshCookie = cookie
		}
		if cookie.Name == sessionCSRFCookie {
			csrfCookie = cookie
		}
	}
	if oldRefreshCookie.Value == refreshCookie.Value {
		t.Fatal("refresh token was not rotated")
	}

	reuseReq := httptest.NewRequest(http.MethodPost, "/v1/auth/refresh", nil)
	reuseReq.Header.Set("Origin", "http://127.0.0.1:8080")
	reuseReq.Header.Set(sessionCSRFHeader, csrfCookie.Value)
	reuseReq.AddCookie(oldRefreshCookie)
	reuseReq.AddCookie(csrfCookie)
	reuseReq.AddCookie(deviceCookie)
	reuseRR := httptest.NewRecorder()
	refreshHandler.ServeHTTP(reuseRR, reuseReq)
	if reuseRR.Code != http.StatusOK {
		t.Fatalf("reused refresh status = %d body %q", reuseRR.Code, reuseRR.Body.String())
	}
	var reused oauthSessionResponse
	if err := json.Unmarshal(reuseRR.Body.Bytes(), &reused); err != nil {
		t.Fatalf("decode reused refresh: %v", err)
	}
	reusedRefresh := refreshCookieFromResponse(t, reuseRR)
	if reused.AccessToken == refreshed.AccessToken || reused.UserID != refreshed.UserID || reusedRefresh.Value != refreshCookie.Value {
		t.Fatalf("grace retry response access_equal=%v user_equal=%v refresh_equal=%v; want fresh access and same user/successor refresh", reused.AccessToken == refreshed.AccessToken, reused.UserID == refreshed.UserID, reusedRefresh.Value == refreshCookie.Value)
	}
	for _, cookie := range reuseRR.Result().Cookies() {
		if cookie.Name == sessionCSRFCookie {
			csrfCookie = cookie
		}
	}

	logoutReq := httptest.NewRequest(http.MethodPost, "/v1/auth/logout", nil)
	logoutReq.Header.Set("Origin", "http://127.0.0.1:8080")
	logoutReq.Header.Set(sessionCSRFHeader, csrfCookie.Value)
	logoutReq.AddCookie(refreshCookie)
	logoutReq.AddCookie(csrfCookie)
	logoutRR := httptest.NewRecorder()
	h.ServeHTTP(logoutRR, logoutReq)
	if logoutRR.Code != http.StatusNoContent {
		t.Fatalf("logout status = %d", logoutRR.Code)
	}
	postLogoutReuse := oauthRefreshRequest(t, refreshHandler, oldRefreshCookie.Value, csrfCookie, deviceCookie)
	if postLogoutReuse.Code != http.StatusUnauthorized {
		t.Fatalf("logged-out refresh reuse status = %d body %q, want 401", postLogoutReuse.Code, postLogoutReuse.Body.String())
	}
	assertHTTPErrorReason(t, postLogoutReuse, ErrorReasonUnauthenticated)
}

func TestOAuthRefreshReuseAfterGraceRevokesFamily(t *testing.T) {
	store := openTestStore(t)
	now := time.Now().UTC()
	cfg := Config{AuthMode: "oauth", AppOrigin: "http://127.0.0.1:8080", MasterKey: "0123456789abcdef0123456789abcdef"}
	if err := store.UpsertUser(User{ID: "github:late-refresh", Provider: "github", Subject: "late-refresh", CreatedAt: now}); err != nil {
		t.Fatalf("UpsertUser: %v", err)
	}
	_, originalRefresh, err := issueStoredSessionPair(cfg, store, "github:late-refresh", now, "", "test device")
	if err != nil {
		t.Fatalf("issueStoredSessionPair: %v", err)
	}
	csrfRecorder := httptest.NewRecorder()
	csrf, err := setCSRFCookie(csrfRecorder, false, now.Add(sessionRefreshTTL))
	if err != nil {
		t.Fatalf("setCSRFCookie: %v", err)
	}
	csrfCookie := &http.Cookie{Name: sessionCSRFCookie, Value: csrf}
	handler := handleOAuthRefresh(cfg, store)
	first := oauthRefreshRequest(t, handler, originalRefresh, csrfCookie)
	if first.Code != http.StatusOK {
		t.Fatalf("first refresh status = %d body %q", first.Code, first.Body.String())
	}
	successor := refreshCookieFromResponse(t, first)
	claims, ok := verifySessionClaims(cfg, originalRefresh, "refresh", time.Now().UTC())
	if !ok {
		t.Fatal("original refresh token did not verify")
	}
	if _, err := store.db.Exec(`UPDATE refresh_tokens SET used_at = ? WHERE jti = ?`, formatTime(time.Now().UTC().Add(-31*time.Second)), claims.JTI); err != nil {
		t.Fatalf("age consumed token past grace window: %v", err)
	}
	lateReuse := oauthRefreshRequest(t, handler, originalRefresh, csrfCookie)
	if lateReuse.Code != http.StatusUnauthorized {
		t.Fatalf("late reuse status = %d body %q, want 401", lateReuse.Code, lateReuse.Body.String())
	}
	assertHTTPErrorReason(t, lateReuse, ErrorReasonUnauthenticated)
	useSuccessor := oauthRefreshRequest(t, handler, successor.Value, csrfCookie)
	if useSuccessor.Code != http.StatusUnauthorized {
		t.Fatalf("successor after late reuse status = %d body %q, want 401", useSuccessor.Code, useSuccessor.Body.String())
	}
}

func TestOAuthStartAndCallbackSupportPopupReturnTo(t *testing.T) {
	store := openTestStore(t)
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/authorize":
			http.Redirect(w, r, "/done", http.StatusFound)
		case "/token":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"access_token":"provider-token","token_type":"bearer"}`))
		case "/user":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"id":42,"email":"alice@example.com"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer provider.Close()

	cfg := Config{
		AuthMode:  "oauth",
		AppOrigin: "https://cashflux.example",
		MasterKey: "0123456789abcdef0123456789abcdef",
		OAuthProviders: map[string]OAuthProviderConfig{
			"github": {
				ClientID:     "github-id",
				ClientSecret: "github-secret",
				RedirectURL:  "https://cashflux.example/v1/auth/github/callback",
				AuthURL:      provider.URL + "/authorize",
				TokenURL:     provider.URL + "/token",
				UserURL:      provider.URL + "/user",
			},
		},
	}
	h := NewMux(cfg, store)
	startReq := httptest.NewRequest(http.MethodGet, "https://cashflux.example/v1/auth/github?returnTo=https%3A%2F%2Fcashflux.example%2Fsettings", nil)
	startRR := httptest.NewRecorder()
	h.ServeHTTP(startRR, startReq)
	if startRR.Code != http.StatusFound {
		t.Fatalf("start status = %d", startRR.Code)
	}
	var stateCookie *http.Cookie
	for _, cookie := range startRR.Result().Cookies() {
		if cookie.Name == oauthStateCookie {
			stateCookie = cookie
		}
	}
	if stateCookie == nil {
		t.Fatal("oauth state cookie missing")
	}
	state, _, ok := strings.Cut(stateCookie.Value, ".")
	if !ok || state == "" {
		t.Fatalf("state cookie = %q", stateCookie.Value)
	}

	callbackReq := httptest.NewRequest(http.MethodGet, "https://cashflux.example/v1/auth/github/callback?code=oauth-code&state="+url.QueryEscape(state), nil)
	callbackReq.AddCookie(stateCookie)
	callbackRR := httptest.NewRecorder()
	h.ServeHTTP(callbackRR, callbackReq)
	if callbackRR.Code != http.StatusOK {
		t.Fatalf("callback status = %d body %q", callbackRR.Code, callbackRR.Body.String())
	}
	body := callbackRR.Body.String()
	if !strings.Contains(callbackRR.Header().Get("Content-Type"), "text/html") ||
		!strings.Contains(body, "cashflux.oauth") ||
		!strings.Contains(body, "https://cashflux.example") {
		t.Fatalf("popup callback content-type/body = %q/%q", callbackRR.Header().Get("Content-Type"), body)
	}
}

func TestOAuthLogoutAllRevokesEveryUserRefreshSession(t *testing.T) {
	store := openTestStore(t)
	now := time.Now().UTC()
	cfg := Config{
		AuthMode:  "oauth",
		AppOrigin: "http://127.0.0.1:8080",
		MasterKey: "0123456789abcdef0123456789abcdef",
	}
	if err := store.UpsertUser(User{ID: "github:42", Provider: "github", Subject: "42", CreatedAt: now}); err != nil {
		t.Fatalf("UpsertUser: %v", err)
	}
	access, _, err := issueStoredSessionPair(cfg, store, "github:42", now, "", "")
	if err != nil {
		t.Fatalf("issue first session: %v", err)
	}
	_, otherRefresh, err := issueStoredSessionPair(cfg, store, "github:42", now, "", "")
	if err != nil {
		t.Fatalf("issue second session: %v", err)
	}
	csrfRR := httptest.NewRecorder()
	csrf, err := setCSRFCookie(csrfRR, false, now.Add(sessionRefreshTTL))
	if err != nil {
		t.Fatalf("set csrf: %v", err)
	}
	var csrfCookie *http.Cookie
	for _, cookie := range csrfRR.Result().Cookies() {
		if cookie.Name == sessionCSRFCookie {
			csrfCookie = cookie
		}
	}
	if csrfCookie == nil {
		t.Fatal("csrf cookie missing")
	}

	h := NewMux(cfg, store)
	logoutReq := httptest.NewRequest(http.MethodPost, "/v1/auth/logout-all", nil)
	logoutReq.Header.Set("Origin", "http://127.0.0.1:8080")
	logoutReq.Header.Set("Authorization", "Bearer "+access)
	logoutReq.Header.Set(sessionCSRFHeader, csrf)
	logoutReq.AddCookie(csrfCookie)
	logoutRR := httptest.NewRecorder()
	h.ServeHTTP(logoutRR, logoutReq)
	if logoutRR.Code != http.StatusNoContent {
		t.Fatalf("logout-all status = %d body %q", logoutRR.Code, logoutRR.Body.String())
	}

	refreshReq := httptest.NewRequest(http.MethodPost, "/v1/auth/refresh", nil)
	refreshReq.Header.Set("Origin", "http://127.0.0.1:8080")
	refreshReq.Header.Set(sessionCSRFHeader, csrf)
	refreshReq.AddCookie(csrfCookie)
	refreshReq.AddCookie(&http.Cookie{Name: sessionRefreshCookie, Value: otherRefresh})
	refreshRR := httptest.NewRecorder()
	h.ServeHTTP(refreshRR, refreshReq)
	if refreshRR.Code != http.StatusUnauthorized {
		t.Fatalf("refresh after logout-all status = %d body %q", refreshRR.Code, refreshRR.Body.String())
	}
	assertHTTPErrorReason(t, refreshRR, ErrorReasonUnauthenticated)
	events, err := store.ListAuditEvents(0, 10)
	if err != nil {
		t.Fatalf("ListAuditEvents: %v", err)
	}
	var sawLogoutAll bool
	for _, event := range events {
		if event.Action == "auth.logout_all" && event.ActorID == "github:42" {
			sawLogoutAll = true
		}
	}
	if !sawLogoutAll {
		t.Fatalf("audit events = %+v", events)
	}
}

func TestOAuthSessionListAndRevokeFamily(t *testing.T) {
	store := openTestStore(t)
	now := time.Now().UTC()
	cfg := Config{
		AuthMode:  "oauth",
		AppOrigin: "http://127.0.0.1:8080",
		MasterKey: "0123456789abcdef0123456789abcdef",
	}
	for _, user := range []User{
		{ID: "github:42", Provider: "github", Subject: "42", CreatedAt: now},
		{ID: "github:99", Provider: "github", Subject: "99", CreatedAt: now},
	} {
		if err := store.UpsertUser(user); err != nil {
			t.Fatalf("UpsertUser %+v: %v", user, err)
		}
	}
	access, refresh, err := issueStoredSessionPair(cfg, store, "github:42", now, "", "")
	if err != nil {
		t.Fatalf("issue first session: %v", err)
	}
	_, otherRefresh, err := issueStoredSessionPair(cfg, store, "github:42", now, "", "")
	if err != nil {
		t.Fatalf("issue second session: %v", err)
	}
	otherAccess, _, err := issueStoredSessionPair(cfg, store, "github:99", now, "", "")
	if err != nil {
		t.Fatalf("issue other user session: %v", err)
	}
	claims, ok := verifySessionClaims(cfg, otherRefresh, "refresh", now)
	if !ok {
		t.Fatal("second refresh token did not verify")
	}
	otherFamily := claims.Family
	csrfRR := httptest.NewRecorder()
	csrf, err := setCSRFCookie(csrfRR, false, now.Add(sessionRefreshTTL))
	if err != nil {
		t.Fatalf("set csrf: %v", err)
	}
	var csrfCookie *http.Cookie
	for _, cookie := range csrfRR.Result().Cookies() {
		if cookie.Name == sessionCSRFCookie {
			csrfCookie = cookie
		}
	}
	if csrfCookie == nil {
		t.Fatal("csrf cookie missing")
	}

	h := NewMux(cfg, store)
	listReq := httptest.NewRequest(http.MethodGet, "/v1/auth/sessions", nil)
	listReq.Header.Set("Origin", "http://127.0.0.1:8080")
	listReq.Header.Set("Authorization", "Bearer "+access)
	listReq.AddCookie(&http.Cookie{Name: sessionRefreshCookie, Value: refresh})
	listRR := httptest.NewRecorder()
	h.ServeHTTP(listRR, listReq)
	if listRR.Code != http.StatusOK {
		t.Fatalf("list sessions status = %d body %q", listRR.Code, listRR.Body.String())
	}
	var listed oauthSessionsResponse
	if err := json.Unmarshal(listRR.Body.Bytes(), &listed); err != nil {
		t.Fatalf("decode sessions: %v", err)
	}
	if len(listed.Sessions) != 2 {
		t.Fatalf("sessions = %+v", listed.Sessions)
	}
	var sawCurrent, sawOther bool
	for _, session := range listed.Sessions {
		if session.Current {
			sawCurrent = true
		}
		if session.FamilyID == otherFamily {
			sawOther = true
		}
	}
	if !sawCurrent || !sawOther {
		t.Fatalf("session list current/other = current %v other %v body %+v", sawCurrent, sawOther, listed.Sessions)
	}

	crossReq := httptest.NewRequest(http.MethodDelete, "/v1/auth/sessions/"+otherFamily, nil)
	crossReq.Header.Set("Origin", "http://127.0.0.1:8080")
	crossReq.Header.Set("Authorization", "Bearer "+otherAccess)
	crossReq.Header.Set(sessionCSRFHeader, csrf)
	crossReq.AddCookie(csrfCookie)
	crossRR := httptest.NewRecorder()
	h.ServeHTTP(crossRR, crossReq)
	if crossRR.Code != http.StatusNotFound {
		t.Fatalf("cross-user revoke status = %d body %q", crossRR.Code, crossRR.Body.String())
	}

	revokeReq := httptest.NewRequest(http.MethodDelete, "/v1/auth/sessions/"+otherFamily, nil)
	revokeReq.Header.Set("Origin", "http://127.0.0.1:8080")
	revokeReq.Header.Set("Authorization", "Bearer "+access)
	revokeReq.Header.Set(sessionCSRFHeader, csrf)
	revokeReq.AddCookie(csrfCookie)
	revokeRR := httptest.NewRecorder()
	h.ServeHTTP(revokeRR, revokeReq)
	if revokeRR.Code != http.StatusNoContent {
		t.Fatalf("revoke status = %d body %q", revokeRR.Code, revokeRR.Body.String())
	}

	refreshReq := httptest.NewRequest(http.MethodPost, "/v1/auth/refresh", nil)
	refreshReq.Header.Set("Origin", "http://127.0.0.1:8080")
	refreshReq.Header.Set(sessionCSRFHeader, csrf)
	refreshReq.AddCookie(csrfCookie)
	refreshReq.AddCookie(&http.Cookie{Name: sessionRefreshCookie, Value: otherRefresh})
	refreshRR := httptest.NewRecorder()
	h.ServeHTTP(refreshRR, refreshReq)
	if refreshRR.Code != http.StatusUnauthorized {
		t.Fatalf("refresh after session revoke status = %d body %q", refreshRR.Code, refreshRR.Body.String())
	}
	assertHTTPErrorReason(t, refreshRR, ErrorReasonUnauthenticated)
}

func TestOAuthCallbackValidatesGoogleIDTokenClaims(t *testing.T) {
	store := openTestStore(t)
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/token":
			w.Header().Set("Content-Type", "application/json")
			idToken := testIDToken(t, map[string]any{
				"iss":   "https://accounts.google.com",
				"aud":   "google-id",
				"nonce": "nonce-123",
				"exp":   time.Now().Add(time.Hour).Unix(),
			})
			_, _ = w.Write([]byte(`{"access_token":"provider-token","id_token":` + strconvQuote(idToken) + `}`))
		case "/user":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"sub":"user-123","email":"alice@example.com"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer provider.Close()

	cfg := Config{
		AuthMode:  "oauth",
		MasterKey: "0123456789abcdef0123456789abcdef",
		OAuthProviders: map[string]OAuthProviderConfig{
			"google": {
				ClientID:     "google-id",
				ClientSecret: "google-secret",
				RedirectURL:  "http://127.0.0.1:8081/v1/auth/google/callback",
				TokenURL:     provider.URL + "/token",
				UserURL:      provider.URL + "/user",
			},
		},
	}
	h := NewMux(cfg, store)
	req := httptest.NewRequest(http.MethodGet, "/v1/auth/google/callback?code=oauth-code&state=state-123", nil)
	req.AddCookie(&http.Cookie{Name: oauthStateCookie, Value: "state-123.verifier-123.nonce-123"})
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("callback status = %d body %q", rr.Code, rr.Body.String())
	}
	var body oauthSessionResponse
	if err := json.Unmarshal(rr.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode callback: %v", err)
	}
	if body.UserID != "google:user-123" {
		t.Fatalf("callback body = %+v", body)
	}
}

func TestOAuthCallbackRejectsUnverifiedGoogleEmail(t *testing.T) {
	store := openTestStore(t)
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/token":
			w.Header().Set("Content-Type", "application/json")
			idToken := testIDToken(t, map[string]any{
				"iss":   "https://accounts.google.com",
				"aud":   "google-id",
				"nonce": "nonce-123",
				"exp":   time.Now().Add(time.Hour).Unix(),
			})
			_, _ = w.Write([]byte(`{"access_token":"provider-token","id_token":` + strconvQuote(idToken) + `}`))
		case "/user":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"sub":"user-123","email":"alice@example.com","email_verified":false}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer provider.Close()

	cfg := Config{
		AuthMode:  "oauth",
		MasterKey: "0123456789abcdef0123456789abcdef",
		OAuthProviders: map[string]OAuthProviderConfig{
			"google": {
				ClientID:     "google-id",
				ClientSecret: "google-secret",
				RedirectURL:  "http://127.0.0.1:8081/v1/auth/google/callback",
				TokenURL:     provider.URL + "/token",
				UserURL:      provider.URL + "/user",
			},
		},
	}
	h := NewMux(cfg, store)
	req := httptest.NewRequest(http.MethodGet, "/v1/auth/google/callback?code=oauth-code&state=state-123", nil)
	req.AddCookie(&http.Cookie{Name: oauthStateCookie, Value: "state-123.verifier-123.nonce-123"})
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != http.StatusBadGateway || !strings.Contains(rr.Body.String(), "email is not verified") {
		t.Fatalf("callback status/body = %d/%q, want unverified email", rr.Code, rr.Body.String())
	}
	assertHTTPErrorReason(t, rr, ErrorReasonUpstreamUnavailable)
}

func TestOAuthCallbackRejectsGoogleIDTokenAudience(t *testing.T) {
	store := openTestStore(t)
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/token":
			w.Header().Set("Content-Type", "application/json")
			idToken := testIDToken(t, map[string]any{
				"iss":   "https://accounts.google.com",
				"aud":   "other-client",
				"nonce": "nonce-123",
				"exp":   time.Now().Add(time.Hour).Unix(),
			})
			_, _ = w.Write([]byte(`{"access_token":"provider-token","id_token":` + strconvQuote(idToken) + `}`))
		case "/user":
			t.Fatal("userinfo should not be fetched after invalid id token")
		default:
			http.NotFound(w, r)
		}
	}))
	defer provider.Close()

	cfg := Config{
		AuthMode:  "oauth",
		MasterKey: "0123456789abcdef0123456789abcdef",
		OAuthProviders: map[string]OAuthProviderConfig{
			"google": {
				ClientID:     "google-id",
				ClientSecret: "google-secret",
				RedirectURL:  "http://127.0.0.1:8081/v1/auth/google/callback",
				TokenURL:     provider.URL + "/token",
				UserURL:      provider.URL + "/user",
			},
		},
	}
	h := NewMux(cfg, store)
	req := httptest.NewRequest(http.MethodGet, "/v1/auth/google/callback?code=oauth-code&state=state-123", nil)
	req.AddCookie(&http.Cookie{Name: oauthStateCookie, Value: "state-123.verifier-123.nonce-123"})
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != http.StatusBadGateway || !strings.Contains(rr.Body.String(), "audience") {
		t.Fatalf("callback status/body = %d/%q, want bad audience", rr.Code, rr.Body.String())
	}
	assertHTTPErrorReason(t, rr, ErrorReasonUpstreamUnavailable)
}

func TestOAuthCallbackRejectsExpiredGoogleIDToken(t *testing.T) {
	store := openTestStore(t)
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/token":
			w.Header().Set("Content-Type", "application/json")
			idToken := testIDToken(t, map[string]any{
				"iss":   "https://accounts.google.com",
				"aud":   "google-id",
				"nonce": "nonce-123",
				"exp":   time.Now().Add(-time.Hour).Unix(),
			})
			_, _ = w.Write([]byte(`{"access_token":"provider-token","id_token":` + strconvQuote(idToken) + `}`))
		case "/user":
			t.Fatal("userinfo should not be fetched after expired id token")
		default:
			http.NotFound(w, r)
		}
	}))
	defer provider.Close()

	cfg := Config{
		AuthMode:  "oauth",
		MasterKey: "0123456789abcdef0123456789abcdef",
		OAuthProviders: map[string]OAuthProviderConfig{
			"google": {
				ClientID:     "google-id",
				ClientSecret: "google-secret",
				RedirectURL:  "http://127.0.0.1:8081/v1/auth/google/callback",
				TokenURL:     provider.URL + "/token",
				UserURL:      provider.URL + "/user",
			},
		},
	}
	h := NewMux(cfg, store)
	req := httptest.NewRequest(http.MethodGet, "/v1/auth/google/callback?code=oauth-code&state=state-123", nil)
	req.AddCookie(&http.Cookie{Name: oauthStateCookie, Value: "state-123.verifier-123.nonce-123"})
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != http.StatusBadGateway || !strings.Contains(rr.Body.String(), "expired") {
		t.Fatalf("callback status/body = %d/%q, want expired id token", rr.Code, rr.Body.String())
	}
	assertHTTPErrorReason(t, rr, ErrorReasonUpstreamUnavailable)
}

func TestOAuthCallbackRequiresGoogleIDToken(t *testing.T) {
	store := openTestStore(t)
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/token":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"access_token":"provider-token"}`))
		case "/user":
			t.Fatal("userinfo should not be fetched without an id token")
		default:
			http.NotFound(w, r)
		}
	}))
	defer provider.Close()

	cfg := Config{
		AuthMode:  "oauth",
		MasterKey: "0123456789abcdef0123456789abcdef",
		OAuthProviders: map[string]OAuthProviderConfig{
			"google": {
				ClientID:     "google-id",
				ClientSecret: "google-secret",
				RedirectURL:  "http://127.0.0.1:8081/v1/auth/google/callback",
				TokenURL:     provider.URL + "/token",
				UserURL:      provider.URL + "/user",
			},
		},
	}
	h := NewMux(cfg, store)
	req := httptest.NewRequest(http.MethodGet, "/v1/auth/google/callback?code=oauth-code&state=state-123", nil)
	req.AddCookie(&http.Cookie{Name: oauthStateCookie, Value: "state-123.verifier-123.nonce-123"})
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != http.StatusBadGateway || !strings.Contains(rr.Body.String(), "required") {
		t.Fatalf("callback status/body = %d/%q, want missing id token", rr.Code, rr.Body.String())
	}
	assertHTTPErrorReason(t, rr, ErrorReasonUpstreamUnavailable)
}

func TestReadyEndpointRequiresStore(t *testing.T) {
	h := NewMux(Config{AuthMode: "token"})
	req := httptest.NewRequest(http.MethodGet, "/livez", nil)
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != http.StatusNoContent {
		t.Fatalf("live without store status = %d, want 204", rr.Code)
	}

	req = httptest.NewRequest(http.MethodGet, "/healthz", nil)
	rr = httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != http.StatusNoContent {
		t.Fatalf("health without store status = %d, want 204", rr.Code)
	}

	req = httptest.NewRequest(http.MethodGet, "/readyz", nil)
	rr = httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != http.StatusServiceUnavailable {
		t.Fatalf("ready without store status = %d, want 503", rr.Code)
	}
	assertHTTPErrorReason(t, rr, ErrorReasonServerUnavailable)
}

func TestLegacyAIHTTPEndpointsAreNotMounted(t *testing.T) {
	h := NewMux(Config{AuthMode: "token", AppOrigin: "http://127.0.0.1:8080"})
	for _, path := range []string{"/v1/ai/key", "/v1/ai/chat", "/v1/ai/vision"} {
		for _, method := range []string{http.MethodOptions, http.MethodPost} {
			req := httptest.NewRequest(method, path, nil)
			req.Header.Set("Origin", "http://127.0.0.1:8080")
			rr := httptest.NewRecorder()
			h.ServeHTTP(rr, req)
			if rr.Code != http.StatusNotFound {
				t.Fatalf("%s %s status = %d, want 404", method, path, rr.Code)
			}
		}
	}
}

func TestGRPCBridgeEndpointMountedAndOriginChecked(t *testing.T) {
	cfg := Config{
		AuthMode:              "token",
		Token:                 "dev-token",
		AppOrigin:             "http://127.0.0.1:8080",
		GRPCReadLimitBytes:    1 << 20,
		GRPCKeepaliveInterval: 30,
		GRPCIdleTimeout:       90,
	}
	h := NewMux(cfg)

	req := httptest.NewRequest(http.MethodGet, "/grpc", nil)
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code == http.StatusNotFound {
		t.Fatal("/grpc was not mounted")
	}

	req = httptest.NewRequest(http.MethodGet, "/grpc", nil)
	req.Header.Set("Origin", "https://evil.example")
	req.Header.Set("Connection", "Upgrade")
	req.Header.Set("Upgrade", "websocket")
	req.Header.Set("Sec-WebSocket-Version", "13")
	req.Header.Set("Sec-WebSocket-Key", "dGhlIHNhbXBsZSBub25jZQ==")
	rr = httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != http.StatusForbidden {
		t.Fatalf("forbidden grpc origin status = %d, want 403", rr.Code)
	}
}

func TestGRPCTokenValidatorMatchesHTTPBearerUser(t *testing.T) {
	cfg := Config{AuthMode: "token", Token: "dev-token"}
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("Authorization", "Bearer dev-token")
	want, ok := httpBearerUser(req, cfg, nil)
	if !ok {
		t.Fatal("http bearer user missing")
	}
	got, err := grpcTokenValidator(cfg, nil)(context.Background(), "dev-token")
	if err != nil {
		t.Fatalf("grpc token validator rejected token: %v", err)
	}
	if got != want {
		t.Fatalf("grpc user = %+v, want %+v", got, want)
	}
	if _, err := grpcTokenValidator(cfg, nil)(context.Background(), "wrong"); err == nil {
		t.Fatal("grpc token validator accepted wrong token")
	}
}

func TestBlobEndpointsPutGetHead(t *testing.T) {
	store := openTestStore(t)
	user := authUserFromToken("dev-token")
	now := time.Date(2026, time.June, 18, 23, 30, 0, 0, time.UTC)
	seedSyncUser(t, store, user.ID, now)
	if err := store.PutWorkspace(Workspace{ID: "w1", UserID: user.ID, Name: "Home", UpdatedAt: now}); err != nil {
		t.Fatalf("PutWorkspace: %v", err)
	}
	data := []byte("receipt bytes")
	hash := blobHash(data)
	cfg := Config{
		AuthMode:     "token",
		Token:        "dev-token",
		DataDir:      t.TempDir(),
		BlobMaxBytes: 1024,
		Metrics:      NewMetrics(),
	}
	h := NewMux(cfg, store)

	req := httptest.NewRequest(http.MethodPut, "/v1/blobs/"+hash+"?workspaceId=w1", bytes.NewReader(data))
	req.Header.Set("Authorization", "Bearer dev-token")
	req.Header.Set("Content-Type", "image/png")
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("put blob status = %d body %q", rr.Code, rr.Body.String())
	}
	var body BlobResponse
	if err := json.NewDecoder(rr.Body).Decode(&body); err != nil {
		t.Fatalf("decode blob response: %v", err)
	}
	if body.Hash != hash || body.Size != int64(len(data)) || body.Mime != "image/png" {
		t.Fatalf("blob response = %+v", body)
	}

	req = httptest.NewRequest(http.MethodHead, "/v1/blobs/"+hash+"?workspaceId=w1", nil)
	req.Header.Set("Authorization", "Bearer dev-token")
	rr = httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("head blob status = %d", rr.Code)
	}
	if rr.Header().Get("Content-Type") != "image/png" || rr.Header().Get("ETag") != `"`+hash+`"` {
		t.Fatalf("head headers = content-type %q etag %q", rr.Header().Get("Content-Type"), rr.Header().Get("ETag"))
	}
	if rr.Header().Get("Content-Disposition") != "attachment" {
		t.Fatalf("content-disposition = %q", rr.Header().Get("Content-Disposition"))
	}
	if rr.Header().Get("Cache-Control") != "private, no-store" {
		t.Fatalf("head cache-control = %q", rr.Header().Get("Cache-Control"))
	}
	if rr.Body.Len() != 0 {
		t.Fatalf("head body length = %d, want 0", rr.Body.Len())
	}

	req = httptest.NewRequest(http.MethodGet, "/v1/blobs/"+hash+"?workspaceId=w1", nil)
	req.Header.Set("Authorization", "Bearer dev-token")
	rr = httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK || rr.Body.String() != string(data) {
		t.Fatalf("get blob status/body = %d/%q", rr.Code, rr.Body.String())
	}
	if rr.Header().Get("Cache-Control") != "private, no-store" {
		t.Fatalf("cache-control = %q", rr.Header().Get("Cache-Control"))
	}

	var metricsOut bytes.Buffer
	cfg.Metrics.WritePrometheus(&metricsOut)
	for _, want := range []string{
		"cashflux_blob_stored_bytes_total 13",
		"cashflux_blob_transferred_bytes_total 13",
	} {
		if !strings.Contains(metricsOut.String(), want) {
			t.Fatalf("blob metrics missing %q in %q", want, metricsOut.String())
		}
	}
}

func TestBlobEndpointsRejectBadAuthHashAndOversize(t *testing.T) {
	store := openTestStore(t)
	user := authUserFromToken("dev-token")
	now := time.Date(2026, time.June, 18, 23, 35, 0, 0, time.UTC)
	seedSyncUser(t, store, user.ID, now)
	if err := store.PutWorkspace(Workspace{ID: "w1", UserID: user.ID, Name: "Home", UpdatedAt: now}); err != nil {
		t.Fatalf("PutWorkspace: %v", err)
	}
	cfg := Config{AuthMode: "token", Token: "dev-token", DataDir: t.TempDir(), BlobMaxBytes: 4}
	h := NewMux(cfg, store)
	hash := blobHash([]byte("abc"))

	req := httptest.NewRequest(http.MethodPut, "/v1/blobs/"+hash+"?workspaceId=w1", bytes.NewReader([]byte("abc")))
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != http.StatusUnauthorized {
		t.Fatalf("missing auth status = %d", rr.Code)
	}
	assertHTTPErrorReason(t, rr, ErrorReasonUnauthenticated)

	req = httptest.NewRequest(http.MethodPut, "/v1/blobs/"+hash+"?workspaceId=w1", bytes.NewReader([]byte("wrong")))
	req.Header.Set("Authorization", "Bearer dev-token")
	rr = httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversize status = %d", rr.Code)
	}
	assertHTTPErrorReason(t, rr, ErrorReasonPayloadTooLarge)

	req = httptest.NewRequest(http.MethodPut, "/v1/blobs/"+hash+"?workspaceId=w1", bytes.NewReader([]byte("abd")))
	req.Header.Set("Authorization", "Bearer dev-token")
	rr = httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != http.StatusBadRequest {
		t.Fatalf("hash mismatch status = %d", rr.Code)
	}
	assertHTTPErrorReason(t, rr, ErrorReasonInvalidArgument)

	req = httptest.NewRequest(http.MethodGet, "/v1/blobs/not-a-hash?workspaceId=w1", nil)
	req.Header.Set("Authorization", "Bearer dev-token")
	rr = httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != http.StatusBadRequest {
		t.Fatalf("bad hash status = %d", rr.Code)
	}
	assertHTTPErrorReason(t, rr, ErrorReasonInvalidArgument)

	safeH := NewMux(Config{AuthMode: "token", Token: "dev-token", DataDir: t.TempDir(), BlobMaxBytes: 1024}, store)
	html := []byte("<!doctype html><script>alert(1)</script>")
	req = httptest.NewRequest(http.MethodPut, "/v1/blobs/"+blobHash(html)+"?workspaceId=w1", bytes.NewReader(html))
	req.Header.Set("Authorization", "Bearer dev-token")
	req.Header.Set("Content-Type", "text/plain")
	rr = httptest.NewRecorder()
	safeH.ServeHTTP(rr, req)
	if rr.Code != http.StatusUnsupportedMediaType {
		t.Fatalf("html sniff status = %d, want 415", rr.Code)
	}
	assertHTTPErrorReason(t, rr, ErrorReasonUnsupportedMedia)

	svg := []byte(`<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`)
	req = httptest.NewRequest(http.MethodPut, "/v1/blobs/"+blobHash(svg)+"?workspaceId=w1", bytes.NewReader(svg))
	req.Header.Set("Authorization", "Bearer dev-token")
	req.Header.Set("Content-Type", "image/svg+xml")
	rr = httptest.NewRecorder()
	safeH.ServeHTTP(rr, req)
	if rr.Code != http.StatusUnsupportedMediaType {
		t.Fatalf("svg declared status = %d, want 415", rr.Code)
	}
	assertHTTPErrorReason(t, rr, ErrorReasonUnsupportedMedia)
}

func TestBlobEndpointRejectsStorageQuotaExceeded(t *testing.T) {
	store := openTestStore(t)
	user := authUserFromToken("dev-token")
	now := time.Date(2026, time.June, 19, 3, 30, 0, 0, time.UTC)
	seedSyncUser(t, store, user.ID, now)
	if err := store.PutWorkspace(Workspace{ID: "w1", UserID: user.ID, Name: "Home", UpdatedAt: now}); err != nil {
		t.Fatalf("PutWorkspace: %v", err)
	}
	cfg := Config{AuthMode: "token", Token: "dev-token", DataDir: t.TempDir(), StorageMaxBytes: 3}
	h := NewMux(cfg, store)
	data := []byte("abcd")
	req := httptest.NewRequest(http.MethodPut, "/v1/blobs/"+blobHash(data)+"?workspaceId=w1", bytes.NewReader(data))
	req.Header.Set("Authorization", "Bearer dev-token")
	req.Header.Set("Content-Type", "text/plain")
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != http.StatusInsufficientStorage {
		t.Fatalf("quota status = %d body %q", rr.Code, rr.Body.String())
	}
	if !strings.Contains(rr.Body.String(), "storage quota exceeded") {
		t.Fatalf("quota body = %q", rr.Body.String())
	}
	assertHTTPErrorReason(t, rr, ErrorReasonResourceExhausted)
}

// TestBlobEndpointEnforcesPerPlanStorageLimit proves that PUT /v1/blobs/{hash}
// (withinStorageQuota via storageLimitForUser) honors a per-plan storage
// override (Config.StoragePlanBytesOverride / StorageLimitForPlan, TODOS.md
// C439) rather than only the flat global Config.StorageMaxBytes — the same
// invariant TestBlobServiceUploadEnforcesPerPlanStorageLimit proves for the
// gRPC BlobService transport. A generous global cap must not let a user on a
// deliberately storage-limited cheap plan upload past their real,
// plan-specific quota.
func TestBlobEndpointEnforcesPerPlanStorageLimit(t *testing.T) {
	store := openTestStore(t)
	user := authUserFromToken("dev-token")
	now := time.Date(2026, time.June, 19, 3, 30, 0, 0, time.UTC)
	seedSyncUser(t, store, user.ID, now)
	if err := store.PutWorkspace(Workspace{ID: "w1", UserID: user.ID, Name: "Home", UpdatedAt: now}); err != nil {
		t.Fatalf("PutWorkspace: %v", err)
	}
	if err := store.PutSubscription(Subscription{
		UserID: user.ID, ProviderCustomer: "cus-1", ProviderSubscription: "sub-1",
		Status: "active", Plan: "free", UpdatedAt: now,
	}); err != nil {
		t.Fatalf("PutSubscription: %v", err)
	}
	cfg := Config{
		AuthMode: "token", Token: "dev-token", Billing: true, DataDir: t.TempDir(),
		StorageMaxBytes:          1_000_000,
		StoragePlanBytesOverride: map[string]int64{"free": 3},
	}
	h := NewMux(cfg, store)
	data := []byte("abcd")
	req := httptest.NewRequest(http.MethodPut, "/v1/blobs/"+blobHash(data)+"?workspaceId=w1", bytes.NewReader(data))
	req.Header.Set("Authorization", "Bearer dev-token")
	req.Header.Set("Content-Type", "text/plain")
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != http.StatusInsufficientStorage {
		t.Fatalf("a free-plan user's 4-byte upload should have been rejected against their real 3-byte plan limit despite the generous 1,000,000-byte global cap; status = %d body %q", rr.Code, rr.Body.String())
	}
}

func TestBlobEndpointWarnsNearStorageQuota(t *testing.T) {
	store := openTestStore(t)
	user := authUserFromToken("dev-token")
	now := time.Date(2026, time.June, 19, 14, 10, 0, 0, time.UTC)
	seedSyncUser(t, store, user.ID, now)
	if err := store.PutWorkspace(Workspace{ID: "w1", UserID: user.ID, Name: "Home", UpdatedAt: now}); err != nil {
		t.Fatalf("PutWorkspace: %v", err)
	}
	cfg := Config{AuthMode: "token", Token: "dev-token", DataDir: t.TempDir(), StorageMaxBytes: 10, StorageWarnBytes: 4, BlobMaxBytes: 1024}
	h := NewMux(cfg, store)
	data := []byte("abcd")
	req := httptest.NewRequest(http.MethodPut, "/v1/blobs/"+blobHash(data)+"?workspaceId=w1", bytes.NewReader(data))
	req.Header.Set("Authorization", "Bearer dev-token")
	req.Header.Set("Content-Type", "text/plain")
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("quota warning status = %d body %q", rr.Code, rr.Body.String())
	}
	if rr.Header().Get(storageWarningHeader) != "storage quota warning" {
		t.Fatalf("storage warning header = %q", rr.Header().Get(storageWarningHeader))
	}
}

func TestBlobEndpointRejectsInactiveCloudEntitlement(t *testing.T) {
	store := openTestStore(t)
	user := authUserFromToken("dev-token")
	now := time.Date(2026, time.June, 19, 13, 45, 0, 0, time.UTC)
	seedSyncUser(t, store, user.ID, now)
	if err := store.PutWorkspace(Workspace{ID: "w1", UserID: user.ID, Name: "Home", UpdatedAt: now}); err != nil {
		t.Fatalf("PutWorkspace: %v", err)
	}
	cfg := Config{AuthMode: "token", Token: "dev-token", Billing: true, DataDir: t.TempDir(), BlobMaxBytes: 1024}
	h := NewMux(cfg, store)
	data := []byte("receipt")
	req := httptest.NewRequest(http.MethodPut, "/v1/blobs/"+blobHash(data)+"?workspaceId=w1", bytes.NewReader(data))
	req.Header.Set("Authorization", "Bearer dev-token")
	req.Header.Set("Content-Type", "text/plain")
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != http.StatusForbidden {
		t.Fatalf("inactive entitlement status = %d body %q", rr.Code, rr.Body.String())
	}
	assertHTTPErrorReason(t, rr, ErrorReasonPermissionDenied)
}

func assertHTTPErrorReason(t *testing.T, rr *httptest.ResponseRecorder, want ErrorReason) {
	t.Helper()
	if rr.Header().Get("Content-Type") != "application/json" {
		t.Fatalf("content-type = %q, want application/json", rr.Header().Get("Content-Type"))
	}
	var body ErrorResponse
	if err := json.Unmarshal(rr.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode error response: %v body %q", err, rr.Body.String())
	}
	if body.Error.Reason != want {
		t.Fatalf("error reason = %s, want %s (body %+v)", body.Error.Reason, want, body)
	}
}

func TestBlobEndpointsRequireOwnedWorkspaceLink(t *testing.T) {
	store := openTestStore(t)
	u1 := authUserFromToken("dev-token")
	u2 := authUserFromToken("other-token")
	now := time.Date(2026, time.June, 18, 23, 40, 0, 0, time.UTC)
	seedSyncUser(t, store, u1.ID, now)
	seedSyncUser(t, store, u2.ID, now)
	if err := store.PutWorkspace(Workspace{ID: "w1", UserID: u1.ID, Name: "Home", UpdatedAt: now}); err != nil {
		t.Fatalf("PutWorkspace u1: %v", err)
	}
	if err := store.PutWorkspace(Workspace{ID: "w2", UserID: u2.ID, Name: "Other", UpdatedAt: now}); err != nil {
		t.Fatalf("PutWorkspace u2: %v", err)
	}
	cfg := Config{AuthMode: "token", Token: "dev-token", DataDir: t.TempDir(), BlobMaxBytes: 1024}
	h := NewMux(cfg, store)
	data := []byte("private receipt")
	hash := blobHash(data)

	req := httptest.NewRequest(http.MethodPut, "/v1/blobs/"+hash+"?workspaceId=w1", bytes.NewReader(data))
	req.Header.Set("Authorization", "Bearer dev-token")
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("put own blob status = %d body %q", rr.Code, rr.Body.String())
	}

	req = httptest.NewRequest(http.MethodGet, "/v1/blobs/"+hash+"?workspaceId=w2", nil)
	req.Header.Set("Authorization", "Bearer dev-token")
	rr = httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != http.StatusNotFound {
		t.Fatalf("get other workspace blob status = %d, want 404", rr.Code)
	}
}

func TestBlobEndpointCORS(t *testing.T) {
	h := NewMux(Config{AuthMode: "token", AppOrigin: "http://127.0.0.1:8080"})
	req := httptest.NewRequest(http.MethodOptions, "/v1/blobs/"+blobHash([]byte("abc")), nil)
	req.Header.Set("Origin", "http://127.0.0.1:8080")
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != http.StatusNoContent || !strings.Contains(rr.Header().Get("Access-Control-Allow-Methods"), "PUT") {
		t.Fatalf("allowed blob cors status/methods = %d/%q", rr.Code, rr.Header().Get("Access-Control-Allow-Methods"))
	}
}

func TestStripeWebhookUpsertsSubscriptionState(t *testing.T) {
	store := openTestStore(t)
	now := time.Date(2026, time.June, 19, 14, 30, 0, 0, time.UTC)
	if err := store.UpsertUser(User{ID: "u1", Provider: "github", Subject: "alice", CreatedAt: now}); err != nil {
		t.Fatalf("UpsertUser: %v", err)
	}
	cfg := Config{AuthMode: "token", Billing: true, StripeWebhookSecret: "whsec_test"}
	h := NewMux(cfg, store)
	payload := []byte(`{
		"type":"customer.subscription.updated",
		"data":{"object":{
			"id":"sub_123",
			"customer":"cus_123",
			"status":"trialing",
			"current_period_end":1781820000,
			"trial_end":1781215200,
			"metadata":{"user_id":"u1","plan":"personal_annual"}
		}}
	}`)
	req := httptest.NewRequest(http.MethodPost, "/v1/billing/stripe/webhook", bytes.NewReader(payload))
	req.Header.Set(stripeSignatureHeader, testStripeSignature(t, payload, cfg.StripeWebhookSecret, time.Now().UTC()))
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != http.StatusNoContent {
		t.Fatalf("webhook status = %d body %q", rr.Code, rr.Body.String())
	}
	got, ok, err := store.GetSubscription("u1")
	if err != nil || !ok {
		t.Fatalf("GetSubscription = %+v/%v/%v", got, ok, err)
	}
	if got.ProviderCustomer != "cus_123" || got.ProviderSubscription != "sub_123" ||
		got.Status != "trialing" || got.Plan != "personal_annual" ||
		got.CurrentPeriodEnd.IsZero() || got.TrialEnd.IsZero() {
		t.Fatalf("subscription = %+v", got)
	}
}

func TestStripeWebhookRejectsInvalidSignature(t *testing.T) {
	store := openTestStore(t)
	cfg := Config{AuthMode: "token", Billing: true, StripeWebhookSecret: "whsec_test"}
	h := NewMux(cfg, store)
	req := httptest.NewRequest(http.MethodPost, "/v1/billing/stripe/webhook", strings.NewReader(`{"type":"customer.subscription.updated"}`))
	req.Header.Set(stripeSignatureHeader, "t=1781820000,v1=bad")
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != http.StatusForbidden {
		t.Fatalf("invalid signature status = %d body %q", rr.Code, rr.Body.String())
	}
	assertHTTPErrorReason(t, rr, ErrorReasonPermissionDenied)
}

func TestStripeWebhookRejectsOversizedBody(t *testing.T) {
	store := openTestStore(t)
	cfg := Config{AuthMode: "token", Billing: true, StripeWebhookSecret: "whsec_test"}
	h := NewMux(cfg, store)
	req := httptest.NewRequest(http.MethodPost, "/v1/billing/stripe/webhook", strings.NewReader(strings.Repeat("x", (1<<20)+1)))
	req.Header.Set(stripeSignatureHeader, "t=1781820000,v1=bad")
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversized webhook status = %d body %q", rr.Code, rr.Body.String())
	}
	assertHTTPErrorReason(t, rr, ErrorReasonPayloadTooLarge)
}

func TestStripeWebhookPaymentFailedMarksPastDue(t *testing.T) {
	store := openTestStore(t)
	now := time.Date(2026, time.June, 19, 14, 40, 0, 0, time.UTC)
	if err := store.UpsertUser(User{ID: "u1", Provider: "github", Subject: "alice", CreatedAt: now}); err != nil {
		t.Fatalf("UpsertUser: %v", err)
	}
	if err := store.PutSubscription(Subscription{
		UserID:               "u1",
		ProviderCustomer:     "cus_123",
		ProviderSubscription: "sub_123",
		Status:               "active",
		Plan:                 "personal_annual",
		CurrentPeriodEnd:     now.Add(24 * time.Hour),
		UpdatedAt:            now,
	}); err != nil {
		t.Fatalf("PutSubscription: %v", err)
	}
	cfg := Config{AuthMode: "token", Billing: true, StripeWebhookSecret: "whsec_test"}
	h := NewMux(cfg, store)
	payload := []byte(`{"type":"invoice.payment_failed","data":{"object":{"customer":"cus_123","subscription":"sub_123"}}}`)
	req := httptest.NewRequest(http.MethodPost, "/v1/billing/stripe/webhook", bytes.NewReader(payload))
	req.Header.Set(stripeSignatureHeader, testStripeSignature(t, payload, cfg.StripeWebhookSecret, time.Now().UTC()))
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != http.StatusNoContent {
		t.Fatalf("payment failed status = %d body %q", rr.Code, rr.Body.String())
	}
	got, ok, err := store.GetSubscription("u1")
	if err != nil || !ok || got.Status != "past_due" || got.Plan != "personal_annual" {
		t.Fatalf("subscription after payment failed = %+v/%v/%v", got, ok, err)
	}
}

func TestStripeWebhookSubscriptionDeletedMarksCanceled(t *testing.T) {
	store := openTestStore(t)
	now := time.Date(2026, time.June, 19, 14, 45, 0, 0, time.UTC)
	if err := store.UpsertUser(User{ID: "u1", Provider: "github", Subject: "alice", CreatedAt: now}); err != nil {
		t.Fatalf("UpsertUser: %v", err)
	}
	if err := store.PutSubscription(Subscription{
		UserID:               "u1",
		ProviderCustomer:     "cus_123",
		ProviderSubscription: "sub_123",
		Status:               "active",
		Plan:                 "personal_annual",
		CurrentPeriodEnd:     now.Add(24 * time.Hour),
		UpdatedAt:            now,
	}); err != nil {
		t.Fatalf("PutSubscription: %v", err)
	}
	cfg := Config{AuthMode: "token", Billing: true, StripeWebhookSecret: "whsec_test"}
	h := NewMux(cfg, store)
	payload := []byte(`{
		"type":"customer.subscription.deleted",
		"data":{"object":{
			"id":"sub_123",
			"customer":"cus_123",
			"status":"active",
			"current_period_end":1781820000,
			"metadata":{"user_id":"u1","plan":"personal_annual"}
		}}
	}`)
	req := httptest.NewRequest(http.MethodPost, "/v1/billing/stripe/webhook", bytes.NewReader(payload))
	req.Header.Set(stripeSignatureHeader, testStripeSignature(t, payload, cfg.StripeWebhookSecret, time.Now().UTC()))
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != http.StatusNoContent {
		t.Fatalf("deleted status = %d body %q", rr.Code, rr.Body.String())
	}
	got, ok, err := store.GetSubscription("u1")
	if err != nil || !ok || got.Status != "canceled" || got.Plan != "personal_annual" {
		t.Fatalf("subscription after deleted = %+v/%v/%v", got, ok, err)
	}
}

func TestStripeWebhookRecordsBusinessMetrics(t *testing.T) {
	store := openTestStore(t)
	now := time.Date(2026, time.June, 19, 15, 10, 0, 0, time.UTC)
	if err := store.UpsertUser(User{ID: "u1", Provider: "github", Subject: "alice", CreatedAt: now}); err != nil {
		t.Fatalf("UpsertUser: %v", err)
	}
	metrics := NewMetrics()
	cfg := Config{AuthMode: "token", Billing: true, StripeWebhookSecret: "whsec_test", Metrics: metrics}
	h := NewMux(cfg, store)
	send := func(payload []byte) {
		t.Helper()
		req := httptest.NewRequest(http.MethodPost, "/v1/billing/stripe/webhook", bytes.NewReader(payload))
		req.Header.Set(stripeSignatureHeader, testStripeSignature(t, payload, cfg.StripeWebhookSecret, time.Now().UTC()))
		rr := httptest.NewRecorder()
		h.ServeHTTP(rr, req)
		if rr.Code != http.StatusNoContent {
			t.Fatalf("webhook status = %d body %q", rr.Code, rr.Body.String())
		}
	}
	send([]byte(`{
		"type":"checkout.session.completed",
		"data":{"object":{
			"customer":"cus_123",
			"subscription":"sub_123",
			"client_reference_id":"u1",
			"payment_status":"no_payment_required",
			"metadata":{"plan":"personal_annual","status":"trialing"}
		}}
	}`))
	send([]byte(`{
		"type":"customer.subscription.updated",
		"data":{"object":{
			"id":"sub_123",
			"customer":"cus_123",
			"status":"active",
			"current_period_end":1781820000,
			"metadata":{"user_id":"u1","plan":"personal_annual"}
		}}
	}`))
	var activeOut strings.Builder
	metrics.WritePrometheus(&activeOut)
	if !strings.Contains(activeOut.String(), `cashflux_billing_mrr_cents 292`) {
		t.Fatalf("active metrics missing MRR in %s", activeOut.String())
	}
	send([]byte(`{
		"type":"customer.subscription.deleted",
		"data":{"object":{
			"id":"sub_123",
			"customer":"cus_123",
			"status":"active",
			"metadata":{"user_id":"u1","plan":"personal_annual"}
		}}
	}`))
	var out strings.Builder
	metrics.WritePrometheus(&out)
	for _, want := range []string{
		`cashflux_billing_events_total{event="signup",plan="personal_annual",status="trialing"} 1`,
		`cashflux_billing_events_total{event="trial_start",plan="personal_annual",status="trialing"} 1`,
		`cashflux_billing_events_total{event="conversion",plan="personal_annual",status="active"} 1`,
		`cashflux_billing_events_total{event="cancellation",plan="personal_annual",status="canceled"} 1`,
		`cashflux_billing_mrr_cents 0`,
	} {
		if !strings.Contains(out.String(), want) {
			t.Fatalf("metrics missing %q in %s", want, out.String())
		}
	}
}

func TestBillingCheckoutCreatesStripeSession(t *testing.T) {
	store := openTestStore(t)
	user := authUserFromToken("dev-token")
	now := time.Date(2026, time.June, 19, 15, 0, 0, 0, time.UTC)
	seedSyncUser(t, store, user.ID, now)
	var gotForm url.Values
	stripe := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/checkout/sessions" {
			t.Fatalf("stripe path = %s", r.URL.Path)
		}
		if r.Header.Get("Authorization") != "Bearer sk_test" {
			t.Fatalf("stripe auth = %q", r.Header.Get("Authorization"))
		}
		if err := r.ParseForm(); err != nil {
			t.Fatalf("ParseForm: %v", err)
		}
		gotForm = r.PostForm
		_, _ = w.Write([]byte(`{"url":"https://checkout.stripe.test/session"}`))
	}))
	defer stripe.Close()
	cfg := Config{
		AuthMode:           "token",
		DevMode:            true,
		Token:              "dev-token",
		Billing:            true,
		StripeAPIBaseURL:   stripe.URL,
		StripeSecretKey:    "sk_test",
		StripePriceAnnual:  "price_annual",
		StripePriceMonthly: "price_monthly",
		StripeSuccessURL:   "https://cashflux.example.com/success",
		StripeCancelURL:    "https://cashflux.example.com/cancel",
	}
	h := NewMux(cfg, store)
	req := httptest.NewRequest(http.MethodPost, "/v1/billing/checkout", strings.NewReader(`{"interval":"monthly"}`))
	req.Header.Set("Authorization", "Bearer dev-token")
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("checkout status = %d body %q", rr.Code, rr.Body.String())
	}
	var body billingSessionResponse
	if err := json.Unmarshal(rr.Body.Bytes(), &body); err != nil || body.URL == "" {
		t.Fatalf("checkout body = %+v err %v", body, err)
	}
	if gotForm.Get("mode") != "subscription" || gotForm.Get("line_items[0][price]") != "price_monthly" ||
		gotForm.Get("client_reference_id") != user.ID || gotForm.Get("subscription_data[metadata][plan]") != "personal_monthly" {
		t.Fatalf("checkout form = %+v", gotForm)
	}
}

func TestBillingPortalCreatesStripeSession(t *testing.T) {
	store := openTestStore(t)
	user := authUserFromToken("dev-token")
	now := time.Date(2026, time.June, 19, 15, 5, 0, 0, time.UTC)
	seedSyncUser(t, store, user.ID, now)
	if err := store.PutSubscription(Subscription{
		UserID:               user.ID,
		ProviderCustomer:     "cus_123",
		ProviderSubscription: "sub_123",
		Status:               "active",
		Plan:                 "personal_annual",
		UpdatedAt:            now,
	}); err != nil {
		t.Fatalf("PutSubscription: %v", err)
	}
	var gotForm url.Values
	stripe := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/billing_portal/sessions" {
			t.Fatalf("stripe path = %s", r.URL.Path)
		}
		if err := r.ParseForm(); err != nil {
			t.Fatalf("ParseForm: %v", err)
		}
		gotForm = r.PostForm
		_, _ = w.Write([]byte(`{"url":"https://billing.stripe.test/session"}`))
	}))
	defer stripe.Close()
	cfg := Config{
		AuthMode:              "token",
		DevMode:               true,
		Token:                 "dev-token",
		Billing:               true,
		StripeAPIBaseURL:      stripe.URL,
		StripeSecretKey:       "sk_test",
		StripePortalReturnURL: "https://cashflux.example.com/cloud",
	}
	h := NewMux(cfg, store)
	req := httptest.NewRequest(http.MethodPost, "/v1/billing/portal", nil)
	req.Header.Set("Authorization", "Bearer dev-token")
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("portal status = %d body %q", rr.Code, rr.Body.String())
	}
	if gotForm.Get("customer") != "cus_123" || gotForm.Get("return_url") != cfg.StripePortalReturnURL {
		t.Fatalf("portal form = %+v", gotForm)
	}
}

func TestBillingCheckoutReplaysIdempotencyKey(t *testing.T) {
	store := openTestStore(t)
	seedSyncUser(t, store, authUserFromToken("dev-token").ID, time.Now().UTC())
	stripeCalls := 0
	stripe := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		stripeCalls++
		_, _ = w.Write([]byte(`{"url":"https://checkout.stripe.test/session-first"}`))
	}))
	defer stripe.Close()
	cfg := Config{
		AuthMode:           "token",
		DevMode:            true,
		Token:              "dev-token",
		Billing:            true,
		StripeAPIBaseURL:   stripe.URL,
		StripeSecretKey:    "sk_test",
		StripePriceAnnual:  "price_annual",
		StripePriceMonthly: "price_monthly",
		StripeSuccessURL:   "https://cashflux.example.com/success",
		StripeCancelURL:    "https://cashflux.example.com/cancel",
	}
	h := NewMux(cfg, store)
	for i := 0; i < 2; i++ {
		req := httptest.NewRequest(http.MethodPost, "/v1/billing/checkout", strings.NewReader(`{"interval":"monthly"}`))
		req.Header.Set("Authorization", "Bearer dev-token")
		req.Header.Set(idempotencyKeyHeader, "checkout-key-1")
		rr := httptest.NewRecorder()
		h.ServeHTTP(rr, req)
		if rr.Code != http.StatusOK {
			t.Fatalf("checkout attempt %d status = %d body %q", i, rr.Code, rr.Body.String())
		}
		if !strings.Contains(rr.Body.String(), "session-first") {
			t.Fatalf("checkout attempt %d body = %q", i, rr.Body.String())
		}
	}
	if stripeCalls != 1 {
		t.Fatalf("stripe calls = %d, want 1", stripeCalls)
	}
}

func TestBillingCheckoutRejectsIdempotencyKeyReuseForDifferentRequest(t *testing.T) {
	store := openTestStore(t)
	seedSyncUser(t, store, authUserFromToken("dev-token").ID, time.Now().UTC())
	stripeCalls := 0
	stripe := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		stripeCalls++
		_, _ = w.Write([]byte(`{"url":"https://checkout.stripe.test/session"}`))
	}))
	defer stripe.Close()
	cfg := Config{
		AuthMode:           "token",
		DevMode:            true,
		Token:              "dev-token",
		Billing:            true,
		StripeAPIBaseURL:   stripe.URL,
		StripeSecretKey:    "sk_test",
		StripePriceAnnual:  "price_annual",
		StripePriceMonthly: "price_monthly",
		StripeSuccessURL:   "https://cashflux.example.com/success",
		StripeCancelURL:    "https://cashflux.example.com/cancel",
	}
	h := NewMux(cfg, store)
	req := httptest.NewRequest(http.MethodPost, "/v1/billing/checkout", strings.NewReader(`{"interval":"monthly"}`))
	req.Header.Set("Authorization", "Bearer dev-token")
	req.Header.Set(idempotencyKeyHeader, "checkout-key-2")
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("first checkout status = %d body %q", rr.Code, rr.Body.String())
	}

	req = httptest.NewRequest(http.MethodPost, "/v1/billing/checkout", strings.NewReader(`{"interval":"annual"}`))
	req.Header.Set("Authorization", "Bearer dev-token")
	req.Header.Set(idempotencyKeyHeader, "checkout-key-2")
	rr = httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != http.StatusBadRequest {
		t.Fatalf("reused checkout status = %d body %q", rr.Code, rr.Body.String())
	}
	assertHTTPErrorReason(t, rr, ErrorReasonInvalidArgument)
	if stripeCalls != 1 {
		t.Fatalf("stripe calls = %d, want 1", stripeCalls)
	}
}

func TestBillingPortalReplaysIdempotencyKey(t *testing.T) {
	store := openTestStore(t)
	user := authUserFromToken("dev-token")
	now := time.Now().UTC()
	seedSyncUser(t, store, user.ID, now)
	if err := store.PutSubscription(Subscription{
		UserID:               user.ID,
		ProviderCustomer:     "cus_123",
		ProviderSubscription: "sub_123",
		Status:               "active",
		Plan:                 "personal_annual",
		UpdatedAt:            now,
	}); err != nil {
		t.Fatalf("PutSubscription: %v", err)
	}
	stripeCalls := 0
	stripe := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		stripeCalls++
		_, _ = w.Write([]byte(`{"url":"https://billing.stripe.test/session-first"}`))
	}))
	defer stripe.Close()
	cfg := Config{
		AuthMode:              "token",
		DevMode:               true,
		Token:                 "dev-token",
		Billing:               true,
		StripeAPIBaseURL:      stripe.URL,
		StripeSecretKey:       "sk_test",
		StripePortalReturnURL: "https://cashflux.example.com/cloud",
	}
	h := NewMux(cfg, store)
	for i := 0; i < 2; i++ {
		req := httptest.NewRequest(http.MethodPost, "/v1/billing/portal", nil)
		req.Header.Set("Authorization", "Bearer dev-token")
		req.Header.Set(idempotencyKeyHeader, "portal-key-1")
		rr := httptest.NewRecorder()
		h.ServeHTTP(rr, req)
		if rr.Code != http.StatusOK {
			t.Fatalf("portal attempt %d status = %d body %q", i, rr.Code, rr.Body.String())
		}
		if !strings.Contains(rr.Body.String(), "session-first") {
			t.Fatalf("portal attempt %d body = %q", i, rr.Body.String())
		}
	}
	if stripeCalls != 1 {
		t.Fatalf("stripe calls = %d, want 1", stripeCalls)
	}
}

func TestBillingCheckoutRejectsInvalidInterval(t *testing.T) {
	store := openTestStore(t)
	seedSyncUser(t, store, authUserFromToken("dev-token").ID, time.Now().UTC())
	cfg := Config{
		AuthMode:          "token",
		Token:             "dev-token",
		Billing:           true,
		StripeSecretKey:   "sk_test",
		StripePriceAnnual: "price_annual",
		StripeSuccessURL:  "https://cashflux.example.com/success",
		StripeCancelURL:   "https://cashflux.example.com/cancel",
	}
	h := NewMux(cfg, store)
	req := httptest.NewRequest(http.MethodPost, "/v1/billing/checkout", strings.NewReader(`{"interval":"weekly"}`))
	req.Header.Set("Authorization", "Bearer dev-token")
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != http.StatusBadRequest {
		t.Fatalf("invalid interval status = %d body %q", rr.Code, rr.Body.String())
	}
	assertHTTPErrorReason(t, rr, ErrorReasonInvalidArgument)
}

func TestBillingCheckoutRejectsMalformedJSON(t *testing.T) {
	store := openTestStore(t)
	seedSyncUser(t, store, authUserFromToken("dev-token").ID, time.Now().UTC())
	stripeCalled := false
	stripe := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		stripeCalled = true
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer stripe.Close()
	cfg := Config{
		AuthMode:          "token",
		DevMode:           true,
		Token:             "dev-token",
		Billing:           true,
		StripeAPIBaseURL:  stripe.URL,
		StripeSecretKey:   "sk_test",
		StripePriceAnnual: "price_annual",
		StripeSuccessURL:  "https://cashflux.example.com/success",
		StripeCancelURL:   "https://cashflux.example.com/cancel",
	}
	h := NewMux(cfg, store)
	for _, tc := range []struct {
		name   string
		body   string
		reason ErrorReason
		status int
	}{
		{name: "malformed", body: `{"interval":`, reason: ErrorReasonInvalidArgument, status: http.StatusBadRequest},
		{name: "unknown field", body: `{"interval":"annual","coupon":"free"}`, reason: ErrorReasonInvalidArgument, status: http.StatusBadRequest},
		{name: "trailing object", body: `{"interval":"annual"} {"interval":"monthly"}`, reason: ErrorReasonInvalidArgument, status: http.StatusBadRequest},
		{name: "too large", body: strings.Repeat(" ", 64<<10) + `{"interval":"annual"}`, reason: ErrorReasonPayloadTooLarge, status: http.StatusRequestEntityTooLarge},
	} {
		t.Run(tc.name, func(t *testing.T) {
			stripeCalled = false
			req := httptest.NewRequest(http.MethodPost, "/v1/billing/checkout", strings.NewReader(tc.body))
			req.Header.Set("Authorization", "Bearer dev-token")
			rr := httptest.NewRecorder()
			h.ServeHTTP(rr, req)
			if rr.Code != tc.status {
				t.Fatalf("checkout status = %d body %q, want %d", rr.Code, rr.Body.String(), tc.status)
			}
			assertHTTPErrorReason(t, rr, tc.reason)
			if stripeCalled {
				t.Fatal("stripe was called for invalid checkout JSON")
			}
		})
	}
}

func TestBillingCheckoutRejectsUnsupportedContentType(t *testing.T) {
	store := openTestStore(t)
	seedSyncUser(t, store, authUserFromToken("dev-token").ID, time.Now().UTC())
	stripeCalled := false
	stripe := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		stripeCalled = true
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer stripe.Close()
	cfg := Config{
		AuthMode:          "token",
		DevMode:           true,
		Token:             "dev-token",
		Billing:           true,
		StripeAPIBaseURL:  stripe.URL,
		StripeSecretKey:   "sk_test",
		StripePriceAnnual: "price_annual",
		StripeSuccessURL:  "https://cashflux.example.com/success",
		StripeCancelURL:   "https://cashflux.example.com/cancel",
	}
	h := NewMux(cfg, store)
	req := httptest.NewRequest(http.MethodPost, "/v1/billing/checkout", strings.NewReader(`{"interval":"annual"}`))
	req.Header.Set("Authorization", "Bearer dev-token")
	req.Header.Set("Content-Type", "text/plain")
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != http.StatusUnsupportedMediaType {
		t.Fatalf("checkout status = %d body %q", rr.Code, rr.Body.String())
	}
	assertHTTPErrorReason(t, rr, ErrorReasonUnsupportedMedia)
	if stripeCalled {
		t.Fatal("stripe was called for unsupported checkout content type")
	}
}

func TestBillingCheckoutAllowsUsedTrialWithoutSecondTrial(t *testing.T) {
	store := openTestStore(t)
	user := authUserFromToken("dev-token")
	now := time.Date(2026, time.June, 19, 15, 20, 0, 0, time.UTC)
	seedSyncUser(t, store, user.ID, now)
	if err := store.PutSubscription(Subscription{
		UserID:               user.ID,
		ProviderCustomer:     "cus_123",
		ProviderSubscription: "sub_123",
		Status:               "canceled",
		Plan:                 "personal_annual",
		TrialEnd:             now.Add(-24 * time.Hour),
		UpdatedAt:            now,
	}); err != nil {
		t.Fatalf("PutSubscription: %v", err)
	}
	var gotForm url.Values
	stripeCalled := false
	stripe := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		stripeCalled = true
		if err := r.ParseForm(); err != nil {
			t.Fatalf("ParseForm: %v", err)
		}
		gotForm = r.PostForm
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"url":"https://checkout.stripe.test/returning"}`))
	}))
	defer stripe.Close()
	cfg := Config{
		AuthMode:          "token",
		DevMode:           true,
		Token:             "dev-token",
		Billing:           true,
		StripeAPIBaseURL:  stripe.URL,
		StripeSecretKey:   "sk_test",
		StripePriceAnnual: "price_annual",
		StripeSuccessURL:  "https://cashflux.example.com/success",
		StripeCancelURL:   "https://cashflux.example.com/cancel",
	}
	h := NewMux(cfg, store)
	req := httptest.NewRequest(http.MethodPost, "/v1/billing/checkout", strings.NewReader(`{"interval":"annual"}`))
	req.Header.Set("Authorization", "Bearer dev-token")
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("checkout status = %d body %q, want 200", rr.Code, rr.Body.String())
	}
	if !stripeCalled {
		t.Fatal("stripe was not called for returning user after ended trial")
	}
	if got := gotForm.Get("subscription_data[trial_period_days]"); got != "" {
		t.Fatalf("returning checkout sent trial_period_days = %q, want empty", got)
	}
	if got := gotForm.Get("metadata[subscription_status]"); got != "active" {
		t.Fatalf("returning checkout metadata[subscription_status] = %q, want active", got)
	}
}

func blobHash(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func testStripeSignature(t *testing.T, payload []byte, secret string, ts time.Time) string {
	t.Helper()
	timestamp := strconv.FormatInt(ts.Unix(), 10)
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write([]byte(timestamp + "."))
	_, _ = mac.Write(payload)
	return "t=" + timestamp + ",v1=" + hex.EncodeToString(mac.Sum(nil))
}

func testIDToken(t *testing.T, claims map[string]any) string {
	t.Helper()
	header, err := json.Marshal(map[string]string{"alg": "none"})
	if err != nil {
		t.Fatalf("marshal id token header: %v", err)
	}
	payload, err := json.Marshal(claims)
	if err != nil {
		t.Fatalf("marshal id token claims: %v", err)
	}
	return base64.RawURLEncoding.EncodeToString(header) + "." + base64.RawURLEncoding.EncodeToString(payload) + ".signature"
}

func strconvQuote(value string) string {
	data, _ := json.Marshal(value)
	return string(data)
}

// TestStripeWebhookCreatedEventUpserts covers customer.subscription.created (the
// event that seeds a real subscription with plan + periods, not just the
// metadata-defaulted checkout.session.completed) — previously unhandled.
func TestStripeWebhookCreatedEventUpserts(t *testing.T) {
	store := openTestStore(t)
	now := time.Date(2026, time.June, 19, 14, 30, 0, 0, time.UTC)
	if err := store.UpsertUser(User{ID: "u1", Provider: "github", Subject: "alice", CreatedAt: now}); err != nil {
		t.Fatalf("UpsertUser: %v", err)
	}
	cfg := Config{AuthMode: "token", Billing: true, StripeWebhookSecret: "whsec_test"}
	h := NewMux(cfg, store)
	payload := []byte(`{
		"id":"evt_created_1",
		"type":"customer.subscription.created",
		"data":{"object":{
			"id":"sub_new","customer":"cus_new","status":"active",
			"current_period_end":1781820000,
			"metadata":{"user_id":"u1","plan":"personal_monthly"}
		}}
	}`)
	req := httptest.NewRequest(http.MethodPost, "/v1/billing/stripe/webhook", bytes.NewReader(payload))
	req.Header.Set(stripeSignatureHeader, testStripeSignature(t, payload, cfg.StripeWebhookSecret, time.Now().UTC()))
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != http.StatusNoContent {
		t.Fatalf("created webhook status = %d body %q", rr.Code, rr.Body.String())
	}
	got, ok, err := store.GetSubscription("u1")
	if err != nil || !ok || got.Status != "active" || got.Plan != "personal_monthly" || got.ProviderSubscription != "sub_new" {
		t.Fatalf("created subscription = %+v/%v/%v", got, ok, err)
	}
}

// TestStripeWebhookDedupesReplay covers the replay guard: a re-sent event id is
// acknowledged but NOT re-applied, so a stale replay can't overwrite newer state.
func TestStripeWebhookDedupesReplay(t *testing.T) {
	store := openTestStore(t)
	now := time.Date(2026, time.June, 19, 14, 30, 0, 0, time.UTC)
	if err := store.UpsertUser(User{ID: "u1", Provider: "github", Subject: "alice", CreatedAt: now}); err != nil {
		t.Fatalf("UpsertUser: %v", err)
	}
	cfg := Config{AuthMode: "token", Billing: true, StripeWebhookSecret: "whsec_test"}
	h := NewMux(cfg, store)
	send := func(payload []byte) int {
		req := httptest.NewRequest(http.MethodPost, "/v1/billing/stripe/webhook", bytes.NewReader(payload))
		req.Header.Set(stripeSignatureHeader, testStripeSignature(t, payload, cfg.StripeWebhookSecret, time.Now().UTC()))
		rr := httptest.NewRecorder()
		h.ServeHTTP(rr, req)
		return rr.Code
	}
	first := []byte(`{"id":"evt_dup","type":"customer.subscription.updated","data":{"object":{"id":"sub_1","customer":"cus_1","status":"active","metadata":{"user_id":"u1","plan":"personal_annual"}}}}`)
	if code := send(first); code != http.StatusNoContent {
		t.Fatalf("first webhook = %d", code)
	}
	// Same event id, but a canceled status — must be ignored as a replay.
	replay := []byte(`{"id":"evt_dup","type":"customer.subscription.updated","data":{"object":{"id":"sub_1","customer":"cus_1","status":"canceled","metadata":{"user_id":"u1","plan":"personal_annual"}}}}`)
	if code := send(replay); code != http.StatusNoContent {
		t.Fatalf("replay webhook = %d", code)
	}
	got, ok, err := store.GetSubscription("u1")
	if err != nil || !ok {
		t.Fatalf("GetSubscription = %v/%v", ok, err)
	}
	if got.Status != "active" {
		t.Fatalf("replay overwrote state: status = %q, want active (replay ignored)", got.Status)
	}
}
