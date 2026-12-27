// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/accountrpc"
	"github.com/monstercameron/CashFlux/internal/backendrpc"
)

// TestBillingStatusSuspendedAccount verifies that both GET /v1/billing/status and Wire
// BillingGetStatus report Active=false for a suspended account, matching IsCloudActive,
// GET /v1/me, and GetEntitlement regardless of whether billing is enabled.
func TestBillingStatusSuspendedAccount(t *testing.T) {
	now := time.Now().UTC()
	cases := []struct {
		name    string
		billing bool
		wantSt  string
	}{
		{name: "billing enabled with active subscription", billing: true, wantSt: "active"},
		{name: "billing disabled self-host", billing: false, wantSt: "disabled"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := Config{
				DevMode:   true,
				Billing:   tc.billing,
				AppOrigin: "*",
			}
			_, srv, st, _ := newAuthWireTestServer(t, cfg, timing{})
			if err := st.UpsertUser(User{ID: "susp-user", Provider: "test", Subject: "susp-user", CreatedAt: now}); err != nil {
				t.Fatal(err)
			}
			if tc.billing {
				if err := st.PutSubscription(Subscription{
					UserID: "susp-user", Provider: "stripe", ProviderCustomer: "cus_susp",
					ProviderSubscription: "sub_susp", Status: "active", Plan: "annual",
					CurrentPeriodEnd: now.Add(24 * time.Hour), UpdatedAt: now,
				}); err != nil {
					t.Fatal(err)
				}
			}
			if err := st.SetUserSuspended("susp-user", true, now); err != nil {
				t.Fatal(err)
			}

			tok := mintTestSession(t, Config{SessionKey: "0123456789abcdef0123456789abcdef"}, "susp-user", time.Minute)
			// 1. Wire BillingGetStatus
			client := accountrpc.NewClient(srv.URL, func() string { return tok })
			wireResp, err := client.GetBillingStatus(context.Background(), backendrpc.GetBillingStatusRequest{})
			if err != nil {
				t.Fatalf("Wire GetBillingStatus: %v", err)
			}
			if wireResp.Active {
				t.Errorf("Wire GetBillingStatus Active = true for suspended user, want false (resp=%+v)", wireResp)
			}
			if wireResp.Status != tc.wantSt {
				t.Errorf("Wire GetBillingStatus Status = %q, want %q", wireResp.Status, tc.wantSt)
			}

			// 2. HTTP GET /v1/billing/status
			req, err := http.NewRequest(http.MethodGet, srv.URL+"/v1/billing/status", nil)
			if err != nil {
				t.Fatal(err)
			}
			req.Header.Set("Authorization", "Bearer "+tok)
			httpResp, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatalf("HTTP GET /v1/billing/status: %v", err)
			}
			defer httpResp.Body.Close()
			if httpResp.StatusCode != http.StatusOK {
				t.Fatalf("HTTP status = %d, want 200", httpResp.StatusCode)
			}
			var got struct {
				Status string `json:"status"`
				Active bool   `json:"active"`
			}
			if err := json.NewDecoder(httpResp.Body).Decode(&got); err != nil {
				t.Fatalf("decode response: %v", err)
			}
			if got.Active {
				t.Errorf("HTTP /v1/billing/status active = true for suspended user, want false (resp=%+v)", got)
			}
			if got.Status != tc.wantSt {
				t.Errorf("HTTP /v1/billing/status status = %q, want %q", got.Status, tc.wantSt)
			}

			// 3. Reinstating restores Active=true.
			if err := st.SetUserSuspended("susp-user", false, now); err != nil {
				t.Fatal(err)
			}
			reinstated, err := client.GetBillingStatus(context.Background(), backendrpc.GetBillingStatusRequest{})
			if err != nil {
				t.Fatalf("Wire GetBillingStatus after reinstate: %v", err)
			}
			if !reinstated.Active {
				t.Errorf("Wire GetBillingStatus Active = false after reinstate, want true (resp=%+v)", reinstated)
			}
		})
	}
}

// Verify NewMux directly as well (non-Wire server).
func TestHTTPBillingStatusSuspendedAccountOnMux(t *testing.T) {
	now := time.Now().UTC()
	st := openTestStore(t)
	if err := st.UpsertUser(User{ID: "u-susp", Provider: "test", Subject: "u-susp", CreatedAt: now}); err != nil {
		t.Fatal(err)
	}
	if err := st.SetUserSuspended("u-susp", true, now); err != nil {
		t.Fatal(err)
	}
	cfg := Config{AuthMode: "oauth", SessionKey: "0123456789abcdef0123456789abcdef", Billing: false}
	h := NewMux(cfg, st)
	tok := mintTestSession(t, cfg, "u-susp", time.Minute)
	req := httptest.NewRequest(http.MethodGet, "/v1/billing/status", nil)
	req.Header.Set("Authorization", "Bearer "+tok)
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", rr.Code, rr.Body.String())
	}
	var got struct {
		Status string `json:"status"`
		Active bool   `json:"active"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.Active {
		t.Fatalf("expected active=false for suspended user on NewMux, got %+v", got)
	}
}
