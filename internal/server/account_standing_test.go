// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package server

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// A page counts as the server's own when host and port match and, whenever the server knows its
// own scheme (TLS, a trusted proxy header, or a configured public address), the scheme matches too.
// When the scheme is unknown, host and port still match and one warning names the setting.
func TestTheServersOwnOriginHasItsScheme(t *testing.T) {
	_, dockerNet, err := net.ParseCIDR("172.16.0.0/12")
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		name        string
		url         string
		remoteAddr  string
		forwarded   string
		origin      string
		appOrigin   string
		noAppOrigin bool
		proxies     []*net.IPNet
		want        bool
		wantWarn    bool
	}{
		{
			name:   "direct TLS with https",
			url:    "https://budget.example/grpc",
			origin: "https://budget.example",
			want:   true,
		},
		{
			name:   "direct TLS with explicit port",
			url:    "https://budget.example/grpc",
			origin: "https://budget.example:443",
			want:   true,
		},
		{
			name:       "trusted proxy with https",
			url:        "http://budget.example/grpc",
			remoteAddr: "172.18.0.2:40000",
			forwarded:  "https",
			origin:     "https://budget.example",
			proxies:    []*net.IPNet{dockerNet},
			want:       true,
		},
		{
			name:       "unknown proxy without the header still works and warns once",
			url:        "http://budget.example/grpc",
			remoteAddr: "198.51.100.10:40000",
			origin:     "https://budget.example",
			want:       true,
			wantWarn:   true,
		},
		{
			name:   "direct http on loopback",
			url:    "http://127.0.0.1:8080/grpc",
			origin: "http://127.0.0.1:8080",
			want:   true,
		},
		{
			name:   "different scheme on direct TLS is refused",
			url:    "https://budget.example/grpc",
			origin: "http://budget.example",
			want:   false,
		},
		{
			name:       "different scheme behind trusted https proxy is refused",
			url:        "http://budget.example/grpc",
			remoteAddr: "172.18.0.2:40000",
			forwarded:  "https",
			origin:     "http://budget.example",
			proxies:    []*net.IPNet{dockerNet},
			want:       false,
		},
		{
			name:       "different scheme behind trusted http proxy is refused",
			url:        "http://budget.example/grpc",
			remoteAddr: "172.18.0.2:40000",
			forwarded:  "http",
			origin:     "https://budget.example",
			proxies:    []*net.IPNet{dockerNet},
			want:       false,
		},
		{
			name:      "different scheme with configured public address is refused",
			url:       "http://budget.example/grpc",
			appOrigin: "https://budget.example",
			origin:    "http://budget.example",
			want:      false,
		},
		{
			name:       "two proxies in a row: trusted http header with configured https public address allows https origin",
			url:        "http://budget.example/grpc",
			remoteAddr: "172.18.0.2:40000",
			forwarded:  "http",
			appOrigin:  "https://budget.example",
			origin:     "https://budget.example",
			proxies:    []*net.IPNet{dockerNet},
			want:       true,
		},
		{
			name:       "trusted https header with configured https public address refuses http origin",
			url:        "http://budget.example/grpc",
			remoteAddr: "172.18.0.2:40000",
			forwarded:  "https",
			appOrigin:  "https://budget.example",
			origin:     "http://budget.example",
			proxies:    []*net.IPNet{dockerNet},
			want:       false,
		},
		{
			name:        "nothing configured for host with trusted https header refuses http origin",
			url:         "http://budget.example/grpc",
			remoteAddr:  "172.18.0.2:40000",
			forwarded:   "https",
			noAppOrigin: true,
			origin:      "http://budget.example",
			proxies:     []*net.IPNet{dockerNet},
			want:        false,
		},
		{
			name:   "different host with known scheme is refused",
			url:    "https://budget.example/grpc",
			origin: "https://other.example",
			want:   false,
		},
		{
			name:   "different host with unknown scheme is refused",
			url:    "http://budget.example/grpc",
			origin: "https://other.example",
			want:   false,
		},
		{
			name:   "different port is refused",
			url:    "https://budget.example/grpc",
			origin: "https://budget.example:8443",
			want:   false,
		},
		{
			name:   "non-http scheme is refused",
			url:    "https://budget.example/grpc",
			origin: "ftp://budget.example",
			want:   false,
		},
		{
			name:   "null origin is refused",
			url:    "https://budget.example/grpc",
			origin: "null",
			want:   false,
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			var logs bytes.Buffer
			appOrigin := test.appOrigin
			if appOrigin == "" && !test.noAppOrigin {
				appOrigin = "https://app.example"
			}
			cfg := Config{
				AppOrigin:      appOrigin,
				TrustedProxies: test.proxies,
				Logger:         slog.New(slog.NewTextHandler(&logs, nil)),
			}
			req := httptest.NewRequest(http.MethodPost, test.url, nil)
			if test.remoteAddr != "" {
				req.RemoteAddr = test.remoteAddr
			}
			req.Header.Set("Origin", test.origin)
			if test.forwarded != "" {
				req.Header.Set("X-Forwarded-Proto", test.forwarded)
			}
			if got := grpcBridgeOriginAllowed(req, cfg); got != test.want {
				t.Errorf("the tunnel: %v, want %v", got, test.want)
			}
			if got := writeCORS(httptest.NewRecorder(), req, cfg); got != test.want {
				t.Errorf("the routes: %v, want %v", got, test.want)
			}
			if got := adminSessionOriginAllowed(httptest.NewRecorder(), req, cfg); got != test.want {
				t.Errorf("the console: %v, want %v", got, test.want)
			}
			logged := logs.String()
			warnCount := strings.Count(logged, "CASHFLUX_SERVER_TRUSTED_PROXIES")
			if test.wantWarn && warnCount != 1 {
				t.Errorf("expected exactly 1 warning naming CASHFLUX_SERVER_TRUSTED_PROXIES, got %d (%q)", warnCount, logged)
			}
			if !test.wantWarn && warnCount != 0 {
				t.Errorf("expected no warning, got %q", logged)
			}
		})
	}
}

