// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package server

import (
	"net/http"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/authrpc"
	"github.com/monstercameron/CashFlux/internal/backendrpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// bcrypt looks at 72 bytes. A longer password is refused wherever somebody chooses one, with a reason of its own, and
// the ones of just 72 bytes count to the last of them.
func TestAPasswordIsNeverCut(t *testing.T) {
	full := strings.Repeat("ñ", 36) // 36 letters, 72 bytes
	reasonOf := func(err error) string {
		return statusErrorForGRPC(t.Context(), err).Code
	}
	s, store, cfg := newCredentialTestService(t)
	if _, err := s.Register(t.Context(), backendrpc.RegisterRequest{Username: "cam", Password: full + "x"}); reasonOf(err) != authrpc.CodePasswordTooLong {
		t.Errorf("a new account: %v", err)
	}
	first, err := s.Register(t.Context(), backendrpc.RegisterRequest{Username: "cam", Password: full})
	if err != nil {
		t.Fatalf("a new account with 72 bytes: %v", err)
	}
	mine := ContextWithAuthUser(t.Context(), AuthUser{ID: "local:cam"})
	if _, err := s.SetPassword(mine, backendrpc.SetPasswordRequest{Username: "cam", Password: full + "x", CurrentPassword: full}); reasonOf(err) != authrpc.CodePasswordTooLong {
		t.Errorf("a new password: %v", err)
	}
	if _, err := s.ResetPassword(t.Context(), backendrpc.ResetPasswordRequest{Username: "cam", RecoveryCode: first.RecoveryCode, NewPassword: full + "x"}); reasonOf(err) != authrpc.CodePasswordTooLong {
		t.Errorf("a reset: %v", err)
	}
	h := NewMux(cfg, store)
	if w := adminReq(t, h, http.MethodPost, "/v1/admin/users", cfg.Token, `{"username":"new","password":"`+full+`x"}`); w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), string(ErrorReasonPasswordTooLong)) {
		t.Errorf("an account that an operator makes: %d %s", w.Code, w.Body)
	}

	// Where somebody enters a password that they have, a longer one is simply wrong.
	if _, err := s.SetPassword(mine, backendrpc.SetPasswordRequest{Username: "cam", Password: "another-horse-battery", CurrentPassword: full + "x"}); status.Code(err) != codes.Unauthenticated {
		t.Errorf("a longer old password: %v", err)
	}
	if _, err := s.Login(t.Context(), backendrpc.LoginRequest{Username: "cam", Password: full + "x"}); status.Code(err) != codes.Unauthenticated {
		t.Errorf("signing in with a longer password: %v", err)
	}
	if _, err := s.Login(t.Context(), backendrpc.LoginRequest{Username: "cam", Password: full}); err != nil {
		t.Errorf("signing in: %v", err)
	}
}
