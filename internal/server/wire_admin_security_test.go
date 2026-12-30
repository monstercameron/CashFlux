// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package server

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/adminrpc"
)

func TestAdminWireOwnerLastOwnerAndSelfGuards(t *testing.T) {
	cfg := Config{
		AuthMode:     "token",
		Token:        "break-glass-secret",
		SessionKey:   "0123456789abcdef0123456789abcdef",
		AdminUserIDs: []string{"local:listed"},
	}
	_, srv, st, _ := newAuthWireTestServer(t, cfg, timing{})
	owner := createAdminSessionUser(t, st, "owner", operatorPassword, RoleOwner)
	listed := createAdminSessionUser(t, st, "listed", operatorPassword, RoleMember)
	member := createAdminSessionUser(t, st, "member", operatorPassword, RoleMember)
	now := time.Now().UTC()
	ownerTok := signedInAs(t, cfg, st, owner.ID, time.Hour)
	listedTok := signedInAs(t, cfg, st, listed.ID, time.Hour)
	ownerClient := adminrpc.NewClient(srv.URL, func() string { return ownerTok })
	listedClient := adminrpc.NewClient(srv.URL, func() string { return listedTok })
	ctx := context.Background()

	// Listed non-owner admin cannot create an owner or modify an owner account.
	if _, err := listedClient.CreateUser(ctx, adminrpc.CreateUserRequest{
		Username: "rogue-owner", Password: operatorPassword, Role: RoleOwner,
	}); !errors.Is(err, adminrpc.ErrForbidden) {
		t.Fatalf("listed admin CreateUser(owner) = %v, want ErrForbidden", err)
	}
	if _, err := listedClient.UpdateUser(ctx, adminrpc.UpdateUserRequest{UserID: owner.ID, Role: RoleMember}); !errors.Is(err, adminrpc.ErrForbidden) {
		t.Fatalf("listed admin demote owner = %v, want ErrForbidden", err)
	}
	if _, err := listedClient.DeleteUser(ctx, owner.ID); !errors.Is(err, adminrpc.ErrForbidden) {
		t.Fatalf("listed admin delete owner = %v, want ErrForbidden", err)
	}
	if _, err := listedClient.SetUserSuspended(ctx, adminrpc.SetUserSuspendedRequest{UserID: owner.ID, Suspended: true}); !errors.Is(err, adminrpc.ErrForbidden) {
		t.Fatalf("listed admin suspend owner = %v, want ErrForbidden", err)
	}
	devID, _, err := st.MintPendingDevice("Laptop", now)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := listedClient.AttachPendingDevice(ctx, adminrpc.AttachDeviceRequest{DeviceID: devID, UserID: owner.ID}); !errors.Is(err, adminrpc.ErrForbidden) {
		t.Fatalf("listed admin attach to owner = %v, want ErrForbidden", err)
	}

	// Owner cannot demote, suspend, or delete self (and last owner stays protected).
	if _, err := ownerClient.UpdateUser(ctx, adminrpc.UpdateUserRequest{UserID: owner.ID, Role: RoleMember}); !errors.Is(err, adminrpc.ErrPreconditionFailed) {
		t.Fatalf("owner self-demote = %v, want ErrPreconditionFailed", err)
	}
	if _, err := ownerClient.SetUserSuspended(ctx, adminrpc.SetUserSuspendedRequest{UserID: owner.ID, Suspended: true}); !errors.Is(err, adminrpc.ErrPreconditionFailed) {
		t.Fatalf("owner self-suspend = %v, want ErrPreconditionFailed", err)
	}
	if _, err := ownerClient.DeleteUser(ctx, owner.ID); !errors.Is(err, adminrpc.ErrPreconditionFailed) {
		t.Fatalf("owner self-delete = %v, want ErrPreconditionFailed", err)
	}

	// Even the static server token cannot remove or demote the last active owner. It may suspend one,
	// because it can reinstate the account itself (#868).
	staticClient := adminrpc.NewClient(srv.URL, func() string { return cfg.Token })
	if _, err := staticClient.DeleteUser(ctx, owner.ID); !errors.Is(err, adminrpc.ErrPreconditionFailed) {
		t.Fatalf("static delete last owner = %v, want ErrPreconditionFailed", err)
	}
	if _, err := staticClient.UpdateUser(ctx, adminrpc.UpdateUserRequest{UserID: owner.ID, Role: RoleMember}); !errors.Is(err, adminrpc.ErrPreconditionFailed) {
		t.Fatalf("static demote last owner = %v, want ErrPreconditionFailed", err)
	}
	for _, suspended := range []bool{true, false} {
		if _, err := staticClient.SetUserSuspended(ctx, adminrpc.SetUserSuspendedRequest{UserID: owner.ID, Suspended: suspended}); err != nil {
			t.Fatalf("static suspend last owner %v = %v, want it done", suspended, err)
		}
	}
	ownerTok = signedInAs(t, cfg, st, owner.ID, time.Hour) // the suspension has ended the sign-in before

	// Non-provisional account cannot be deleted via DeleteProvisionalUser.
	if _, err := ownerClient.DeleteProvisionalUser(ctx, member.ID); !errors.Is(err, adminrpc.ErrPreconditionFailed) {
		t.Fatalf("delete provisional member = %v, want ErrPreconditionFailed", err)
	}
}

