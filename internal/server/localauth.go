// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package server

import (
	"crypto/rand"
	"database/sql"
	"encoding/base32"
	"errors"
	"fmt"
	"strings"
	"time"
)

// localUserIDPrefix marks a User.ID as a username/password account (as
// opposed to "google:<subject>"/"github:<subject>" OAuth ids) so the id
// itself is sufficient to tell the two enrollment doors apart at a glance.
const localUserIDPrefix = "local:"

// localUserID derives the deterministic User.ID for a username/password
// account, matching the existing "provider:subject" id convention (see User
// in repository.go) so local accounts share the same users table and id
// shape as OAuth accounts rather than needing a parallel identity scheme.
func localUserID(username string) string {
	return localUserIDPrefix + username
}

// ErrUsernameTaken is returned by CreateLocalUser when username is already registered.
var ErrUsernameTaken = errors.New("server store: username is already registered")

// HasOwner reports whether the local installation has completed its one-time
// operator bootstrap. It deliberately checks the persisted role rather than
// configuration so a restart cannot reopen first-owner registration.
func (s *Store) HasOwner() (bool, error) {
	if s == nil || s.db == nil {
		return false, fmt.Errorf("server store: not configured")
	}
	defer s.observeDB("HasOwner", time.Now())
	var exists int
	err := s.db.QueryRow(`SELECT EXISTS(SELECT 1 FROM users WHERE role = ? LIMIT 1)`, RoleOwner).Scan(&exists)
	if err != nil {
		return false, fmt.Errorf("server store: check owner: %w", err)
	}
	return exists == 1, nil
}

// CreateLocalUser creates a new username/password account (TODOS.md C422).
// It fails with ErrUsernameTaken if the username is already registered;
// callers are expected to have already validated username/passwordHash are
// non-empty and passwordHash is a bcrypt hash, not a raw password.
func (s *Store) CreateLocalUser(username, passwordHash, recoveryCodeHash string, now time.Time) (User, error) {
	return s.CreateLocalUserWithRole(username, passwordHash, recoveryCodeHash, RoleMember, now)
}

// CreateLocalUserWithRole creates a local account and assigns its role in one
// transaction. It is the admin-create counterpart of CreateLocalUser; keeping the
// insert and authorization role atomic prevents a partially-created account when
// role persistence fails.
func (s *Store) CreateLocalUserWithRole(username, passwordHash, recoveryCodeHash, role string, now time.Time) (User, error) {
	return s.createLocalUser(username, passwordHash, recoveryCodeHash, role, now, nil)
}

