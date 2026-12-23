// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package server

import (
	"context"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/backendrpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// Clearing local credentials removes both the password and the recovery code so neither can be used
// again, while a fresh activation code still lets the account set a new password.
func TestClearLocalPasswordRefusesEarlierRecoveryAndAllowsReparing(t *testing.T) {
	s := newTestAuthServer(t)
	ctx := context.Background()
	registered, err := s.Register(ctx, backendrpc.RegisterRequest{
		Username: "dana",
		Password: operatorPassword,
	})
	if err != nil || registered.RecoveryCode == "" {
		t.Fatalf("Register: %v", err)
	}
	userID := localUserID("dana")

	if err := s.store.ClearLocalPassword(userID); err != nil {
		t.Fatalf("ClearLocalPassword: %v", err)
	}
	if err := s.store.RevokeRefreshSessionsForUser(userID, time.Now().UTC()); err != nil {
		t.Fatalf("RevokeRefreshSessionsForUser: %v", err)
	}

	// Earlier password is refused.
	if _, err := s.Login(ctx, backendrpc.LoginRequest{
		Username: "dana",
		Password: operatorPassword,
	}); status.Code(err) != codes.Unauthenticated {
		t.Errorf("Login with earlier password: got %v, want Unauthenticated", err)
	}

	// Earlier recovery code is refused (empty recovery hash must never match).
	if _, err := s.ResetPassword(ctx, backendrpc.ResetPasswordRequest{
		Username:     "dana",
		RecoveryCode: registered.RecoveryCode,
		NewPassword:  "new-password-after-reset",
	}); status.Code(err) != codes.Unauthenticated {
		t.Errorf("ResetPassword with earlier recovery code: got %v, want Unauthenticated", err)
	}

	// A new activation code still leads to a session and a new password.
	code, _, err := s.store.MintPairingCode(userID, time.Now().UTC())
	if err != nil {
		t.Fatalf("MintPairingCode: %v", err)
	}
	paired, err := s.RedeemPairingCode(ctx, backendrpc.RedeemPairingCodeRequest{
		PairingCode: code,
		DeviceLabel: "Recovered",
	})
	if err != nil || paired.AccessToken == "" {
		t.Fatalf("RedeemPairingCode: %v", err)
	}
	authedCtx := ContextWithAuthUser(ctx, AuthUser{ID: userID, Token: paired.AccessToken})
	setOut, err := s.SetPassword(authedCtx, backendrpc.SetPasswordRequest{
		Username: "dana",
		Password: "fresh-password-123",
	})
	if err != nil || setOut.RecoveryCode == "" {
		t.Fatalf("SetPassword after reset: %v", err)
	}
	if _, err := s.Login(ctx, backendrpc.LoginRequest{
		Username: "dana",
		Password: "fresh-password-123",
	}); err != nil {
		t.Errorf("Login with new password: %v", err)
	}
}
