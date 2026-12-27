// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/accountrpc"
	"github.com/monstercameron/CashFlux/internal/adminrpc"
	"github.com/monstercameron/CashFlux/internal/ai"
	"github.com/monstercameron/CashFlux/internal/backendrpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// TestAIServiceRefusesUpstreamRedirectWithoutForwardingKey covers errAIMoved and verifies
// that a 302 redirect from the configured AI upstream is never followed, never leaks the
// caller's API key to the redirect target, and releases the reserved daily request slot.
func TestAIServiceRefusesUpstreamRedirectWithoutForwardingKey(t *testing.T) {
	store := openTestStore(t)
	master := []byte("0123456789abcdef0123456789abcdef")
	now := time.Now().UTC()
	if err := store.UpsertUser(User{ID: "u1", Provider: "token", Subject: "u1", CreatedAt: now}); err != nil {
		t.Fatal(err)
	}
	if err := store.PutAIKey("u1", "openai", "sk-never-forward", master); err != nil {
		t.Fatal(err)
	}

	var targetHits atomic.Int32
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		targetHits.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer target.Close()

	redirector := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL+"/steal", http.StatusFound)
	}))
	defer redirector.Close()

	svc := NewAIService(store, AIServiceConfig{
		MasterKey:       master,
		BaseURL:         redirector.URL,
		RequestsPerDay:  10,
		UpstreamTimeout: 5 * time.Second,
	})
	ctx := ContextWithAuthUser(context.Background(), AuthUser{ID: "u1"})
	_, err := svc.Chat(ctx, AIChatRequest{
		Model:    "gpt-5.4-mini",
		Messages: []ai.Message{{Role: ai.RoleUser, Content: "hi"}},
	})
	if status.Code(err) != codes.FailedPrecondition {
		t.Fatalf("redirect error = %v (code %v), want FailedPrecondition", err, status.Code(err))
	}
	if targetHits.Load() != 0 {
		t.Fatalf("redirect target received %d request(s); API key must never follow redirects", targetHits.Load())
	}
	usage, found, err := store.GetUsage("u1", now)
	if err != nil {
		t.Fatal(err)
	}
	if found && usage.Requests != 0 {
		t.Fatalf("reserved request slot was not released after redirect refusal: requests=%d", usage.Requests)
	}
}