// createLocalUser is CreateLocalUserWithRole. A check, if there is one, can refuse in the transaction.
func (s *Store) createLocalUser(username, passwordHash, recoveryCodeHash, role string, now time.Time, check func(*sql.Tx) error) (User, error) {
	if s == nil || s.db == nil {
		return User{}, fmt.Errorf("server store: not configured")
	}
	username = strings.TrimSpace(username)
	if username == "" || strings.TrimSpace(passwordHash) == "" {
		return User{}, fmt.Errorf("server store: username and password hash are required")
	}
	if !ValidRole(role) {
		return User{}, fmt.Errorf("server store: unknown role %q", role)
	}
	defer s.observeDB("CreateLocalUserWithRole", time.Now())
	id := localUserID(username)
	now = now.UTC()
	tx, err := s.db.Begin()
	if err != nil {
		return User{}, fmt.Errorf("server store: begin create local user: %w", err)
	}
	defer tx.Rollback()
	if check != nil {
		if err := check(tx); err != nil {
			return User{}, err
		}
	}
	_, err = tx.Exec(`
INSERT INTO users(id, provider, subject, email, created_at, password_hash, recovery_code_hash, username, role)
VALUES(?, 'local', ?, '', ?, ?, ?, ?, ?)`,
		id, username, formatTime(now), passwordHash, recoveryCodeHash, username, role)
	if err != nil {
		if isUniqueConstraintErr(err) {
			return User{}, ErrUsernameTaken
		}
		return User{}, fmt.Errorf("server store: create local user: %w", err)
	}
	// A local account's id is derived from its username (localUserID), so
	// registering a name that was used before produces the id that name had last
	// time — including a name whose account was deleted. Deliberately creating an
	// account is the moment its tombstone stops meaning anything: what the
	// tombstone guards against is a stale credential walking back in, not a
	// person signing up again. Cleared in the same transaction as the insert so
	// the two can never disagree.
	if err := clearAccountTombstoneTx(tx, id); err != nil {
		return User{}, fmt.Errorf("server store: clear account tombstone: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return User{}, fmt.Errorf("server store: commit create local user: %w", err)
	}
	return User{ID: id, Provider: "local", Subject: username, Username: username, Role: role, CreatedAt: now}, nil
}

// UpdateUserIdentity changes an existing account's username and/or role in one
// transaction. Blank fields are left unchanged. Username collisions use
// ErrUsernameTaken so HTTP/RPC callers can report a safe validation error.
func (s *Store) UpdateUserIdentity(userID, username, role string) error {
	return s.updateUserIdentity(userID, username, role, nil)
}

// updateUserIdentity is UpdateUserIdentity. A check, if there is one, can refuse in the transaction.
func (s *Store) updateUserIdentity(userID, username, role string, check func(*sql.Tx) error) error {
	if s == nil || s.db == nil {
		return fmt.Errorf("server store: not configured")
	}
	userID, username, role = strings.TrimSpace(userID), strings.TrimSpace(username), strings.TrimSpace(role)
	if userID == "" {
		return fmt.Errorf("server store: user id is required")
	}
	if username == "" && role == "" {
		return fmt.Errorf("server store: username or role is required")
	}
	if role != "" && !ValidRole(role) {
		return fmt.Errorf("server store: unknown role %q", role)
	}
	defer s.observeDB("UpdateUserIdentity", time.Now())
	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("server store: begin update user identity: %w", err)
	}
	defer tx.Rollback()
	var currentRole, provider, passwordHash string
	if err := tx.QueryRow(`SELECT COALESCE(role, ''), COALESCE(provider, ''), COALESCE(password_hash, '') FROM users WHERE id = ?`, userID).Scan(&currentRole, &provider, &passwordHash); errors.Is(err, sql.ErrNoRows) {
		return ErrUserNotFound
	} else if err != nil {
		return fmt.Errorf("server store: look up user identity: %w", err)
	}
	if check != nil {
		if err := check(tx); err != nil {
			return err
		}
	}
	promotingToOwner := role == RoleOwner && currentRole != RoleOwner
	if promotingToOwner && strings.TrimSpace(passwordHash) == "" && !hasLinkedSignInService(provider) {
		return errOwnerNeedsSignIn
	}
	if username != "" {
		if _, err := tx.Exec(`UPDATE users SET username = ? WHERE id = ?`, username, userID); err != nil {
			if isUniqueConstraintErr(err) {
				return ErrUsernameTaken
			}
			return fmt.Errorf("server store: update username: %w", err)
		}
	}
	if role != "" {
		if _, err := tx.Exec(`UPDATE users SET role = ? WHERE id = ?`, role, userID); err != nil {
			return fmt.Errorf("server store: update user role: %w", err)
		}
		if promotingToOwner {
			now := formatTime(time.Now().UTC())
			if _, err := tx.Exec(`UPDATE pairing_codes SET consumed_at = ? WHERE user_id = ? AND consumed_at = ''`, now, userID); err != nil {
				return fmt.Errorf("server store: end open pairing codes: %w", err)
			}
			if _, err := tx.Exec(`UPDATE refresh_tokens SET revoked_at = ? WHERE user_id = ? AND revoked_at = ''`, now, userID); err != nil {
				return fmt.Errorf("server store: end pre-promotion sessions: %w", err)
			}
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("server store: commit update user identity: %w", err)
	}
	return nil
}

// GetLocalUserByUsername looks up an account by its login username and its
// bcrypt password hash for Login (TODOS.md C422). ok is false if no account
// has that username set. Deliberately keyed off the username COLUMN rather
// than deriving an id from username (as CreateLocalUser's `local:<username>`
// id does): SetPassword (TODOS.md C454) attaches a username/password to
// whatever account a session already belongs to — which may have originated
// from token-mode, OAuth, or device pairing, none of which use the `local:`
// id scheme — so the lookup must work for any provider, not just 'local'.
func (s *Store) GetLocalUserByUsername(username string) (user User, passwordHash string, ok bool, err error) {
	if s == nil || s.db == nil {
		return User{}, "", false, fmt.Errorf("server store: not configured")
	}
	username = strings.TrimSpace(username)
	if username == "" {
		return User{}, "", false, nil
	}
	defer s.observeDB("GetLocalUserByUsername", time.Now())
	var created string
	err = s.db.QueryRow(`
SELECT id, provider, subject, email, created_at, password_hash
FROM users WHERE username = ?`, username).
		Scan(&user.ID, &user.Provider, &user.Subject, &user.Email, &created, &passwordHash)
	if errors.Is(err, sql.ErrNoRows) || strings.TrimSpace(passwordHash) == "" {
		return User{}, "", false, nil
	}
	if err != nil {
		return User{}, "", false, fmt.Errorf("server store: get local user: %w", err)
	}
	user.CreatedAt, err = parseTime(created)
	if err != nil {
		return User{}, "", false, fmt.Errorf("server store: parse local user time: %w", err)
	}
	return user, passwordHash, true, nil
}

// GetLocalRecoveryByUsername returns the account and recovery-code hash used
// by ResetPassword. A missing username and an account without recovery
// credentials are intentionally indistinguishable to the caller.
func (s *Store) GetLocalRecoveryByUsername(username string) (user User, recoveryHash string, ok bool, err error) {
	if s == nil || s.db == nil {
		return User{}, "", false, fmt.Errorf("server store: not configured")
	}
	username = strings.TrimSpace(username)
	if username == "" {
		return User{}, "", false, nil
	}
	defer s.observeDB("GetLocalRecoveryByUsername", time.Now())
	var created string
	err = s.db.QueryRow(`
SELECT id, provider, subject, email, created_at, recovery_code_hash
FROM users WHERE username = ?`, username).
		Scan(&user.ID, &user.Provider, &user.Subject, &user.Email, &created, &recoveryHash)
	if errors.Is(err, sql.ErrNoRows) || strings.TrimSpace(recoveryHash) == "" {
		return User{}, "", false, nil
	}
	if err != nil {
		return User{}, "", false, fmt.Errorf("server store: get local recovery: %w", err)
	}
	user.CreatedAt, err = parseTime(created)
	if err != nil {
		return User{}, "", false, fmt.Errorf("server store: parse local recovery time: %w", err)
	}
	return user, recoveryHash, true, nil
}

// RotateLocalRecovery atomically installs a new password/recovery-code pair
// and revokes every existing refresh-token family. expectedRecoveryHash makes
// concurrent or replayed resets single-use: only the caller that verified the
// still-current hash can win the conditional update.
func (s *Store) RotateLocalRecovery(userID, expectedRecoveryHash, passwordHash, recoveryHash string, now time.Time) (bool, error) {
	if s == nil || s.db == nil {
		return false, fmt.Errorf("server store: not configured")
	}
	userID = strings.TrimSpace(userID)
	if userID == "" || strings.TrimSpace(expectedRecoveryHash) == "" ||
		strings.TrimSpace(passwordHash) == "" || strings.TrimSpace(recoveryHash) == "" {
		return false, fmt.Errorf("server store: user and credential hashes are required")
	}
	defer s.observeDB("RotateLocalRecovery", time.Now())
	tx, err := s.db.Begin()
	if err != nil {
		return false, fmt.Errorf("server store: begin recovery rotation: %w", err)
	}
	defer tx.Rollback()
	result, err := tx.Exec(`
UPDATE users
SET password_hash = ?, recovery_code_hash = ?
WHERE id = ? AND recovery_code_hash = ?`,
		passwordHash, recoveryHash, userID, expectedRecoveryHash)
	if err != nil {
		return false, fmt.Errorf("server store: rotate recovery credentials: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("server store: rotate recovery credential rows: %w", err)
	}
	if affected == 0 {
		return false, tx.Commit()
	}
	if _, err := tx.Exec(`
UPDATE refresh_tokens SET revoked_at = ?
WHERE user_id = ? AND revoked_at = ''`, formatTime(now.UTC()), userID); err != nil {
		return false, fmt.Errorf("server store: revoke sessions during recovery: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return false, fmt.Errorf("server store: commit recovery rotation: %w", err)
	}
	return true, nil
}

// SetLocalCredentials attaches a login username and bcrypt password hash to
// an EXISTING user row (looked up by userID, never creating a new one) — the
// store half of SetPassword's pairing-bootstrap contract (TODOS.md C454):
// the account the caller is already signed in as gains a username/password,
// it does not get a second, disconnected account the way calling
// CreateLocalUser would. Fails with ErrUsernameTaken if another account
// already owns that username, and with ErrUserNotFound if userID doesn't
// exist (callers are expected to have already lazily materialized it — see
// SyncService.ensureUser's doc comment for why that lazy-creation exists).
func (s *Store) SetLocalCredentials(userID, username, passwordHash, recoveryCodeHash string) error {
	if s == nil || s.db == nil {
		return fmt.Errorf("server store: not configured")
	}
	userID = strings.TrimSpace(userID)
	username = strings.TrimSpace(username)
	if userID == "" || username == "" || strings.TrimSpace(passwordHash) == "" || strings.TrimSpace(recoveryCodeHash) == "" {
		return fmt.Errorf("server store: user id, username, password hash, and recovery hash are required")
	}
	defer s.observeDB("SetLocalCredentials", time.Now())
	res, err := s.db.Exec(`UPDATE users SET username = ?, password_hash = ?, recovery_code_hash = ? WHERE id = ?`,
		username, passwordHash, recoveryCodeHash, userID)
	if err != nil {
		if isUniqueConstraintErr(err) {
			return ErrUsernameTaken
		}
		return fmt.Errorf("server store: set local credentials: %w", err)
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("server store: set local credentials: %w", err)
	}
	if affected == 0 {
		return ErrUserNotFound
	}
	return nil
}

// ErrUserNotFound is returned by SetLocalCredentials when userID does not
// name an existing users row.
var ErrUserNotFound = errors.New("server store: user not found")

// generateRecoveryCode returns a random, human-typeable one-time account
// recovery code (TODOS.md C422) shown to the caller exactly once at
// Register time — password accounts have no email/SMS-backed recovery path,
// so this is what stands in for "forgot password" until a ResetPassword
// door exists. Base32 (Crockford-free but unambiguous enough for a save-me
// note) keeps it free of visually confusable characters like 0/O and 1/I/l
// found in mixed-case alphanumerics.
func generateRecoveryCode() (string, error) {
	buf := make([]byte, 10) // 16 base32 chars, well above brute-force range for a hashed, unindexed secret
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("server store: generate recovery code: %w", err)
	}
	return base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(buf), nil
}

// LocalPasswordHash returns the bcrypt password hash stored for userID, and
// whether the account has one at all.
//
// SetPassword needs this to tell its two situations apart: a device that just
// paired is setting the account's FIRST password and has nothing to
// re-authenticate against, while a caller changing an EXISTING password must
// prove they know the current one. Deciding that server-side — rather than
// trusting the client to say which it is doing — is what stops the check being
// skipped by simply omitting the field.
func (s *Store) LocalPasswordHash(userID string) (hash string, has bool, err error) {
	if s == nil || s.db == nil {
		return "", false, fmt.Errorf("server store: not configured")
	}
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return "", false, fmt.Errorf("server store: user id is required")
	}
	defer s.observeDB("LocalPasswordHash", time.Now())
	err = s.db.QueryRow(`SELECT COALESCE(password_hash, '') FROM users WHERE id = ?`, userID).Scan(&hash)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("server store: local password hash: %w", err)
	}
	return hash, strings.TrimSpace(hash) != "", nil
}