// A suspended account sees that it is suspended, cannot pair devices or start checkout, and may
// still open the billing portal only to cancel a running paid subscription.
func TestWhatASuspendedAccountCanDo(t *testing.T) {
	stripe := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]string{"url": "https://billing.stripe.example/session"})
	}))
	defer stripe.Close()

	store := openTestStore(t)
	createAdminSessionUser(t, store, "member", operatorPassword, RoleMember)
	now := time.Now().UTC()
	if err := store.PutSubscription(Subscription{
		UserID: "local:member", Provider: "stripe", ProviderCustomer: "cus_1", ProviderSubscription: "sub_1",
		Status: "active", Plan: "personal_monthly", CurrentPeriodEnd: now.AddDate(0, 1, 0), UpdatedAt: now,
	}); err != nil {
		t.Fatal(err)
	}
	cfg := Config{
		AuthMode:              "token",
		DevMode:               true,
		Token:                 "break-glass",
		SessionKey:            "admin-session-test-key",
		Billing:               true,
		StripeAPIBaseURL:      stripe.URL,
		StripeSecretKey:       "sk_test_123",
		StripePriceAnnual:     "price_annual",
		StripePriceMonthly:    "price_monthly",
		StripeSuccessURL:      "https://app.example/success",
		StripeCancelURL:       "https://app.example/cancel",
		StripePortalReturnURL: "https://app.example/portal",
		Metrics:               NewMetrics(),
	}
	h := NewMux(cfg, store)

	for _, suspended := range []bool{false, true} {
		if err := store.SetUserSuspended("local:member", suspended, now); err != nil {
			t.Fatal(err)
		}
		w := operatorRequest(t, cfg, h, "local:member", http.MethodGet, "/v1/me", "")
		var me MeResponse
		if err := json.Unmarshal(w.Body.Bytes(), &me); err != nil || w.Code != http.StatusOK {
			t.Fatalf("suspended %v: %d %s", suspended, w.Code, w.Body)
		}
		if me.Suspended != suspended || me.Subscription.Active == suspended || me.Subscription.Status != "active" {
			t.Errorf("suspended %v: the profile is %+v", suspended, me)
		}
		// Pairing and checkout are refused when suspended.
		for _, path := range []string{"/v1/devices/pair", "/v1/billing/checkout"} {
			w := operatorRequest(t, cfg, h, "local:member", http.MethodPost, path, "")
			if refused := w.Code == http.StatusForbidden; refused != suspended {
				t.Errorf("suspended %v: %s gives %d %s", suspended, path, w.Code, w.Body)
			}
		}
		// Billing portal stays reachable while a paid subscription is still running, so a suspended
		// person can cancel it.
		if w := operatorRequest(t, cfg, h, "local:member", http.MethodPost, "/v1/billing/portal", ""); w.Code != http.StatusOK {
			t.Errorf("suspended %v with running sub: /v1/billing/portal gives %d %s, want 200", suspended, w.Code, w.Body)
		}
	}

	// Once the subscription is canceled (no longer running), a suspended account is refused the portal too.
	if err := store.PutSubscription(Subscription{
		UserID: "local:member", Provider: "stripe", ProviderCustomer: "cus_1", ProviderSubscription: "sub_1",
		Status: "canceled", Plan: "personal_monthly", CurrentPeriodEnd: now.AddDate(0, 1, 0), UpdatedAt: now.Add(time.Second),
	}); err != nil {
		t.Fatal(err)
	}
	if w := operatorRequest(t, cfg, h, "local:member", http.MethodPost, "/v1/billing/portal", ""); w.Code != http.StatusForbidden {
		t.Errorf("suspended with canceled sub: /v1/billing/portal gives %d %s, want 403", w.Code, w.Body)
	}

	// A suspended account with no subscription at all is also refused the portal.
	createAdminSessionUser(t, store, "nosub", operatorPassword, RoleMember)
	if err := store.SetUserSuspended("local:nosub", true, now); err != nil {
		t.Fatal(err)
	}
	if w := operatorRequest(t, cfg, h, "local:nosub", http.MethodPost, "/v1/billing/portal", ""); w.Code != http.StatusForbidden {
		t.Errorf("suspended without sub: /v1/billing/portal gives %d %s, want 403", w.Code, w.Body)
	}

	// Without billing enabled, /v1/me still reports Suspended: true and Active: false.
	cfg.Billing = false
	w := operatorRequest(t, cfg, NewMux(cfg, store), "local:member", http.MethodGet, "/v1/me", "")
	var me MeResponse
	if err := json.Unmarshal(w.Body.Bytes(), &me); err != nil || !me.Suspended || me.Subscription.Active {
		t.Errorf("without billing the profile is %+v, %v", me, err)
	}
}
