// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package server

import (
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"time"
)

// signedInUser is whoever an access token belongs to while its sign-in is open. Without a store it only says whose
// token it is, which is enough to count requests and never to answer one.
func signedInUser(cfg Config, store *Store, token string) (AuthUser, bool) {
	now := time.Now().UTC()
	if store == nil {
		claims, ok := verifySessionClaims(cfg, token, "access", now)
		return AuthUser{ID: claims.Sub, Token: token}, ok
	}
	claims, open, err := openSignIn(cfg, store, token, now)
	if err != nil || !open {
		return AuthUser{}, false
	}
	return AuthUser{ID: claims.Sub, Token: token}, true
}

// openSignIn reads an access token and reports whether the sign-in that gave it out is still open. Every request with
// a token asks this, and a stream asks it again while it is open, so that a sign-in counts no longer from the moment
// that it ends. The error says that the store did not answer.
func openSignIn(cfg Config, store *Store, token string, now time.Time) (sessionClaims, bool, error) {
	claims, ok := verifySessionClaims(cfg, token, "access", now)
	if !ok {
		return sessionClaims{}, false, nil
	}
	open, err := store.signInOpen(claims, now)
	return claims, open, err
}

// signInOpen looks once at the refresh credential that an access token was given with. A renewal replaces that one, and
// the token still counts; the end of a sign-in revokes all of them, and deleting an account deletes them.
//
// It notes too that the credential has arrived, because the device that uses the token has it. That is written only
// once. When it cannot be, the credential before it counts until the next renewal, and nobody is refused for it.
func (s *Store) signInOpen(claims sessionClaims, now time.Time) (bool, error) {
	if s == nil || s.db == nil {
		return false, fmt.Errorf("server store: not configured")
	}
	defer s.observeDB("SignInOpen", time.Now())
	var arrived string
	err := s.db.QueryRow(`SELECT arrived_at FROM refresh_tokens WHERE jti = ? AND user_id = ? AND revoked_at = ''
AND NOT EXISTS (SELECT 1 FROM deleted_accounts WHERE deleted_accounts.user_id = refresh_tokens.user_id)`, claims.Refresh, claims.Sub).Scan(&arrived)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("server store: find sign-in: %w", err)
	}
	if arrived == "" {
		if _, err := s.db.Exec(`UPDATE refresh_tokens SET arrived_at = ? WHERE jti = ? AND arrived_at = ''`, formatTime(now.UTC()), claims.Refresh); err != nil {
			slog.Warn("server session: arrival of a refresh credential not noted", "err", err)
		}
	}
	return true, nil
}
