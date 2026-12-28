// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package server

import (
	"errors"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// issueSessionToken signs a credential that belongs to no stored sign-in, for tests of the signature alone.
func issueSessionToken(cfg Config, userID, tokenType string, ttl time.Duration, now time.Time) (string, error) {
	return issueSessionTokenWithClaims(cfg, sessionClaims{Sub: userID, Type: tokenType, Exp: now.Add(ttl).Unix()})
}

// signedInAs is the access token of a sign-in that the store knows. A deleted account has none, and its token is one
// from before.
func signedInAs(t *testing.T, cfg Config, store *Store, userID string, ttl time.Duration) string {
	t.Helper()
	jti, err := randomURLToken(24)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	session, err := makeRefreshSuccessor(cfg, userID, "family-"+jti, jti, now, "")
	if err != nil {
		t.Fatal(err)
	}
	if err := ensureUserRow(store, AuthUser{ID: userID}); status.Code(err) != codes.Unauthenticated {
		if err := errors.Join(err, store.PutRefreshSession(session)); err != nil {
			t.Fatal(err)
		}
	}
	token, err := issueSessionTokenWithClaims(cfg, sessionClaims{Sub: userID, Type: "access", Exp: now.Add(ttl).Unix(), Refresh: jti})
	if err != nil {
		t.Fatal(err)
	}
	return token
}
