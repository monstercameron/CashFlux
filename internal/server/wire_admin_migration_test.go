// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package server

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/rpc"
)

func TestMigrationRefusalOpErrorSealedUnsupported(t *testing.T) {
	wrapped := fmt.Errorf("commit replace: %w", ErrMigrationSealedUnsupported)
	got := migrationRefusalOpError(wrapped)
	if got == nil {
		t.Fatal("migrationRefusalOpError(ErrMigrationSealedUnsupported) = nil, want failed_precondition")
	}
	if got.reason != ErrorReasonFailedPrecondition {
		t.Errorf("reason = %q, want %q", got.reason, ErrorReasonFailedPrecondition)
	}
	if !strings.Contains(strings.ToLower(got.message), "sealed") {
		t.Errorf("message = %q, want plain-English explanation mentioning sealed workspaces", got.message)
	}
	wireErr := wireAdminError(got)
	var rpcErr *rpc.StatusError
	if !errors.As(wireErr, &rpcErr) {
		t.Fatalf("wireAdminError returned %T (%v), want *rpc.StatusError", wireErr, wireErr)
	}
	if rpcErr.Status != http.StatusPreconditionFailed || rpcErr.Code != "failed_precondition" {
		t.Errorf("rpc error = status %d code %q, want %d failed_precondition",
			rpcErr.Status, rpcErr.Code, http.StatusPreconditionFailed)
	}
}

func TestMigrationRefusalOpErrorMapping(t *testing.T) {
	if got := migrationRefusalOpError(nil); got != nil {
		t.Fatalf("migrationRefusalOpError(nil) = %+v, want nil", got)
	}
	cases := []struct {
		name   string
		err    error
		reason ErrorReason
	}{
		{"source missing", ErrMigrationSourceMissing, ErrorReasonFailedPrecondition},
		{"target missing", ErrMigrationTargetMissing, ErrorReasonNotFound},
		{"same account", ErrMigrationSameAccount, ErrorReasonInvalidArgument},
		{"target unlocked", ErrMigrationTargetUnlocked, ErrorReasonFailedPrecondition},
		{"sealed unsupported", ErrMigrationSealedUnsupported, ErrorReasonFailedPrecondition},
		{"unexpected", errors.New("boom"), ErrorReasonInternal},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := migrationRefusalOpError(tc.err)
			if got == nil || got.reason != tc.reason {
				t.Fatalf("got %+v, want reason %q", got, tc.reason)
			}
		})
	}
}
