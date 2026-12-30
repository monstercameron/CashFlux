// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package server

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/backendrpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// A new password, the end of the other sign-ins, the new sign-in and the remembered answer come together or not at
// all. Wherever the server stops, the old password, the old recovery code and the old sign-in are as good as before,
// and asking again works.
func TestANewPasswordIsWholeOrNothing(t *testing.T) {
	const oldPassword, newPassword = "correct-horse-battery", "another-horse-battery"
	set := func(t *testing.T, s *authServer, _ backendrpc.TokenPairResponse) error {
		_, err := s.SetPassword(ContextWithAuthUser(t.Context(), AuthUser{ID: "local:cam"}), backendrpc.SetPasswordRequest{Username: "cam", Password: newPassword, CurrentPassword: oldPassword})
		return err
	}
	reset := func(t *testing.T, s *authServer, first backendrpc.TokenPairResponse) error {
		_, err := s.ResetPassword(t.Context(), backendrpc.ResetPasswordRequest{Username: "cam", RecoveryCode: first.RecoveryCode, NewPassword: newPassword, IdempotencyKey: "reset-1"})
		return err
	}
	for name, c := range map[string]struct {
		stops  string
		change func(*testing.T, *authServer, backendrpc.TokenPairResponse) error
	}{
		"a new password, ending the others":   {"UPDATE ON refresh_tokens", set},
		"a new password, the new sign-in":     {"INSERT ON refresh_tokens", set},
		"a reset, ending the others":          {"UPDATE ON refresh_tokens", reset},
		"a reset, the new sign-in":            {"INSERT ON refresh_tokens", reset},
		"a reset, the answer to give a retry": {"INSERT ON idempotency_keys", reset},
	} {
		t.Run(name, func(t *testing.T) {
			s, store, _ := newCredentialTestService(t)
			_, first := registerCam(t, s)
			if _, err := store.db.Exec(`CREATE TRIGGER stops BEFORE ` + c.stops + ` BEGIN SELECT RAISE(ABORT, 'the server stops here'); END`); err != nil {
				t.Fatal(err)
			}
			if err := c.change(t, s, first); status.Code(err) != codes.Internal {
				t.Errorf("the change that stops: %v", err)
			}
			if _, err := store.db.Exec(`DROP TRIGGER stops`); err != nil {
				t.Fatal(err)
			}
			if _, ok := authUserForToken(first.AccessToken, s.cfg, store); !ok {
				t.Error("the old sign-in is over")
			}
			if _, err := s.Login(t.Context(), backendrpc.LoginRequest{Username: "cam", Password: oldPassword}); err != nil {
				t.Errorf("the old password: %v", err)
			}
			if err := c.change(t, s, first); err != nil {
				t.Errorf("asking again: %v", err)
			}
			if _, err := s.Login(t.Context(), backendrpc.LoginRequest{Username: "cam", Password: newPassword}); err != nil {
				t.Errorf("the new password: %v", err)
			}
		})
	}
}
