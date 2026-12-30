// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package server

import (
	"context"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/backendrpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

func TestRefreshTokenReuseGraceIsBoundAndRevokes(t *testing.T) {
	for _, tc := range []struct {
		name          string
		age           time.Duration
		arrived       bool // the device has used what came with the successor
		deviceID      string
		presentedHash bool
		wantGrace     bool
	}{
		{name: "bound within grace", age: 0, arrived: true, deviceID: "device-1", presentedHash: true, wantGrace: true},
		{name: "an answer that took longer than a minute", age: 90 * time.Second, deviceID: "device-1", presentedHash: true, wantGrace: true},
		{name: "an answer that never arrived", age: 20 * 24 * time.Hour, deviceID: "device-1", presentedHash: true, wantGrace: true},
		{name: "never arrived, from another device", age: 90 * time.Second, presentedHash: true},
		{name: "unbound replay", age: 0, presentedHash: true},
		{name: "after grace", age: 11 * time.Second, arrived: true, deviceID: "device-1", presentedHash: true},
		{name: "token hash mismatch", age: 0, deviceID: "device-1"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := newTestAuthServer(t)
			registered, err := s.Register(context.Background(), backendrpc.RegisterRequest{Username: "refresh-user", Password: "correct-horse-battery"})
			if err != nil {
				t.Fatalf("register: %v", err)
			}
			ctx := context.Background()
			if tc.deviceID != "" {
				ctx = metadata.NewIncomingContext(ctx, metadata.Pairs("x-cashflux-device-id", tc.deviceID))
			}
			first, err := s.RefreshToken(ctx, backendrpc.RefreshTokenRequest{RefreshToken: registered.RefreshToken})
			if err != nil {
				t.Fatalf("first refresh: %v", err)
			}
			if tc.arrived {
				if _, ok := authUserForToken(first.AccessToken, s.cfg, s.store); !ok {
					t.Fatal("the new access token was refused")
				}
			}
			claims, ok := verifySessionClaims(s.cfg, registered.RefreshToken, "refresh", time.Now().UTC())
			if !ok {
				t.Fatal("original refresh token did not verify")
			}
			if _, err := s.store.db.Exec(`UPDATE refresh_tokens SET used_at = ? WHERE jti = ?`, formatTime(time.Now().UTC().Add(-tc.age)), claims.JTI); err != nil {
				t.Fatalf("age consumed token: %v", err)
			}

			presented := registered.RefreshToken
			if !tc.presentedHash {
				claims.Exp++
				presented, err = issueSessionTokenWithClaims(s.cfg, claims)
				if err != nil {
					t.Fatalf("issue hash-mismatched token: %v", err)
				}
			}
			second, err := s.RefreshToken(ctx, backendrpc.RefreshTokenRequest{RefreshToken: presented})
			if tc.wantGrace {
				if err != nil {
					t.Fatalf("duplicate inside grace: %v", err)
				}
				if second.AccessToken == first.AccessToken || second.RefreshToken != first.RefreshToken {
					t.Fatalf("grace replay must mint fresh access and keep successor refresh: access_equal=%v refresh_equal=%v", second.AccessToken == first.AccessToken, second.RefreshToken == first.RefreshToken)
				}
				return
			}
			if status.Code(err) != codes.Unauthenticated {
				t.Fatalf("late reuse error = %v, want Unauthenticated", err)
			}
			if second.AccessToken != "" {
				t.Fatalf("late reuse returned a token pair: %+v", second)
			}
			if _, err := s.RefreshToken(context.Background(), backendrpc.RefreshTokenRequest{RefreshToken: first.RefreshToken}); status.Code(err) != codes.Unauthenticated {
				t.Fatalf("late reuse did not revoke successor: %v", err)
			}
		})
	}
}

// Whoever has stolen a credential gets no longer use out of it than before: the first renewal of the device after
// the theft ends the sign-in for both.
func TestAStolenOldCredentialEndsTheSignIn(t *testing.T) {
	ctx := metadata.NewIncomingContext(t.Context(), metadata.Pairs("x-cashflux-device-id", "device-1"))
	renew := func(s *authServer, token string) (backendrpc.TokenPairResponse, error) {
		return s.RefreshToken(ctx, backendrpc.RefreshTokenRequest{RefreshToken: token})
	}
	use := func(t *testing.T, s *authServer, token string) {
		t.Helper()
		if _, ok := authUserForToken(token, s.cfg, s.store); !ok {
			t.Fatal("a new access token was refused")
		}
	}
	age := func(t *testing.T, s *authServer) {
		t.Helper()
		if _, err := s.store.db.Exec(`UPDATE refresh_tokens SET used_at = ? WHERE used_at != ''`, formatTime(time.Now().UTC().Add(-time.Minute))); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		name  string
		steal func(t *testing.T, s *authServer, old string) (left string)
	}{
		{"the thief uses the answer that the device never got", func(t *testing.T, s *authServer, old string) string {
			if _, err := renew(s, old); err != nil { // the device, whose answer is lost
				t.Fatal(err)
			}
			age(t, s)
			stolen, err := renew(s, old)
			if err != nil {
				t.Fatal(err)
			}
			use(t, s, stolen.AccessToken)
			return stolen.RefreshToken
		}},
		{"the thief renews once more", func(t *testing.T, s *authServer, old string) string {
			if _, err := renew(s, old); err != nil {
				t.Fatal(err)
			}
			age(t, s)
			stolen, err := renew(s, old)
			if err != nil {
				t.Fatal(err)
			}
			if stolen, err = renew(s, stolen.RefreshToken); err != nil {
				t.Fatal(err)
			}
			return stolen.RefreshToken
		}},
		{"the thief is first", func(t *testing.T, s *authServer, old string) string {
			stolen, err := renew(s, old)
			if err != nil {
				t.Fatal(err)
			}
			use(t, s, stolen.AccessToken)
			age(t, s)
			return stolen.RefreshToken
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := newTestAuthServer(t)
			device, err := s.Register(ctx, backendrpc.RegisterRequest{Username: "ana", Password: "correct-horse-battery"})
			if err != nil {
				t.Fatal(err)
			}
			stolen := tc.steal(t, s, device.RefreshToken)
			age(t, s)
			for _, token := range []string{device.RefreshToken, stolen} {
				if _, err := renew(s, token); status.Code(err) != codes.Unauthenticated {
					t.Fatalf("after the device renewed with an old credential: %v, want Unauthenticated", err)
				}
			}
		})
	}
}
