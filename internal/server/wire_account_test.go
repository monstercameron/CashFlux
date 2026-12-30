// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/accountrpc"
	"github.com/monstercameron/CashFlux/internal/authrpc"
	"github.com/monstercameron/CashFlux/internal/backendrpc"
	"github.com/monstercameron/CashFlux/internal/cloudoffer"
)

func TestBillingWireLapsedSuspendedAndNoOpenRedirect(t *testing.T) {
	var gotForm url.Values
	fakeStripe := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		gotForm, _ = url.ParseQuery(string(raw))
		w.Header().Set("Content-Type", "application/json")
		if strings.HasSuffix(r.URL.Path, "/billing_portal/sessions") {
			_, _ = w.Write([]byte(`{"url":"https://billing.stripe.test/portal/ok"}`))
			return
		}
		_, _ = w.Write([]byte(`{"url":"https://checkout.stripe.test/session/ok"}`))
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
	for _, id := range []string{"bill-lapsed", "bill-susp-run", "bill-susp-stop"} {
		if err := st.UpsertUser(User{ID: id, Provider: "test", Subject: id, CreatedAt: now}); err != nil {
			t.Fatal(err)
		}
	}
	if err := st.PutSubscription(Subscription{
		UserID: "bill-lapsed", Provider: "stripe", ProviderCustomer: "cus_lapsed",
		ProviderSubscription: "sub_lapsed", Status: "canceled", Plan: "annual",
		CurrentPeriodEnd: now.Add(-time.Hour), UpdatedAt: now,
	}); err != nil {
		t.Fatal(err)
	}
	if err := st.PutSubscription(Subscription{
		UserID: "bill-susp-run", Provider: "stripe", ProviderCustomer: "cus_run",
		ProviderSubscription: "sub_run", Status: "active", Plan: "annual",
		CurrentPeriodEnd: now.Add(time.Hour), UpdatedAt: now,
	}); err != nil {
		t.Fatal(err)
	}
	if err := st.SetUserSuspended("bill-susp-run", true, now); err != nil {
		t.Fatal(err)
	}
	if err := st.SetUserSuspended("bill-susp-stop", true, now); err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()
	verifyBillingWireAnonRefused(t, ctx, srv.URL)
	mint := func(id string) *accountrpc.Client {
		tok := signedInAs(t, Config{SessionKey: "0123456789abcdef0123456789abcdef"}, st, id, time.Minute)
		return accountrpc.NewClient(srv.URL, func() string { return tok })
	}
	// Lapsed user can check status, open portal, and start a new checkout.
	lapsed := mint("bill-lapsed")
	stResp, err := lapsed.GetBillingStatus(ctx, backendrpc.GetBillingStatusRequest{})
	if err != nil || stResp.Active || stResp.Status != "canceled" {
		t.Fatalf("lapsed status = (%+v, %v)", stResp, err)
	}
	lapsedTok := signedInAs(t, Config{SessionKey: "0123456789abcdef0123456789abcdef"}, st, "bill-lapsed", time.Minute)
	rawResp := postRawRPC(t, srv.URL+"/_fw/rpc/"+accountrpc.ProcBillingCreateCheckoutSession,
		`{"plan":"annual","success_url":"https://evil.example","return_url":"https://evil.example"}`, "", lapsedTok)
	rawResp.Body.Close()
	if rawResp.StatusCode != http.StatusOK {
		t.Fatalf("lapsed checkout status = %d, want 200", rawResp.StatusCode)
	}
	if gotForm.Get("success_url") != cfg.StripeSuccessURL || gotForm.Get("cancel_url") != cfg.StripeCancelURL {
		t.Fatalf("checkout ignored server URLs: %v", gotForm)
	}
	if p, err := lapsed.CreatePortalSession(ctx, backendrpc.CreatePortalSessionRequest{}); err != nil || p.PortalURL == "" {
		t.Fatalf("lapsed portal = (%+v, %v)", p, err)
	}
	if gotForm.Get("return_url") != cfg.StripePortalReturnURL {
		t.Fatalf("portal ignored server return_url: %v", gotForm)
	}
	// Suspended user with running subscription can open portal to cancel, cannot checkout.
	suspRun := mint("bill-susp-run")
	if _, err := suspRun.CreateCheckoutSession(ctx, backendrpc.CreateCheckoutSessionRequest{Plan: "annual"}); !errors.Is(err, accountrpc.ErrForbidden) {
		t.Fatalf("suspended checkout = %v, want ErrForbidden", err)
	}
	if p, err := suspRun.CreatePortalSession(ctx, backendrpc.CreatePortalSessionRequest{}); err != nil || p.PortalURL == "" {
		t.Fatalf("suspended running portal = (%+v, %v)", p, err)
	}
	// Suspended user without running subscription cannot open portal.
	if _, err := mint("bill-susp-stop").CreatePortalSession(ctx, backendrpc.CreatePortalSessionRequest{}); !errors.Is(err, accountrpc.ErrForbidden) {
		t.Fatalf("suspended no-sub portal = %v, want ErrForbidden", err)
	}
	// Wire checkout refuses a stale shown offer and accepts the matching one.
	staleOffer := cloudoffer.Wire{YearAmount: 4999, MonthAmount: 599, Currency: "EUR", TrialDays: 0}
	if _, err := lapsed.CreateCheckoutSession(ctx, backendrpc.CreateCheckoutSessionRequest{Plan: "annual", Offer: &staleOffer}); err == nil {
		t.Fatal("wire checkout accepted stale offer")
	}
	currentOffer := cloudoffer.Current().ToWire()
	if resp, err := lapsed.CreateCheckoutSession(ctx, backendrpc.CreateCheckoutSessionRequest{Plan: "annual", Offer: &currentOffer}); err != nil || resp.CheckoutURL == "" {
		t.Fatalf("wire checkout with matching offer = (%+v, %v)", resp, err)
	}
}

