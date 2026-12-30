// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package server

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/backendrpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// Promoting an account to owner requires its own sign-in (a password or a linked sign-in service)
// and ends both open pairing codes and pre-promotion sessions in the same transaction.
func TestPromotionToOwnerEndsOpenPairingCodesAndSessions(t *testing.T) {
	t.Run("HTTP promotion ends open codes and pre-promotion sessions", func(t *testing.T) {
		h, cfg, store := operatorServer(t)
		now := time.Now().UTC()
		directCode, _, err := store.MintPairingCode("local:member", now)
		if err != nil {
			t.Fatal(err)
		}
		dev, _, err := store.MintPendingDevice("Laptop", now)
		if err != nil {
			t.Fatal(err)
		}
		attached, attachedCode, err := attachPendingDeviceToUser(store, dev, "local:member", accountCaller{ID: "local:listed"}, now)
		if err != nil || !attached {
			t.Fatalf("attach: ok=%v err=%v", attached, err)
		}
		_, preRefresh, err := issueStoredSessionPair(cfg, store, "local:member", now, "pre-fam", "OldBrowser")
		if err != nil {
			t.Fatal(err)
		}

		// Promote local:member (which has a password) to owner.
		if w := operatorRequest(t, cfg, store, h, "local:cam", http.MethodPatch, "/v1/admin/users/local:member", `{"role":"owner"}`); w.Code != http.StatusOK {
			t.Fatalf("promote: got %d %s", w.Code, w.Body)
		}

		svc := newAuthService(store, cfg)
		for _, tc := range []struct{ name, code string }{
			{"direct code", directCode},
			{"attached device code", attachedCode},
		} {
			if _, err := svc.RedeemPairingCode(context.Background(), backendrpc.RedeemPairingCodeRequest{
				PairingCode: tc.code,
				DeviceLabel: tc.name,
			}); status.Code(err) != codes.Unauthenticated {
				t.Errorf("%s after promotion: got %v, want Unauthenticated", tc.name, err)
			}
		}
		if _, err := svc.RefreshToken(context.Background(), backendrpc.RefreshTokenRequest{
			RefreshToken: preRefresh,
		}); status.Code(err) != codes.Unauthenticated {
			t.Errorf("pre-promotion refresh token after promotion: got %v, want Unauthenticated", err)
		}
		if sessions, err := store.ListRefreshSessionFamilies("local:member", now); err != nil || len(sessions) != 0 {
			t.Errorf("sessions after promotion = %d, err=%v; want 0", len(sessions), err)
		}

		// A fresh code minted after promotion works.
		fresh, _, err := store.MintPairingCode("local:member", now.Add(time.Second))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := svc.RedeemPairingCode(context.Background(), backendrpc.RedeemPairingCodeRequest{
			PairingCode: fresh,
			DeviceLabel: "Fresh",
		}); err != nil {
			t.Errorf("fresh code after promotion: %v", err)
		}
	})

	t.Run("account without password or linked sign-in service cannot become an owner", func(t *testing.T) {
		h, cfg, store := operatorServer(t)
		now := time.Now().UTC()
		const deviceUser = "device:nopass"
		if err := store.UpsertUser(User{ID: deviceUser, Provider: "device", Subject: "nopass", CreatedAt: now}); err != nil {
			t.Fatal(err)
		}
		code, _, err := store.MintPairingCode(deviceUser, now)
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := issueStoredSessionPair(cfg, store, deviceUser, now, "dev-fam", "Phone"); err != nil {
			t.Fatal(err)
		}

		w := operatorRequest(t, cfg, store, h, "local:cam", http.MethodPatch, "/v1/admin/users/"+deviceUser, `{"role":"owner"}`)
		if w.Code != http.StatusPreconditionFailed {
			t.Fatalf("promote passwordless device account: got %d %s, want 412", w.Code, w.Body)
		}
		if !strings.Contains(strings.ToLower(w.Body.String()), "sign-in") {
			t.Errorf("error message should explain sign-in requirement, got %s", w.Body)
		}
		if role, err := store.UserRole(deviceUser); err != nil || role != RoleMember {
			t.Errorf("role after refused promotion = %q, err=%v; want member", role, err)
		}
		if sessions, err := store.ListRefreshSessionFamilies(deviceUser, now); err != nil || len(sessions) != 1 {
			t.Errorf("sessions after refused promotion = %d, err=%v; want 1", len(sessions), err)
		}
		svc := newAuthService(store, cfg)
		if _, err := svc.RedeemPairingCode(context.Background(), backendrpc.RedeemPairingCodeRequest{
			PairingCode: code,
			DeviceLabel: "StillValid",
		}); err != nil {
			t.Errorf("pairing code after refused promotion: %v", err)
		}
	})

	t.Run("linked OAuth account without local password can become an owner and ends prior codes/sessions", func(t *testing.T) {
		h, cfg, store := operatorServer(t)
		now := time.Now().UTC()
		const oauthUser = "github:alice"
		if err := store.UpsertUser(User{ID: oauthUser, Provider: "github", Subject: "alice", Email: "alice@example.com", CreatedAt: now}); err != nil {
			t.Fatal(err)
		}
		code, _, err := store.MintPairingCode(oauthUser, now)
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := issueStoredSessionPair(cfg, store, oauthUser, now, "gh-fam", "Browser"); err != nil {
			t.Fatal(err)
		}

		if w := operatorRequest(t, cfg, store, h, "local:cam", http.MethodPatch, "/v1/admin/users/"+oauthUser, `{"role":"owner"}`); w.Code != http.StatusOK {
			t.Fatalf("promote OAuth account: got %d %s, want 200", w.Code, w.Body)
		}
		if role, err := store.UserRole(oauthUser); err != nil || role != RoleOwner {
			t.Errorf("role = %q, err=%v; want owner", role, err)
		}
		if sessions, err := store.ListRefreshSessionFamilies(oauthUser, now); err != nil || len(sessions) != 0 {
			t.Errorf("sessions after OAuth promotion = %d, err=%v; want 0", len(sessions), err)
		}
		svc := newAuthService(store, cfg)
		if _, err := svc.RedeemPairingCode(context.Background(), backendrpc.RedeemPairingCodeRequest{
			PairingCode: code,
			DeviceLabel: "OldCode",
		}); status.Code(err) != codes.Unauthenticated {
			t.Errorf("code after OAuth promotion: got %v, want Unauthenticated", err)
		}
	})

	t.Run("failed promotion rolls back and keeps open code and session usable", func(t *testing.T) {
		h, cfg, store := operatorServer(t)
		now := time.Now().UTC()
		code, _, err := store.MintPairingCode("local:member", now)
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := issueStoredSessionPair(cfg, store, "local:member", now, "rb-fam", "Browser"); err != nil {
			t.Fatal(err)
		}
		// Colliding username "cam" aborts the promotion transaction.
		if w := operatorRequest(t, cfg, store, h, "local:cam", http.MethodPatch, "/v1/admin/users/local:member", `{"username":"cam","role":"owner"}`); w.Code != http.StatusBadRequest {
			t.Fatalf("colliding promote: got %d %s, want 400", w.Code, w.Body)
		}
		if sessions, err := store.ListRefreshSessionFamilies("local:member", now); err != nil || len(sessions) != 1 {
			t.Errorf("sessions after rolled-back promotion = %d, err=%v; want 1", len(sessions), err)
		}
		svc := newAuthService(store, cfg)
		if _, err := svc.RedeemPairingCode(context.Background(), backendrpc.RedeemPairingCodeRequest{
			PairingCode: code,
			DeviceLabel: "StillValid",
		}); err != nil {
			t.Errorf("code after rolled-back promotion: %v", err)
		}
	})

	t.Run("renaming an existing owner keeps their open code and sessions", func(t *testing.T) {
		h, cfg, store := operatorServer(t)
		now := time.Now().UTC()
		code, _, err := store.MintPairingCode("local:cam", now)
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := issueStoredSessionPair(cfg, store, "local:cam", now, "cam-fam", "Desktop"); err != nil {
			t.Fatal(err)
		}
		if w := operatorRequest(t, cfg, store, h, "local:cam", http.MethodPatch, "/v1/admin/users/local:cam", `{"username":"cam-renamed"}`); w.Code != http.StatusOK {
			t.Fatalf("rename owner: got %d %s", w.Code, w.Body)
		}
		if sessions, err := store.ListRefreshSessionFamilies("local:cam", now); err != nil || len(sessions) != 2 {
			t.Errorf("owner sessions after rename = %d, err=%v; want the desktop and the one that renamed", len(sessions), err)
		}
		svc := newAuthService(store, cfg)
		if _, err := svc.RedeemPairingCode(context.Background(), backendrpc.RedeemPairingCodeRequest{
			PairingCode: code,
			DeviceLabel: "OwnerSecondDevice",
		}); err != nil {
			t.Errorf("owner code after rename: %v", err)
		}
	})

	t.Run("SetUserRole promotion ends open codes and sessions", func(t *testing.T) {
		_, cfg, store := operatorServer(t)
		now := time.Now().UTC()
		code, _, err := store.MintPairingCode("local:member", now)
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := issueStoredSessionPair(cfg, store, "local:member", now, "sr-fam", "Browser"); err != nil {
			t.Fatal(err)
		}
		if err := store.SetUserRole("local:member", RoleOwner); err != nil {
			t.Fatal(err)
		}
		if sessions, err := store.ListRefreshSessionFamilies("local:member", now); err != nil || len(sessions) != 0 {
			t.Errorf("sessions after SetUserRole(RoleOwner) = %d, err=%v; want 0", len(sessions), err)
		}
		svc := newAuthService(store, cfg)
		if _, err := svc.RedeemPairingCode(context.Background(), backendrpc.RedeemPairingCodeRequest{
			PairingCode: code,
			DeviceLabel: "SetRole",
		}); status.Code(err) != codes.Unauthenticated {
			t.Errorf("code after SetUserRole(RoleOwner): got %v, want Unauthenticated", err)
		}
	})
}
