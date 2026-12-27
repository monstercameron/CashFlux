// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package server

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/backendrpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func TestAuthRejectsOversizedDeviceLabelAndIdempotencyKey(t *testing.T) {
	store := openTestStore(t)
	cfg := Config{
		AuthMode:         "oauth",
		RegistrationOpen: true,
		SessionKey:       "0123456789abcdef0123456789abcdef",
	}
	svc := newAuthService(store, cfg)
	ctx := context.Background()

	tooLongLabel := strings.Repeat("a", maxUsernameLength+1)
	tooLongKey := strings.Repeat("k", maxIdempotencyKeyLength+1)

	// Register must reject oversized DeviceLabel before creating the account.
	if _, err := svc.Register(ctx, backendrpc.RegisterRequest{
		Username:    "bound-reg",
		Password:    "correct-horse-battery",
		DeviceLabel: tooLongLabel,
	}); status.Code(err) != codes.InvalidArgument {
		t.Fatalf("Register oversized DeviceLabel err = %v, want InvalidArgument", err)
	}
	if _, _, found, err := store.GetLocalUserByUsername("bound-reg"); err != nil || found {
		t.Fatalf("Register with oversized DeviceLabel created user: found=%v err=%v", found, err)
	}

	// Create a real user to test Login, RedeemPairingCode, and ResetPassword.
	reg, err := svc.Register(ctx, backendrpc.RegisterRequest{
		Username:    "bound-user",
		Password:    "correct-horse-battery",
		DeviceLabel: "Phone",
	})
	if err != nil {
		t.Fatalf("Register valid: %v", err)
	}
	userID := localUserID("bound-user")

	// Login must reject oversized DeviceLabel and oversized IdempotencyKey.
	if _, err := svc.Login(ctx, backendrpc.LoginRequest{
		Username:    "bound-user",
		Password:    "correct-horse-battery",
		DeviceLabel: tooLongLabel,
	}); status.Code(err) != codes.InvalidArgument {
		t.Fatalf("Login oversized DeviceLabel err = %v, want InvalidArgument", err)
	}
	if _, err := svc.Login(ctx, backendrpc.LoginRequest{
		Username:       "bound-user",
		Password:       "correct-horse-battery",
		DeviceLabel:    "Laptop",
		IdempotencyKey: tooLongKey,
	}); status.Code(err) != codes.InvalidArgument {
		t.Fatalf("Login oversized IdempotencyKey err = %v, want InvalidArgument", err)
	}

	// RedeemPairingCode must reject oversized DeviceLabel and oversized IdempotencyKey without consuming the code.
	code, _, err := store.MintPairingCode(userID, time.Now().UTC())
	if err != nil {
		t.Fatalf("MintPairingCode: %v", err)
	}
	if _, err := svc.RedeemPairingCode(ctx, backendrpc.RedeemPairingCodeRequest{
		PairingCode: code,
		DeviceLabel: tooLongLabel,
	}); status.Code(err) != codes.InvalidArgument {
		t.Fatalf("RedeemPairingCode oversized DeviceLabel err = %v, want InvalidArgument", err)
	}
	if _, err := svc.RedeemPairingCode(ctx, backendrpc.RedeemPairingCodeRequest{
		PairingCode:    code,
		DeviceLabel:    "Tablet",
		IdempotencyKey: tooLongKey,
	}); status.Code(err) != codes.InvalidArgument {
		t.Fatalf("RedeemPairingCode oversized IdempotencyKey err = %v, want InvalidArgument", err)
	}
	// The code must still be valid because the rejected calls did not consume it.
	if _, err := svc.RedeemPairingCode(ctx, backendrpc.RedeemPairingCodeRequest{
		PairingCode: code,
		DeviceLabel: "Tablet",
	}); err != nil {
		t.Fatalf("RedeemPairingCode after rejected attempts: %v", err)
	}

	// ResetPassword must reject oversized DeviceLabel without consuming the recovery code.
	if _, err := svc.ResetPassword(ctx, backendrpc.ResetPasswordRequest{
		Username:     "bound-user",
		RecoveryCode: reg.RecoveryCode,
		NewPassword:  "new-correct-horse-battery",
		DeviceLabel:  tooLongLabel,
	}); status.Code(err) != codes.InvalidArgument {
		t.Fatalf("ResetPassword oversized DeviceLabel err = %v, want InvalidArgument", err)
	}
	if _, err := svc.ResetPassword(ctx, backendrpc.ResetPasswordRequest{
		Username:     "bound-user",
		RecoveryCode: reg.RecoveryCode,
		NewPassword:  "new-correct-horse-battery",
		DeviceLabel:  "Recovered Laptop",
	}); err != nil {
		t.Fatalf("ResetPassword after rejected DeviceLabel: %v", err)
	}
}