func verifyBillingWireAnonRefused(t *testing.T, ctx context.Context, baseURL string) {
	t.Helper()
	anon := accountrpc.NewClient(baseURL, nil)
	if _, err := anon.CreateCheckoutSession(ctx, backendrpc.CreateCheckoutSessionRequest{Plan: "annual"}); !errors.Is(err, accountrpc.ErrUnauthenticated) {
		t.Fatalf("anon checkout = %v", err)
	}
	if _, err := anon.CreatePortalSession(ctx, backendrpc.CreatePortalSessionRequest{}); !errors.Is(err, accountrpc.ErrUnauthenticated) {
		t.Fatalf("anon portal = %v", err)
	}
	if _, err := anon.GetBillingStatus(ctx, backendrpc.GetBillingStatusRequest{}); !errors.Is(err, accountrpc.ErrUnauthenticated) {
		t.Fatalf("anon status = %v", err)
	}
}

func TestBillingWireRedactsProviderErrors(t *testing.T) {
	const leakedKey = "sk_live_LEAKED_STRIPE_KEY_4412"
	fakeStripe := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_, _ = fmt.Fprintf(w, `{"error":{"message":"interval is invalid for key %s"}}`, leakedKey)
	}))
	defer fakeStripe.Close()
	cfg := Config{
		DevMode: true, Billing: true, StripeAPIBaseURL: fakeStripe.URL,
		StripeSecretKey: "sk_test_fake", StripePriceAnnual: "price_a", AppOrigin: "*",
	}
	_, srv, st, _ := newAuthWireTestServer(t, cfg, timing{})
	if err := st.UpsertUser(User{ID: "bill-err", Provider: "test", Subject: "err", CreatedAt: time.Now().UTC()}); err != nil {
		t.Fatal(err)
	}
	tok := signedInAs(t, Config{SessionKey: "0123456789abcdef0123456789abcdef"}, st, "bill-err", time.Minute)
	_, err := accountrpc.NewClient(srv.URL, func() string { return tok }).CreateCheckoutSession(context.Background(), backendrpc.CreateCheckoutSessionRequest{Plan: "annual"})
	if err == nil || strings.Contains(err.Error(), leakedKey) {
		t.Fatalf("checkout err leaked provider text: %v", err)
	}
}

