// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package server

import (
	"crypto/hmac"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/monstercameron/CashFlux/internal/backendrpc"
)

// When a refresh credential may be used a second time.
//
// Each renewal replaces it, and an old one that comes back usually means that two people have it: the whole sign-in
// ends then. But the answer to a renewal can be lost, or arrive when the device has long given up. The device then has
// nothing but the old credential, and must not be signed out for it, not even when it asks again a day later.
//
// So the old one counts until the server hears that its successor arrived. A device proves that with the first request
// it makes with the access token of the same answer, which it does at once. This helps a thief no more than before:
//
//   - A credential whose successor has arrived is worth nothing after refreshReuseGrace, and ends the sign-in, for the
//     thief too.
//   - One whose successor never arrived is still the credential of the device, as if it had not been renewed. Whoever
//     stole it gets the one successor there is and no second one. Once they use it, the next renewal of the device
//     comes with an old credential and ends the sign-in for both.
//   - It never lives longer than its own thirty days, and needs the binding of the device that renewed it.

// refreshReuseGrace is how long an old credential counts whatever arrived. Two tabs may have sent it at once.
const refreshReuseGrace = 10 * time.Second

// refreshAgain gives the answer to a renewal once more. It reports false when that credential must not be used again,
// or never was one of this device.
func (s *authServer) refreshAgain(used RefreshSession, presentedHash, binding string, now time.Time) (backendrpc.TokenPairResponse, bool, error) {
	same := hmac.Equal([]byte(used.TokenHash), []byte(presentedHash))
	bound := binding != "" && hmac.Equal([]byte(used.RotationBinding), []byte(binding))
	if !same || !bound || used.UsedAt.IsZero() || used.SuccessorJTI == "" || !used.RevokedAt.IsZero() {
		return backendrpc.TokenPairResponse{}, false, nil
	}
	successor, ok, err := s.store.GetRefreshSession(used.SuccessorJTI)
	if err != nil || !ok || !successor.UsedAt.IsZero() || !successor.RevokedAt.IsZero() {
		return backendrpc.TokenPairResponse{}, false, err
	}
	age := now.Sub(used.UsedAt)
	if arrived := !successor.ArrivedAt.IsZero(); arrived && (age < 0 || age > refreshReuseGrace) {
		return backendrpc.TokenPairResponse{}, false, nil
	}
	return s.successorPairAgain(successor, now)
}

// refreshArrived notes that a device has the refresh credential that came with its access token. When that cannot be
// written, the credential before it counts until the next renewal, and nobody is refused for it.
func refreshArrived(store *Store, claims sessionClaims, now time.Time) {
	if store == nil || claims.Refresh == "" {
		return
	}
	if err := store.markRefreshArrived(claims.Refresh, now); err != nil {
		slog.Warn("server session: arrival of a refresh credential not noted", "err", err)
	}
}

// markRefreshArrived writes once. Every later request only reads.
func (s *Store) markRefreshArrived(jti string, now time.Time) error {
	var at string
	err := s.db.QueryRow(`SELECT arrived_at FROM refresh_tokens WHERE jti = ?`, jti).Scan(&at)
	if errors.Is(err, sql.ErrNoRows) || err == nil && at != "" {
		return nil
	}
	if err != nil {
		return fmt.Errorf("server store: read refresh arrival: %w", err)
	}
	if _, err := s.db.Exec(`UPDATE refresh_tokens SET arrived_at = ? WHERE jti = ? AND arrived_at = ''`, formatTime(now.UTC()), jti); err != nil {
		return fmt.Errorf("server store: note refresh arrival: %w", err)
	}
	return nil
}

// migrateTo25 adds when a refresh credential was known to have arrived. Of those from before nobody knows, so they
// count as arrived, which is the stricter rule that they were given under.
func (s *Store) migrateTo25() error {
	has, err := s.columnExists("refresh_tokens", "arrived_at")
	if err != nil {
		return fmt.Errorf("server store: migrate v25 inspect refresh_tokens: %w", err)
	}
	if has {
		return nil
	}
	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("server store: migrate v25 begin: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.Exec(`ALTER TABLE refresh_tokens ADD COLUMN arrived_at TEXT NOT NULL DEFAULT ''`); err != nil {
		return fmt.Errorf("server store: migrate v25 add arrival: %w", err)
	}
	if _, err := tx.Exec(`UPDATE refresh_tokens SET arrived_at = ?`, formatTime(time.Now().UTC())); err != nil {
		return fmt.Errorf("server store: migrate v25 mark arrived: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("server store: migrate v25 commit: %w", err)
	}
	return nil
}
