// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/authrpc"
	"github.com/monstercameron/CashFlux/internal/backendrpc"
	"github.com/monstercameron/CashFlux/internal/syncrpc"
)

// However a sign-in ends, the credential that it gave out counts no longer: not for a call, not for the plain HTTP
// routes, not for the console of an operator, and a stream that is open already hears nothing more. The other
// sign-ins of the account stay, unless all of them ended.
func TestAnEndedSignInCountsNoLonger(t *testing.T) {
	const ana, password, next = "local:ana", "correct-horse-battery", "another-horse-battery"
	for name, c := range map[string]struct {
		end        func(t *testing.T, s *authServer, ended backendrpc.TokenPairResponse) error
		othersStay bool
	}{
		"signed out": {othersStay: true, end: func(t *testing.T, s *authServer, ended backendrpc.TokenPairResponse) error {
			_, err := s.Logout(t.Context(), backendrpc.LogoutRequest{RefreshToken: ended.RefreshToken})
			return err
		}},
		"signed out by another device": {othersStay: true, end: func(t *testing.T, s *authServer, ended backendrpc.TokenPairResponse) error {
			_, err := s.RevokeDevice(ContextWithAuthUser(t.Context(), AuthUser{ID: ana}), backendrpc.RevokeDeviceRequest{FamilyID: ended.DeviceID})
			return err
		}},
		"signed out everywhere": {end: func(_ *testing.T, s *authServer, ended backendrpc.TokenPairResponse) error {
			return s.store.RevokeRefreshSessionsForUser(ana, time.Now())
		}},
		"a new password": {end: func(t *testing.T, s *authServer, ended backendrpc.TokenPairResponse) error {
			_, err := s.SetPassword(ContextWithAuthUser(t.Context(), AuthUser{ID: ana}), backendrpc.SetPasswordRequest{Username: "ana", Password: next, CurrentPassword: password})
			return err
		}},
		"a reset": {end: func(t *testing.T, s *authServer, ended backendrpc.TokenPairResponse) error {
			_, err := s.ResetPassword(t.Context(), backendrpc.ResetPasswordRequest{Username: "ana", RecoveryCode: ended.RecoveryCode, NewPassword: next})
			return err
		}},
	} {
		t.Run(name, func(t *testing.T) {
			frame, srv, st, _ := newAuthWireTestServer(t, Config{Token: "static"}, timing{})
			frame.blobs.watchRecheckInterval = 20 * time.Millisecond
			cfg := Config{AuthMode: "token", Token: "static", SessionKey: "0123456789abcdef0123456789abcdef"}
			s := newAuthService(st, cfg)
			ended, err := s.Register(t.Context(), backendrpc.RegisterRequest{Username: "ana", Password: password})
			if err != nil {
				t.Fatal(err)
			}
			in, err := s.Login(t.Context(), backendrpc.LoginRequest{Username: "ana", Password: password})
			if err != nil {
				t.Fatal(err)
			}
			for _, token := range []string{ended.AccessToken, in.AccessToken} {
				if !countsEverywhere(t, cfg, st, srv.URL, token, true) {
					t.Fatal("a new sign-in does not count")
				}
			}
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()
			watched := make(chan error, 1)
			go func() {
				watched <- syncrpc.NewClient(srv.URL, func() string { return ended.AccessToken }).Watch(ctx, backendrpc.WatchRequest{Workspace: "home"}, nil)
			}()
			waitForWatcherCount(t, frame.blobs, ana, 1)

			if err := c.end(t, s, ended); err != nil {
				t.Fatal(err)
			}
			countsEverywhere(t, cfg, st, srv.URL, ended.AccessToken, false)
			countsEverywhere(t, cfg, st, srv.URL, in.AccessToken, c.othersStay)
			select {
			case err := <-watched:
				if err == nil || ctx.Err() != nil {
					t.Errorf("the open stream ended with %v", err)
				}
			case <-time.After(5 * time.Second):
				t.Error("the stream of the ended sign-in is still open")
			}
		})
	}
}

// countsEverywhere asks each door of the server whether it takes a credential.
func countsEverywhere(t *testing.T, cfg Config, st *Store, address, token string, want bool) bool {
	t.Helper()
	_, wireErr := authrpc.NewClient(address, func() string { return token }).ListDevices(t.Context(), backendrpc.ListDevicesRequest{})
	req := httptest.NewRequest(http.MethodGet, "/v1/me", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	_, plain := httpBearerUser(req, cfg, st)
	console := httptest.NewRequest(http.MethodGet, "/v1/admin/overview", nil)
	console.AddCookie(&http.Cookie{Name: adminAccessCookie, Value: token})
	_, operator := httpAdminCookieUser(console, cfg, st)
	got := map[string]bool{"a call": wireErr == nil, "a plain route": plain, "the console": operator}
	all := true
	for door, counts := range got {
		if counts != want {
			t.Errorf("%s: the credential counts is %v, want %v", door, counts, want)
			all = false
		}
	}
	return all
}