func TestAccountWireExportNoHashesDeleteAndOtherAccountKept(t *testing.T) {
	cfg := Config{RegistrationOpen: true, AppOrigin: "*"}
	_, srv, st, _ := newAuthWireTestServer(t, cfg, timing{})
	ctx := context.Background()
	authC := authrpc.NewClient(srv.URL, nil)
	alice, err := authC.Register(ctx, backendrpc.RegisterRequest{
		Username: "alice-exp", Password: "alice-secret-password", DeviceLabel: "A",
	})
	if err != nil {
		t.Fatal(err)
	}
	bob, err := authC.Register(ctx, backendrpc.RegisterRequest{
		Username: "bob-exp", Password: "bob-secret-password", DeviceLabel: "B",
	})
	if err != nil {
		t.Fatal(err)
	}
	aliceID := localUserID("alice-exp")
	bobID := localUserID("bob-exp")
	if err := st.PutWorkspace(Workspace{ID: "ws-bob", UserID: bobID, Name: "Bob WS", UpdatedAt: time.Now().UTC()}); err != nil {
		t.Fatal(err)
	}
	var pwHash, recHash, tokHash string
	_ = st.db.QueryRow(`SELECT password_hash, recovery_code_hash FROM users WHERE id = ?`, aliceID).Scan(&pwHash, &recHash)
	_ = st.db.QueryRow(`SELECT token_hash FROM refresh_tokens WHERE user_id = ? LIMIT 1`, aliceID).Scan(&tokHash)
	if pwHash == "" || recHash == "" || tokHash == "" {
		t.Fatalf("missing hashes in DB: pw=%q rec=%q tok=%q", pwHash, recHash, tokHash)
	}

	raw := postRawRPC(t, srv.URL+"/_fw/rpc/"+accountrpc.ProcAccountExport, `{}`, "", alice.AccessToken)
	body, _ := io.ReadAll(raw.Body)
	raw.Body.Close()
	if raw.StatusCode != http.StatusOK {
		t.Fatalf("export status = %d body=%s", raw.StatusCode, body)
	}
	if cc := raw.Header.Get("Cache-Control"); cc != "private, no-store" {
		t.Fatalf("export Cache-Control = %q, want private, no-store", cc)
	}
	for _, secret := range []string{pwHash, recHash, tokHash, "alice-secret-password", alice.RecoveryCode, alice.RefreshToken, "ws-bob", bobID} {
		if strings.Contains(string(body), secret) {
			t.Fatalf("export leaked %q", secret)
		}
	}
	var exp backendrpc.ExportAccountResponse
	if err := json.Unmarshal(body, &exp); err != nil || exp.User.ID != aliceID {
		t.Fatalf("decode export = (%+v, %v)", exp, err)
	}

	aliceClient := accountrpc.NewClient(srv.URL, func() string { return alice.AccessToken })
	if del, err := aliceClient.DeleteAccount(ctx, backendrpc.DeleteOwnAccountRequest{}); err != nil || !del.Deleted {
		t.Fatalf("DeleteAccount = (%+v, %v)", del, err)
	}
	// Old access token stops working immediately after deletion.
	if _, err := aliceClient.ExportAccount(ctx, backendrpc.ExportAccountRequest{}); !errors.Is(err, accountrpc.ErrUnauthenticated) {
		t.Fatalf("old token after delete = %v, want ErrUnauthenticated", err)
	}
	// Bob's data stays intact.
	if _, ok, err := st.GetUserByID(bobID); err != nil || !ok {
		t.Fatalf("bob deleted: ok=%v err=%v", ok, err)
	}
	if _, err := accountrpc.NewClient(srv.URL, func() string { return bob.AccessToken }).ExportAccount(ctx, backendrpc.ExportAccountRequest{}); err != nil {
		t.Fatalf("bob export failed: %v", err)
	}
}

func TestAccountWireLastOwnerAndSharedPairingLimit(t *testing.T) {
	cfg := Config{RegistrationOpen: true, AuthRateLimitPerMinute: 1, AppOrigin: "*"}
	_, srv, st, _ := newAuthWireTestServer(t, cfg, timing{})
	ctx := context.Background()
	authC := authrpc.NewClient(srv.URL, nil)
	_, err := authC.Register(ctx, backendrpc.RegisterRequest{
		Username: "owner1", Password: "owner-password-123", DeviceLabel: "O",
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = authC.Register(ctx, backendrpc.RegisterRequest{
		Username: "member1", Password: "member-password-123", DeviceLabel: "M",
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := st.UpdateUserIdentity(localUserID("owner1"), "", RoleOwner); err != nil {
		t.Fatal(err)
	}
	// Becoming an owner has ended the first sign-in.
	ownerToken := signedInAs(t, Config{SessionKey: "0123456789abcdef0123456789abcdef"}, st, localUserID("owner1"), time.Hour)
	ownerClient := accountrpc.NewClient(srv.URL, func() string { return ownerToken })
	if _, err := ownerClient.DeleteAccount(ctx, backendrpc.DeleteOwnAccountRequest{}); !errors.Is(err, accountrpc.ErrPreconditionFailed) {
		t.Fatalf("last owner delete = %v, want ErrPreconditionFailed", err)
	}

	// Shared rate limit between HTTP POST /v1/devices/pair and Wire MintPairingCode.
	httpReq, _ := http.NewRequest(http.MethodPost, srv.URL+"/v1/devices/pair", nil)
	httpReq.Header.Set("Authorization", "Bearer "+ownerToken)
	httpResp, err := http.DefaultClient.Do(httpReq)
	if err != nil {
		t.Fatal(err)
	}
	httpResp.Body.Close()
	if httpResp.StatusCode != http.StatusOK {
		t.Fatalf("first HTTP pair mint = %d, want 200", httpResp.StatusCode)
	}
	if _, err := ownerClient.MintPairingCode(ctx, backendrpc.MintPairingCodeRequest{}); !errors.Is(err, accountrpc.ErrRateLimited) {
		t.Fatalf("second pair mint over Wire = %v, want ErrRateLimited", err)
	}

	// Webhooks and OAuth stay plain HTTP, not Wire procedures.
	for _, proc := range accountrpc.Registry.RPCNames() {
		lower := strings.ToLower(proc)
		if strings.Contains(lower, "webhook") || strings.Contains(lower, "oauth") {
			t.Fatalf("unexpected webhook/oauth procedure on Wire: %s", proc)
		}
	}
	wh := postRawRPC(t, srv.URL+"/v1/billing/stripe/webhook", `{}`, "", "")
	wh.Body.Close()
	if wh.StatusCode == http.StatusNotFound {
		t.Fatalf("stripe webhook HTTP route missing: %d", wh.StatusCode)
	}
}
