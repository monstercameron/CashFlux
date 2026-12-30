// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package server

import (
	"fmt"
	"time"
)

// credentialChange is a new password of an account, with everything that has to come with it.
type credentialChange struct {
	UserID string
	// Username is the name to sign in with from now on. Empty keeps the one that the account has.
	Username string
	// RecoveryHash is the hash of the code that allows a reset. The change is made only while that is still the
	// one of the account, so that a code counts once. It is empty when the old password allowed the change.
	RecoveryHash    string
	NewPasswordHash string
	NewRecoveryHash string
	// SignIn is that of the device that asks. All others end.
	SignIn RefreshSession
	// Answer is remembered for a device that asks again. It may be nil.
	Answer *IdempotencyResult
}

// changeCredentials makes the whole change or nothing of it, wherever the server stops. It fails with ErrUserNotFound
// when there is no such account, or its recovery code is another one by now, and with ErrUsernameTaken.
func (s *Store) changeCredentials(change credentialChange, now time.Time) error {
	if s == nil || s.db == nil {
		return fmt.Errorf("server store: not configured")
	}
	if change.UserID == "" || change.NewPasswordHash == "" || change.NewRecoveryHash == "" {
		return fmt.Errorf("server store: user id, password hash, and recovery hash are required")
	}
	defer s.observeDB("ChangeCredentials", time.Now())
	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("server store: begin credential change: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	result, err := tx.Exec(`
UPDATE users SET username = COALESCE(NULLIF(?1, ''), username), password_hash = ?2, recovery_code_hash = ?3
WHERE id = ?4 AND (?5 = '' OR recovery_code_hash = ?5)`,
		change.Username, change.NewPasswordHash, change.NewRecoveryHash, change.UserID, change.RecoveryHash)
	if err != nil {
		if isUniqueConstraintErr(err) {
			return ErrUsernameTaken
		}
		return fmt.Errorf("server store: change credentials: %w", err)
	}
	if n, err := result.RowsAffected(); err != nil {
		return fmt.Errorf("server store: change credentials: %w", err)
	} else if n == 0 {
		return ErrUserNotFound
	}
	if _, err := tx.Exec(`UPDATE refresh_tokens SET revoked_at = ? WHERE user_id = ? AND revoked_at = ''`, formatTime(now.UTC()), change.UserID); err != nil {
		return fmt.Errorf("server store: end the other sign-ins: %w", err)
	}
	if err := insertRefreshSession(tx, change.SignIn); err != nil {
		return err
	}
	if change.Answer != nil {
		if err := insertIdempotencyResult(tx, *change.Answer); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("server store: commit credential change: %w", err)
	}
	return nil
}