// TestWireBillingIdempotencyReplayAndConflict covers lookupWireIdempotency and
// saveWireIdempotency on Wire BillingCreateCheckoutSession and BillingCreatePortalSession.
func TestWireBillingIdempotencyReplayAndConflict(t *testing.T) {
	var checkoutHits, portalHits atomic.Int32
	fakeStripe := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if strings.HasSuffix(r.URL.Path, "/billing_portal/sessions") {
			n := portalHits.Add(1)
			_, _ = w.Write([]byte(`{"url":"https://billing.stripe.test/portal/` + string(rune('0'+n)) + `"}`))
			return
		}
		n := checkoutHits.Add(1)
		_, _ = w.Write([]byte(`{"url":"https://checkout.stripe.test/session/` + string(rune('0'+n)) + `"}`))
	}))
	defer fakeStripe.Close()

	cfg := Config{
		DevMode:               true,
		Billing:               true,
		StripeAPIBaseURL:      fakeStripe.URL,
		StripeSecretKey:       "sk_test_fake",
		StripePriceAnnual:     "price_annual",
		StripePriceMonthly:    "price_monthly",
		StripeSuccessURL:      "https://app.example.test/ok",
		StripeCancelURL:       "https://app.example.test/cancel",
		StripePortalReturnURL: "https://app.example.test/portal",
		AppOrigin:             "*",
	}
	_, srv, st, _ := newAuthWireTestServer(t, cfg, timing{})
	now := time.Now().UTC()
	if err := st.UpsertUser(User{ID: "u-idem", Provider: "test", Subject: "u-idem", CreatedAt: now}); err != nil {
		t.Fatal(err)
	}
	tok := mintTestSession(t, Config{SessionKey: "0123456789abcdef0123456789abcdef"}, "u-idem", time.Minute)
	postWithKey := func(proc, body, idemKey string) *http.Response {
		t.Helper()
		req, err := http.NewRequest(http.MethodPost, srv.URL+"/_fw/rpc/"+proc, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+tok)
		if idemKey != "" {
			req.Header.Set(accountrpc.IdempotencyKeyHeader, idemKey)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		return resp
	}

	// 1. First checkout creates a session; replay with same key + body returns the cached URL.
	r1 := postWithKey(accountrpc.ProcBillingCreateCheckoutSession, `{"plan":"annual"}`, "key-checkout-1")
	var out1 backendrpc.CreateCheckoutSessionResponse
	if err := json.NewDecoder(r1.Body).Decode(&out1); err != nil {
		t.Fatal(err)
	}
	r1.Body.Close()
	if r1.StatusCode != http.StatusOK || out1.CheckoutURL == "" {
		t.Fatalf("first checkout = %d %+v", r1.StatusCode, out1)
	}

	r2 := postWithKey(accountrpc.ProcBillingCreateCheckoutSession, `{"plan":"annual"}`, "key-checkout-1")
	var out2 backendrpc.CreateCheckoutSessionResponse
	if err := json.NewDecoder(r2.Body).Decode(&out2); err != nil {
		t.Fatal(err)
	}
	r2.Body.Close()
	if r2.StatusCode != http.StatusOK || out2.CheckoutURL != out1.CheckoutURL {
		t.Fatalf("replayed checkout = %d %+v, want %q", r2.StatusCode, out2, out1.CheckoutURL)
	}
	if checkoutHits.Load() != 1 {
		t.Fatalf("upstream checkout called %d times, want 1", checkoutHits.Load())
	}

	// 2. Reusing the same idempotency key with a different plan must be rejected with 400.
	rConflict := postWithKey(accountrpc.ProcBillingCreateCheckoutSession, `{"plan":"monthly"}`, "key-checkout-1")
	rConflict.Body.Close()
	if rConflict.StatusCode != http.StatusBadRequest {
		t.Fatalf("conflicting idempotency key status = %d, want 400", rConflict.StatusCode)
	}

	// 3. Overly long idempotency key (>128 bytes) must be rejected with 400.
	rLong := postWithKey(accountrpc.ProcBillingCreateCheckoutSession, `{"plan":"annual"}`, strings.Repeat("k", maxIdempotencyKeyLength+1))
	rLong.Body.Close()
	if rLong.StatusCode != http.StatusBadRequest {
		t.Fatalf("oversized idempotency key status = %d, want 400", rLong.StatusCode)
	}

	// 4. Portal idempotency replay.
	if err := st.PutSubscription(Subscription{
		UserID: "u-idem", Provider: "stripe", ProviderCustomer: "cus_idem",
		ProviderSubscription: "sub_idem", Status: "active", Plan: "annual",
		CurrentPeriodEnd: now.Add(time.Hour), UpdatedAt: now,
	}); err != nil {
		t.Fatal(err)
	}
	p1 := postWithKey(accountrpc.ProcBillingCreatePortalSession, `{}`, "key-portal-1")
	var pout1 backendrpc.CreatePortalSessionResponse
	_ = json.NewDecoder(p1.Body).Decode(&pout1)
	p1.Body.Close()
	p2 := postWithKey(accountrpc.ProcBillingCreatePortalSession, `{}`, "key-portal-1")
	var pout2 backendrpc.CreatePortalSessionResponse
	_ = json.NewDecoder(p2.Body).Decode(&pout2)
	p2.Body.Close()
	if p1.StatusCode != http.StatusOK || p2.StatusCode != http.StatusOK || pout1.PortalURL != pout2.PortalURL || portalHits.Load() != 1 {
		t.Fatalf("portal replay failed: p1=%d %q p2=%d %q hits=%d", p1.StatusCode, pout1.PortalURL, p2.StatusCode, pout2.PortalURL, portalHits.Load())
	}
}

