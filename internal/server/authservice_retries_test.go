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

// signIns are the three ways to a session that remember their answer for a retry. Each prepares a request
// for the account "cam" and returns what sends it.
var signIns = []struct {
	name    string
	prepare func(*testing.T, *authServer, string) func(*authServer) (backendrpc.TokenPairResponse, error)
}{
	{"login", func(_ *testing.T, _ *authServer, _ string) func(*authServer) (backendrpc.TokenPairResponse, error) {
		return func(s *authServer) (backendrpc.TokenPairResponse, error) {
			return s.Login(context.Background(), backendrpc.LoginRequest{Username: "cam", Password: operatorPassword, IdempotencyKey: "key"})
		}
	}},
	{"pairing code", func(t *testing.T, s *authServer, _ string) func(*authServer) (backendrpc.TokenPairResponse, error) {
		code, _, err := s.store.MintPairingCode(localUserID("cam"), time.Now().UTC())
		if err != nil {
			t.Fatal(err)
		}
		return func(s *authServer) (backendrpc.TokenPairResponse, error) {
			return s.RedeemPairingCode(context.Background(), backendrpc.RedeemPairingCodeRequest{PairingCode: code, IdempotencyKey: "key"})
		}
	}},
	{"password reset", func(_ *testing.T, _ *authServer, recovery string) func(*authServer) (backendrpc.TokenPairResponse, error) {
		return func(s *authServer) (backendrpc.TokenPairResponse, error) {
			return s.ResetPassword(context.Background(), backendrpc.ResetPasswordRequest{Username: "cam", RecoveryCode: recovery, NewPassword: "another-long-password", IdempotencyKey: "key"})
		}
	}},
}

// A retry gets the remembered answer only while the account could still sign in.
func TestRetriesAskAboutTheAccount(t *testing.T) {
	for _, way := range signIns {
		for _, test := range []struct {
			name   string
			change func(*Store, string) error
			want   codes.Code
		}{
			{"unchanged", func(*Store, string) error { return nil }, codes.OK},
			{"suspended", func(s *Store, id string) error { return s.SetUserSuspended(id, true, time.Now().UTC()) }, codes.PermissionDenied},
			{"deleted", func(s *Store, id string) error { _, err := s.DeleteAccount(id); return err }, codes.Unauthenticated},
		} {
			t.Run(way.name+", "+test.name, func(t *testing.T) {
				s := newTestAuthServer(t)
				registered, err := s.Register(context.Background(), backendrpc.RegisterRequest{Username: "cam", Password: operatorPassword})
				if err != nil {
					t.Fatal(err)
				}
				send := way.prepare(t, s, registered.RecoveryCode)
				first, err := send(s)
				if err != nil {
					t.Fatal(err)
				}
				if err := test.change(s.store, localUserID("cam")); err != nil {
					t.Fatal(err)
				}
				again, err := send(s)
				if status.Code(err) != test.want {
					t.Errorf("the retry: %v, want %v", err, test.want)
				}
				if want := (backendrpc.TokenPairResponse{}); test.want != codes.OK && again != want {
					t.Errorf("a refused retry has a session")
				}
				if test.want == codes.OK && again != first {
					t.Errorf("the retry differs from the first answer")
				}
			})
		}
	}
}

// A retried password reset shows the recovery code of the first answer, whichever setting the server
// signs with, and none when that code no longer works. When the key was replaced and the previous one
// was not kept, the session of the first answer is over and the retry has to sign in.
func TestRetriedResetsShowTheSameRecoveryCode(t *testing.T) {
	const one, two = "session-key-number-one-0123456789", "session-key-number-two-0123456789"
	for _, test := range []struct {
		name          string
		before, after Config
		newer         bool
		same          bool
		over          bool
	}{
		{"a session key", Config{SessionKey: one}, Config{SessionKey: one}, false, true, false},
		{"only a master key", Config{MasterKey: "0123456789abcdef0123456789abcdef"}, Config{MasterKey: "0123456789abcdef0123456789abcdef"}, false, true, false},
		{"a new session key, the previous one kept", Config{SessionKey: one}, Config{SessionKey: two, SessionKeyPrevious: one}, false, true, false},
		{"a new session key alone", Config{SessionKey: one}, Config{SessionKey: two}, false, false, true},
		{"a newer recovery code", Config{SessionKey: one}, Config{SessionKey: one}, true, false, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			store := openTestStore(t)
			s := newAuthService(store, test.before)
			registered, err := s.Register(context.Background(), backendrpc.RegisterRequest{Username: "cam", Password: operatorPassword})
			if err != nil {
				t.Fatal(err)
			}
			request := backendrpc.ResetPasswordRequest{Username: "cam", RecoveryCode: registered.RecoveryCode, NewPassword: "another-long-password", IdempotencyKey: "key"}
			first, err := s.ResetPassword(context.Background(), request)
			if err != nil || first.RecoveryCode == "" {
				t.Fatalf("reset: %q, %v", first.RecoveryCode, err)
			}
			if test.newer {
				if _, err := s.ResetPassword(context.Background(), backendrpc.ResetPasswordRequest{Username: "cam", RecoveryCode: first.RecoveryCode, NewPassword: "a-third-long-password", IdempotencyKey: "other"}); err != nil {
					t.Fatal(err)
				}
			}
			again, err := newAuthService(store, test.after).ResetPassword(context.Background(), request)
			if test.over {
				if status.Code(err) != codes.Unauthenticated || again != (backendrpc.TokenPairResponse{}) {
					t.Fatalf("the retry got %v, want Unauthenticated", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			want := ""
			if test.same {
				want = first.RecoveryCode
			}
			if again.RecoveryCode != want {
				t.Errorf("the retry shows %q, want %q", again.RecoveryCode, want)
			}
		})
	}
}