func TestAdminWireSharedRateLimit(t *testing.T) {
	cfg := Config{
		AuthMode:               "token",
		Token:                  "break-glass-secret",
		SessionKey:             "0123456789abcdef0123456789abcdef",
		HTTPRateLimitPerMinute: 3,
	}
	_, srv, _, _ := newAuthWireTestServer(t, cfg, timing{})
	client := adminrpc.NewClient(srv.URL, func() string { return cfg.Token })
	ctx := context.Background()

	// 2 calls on legacy HTTP + 1 call on Wire exhaust the shared bucket of 3.
	for i := 0; i < 2; i++ {
		req, _ := http.NewRequest(http.MethodGet, srv.URL+"/v1/admin/overview", nil)
		req.Header.Set("Authorization", "Bearer "+cfg.Token)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("old call %d status = %d, want 200", i, resp.StatusCode)
		}
	}
	if _, err := client.GetOverview(ctx); err != nil {
		t.Fatalf("wire call 3 = %v, want ok", err)
	}
	if _, err := client.GetOverview(ctx); !errors.Is(err, adminrpc.ErrRateLimited) {
		t.Fatalf("wire call 4 = %v, want ErrRateLimited", err)
	}
}

func TestAdminWireAuditSingleEntryAndDenial(t *testing.T) {
	cfg := Config{
		AuthMode:   "token",
		Token:      "break-glass-secret",
		SessionKey: "0123456789abcdef0123456789abcdef",
	}
	_, srv, st, _ := newAuthWireTestServer(t, cfg, timing{})
	member := createAdminSessionUser(t, st, "member", operatorPassword, RoleMember)
	memberTok := signedInAs(t, cfg, st, member.ID, time.Hour)
	staticClient := adminrpc.NewClient(srv.URL, func() string { return cfg.Token })
	memberClient := adminrpc.NewClient(srv.URL, func() string { return memberTok })
	ctx := context.Background()

	if _, err := staticClient.GetOverview(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := memberClient.GetOverview(ctx); !errors.Is(err, adminrpc.ErrForbidden) {
		t.Fatalf("member overview = %v, want ErrForbidden", err)
	}
	if _, err := staticClient.SetUserSuspended(ctx, adminrpc.SetUserSuspendedRequest{UserID: member.ID, Suspended: true}); err != nil {
		t.Fatal(err)
	}

	events, err := st.LatestAuditEvents(20)
	if err != nil {
		t.Fatal(err)
	}
	counts := map[string]int{}
	for _, ev := range events {
		counts[ev.Action]++
		if ev.Action == "admin.overview.read" && ev.ActorID != authUserFromToken(cfg.Token).ID {
			t.Errorf("overview actor = %q", ev.ActorID)
		}
		if ev.Action == "admin.overview.denied" && ev.ActorID != member.ID {
			t.Errorf("denied actor = %q", ev.ActorID)
		}
		if ev.Action == "admin.user.suspend" && ev.TargetID != member.ID {
			t.Errorf("suspend target = %q", ev.TargetID)
		}
	}
	for _, want := range []string{"admin.overview.read", "admin.overview.denied", "admin.user.suspend"} {
		if counts[want] != 1 {
			t.Errorf("audit action %q count = %d, want 1 (all=%+v)", want, counts[want], events)
		}
	}

	// Non-admin bearer receives only their own audit events.
	memberTok = signedInAs(t, cfg, st, member.ID, time.Hour) // the suspension has ended the sign-in before
	own, err := memberClient.ListAuditEvents(ctx, adminrpc.ListAuditEventsRequest{Limit: 50})
	if err != nil {
		t.Fatal(err)
	}
	for _, ev := range own.Events {
		if ev.ActorID != member.ID {
			t.Fatalf("member saw foreign audit event: %+v", ev)
		}
	}
	if len(own.Events) != 1 || own.Events[0].Action != "admin.overview.denied" {
		t.Fatalf("member own audit events = %+v", own.Events)
	}
}

func TestAdminWireCORSAndBounds(t *testing.T) {
	cfg := Config{
		AuthMode:   "token",
		Token:      "break-glass-secret",
		SessionKey: "0123456789abcdef0123456789abcdef",
		AppOrigin:  "https://console.example.test",
	}
	_, srv, _, _ := newAuthWireTestServer(t, cfg, timing{})

	// Foreign origin is rejected.
	foreign := postRawRPC(t, srv.URL+"/_fw/rpc/"+adminrpc.ProcGetOverview, `{}`, "https://evil.example.test", cfg.Token)
	_, _ = io.Copy(io.Discard, foreign.Body)
	foreign.Body.Close()
	if foreign.StatusCode != http.StatusForbidden {
		t.Fatalf("foreign origin status = %d, want 403", foreign.StatusCode)
	}

	// Trusted origin is echoed.
	trusted := postRawRPC(t, srv.URL+"/_fw/rpc/"+adminrpc.ProcGetOverview, `{}`, cfg.AppOrigin, cfg.Token)
	_, _ = io.Copy(io.Discard, trusted.Body)
	trusted.Body.Close()
	if trusted.StatusCode != http.StatusOK || trusted.Header.Get("Access-Control-Allow-Origin") != cfg.AppOrigin {
		t.Fatalf("trusted origin status=%d acao=%q", trusted.StatusCode, trusted.Header.Get("Access-Control-Allow-Origin"))
	}

	// Oversized ID and search query rejected.
	tooLong := strings.Repeat("a", adminrpc.MaxIDBytes+1)
	idResp := postRawRPC(t, srv.URL+"/_fw/rpc/"+adminrpc.ProcGetUser, `{"userId":"`+tooLong+`"}`, "", cfg.Token)
	_, _ = io.Copy(io.Discard, idResp.Body)
	idResp.Body.Close()
	if idResp.StatusCode != http.StatusBadRequest {
		t.Fatalf("oversized userId status = %d, want 400", idResp.StatusCode)
	}
	qResp := postRawRPC(t, srv.URL+"/_fw/rpc/"+adminrpc.ProcListUsers, `{"query":"`+tooLong+`"}`, "", cfg.Token)
	_, _ = io.Copy(io.Discard, qResp.Body)
	qResp.Body.Close()
	if qResp.StatusCode != http.StatusBadRequest {
		t.Fatalf("oversized query status = %d, want 400", qResp.StatusCode)
	}

	// Page limit cap honored.
	listResp := postRawRPC(t, srv.URL+"/_fw/rpc/"+adminrpc.ProcListUsers, `{"limit":9999}`, "", cfg.Token)
	body, _ := io.ReadAll(listResp.Body)
	listResp.Body.Close()
	var lr adminrpc.ListUsersResponse
	if err := json.Unmarshal(body, &lr); err != nil {
		t.Fatal(err)
	}
	if lr.Limit != adminrpc.MaxUsersLimit {
		t.Fatalf("ListUsers limit = %d, want capped at %d", lr.Limit, adminrpc.MaxUsersLimit)
	}
}