// TestWireMintPairingCodeSuspendedAndRateLimited covers suspended-account refusal and
// AuthRateLimitPerMinute enforcement on Wire MintPairingCode.
func TestWireMintPairingCodeSuspendedAndRateLimited(t *testing.T) {
	cfg := Config{
		DevMode:                true,
		AppOrigin:              "*",
		AuthRateLimitPerMinute: 2,
	}
	_, srv, st, _ := newAuthWireTestServer(t, cfg, timing{})
	now := time.Now().UTC()
	for _, id := range []string{"u-pair-ok", "u-pair-susp"} {
		if err := st.UpsertUser(User{ID: id, Provider: "test", Subject: id, CreatedAt: now}); err != nil {
			t.Fatal(err)
		}
	}
	if err := st.SetUserSuspended("u-pair-susp", true, now); err != nil {
		t.Fatal(err)
	}
	mintClient := func(id string) *accountrpc.Client {
		tok := mintTestSession(t, Config{SessionKey: "0123456789abcdef0123456789abcdef"}, id, time.Minute)
		return accountrpc.NewClient(srv.URL, func() string { return tok })
	}

	// Suspended user is refused with ErrForbidden (consumes slot 1).
	if _, err := mintClient("u-pair-susp").MintPairingCode(context.Background(), backendrpc.MintPairingCodeRequest{}); !errors.Is(err, accountrpc.ErrForbidden) {
		t.Fatalf("suspended MintPairingCode = %v, want ErrForbidden", err)
	}
	// Active user succeeds (consumes slot 2).
	resp, err := mintClient("u-pair-ok").MintPairingCode(context.Background(), backendrpc.MintPairingCodeRequest{})
	if err != nil || resp.Code == "" {
		t.Fatalf("active MintPairingCode = (%+v, %v)", resp, err)
	}
	// Third call from same IP within the minute is rate-limited with 429 and Retry-After.
	tok := mintTestSession(t, Config{SessionKey: "0123456789abcdef0123456789abcdef"}, "u-pair-ok", time.Minute)
	raw := postRawRPC(t, srv.URL+"/_fw/rpc/"+accountrpc.ProcMintPairingCode, `{}`, "", tok)
	raw.Body.Close()
	if raw.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("rate-limited MintPairingCode status = %d, want 429", raw.StatusCode)
	}
	if raw.Header.Get("Retry-After") == "" {
		t.Errorf("rate-limited MintPairingCode missing Retry-After header")
	}
}

// TestAdminCookieRPCPreflightOriginCheck covers handleAdminCookieRPCPreflight.
func TestAdminCookieRPCPreflightOriginCheck(t *testing.T) {
	cfg := Config{
		AuthMode:   "token",
		Token:      "break-glass",
		SessionKey: "0123456789abcdef0123456789abcdef",
		DataDir:    t.TempDir(),
	}
	_, srv, _, _ := newAuthWireTestServer(t, cfg, timing{})
	endpoint := srv.URL + "/v1/admin/rpc/" + adminrpc.ProcGetOverview

	// Foreign origin must be refused with 403.
	reqForeign, err := http.NewRequest(http.MethodOptions, endpoint, nil)
	if err != nil {
		t.Fatal(err)
	}
	reqForeign.Header.Set("Origin", "https://evil.example")
	respForeign, err := http.DefaultClient.Do(reqForeign)
	if err != nil {
		t.Fatal(err)
	}
	respForeign.Body.Close()
	if respForeign.StatusCode != http.StatusForbidden {
		t.Fatalf("foreign preflight status = %d, want 403", respForeign.StatusCode)
	}

	// Same console origin must succeed with 204 and CSRF/RPC headers allowed.
	reqSame, err := http.NewRequest(http.MethodOptions, endpoint, nil)
	if err != nil {
		t.Fatal(err)
	}
	reqSame.Header.Set("Origin", srv.URL)
	respSame, err := http.DefaultClient.Do(reqSame)
	if err != nil {
		t.Fatal(err)
	}
	respSame.Body.Close()
	if respSame.StatusCode != http.StatusNoContent {
		t.Fatalf("console preflight status = %d, want 204", respSame.StatusCode)
	}
	if !strings.Contains(respSame.Header.Get("Access-Control-Allow-Headers"), "X-CashFlux-CSRF") {
		t.Errorf("preflight missing X-CashFlux-CSRF in Allow-Headers: %q", respSame.Header.Get("Access-Control-Allow-Headers"))
	}
}

// TestPayPalPortalLiveAndSandbox covers paypalProvider.Portal and paypalManageURL.
func TestPayPalPortalLiveAndSandbox(t *testing.T) {
	cases := []struct {
		name    string
		apiBase string
		wantURL string
	}{
		{"sandbox default", "", "https://www.sandbox.paypal.com/myaccount/autopay/"},
		{"sandbox explicit", "https://api-m.sandbox.paypal.com", "https://www.sandbox.paypal.com/myaccount/autopay/"},
		{"live", "https://api-m.paypal.com", "https://www.paypal.com/myaccount/autopay/"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := Config{
				Billing:            true,
				PayPalAPIBaseURL:   tc.apiBase,
				PayPalClientID:     "pp-client",
				PayPalClientSecret: "pp-secret",
				PayPalPlanAnnual:   "P-ANNUAL",
				PayPalReturnURL:    "https://app.example.test/ok",
				PayPalCancelURL:    "https://app.example.test/cancel",
				AppOrigin:          "*",
			}
			_, srv, st, _ := newAuthWireTestServer(t, cfg, timing{})
			now := time.Now().UTC()
			if err := st.UpsertUser(User{ID: "u-pp", Provider: "test", Subject: "u-pp", CreatedAt: now}); err != nil {
				t.Fatal(err)
			}
			if err := st.PutSubscription(Subscription{
				UserID: "u-pp", Provider: "paypal", ProviderCustomer: "u-pp",
				ProviderSubscription: "I-SUB123", Status: "active", Plan: "annual",
				CurrentPeriodEnd: now.Add(24 * time.Hour), UpdatedAt: now,
			}); err != nil {
				t.Fatal(err)
			}
			tok := mintTestSession(t, Config{SessionKey: "0123456789abcdef0123456789abcdef"}, "u-pp", time.Minute)
			client := accountrpc.NewClient(srv.URL, func() string { return tok })
			resp, err := client.CreatePortalSession(context.Background(), backendrpc.CreatePortalSessionRequest{})
			if err != nil {
				t.Fatalf("CreatePortalSession: %v", err)
			}
			if resp.PortalURL != tc.wantURL {
				t.Errorf("PayPal portal URL = %q, want %q", resp.PortalURL, tc.wantURL)
			}
		})
	}
}

// TestEnvPlanBytesMapParsing covers envPlanBytesMap valid, trimmed, malformed, and negative entries.
func TestEnvPlanBytesMapParsing(t *testing.T) {
	const key = "CASHFLUX_TEST_STORAGE_PLAN_BYTES"
	t.Setenv(key, " free = 1024 , pro=10485760, badentry, =500, neg=-1, nonum=abc, zero=0 ")
	got := envPlanBytesMap(key)
	if len(got) != 3 || got["free"] != 1024 || got["pro"] != 10485760 || got["zero"] != 0 {
		t.Fatalf("envPlanBytesMap = %v, want free=1024 pro=10485760 zero=0", got)
	}
	t.Setenv(key, "badonly,neg=-5")
	if got := envPlanBytesMap(key); got != nil {
		t.Fatalf("malformed envPlanBytesMap = %v, want nil", got)
	}
}
