// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package server

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/monstercameron/CashFlux/internal/cryptobox"
	"github.com/monstercameron/CashFlux/internal/syncstate"
)

var errPayloadTooLarge = errors.New("server store: payload too large")

// User is an authenticated backend account.
type User struct {
	ID        string
	Provider  string
	Subject   string
	Email     string
	Username  string
	Role      string
	CreatedAt time.Time
}

// Workspace is the server-side registry row for one synced client workspace.
type Workspace struct {
	ID        string
	UserID    string
	Name      string
	Color     string
	Sort      int
	Deleted   bool
	Version   int64
	UpdatedAt time.Time
	DeviceID  string
	Label     []byte `json:"-"`
}

// Snapshot is an opaque gzipped dataset payload for one workspace version.
type Snapshot struct {
	// UserID is the account that owns the workspace this snapshot belongs to.
	// Part of the identity, not decoration: workspace ids are minted by clients
	// and collide across accounts (every install starts with "default"), so a
	// snapshot keyed by workspace alone belongs to whoever wrote it last.
	UserID      string
	WorkspaceID string
	Dataset     []byte
	Version     int64
	UpdatedAt   time.Time
}

// Blob is content-addressed artifact metadata. Bytes live on disk by hash.
type Blob struct {
	Hash      string
	Size      int64
	Mime      string
	Name      string
	CreatedAt time.Time
}

// Usage is a per-user daily server usage counter.
type Usage struct {
	UserID               string
	Day                  string
	Requests             int64
	Tokens               int64
	EstimatedCostNanoUSD int64 `json:"estimatedCostNanoUsd"`
	CostIncomplete       bool  `json:"costIncomplete"`
}

// Subscription is the server-side subscription state for one Cloud user, held
// provider-neutrally so Stripe and PayPal share one row shape. Provider is the
// payment provider that owns this subscription ("stripe" | "paypal"); the
// customer/subscription ids are that provider's opaque handles.
type Subscription struct {
	UserID               string
	Provider             string
	ProviderCustomer     string
	ProviderSubscription string
	Status               string
	Plan                 string
	CurrentPeriodEnd     time.Time
	TrialEnd             time.Time
	UpdatedAt            time.Time
	// LastEventAt is the provider-supplied timestamp of the most recent webhook
	// event that mutated Status/Plan/CurrentPeriodEnd/TrialEnd (TODOS.md C430).
	// It is the ordering guard: webhook delivery is at-least-once but not
	// ordered, so applyStripeEvent/ApplyWebhook only overwrite the row when the
	// incoming event is newer than this. Zero means no event has ever driven a
	// status change (e.g. an admin-set row).
	LastEventAt time.Time
}

// AccountExport is the self-serve server-side data bundle for a user.
type AccountExport struct {
	ExportedAt time.Time   `json:"exportedAt"`
	User       User        `json:"user"`
	Workspaces []Workspace `json:"workspaces"`
	Snapshots  []Snapshot  `json:"snapshots"`
	// Sealed are the households that the present app syncs. Snapshots are those of the app before it.
	Sealed          []SealedWorkspace `json:"sealed"`
	Blobs           []Blob            `json:"blobs"`
	Usage           []Usage           `json:"usage"`
	Subscription    *Subscription     `json:"subscription,omitempty"`
	AIKeyProviders  []string          `json:"aiKeyProviders"`
	AuditEvents     []AuditEvent      `json:"auditEvents"`
	RefreshSessions int               `json:"refreshSessions"`
}

// AuditEvent is a security-relevant, append-only backend event.
type AuditEvent struct {
	ID           int64     `json:"id"`
	Timestamp    time.Time `json:"timestamp"`
	ActorID      string    `json:"actorId"`
	Action       string    `json:"action"`
	TargetType   string    `json:"targetType"`
	TargetID     string    `json:"targetId"`
	IP           string    `json:"ip,omitempty"`
	RequestID    string    `json:"requestId,omitempty"`
	PreviousHash string    `json:"previousHash"`
	Hash         string    `json:"hash"`
}

// UpsertUser stores an OAuth identity, keyed by provider+subject.
func (s *Store) UpsertUser(u User) error {
	if strings.TrimSpace(u.ID) == "" || strings.TrimSpace(u.Provider) == "" || strings.TrimSpace(u.Subject) == "" {
		return fmt.Errorf("server store: user id, provider, and subject are required")
	}
	if u.CreatedAt.IsZero() {
		u.CreatedAt = time.Now().UTC()
	}
	defer s.observeDB("UpsertUser", time.Now())
	_, err := s.db.Exec(`
INSERT INTO users(id, provider, subject, email, created_at)
VALUES(?, ?, ?, ?, ?)
ON CONFLICT(provider, subject) DO UPDATE SET email = excluded.email`,
		u.ID, u.Provider, u.Subject, u.Email, formatTime(u.CreatedAt))
	if err != nil {
		return fmt.Errorf("server store: upsert user: %w", err)
	}
	return nil
}

func (s *Store) GetUserByID(userID string) (User, bool, error) {
	defer s.observeDB("GetUserByID", time.Now())
	var u User
	var created string
	err := s.db.QueryRow(`
SELECT id, provider, subject, email, COALESCE(username, ''), COALESCE(role, ''), created_at
FROM users WHERE id = ?`, userID).
		Scan(&u.ID, &u.Provider, &u.Subject, &u.Email, &u.Username, &u.Role, &created)
	if errors.Is(err, sql.ErrNoRows) {
		return User{}, false, nil
	}
	if err != nil {
		return User{}, false, fmt.Errorf("server store: get user: %w", err)
	}
	u.CreatedAt, err = parseTime(created)
	if err != nil {
		return User{}, false, fmt.Errorf("server store: parse user time: %w", err)
	}
	if strings.TrimSpace(u.Role) == "" {
		u.Role = RoleMember
	}
	return u, true, nil
}

// ExportAccount returns the user's server-side Cloud data without decrypted secrets or blob bytes.
func (s *Store) ExportAccount(userID string, exportedAt time.Time) (AccountExport, bool, error) {
	if strings.TrimSpace(userID) == "" {
		return AccountExport{}, false, fmt.Errorf("server store: user id is required")
	}
	user, ok, err := s.GetUserByID(userID)
	if err != nil || !ok {
		return AccountExport{}, ok, err
	}
	out := AccountExport{ExportedAt: exportedAt.UTC(), User: user}
	if out.Workspaces, err = s.ListWorkspaces(userID, true); err != nil {
		return AccountExport{}, false, err
	}
	if out.Snapshots, err = s.exportSnapshots(userID); err != nil {
		return AccountExport{}, false, err
	}
	if out.Sealed, err = s.exportSealed(userID); err != nil {
		return AccountExport{}, false, err
	}
	if out.Blobs, err = s.exportBlobs(userID); err != nil {
		return AccountExport{}, false, err
	}
	if out.Usage, err = s.exportUsage(userID); err != nil {
		return AccountExport{}, false, err
	}
	if out.Subscription, err = s.exportSubscription(userID); err != nil {
		return AccountExport{}, false, err
	}
	if out.AIKeyProviders, err = s.exportAIKeyProviders(userID); err != nil {
		return AccountExport{}, false, err
	}
	if out.AuditEvents, err = s.exportAuditEvents(userID); err != nil {
		return AccountExport{}, false, err
	}
	if out.RefreshSessions, err = s.exportRefreshSessionCount(userID); err != nil {
		return AccountExport{}, false, err
	}
	return out, true, nil
}

// DeleteAccount purges the user's relational server data. Blob files are removed by a follow-up GC sweep.
//
// Every child table is deleted EXPLICITLY (children before parents), rather than
// relying on SQLite ON DELETE CASCADE. Cascade only fires when PRAGMA foreign_keys
// is ON, which is a per-connection setting; if the pooled connection were ever
// replaced without it, a cascade-only delete would silently orphan the user's
// encrypted AI keys, sync snapshots, and — worst — their refresh tokens (a deleted
// account could then be resurrected via a surviving token). Right-to-erasure must not
// depend on a connection pragma, so the purge is spelled out and self-contained.
// audit_events are intentionally retained (append-only, tamper-evident log, no FK);
// content-addressed blob rows are shared across users and reclaimed by the unreferenced
// -blob GC sweep the caller runs afterward.
func (s *Store) DeleteAccount(userID string) (bool, error) {
	return s.deleteAccount(userID, nil)
}

// deleteAccount is DeleteAccount. A check, if there is one, can refuse in the transaction.
func (s *Store) deleteAccount(userID string, check func(*sql.Tx) error) (bool, error) {
	if strings.TrimSpace(userID) == "" {
		return false, fmt.Errorf("server store: user id is required")
	}
	defer s.observeDB("DeleteAccount", time.Now())
	tx, err := s.db.Begin()
	if err != nil {
		return false, fmt.Errorf("server store: begin delete account: %w", err)
	}
	defer tx.Rollback()
	if check != nil {
		if err := check(tx); err != nil {
			return false, err
		}
	}
	// Children of the user's workspaces first, then the workspaces, then the remaining
	// user-owned rows, then the user itself.
	childDeletes := []string{
		`DELETE FROM snapshot_history WHERE user_id = ?`,
		`DELETE FROM snapshots WHERE user_id = ?`,
		`DELETE FROM workspace_blobs WHERE user_id = ?`,
		`DELETE FROM workspaces WHERE user_id = ?`,
		`DELETE FROM change_hash WHERE user_id = ?`,
		`DELETE FROM change_log WHERE user_id = ?`,
		`DELETE FROM ws_snapshot WHERE user_id = ?`,
		`DELETE FROM keyring WHERE user_id = ?`,
		`DELETE FROM pairing_relay WHERE user_id = ?`,
		`DELETE FROM ws_head WHERE user_id = ?`,
		`DELETE FROM ai_keys WHERE user_id = ?`,
		`DELETE FROM usage WHERE user_id = ?`,
		`DELETE FROM refresh_tokens WHERE user_id = ?`,
		`DELETE FROM idempotency_keys WHERE user_id = ?`,
		`DELETE FROM subscriptions WHERE user_id = ?`,
	}
	for _, stmt := range childDeletes {
		if _, err := tx.Exec(stmt, userID); err != nil {
			return false, fmt.Errorf("server store: delete account child rows: %w", err)
		}
	}
	result, err := tx.Exec(`DELETE FROM users WHERE id = ?`, userID)
	if err != nil {
		return false, fmt.Errorf("server store: delete account: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("server store: delete account rows: %w", err)
	}
	// The tombstone goes in the SAME transaction as the delete. Any credential
	// issued before this moment is still cryptographically valid for up to its
	// remaining lifetime, and the row it authenticated is now gone — which is
	// precisely the state ensureUserRow used to repair by recreating the
	// account. Remembering the id is what turns "deleted" into something a
	// stale token cannot undo.
	if affected > 0 {
		if err := markAccountDeletedTx(tx, userID, time.Now().UTC()); err != nil {
			return false, fmt.Errorf("server store: tombstone deleted account: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return false, fmt.Errorf("server store: commit delete account: %w", err)
	}
	return affected > 0, nil
}

type RefreshSession struct {
	JTI             string
	FamilyID        string
	UserID          string
	TokenHash       string
	DeviceLabel     string
	ExpiresAt       time.Time
	UsedAt          time.Time
	RevokedAt       time.Time
	SuccessorJTI    string
	RotationBinding string
	// ArrivedAt is when a device first showed that it has this credential, or zero.
	ArrivedAt time.Time
}

type RefreshSessionFamily struct {
	FamilyID    string    `json:"familyId"`
	DeviceLabel string    `json:"deviceLabel,omitempty"`
	ExpiresAt   time.Time `json:"expiresAt"`
	Current     bool      `json:"current,omitempty"`
}

type IdempotencyResult struct {
	UserID       string
	Route        string
	Key          string
	RequestHash  string
	ResponseBody []byte
	CreatedAt    time.Time
}

func (s *Store) PutRefreshSession(session RefreshSession) error {
	if strings.TrimSpace(session.JTI) == "" || strings.TrimSpace(session.FamilyID) == "" || strings.TrimSpace(session.UserID) == "" || strings.TrimSpace(session.TokenHash) == "" || session.ExpiresAt.IsZero() {
		return fmt.Errorf("server store: refresh session jti, family, user, hash, and expiry are required")
	}
	defer s.observeDB("PutRefreshSession", time.Now())
	return insertRefreshSession(s.db, session)
}

// execer is the database, or a transaction in it.
type execer interface {
	Exec(query string, args ...any) (sql.Result, error)
}

func insertRefreshSession(db execer, session RefreshSession) error {
	_, err := db.Exec(`
INSERT INTO refresh_tokens(jti, family_id, user_id, token_hash, device_label, expires_at, used_at, revoked_at)
VALUES(?, ?, ?, ?, ?, ?, '', '')`,
		session.JTI, session.FamilyID, session.UserID, session.TokenHash, session.DeviceLabel, formatTime(session.ExpiresAt.UTC()))
	if err != nil {
		return fmt.Errorf("server store: put refresh session: %w", err)
	}
	return nil
}

// RotateRefreshSession atomically consumes an unused refresh token, creates
// its successor, and records the successor JTI on the consumed row. A replay
// returns the consumed row unchanged so the caller can apply its grace policy.
func (s *Store) RotateRefreshSession(jti, tokenHash string, now time.Time, successor RefreshSession) (RefreshSession, bool, error) {
	return s.RotateRefreshSessionBound(jti, tokenHash, "", now, successor)
}

// RotateRefreshSessionBound atomically consumes an unused refresh token,
// creates its successor, and stores the requester binding on the consumed row.
func (s *Store) RotateRefreshSessionBound(jti, tokenHash, binding string, now time.Time, successor RefreshSession) (RefreshSession, bool, error) {
	if strings.TrimSpace(jti) == "" || strings.TrimSpace(tokenHash) == "" {
		return RefreshSession{}, false, fmt.Errorf("server store: refresh jti and hash are required")
	}
	if strings.TrimSpace(successor.JTI) == "" || strings.TrimSpace(successor.TokenHash) == "" || successor.ExpiresAt.IsZero() {
		return RefreshSession{}, false, fmt.Errorf("server store: successor refresh session is incomplete")
	}
	tx, err := s.db.Begin()
	if err != nil {
		return RefreshSession{}, false, fmt.Errorf("server store: begin rotate refresh session: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	// Claim the rotation with a conditional UPDATE first. This serializes two
	// simultaneous refreshes at the SQLite write lock: one consumes the token;
	// the other sees zero rows and reads the committed successor link below.
	claimed, err := tx.Exec(`UPDATE refresh_tokens SET used_at = ?, successor_jti = ?, rotation_binding = ?
WHERE jti = ? AND token_hash = ? AND used_at = '' AND revoked_at = '' AND expires_at > ?`,
		formatTime(now.UTC()), successor.JTI, binding, jti, tokenHash, formatTime(now.UTC()))
	if err != nil {
		return RefreshSession{}, false, fmt.Errorf("server store: claim refresh rotation: %w", err)
	}
	claimedRows, err := claimed.RowsAffected()
	if err != nil {
		return RefreshSession{}, false, fmt.Errorf("server store: refresh rotation rows: %w", err)
	}
	var session RefreshSession
	var expiresAt, usedAt, revokedAt string
	readSession := func() error {
		return tx.QueryRow(`SELECT jti, family_id, user_id, token_hash, device_label, expires_at, used_at, revoked_at, successor_jti, rotation_binding FROM refresh_tokens WHERE jti = ?`, jti).
			Scan(&session.JTI, &session.FamilyID, &session.UserID, &session.TokenHash, &session.DeviceLabel, &expiresAt, &usedAt, &revokedAt, &session.SuccessorJTI, &session.RotationBinding)
	}
	if claimedRows == 0 {
		err := readSession()
		if errors.Is(err, sql.ErrNoRows) {
			return RefreshSession{}, false, tx.Commit()
		}
		if err != nil {
			return RefreshSession{}, false, fmt.Errorf("server store: read refresh session for rotation: %w", err)
		}
		session.ExpiresAt, err = parseTime(expiresAt)
		if err != nil {
			return RefreshSession{}, false, fmt.Errorf("server store: parse refresh expiry: %w", err)
		}
		if usedAt != "" {
			session.UsedAt, err = parseTime(usedAt)
			if err != nil {
				return RefreshSession{}, false, fmt.Errorf("server store: parse used refresh time: %w", err)
			}
		}
		if revokedAt != "" {
			session.RevokedAt, err = parseTime(revokedAt)
			if err != nil {
				return RefreshSession{}, false, fmt.Errorf("server store: parse revoked refresh time: %w", err)
			}
		}
		return session, false, tx.Commit()
	}
	if err := readSession(); err != nil {
		return RefreshSession{}, false, fmt.Errorf("server store: read claimed refresh session: %w", err)
	}
	session.ExpiresAt, err = parseTime(expiresAt)
	if err != nil {
		return RefreshSession{}, false, fmt.Errorf("server store: parse refresh expiry: %w", err)
	}
	successor.FamilyID, successor.UserID = session.FamilyID, session.UserID
	if successor.DeviceLabel == "" {
		successor.DeviceLabel = session.DeviceLabel
	}
	if _, err := tx.Exec(`INSERT INTO refresh_tokens(jti, family_id, user_id, token_hash, device_label, expires_at, used_at, revoked_at) VALUES(?, ?, ?, ?, ?, ?, '', '')`, successor.JTI, successor.FamilyID, successor.UserID, successor.TokenHash, successor.DeviceLabel, formatTime(successor.ExpiresAt.UTC())); err != nil {
		return RefreshSession{}, false, fmt.Errorf("server store: insert successor refresh session: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return RefreshSession{}, false, fmt.Errorf("server store: commit rotate refresh session: %w", err)
	}
	session.UsedAt, session.SuccessorJTI = now.UTC(), successor.JTI
	return session, true, nil
}

// GetRefreshSession returns one refresh session by JTI.
func (s *Store) GetRefreshSession(jti string) (RefreshSession, bool, error) {
	var session RefreshSession
	var expiresAt, usedAt, revokedAt, arrivedAt string
	err := s.db.QueryRow(`SELECT jti, family_id, user_id, token_hash, device_label, expires_at, used_at, revoked_at, successor_jti, rotation_binding, arrived_at FROM refresh_tokens WHERE jti = ?`, jti).
		Scan(&session.JTI, &session.FamilyID, &session.UserID, &session.TokenHash, &session.DeviceLabel, &expiresAt, &usedAt, &revokedAt, &session.SuccessorJTI, &session.RotationBinding, &arrivedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return RefreshSession{}, false, nil
	}
	if err != nil {
		return RefreshSession{}, false, fmt.Errorf("server store: get refresh session: %w", err)
	}
	var parseErr error
	session.ExpiresAt, parseErr = parseTime(expiresAt)
	if parseErr != nil {
		return RefreshSession{}, false, fmt.Errorf("server store: parse refresh expiry: %w", parseErr)
	}
	if usedAt != "" {
		session.UsedAt, parseErr = parseTime(usedAt)
		if parseErr != nil {
			return RefreshSession{}, false, fmt.Errorf("server store: parse refresh used time: %w", parseErr)
		}
	}
	if revokedAt != "" {
		session.RevokedAt, parseErr = parseTime(revokedAt)
		if parseErr != nil {
			return RefreshSession{}, false, fmt.Errorf("server store: parse refresh revoked time: %w", parseErr)
		}
	}
	if arrivedAt != "" {
		session.ArrivedAt, parseErr = parseTime(arrivedAt)
		if parseErr != nil {
			return RefreshSession{}, false, fmt.Errorf("server store: parse refresh arrival time: %w", parseErr)
		}
	}
	return session, true, nil
}

func (s *Store) GetIdempotencyResult(userID, route, key string) (IdempotencyResult, bool, error) {
	if strings.TrimSpace(userID) == "" || strings.TrimSpace(route) == "" || strings.TrimSpace(key) == "" {
		return IdempotencyResult{}, false, fmt.Errorf("server store: idempotency user, route, and key are required")
	}
	defer s.observeDB("GetIdempotencyResult", time.Now())
	var out IdempotencyResult
	var created string
	err := s.db.QueryRow(`
SELECT user_id, route, key, request_hash, response_body, created_at
FROM idempotency_keys
WHERE user_id = ? AND route = ? AND key = ?`, userID, route, key).
		Scan(&out.UserID, &out.Route, &out.Key, &out.RequestHash, &out.ResponseBody, &created)
	if errors.Is(err, sql.ErrNoRows) {
		return IdempotencyResult{}, false, nil
	}
	if err != nil {
		return IdempotencyResult{}, false, fmt.Errorf("server store: get idempotency result: %w", err)
	}
	out.CreatedAt, err = parseTime(created)
	if err != nil {
		return IdempotencyResult{}, false, fmt.Errorf("server store: parse idempotency created_at: %w", err)
	}
	return out, true, nil
}

// rememberAnswers is how long the answer to a request is kept for a retry of the same request. An app that has
// heard nothing tries again within moments, and nobody waits a week for a sign-in.
const rememberAnswers = 7 * 24 * time.Hour

// PutIdempotencyResult keeps the answer to a request for a retry, and forgets those that are too old for one.
func (s *Store) PutIdempotencyResult(result IdempotencyResult) error {
	if strings.TrimSpace(result.UserID) == "" || strings.TrimSpace(result.Route) == "" ||
		strings.TrimSpace(result.Key) == "" || strings.TrimSpace(result.RequestHash) == "" || len(result.ResponseBody) == 0 {
		return fmt.Errorf("server store: idempotency user, route, key, hash, and response are required")
	}
	if result.CreatedAt.IsZero() {
		result.CreatedAt = time.Now().UTC()
	}
	defer s.observeDB("PutIdempotencyResult", time.Now())
	return insertIdempotencyResult(s.db, result)
}

func insertIdempotencyResult(db execer, result IdempotencyResult) error {
	if _, err := db.Exec(`
INSERT INTO idempotency_keys(user_id, route, key, request_hash, response_body, created_at)
VALUES(?, ?, ?, ?, ?, ?)
ON CONFLICT(user_id, route, key) DO NOTHING`,
		result.UserID, result.Route, result.Key, result.RequestHash, result.ResponseBody, formatTime(result.CreatedAt.UTC())); err != nil {
		return fmt.Errorf("server store: put idempotency result: %w", err)
	}
	if _, err := db.Exec(`DELETE FROM idempotency_keys WHERE created_at < ?`, formatTime(result.CreatedAt.Add(-rememberAnswers))); err != nil {
		return fmt.Errorf("server store: forget old idempotency results: %w", err)
	}
	return nil
}

func (s *Store) ConsumeRefreshSession(jti, tokenHash string, now time.Time) (RefreshSession, bool, error) {
	if strings.TrimSpace(jti) == "" || strings.TrimSpace(tokenHash) == "" {
		return RefreshSession{}, false, fmt.Errorf("server store: refresh jti and hash are required")
	}
	defer s.observeDB("ConsumeRefreshSession", time.Now())
	tx, err := s.db.Begin()
	if err != nil {
		return RefreshSession{}, false, fmt.Errorf("server store: begin consume refresh session: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	row := tx.QueryRow(`
SELECT jti, family_id, user_id, token_hash, device_label, expires_at, used_at, revoked_at
FROM refresh_tokens
WHERE jti = ?`, jti)
	session, err := scanRefreshSession(row)
	if errors.Is(err, sql.ErrNoRows) {
		return RefreshSession{}, false, nil
	}
	if err != nil {
		return RefreshSession{}, false, err
	}
	if session.TokenHash != tokenHash || !session.UsedAt.IsZero() || !session.RevokedAt.IsZero() || !now.Before(session.ExpiresAt) {
		return session, false, tx.Commit()
	}
	if _, err := tx.Exec(`UPDATE refresh_tokens SET used_at = ? WHERE jti = ?`, formatTime(now.UTC()), jti); err != nil {
		return RefreshSession{}, false, fmt.Errorf("server store: mark refresh session used: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return RefreshSession{}, false, fmt.Errorf("server store: commit refresh session: %w", err)
	}
	session.UsedAt = now.UTC()
	return session, true, nil
}

func (s *Store) RevokeRefreshSessionFamily(familyID string, now time.Time) error {
	if strings.TrimSpace(familyID) == "" {
		return fmt.Errorf("server store: refresh family is required")
	}
	defer s.observeDB("RevokeRefreshSessionFamily", time.Now())
	if _, err := s.db.Exec(`UPDATE refresh_tokens SET revoked_at = ? WHERE family_id = ? AND revoked_at = ''`, formatTime(now.UTC()), familyID); err != nil {
		return fmt.Errorf("server store: revoke refresh family: %w", err)
	}
	return nil
}

func (s *Store) RevokeRefreshSessionFamilyForUser(userID, familyID string, now time.Time) (bool, error) {
	if strings.TrimSpace(userID) == "" || strings.TrimSpace(familyID) == "" {
		return false, fmt.Errorf("server store: refresh user and family are required")
	}
	defer s.observeDB("RevokeRefreshSessionFamilyForUser", time.Now())
	result, err := s.db.Exec(`
UPDATE refresh_tokens SET revoked_at = ?
WHERE user_id = ? AND family_id = ? AND revoked_at = ''`,
		formatTime(now.UTC()), strings.TrimSpace(userID), strings.TrimSpace(familyID))
	if err != nil {
		return false, fmt.Errorf("server store: revoke refresh family for user: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("server store: revoke refresh family rows: %w", err)
	}
	return affected > 0, nil
}

func (s *Store) RevokeRefreshSessionsForUser(userID string, now time.Time) error {
	if strings.TrimSpace(userID) == "" {
		return fmt.Errorf("server store: refresh user is required")
	}
	defer s.observeDB("RevokeRefreshSessionsForUser", time.Now())
	if _, err := s.db.Exec(`UPDATE refresh_tokens SET revoked_at = ? WHERE user_id = ? AND revoked_at = ''`, formatTime(now.UTC()), userID); err != nil {
		return fmt.Errorf("server store: revoke refresh sessions for user: %w", err)
	}
	return nil
}

func (s *Store) ListRefreshSessionFamilies(userID string, now time.Time) ([]RefreshSessionFamily, error) {
	if strings.TrimSpace(userID) == "" {
		return nil, fmt.Errorf("server store: refresh user is required")
	}
	defer s.observeDB("ListRefreshSessionFamilies", time.Now())
	rows, err := s.db.Query(`
SELECT family_id, MAX(expires_at), MAX(device_label)
FROM refresh_tokens
WHERE user_id = ? AND revoked_at = '' AND expires_at > ?
GROUP BY family_id
ORDER BY MAX(expires_at) DESC`,
		strings.TrimSpace(userID), formatTime(now.UTC()))
	if err != nil {
		return nil, fmt.Errorf("server store: list refresh session families: %w", err)
	}
	defer rows.Close()
	var out []RefreshSessionFamily
	for rows.Next() {
		var family RefreshSessionFamily
		var expiresAt string
		if err := rows.Scan(&family.FamilyID, &expiresAt, &family.DeviceLabel); err != nil {
			return nil, fmt.Errorf("server store: scan refresh session family: %w", err)
		}
		family.ExpiresAt, err = parseTime(expiresAt)
		if err != nil {
			return nil, fmt.Errorf("server store: parse refresh session family expiry: %w", err)
		}
		out = append(out, family)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("server store: list refresh session family rows: %w", err)
	}
	return out, nil
}

// AppendAuditEvent stores a security-relevant event and links it to the previous
// event hash. Payloads intentionally carry ids and metadata, never secrets.
func (s *Store) AppendAuditEvent(event AuditEvent) (AuditEvent, error) {
	for _, field := range []*string{&event.ActorID, &event.Action, &event.TargetType, &event.TargetID, &event.IP, &event.RequestID} {
		*field = auditText(*field)
	}
	if event.ActorID == "" || event.Action == "" || event.TargetType == "" {
		return AuditEvent{}, fmt.Errorf("server store: audit actor, action, and target type are required")
	}
	if event.Timestamp.IsZero() {
		event.Timestamp = time.Now().UTC()
	}

	defer s.observeDB("AppendAuditEvent", time.Now())
	tx, err := s.db.Begin()
	if err != nil {
		return AuditEvent{}, fmt.Errorf("server store: begin audit event: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	var previousHash string
	err = tx.QueryRow(`SELECT hash FROM audit_events ORDER BY id DESC LIMIT 1`).Scan(&previousHash)
	if errors.Is(err, sql.ErrNoRows) {
		previousHash = ""
	} else if err != nil {
		return AuditEvent{}, fmt.Errorf("server store: read previous audit hash: %w", err)
	}
	event.PreviousHash = previousHash
	event.Hash = auditEventHash(event)
	res, err := tx.Exec(`
INSERT INTO audit_events(timestamp, actor_id, action, target_type, target_id, ip, request_id, previous_hash, hash)
VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		formatSortableTime(event.Timestamp), event.ActorID, event.Action, event.TargetType, event.TargetID, event.IP, event.RequestID, event.PreviousHash, event.Hash)
	if err != nil {
		return AuditEvent{}, fmt.Errorf("server store: append audit event: %w", err)
	}
	event.ID, err = res.LastInsertId()
	if err != nil {
		return AuditEvent{}, fmt.Errorf("server store: audit event id: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return AuditEvent{}, fmt.Errorf("server store: commit audit event: %w", err)
	}
	return event, nil
}

// auditText is a field as the audit log keeps it: one line, without control characters. The hash of an
// event puts such a character between its fields, so none may hold one.
func auditText(s string) string {
	return strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, s))
}

// LatestAuditEvents returns the last events of the audit log, the oldest of them first. The limit is
// that of ListAuditEvents.
func (s *Store) LatestAuditEvents(limit int) ([]AuditEvent, error) {
	defer s.observeDB("LatestAuditEvents", time.Now())
	return s.latestAuditEvents("", limit)
}

// LatestAuditEventsForActor is LatestAuditEvents for the events of one actor, and none without one.
func (s *Store) LatestAuditEventsForActor(actorID string, limit int) ([]AuditEvent, error) {
	if strings.TrimSpace(actorID) == "" {
		return nil, nil
	}
	defer s.observeDB("LatestAuditEventsForActor", time.Now())
	return s.latestAuditEvents(actorID, limit)
}

// latestAuditEvents reads the last events, of one actor or, with "", of everybody.
func (s *Store) latestAuditEvents(actorID string, limit int) ([]AuditEvent, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	query, args := `
SELECT id, timestamp, actor_id, action, target_type, target_id, ip, request_id, previous_hash, hash
FROM audit_events
ORDER BY id DESC
LIMIT ?`, []any{limit}
	if actorID != "" {
		query, args = `
SELECT id, timestamp, actor_id, action, target_type, target_id, ip, request_id, previous_hash, hash
FROM audit_events
WHERE actor_id = ?
ORDER BY id DESC
LIMIT ?`, []any{actorID, limit}
	}
	rows, err := s.db.Query(query, args...)
	if err != nil {
		return nil, fmt.Errorf("server store: latest audit events: %w", err)
	}
	defer rows.Close()
	var events []AuditEvent
	for rows.Next() {
		event, err := scanAuditEvent(rows)
		if err != nil {
			return nil, err
		}
		events = append(events, event)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("server store: latest audit rows: %w", err)
	}
	slices.Reverse(events)
	return events, nil
}

// ListAuditEvents returns audit events after the given id, capped by limit.
func (s *Store) ListAuditEvents(afterID int64, limit int) ([]AuditEvent, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	defer s.observeDB("ListAuditEvents", time.Now())
	rows, err := s.db.Query(`
SELECT id, timestamp, actor_id, action, target_type, target_id, ip, request_id, previous_hash, hash
FROM audit_events
WHERE id > ?
ORDER BY id
LIMIT ?`, afterID, limit)
	if err != nil {
		return nil, fmt.Errorf("server store: list audit events: %w", err)
	}
	defer rows.Close()
	var events []AuditEvent
	for rows.Next() {
		event, err := scanAuditEvent(rows)
		if err != nil {
			return nil, err
		}
		events = append(events, event)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("server store: list audit rows: %w", err)
	}
	return events, nil
}

// ListAuditEventsForActor is the tenant-scoped audit read: it returns only the
// events whose actor_id matches actorID. Non-admin callers use this so a Cloud
// user can review their OWN activity without seeing the cross-tenant global log
// (only admins call the unscoped ListAuditEvents). Same paging contract as
// ListAuditEvents (afterID cursor, default/cap 100/500).
func (s *Store) ListAuditEventsForActor(actorID string, afterID int64, limit int) ([]AuditEvent, error) {
	if strings.TrimSpace(actorID) == "" {
		return nil, nil
	}
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	defer s.observeDB("ListAuditEventsForActor", time.Now())
	rows, err := s.db.Query(`
SELECT id, timestamp, actor_id, action, target_type, target_id, ip, request_id, previous_hash, hash
FROM audit_events
WHERE actor_id = ? AND id > ?
ORDER BY id
LIMIT ?`, actorID, afterID, limit)
	if err != nil {
		return nil, fmt.Errorf("server store: list audit events for actor: %w", err)
	}
	defer rows.Close()
	var events []AuditEvent
	for rows.Next() {
		event, err := scanAuditEvent(rows)
		if err != nil {
			return nil, err
		}
		events = append(events, event)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("server store: list audit rows for actor: %w", err)
	}
	return events, nil
}

// PruneAuditEventsBefore removes audit events older than before and returns the rows deleted.
func (s *Store) PruneAuditEventsBefore(ctx context.Context, before time.Time) (int64, error) {
	defer s.observeDB("PruneAuditEventsBefore", time.Now())
	res, err := s.db.ExecContext(ctx, `DELETE FROM audit_events WHERE timestamp < ?`, formatSortableTime(before))
	if err != nil {
		return 0, fmt.Errorf("server store: prune audit events: %w", err)
	}
	deleted, err := res.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("server store: audit prune rows: %w", err)
	}
	return deleted, nil
}

func auditEventHash(event AuditEvent) string {
	sum := sha256.Sum256([]byte(strings.Join([]string{
		event.PreviousHash,
		formatTime(event.Timestamp),
		event.ActorID,
		event.Action,
		event.TargetType,
		event.TargetID,
		event.IP,
		event.RequestID,
	}, "\x00")))
	return hex.EncodeToString(sum[:])
}

type auditScanner interface {
	Scan(dest ...any) error
}

type refreshSessionScanner interface {
	Scan(dest ...any) error
}

type subscriptionScanner interface {
	Scan(dest ...any) error
}

func scanRefreshSession(row refreshSessionScanner) (RefreshSession, error) {
	var session RefreshSession
	var expiresAt, usedAt, revokedAt string
	if err := row.Scan(&session.JTI, &session.FamilyID, &session.UserID, &session.TokenHash, &session.DeviceLabel, &expiresAt, &usedAt, &revokedAt); err != nil {
		return RefreshSession{}, fmt.Errorf("server store: scan refresh session: %w", err)
	}
	var err error
	session.ExpiresAt, err = parseTime(expiresAt)
	if err != nil {
		return RefreshSession{}, fmt.Errorf("server store: parse refresh expiry: %w", err)
	}
	if strings.TrimSpace(usedAt) != "" {
		session.UsedAt, err = parseTime(usedAt)
		if err != nil {
			return RefreshSession{}, fmt.Errorf("server store: parse refresh used time: %w", err)
		}
	}
	if strings.TrimSpace(revokedAt) != "" {
		session.RevokedAt, err = parseTime(revokedAt)
		if err != nil {
			return RefreshSession{}, fmt.Errorf("server store: parse refresh revoked time: %w", err)
		}
	}
	return session, nil
}

func scanAuditEvent(row auditScanner) (AuditEvent, error) {
	var event AuditEvent
	var timestamp string
	if err := row.Scan(&event.ID, &timestamp, &event.ActorID, &event.Action, &event.TargetType, &event.TargetID, &event.IP, &event.RequestID, &event.PreviousHash, &event.Hash); err != nil {
		return AuditEvent{}, fmt.Errorf("server store: scan audit event: %w", err)
	}
	var err error
	event.Timestamp, err = parseTime(timestamp)
	if err != nil {
		return AuditEvent{}, fmt.Errorf("server store: parse audit time: %w", err)
	}
	return event, nil
}

func scanSubscription(row subscriptionScanner) (Subscription, bool, error) {
	var sub Subscription
	var currentPeriodEnd, trialEnd, updatedAt, lastEventAt string
	err := row.Scan(
		&sub.UserID,
		&sub.Provider,
		&sub.ProviderCustomer,
		&sub.ProviderSubscription,
		&sub.Status,
		&sub.Plan,
		&currentPeriodEnd,
		&trialEnd,
		&updatedAt,
		&lastEventAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return Subscription{}, false, nil
	}
	if err != nil {
		return Subscription{}, false, fmt.Errorf("server store: scan subscription: %w", err)
	}
	var parseErr error
	if sub.CurrentPeriodEnd, parseErr = parseOptionalTime(currentPeriodEnd); parseErr != nil {
		return Subscription{}, false, fmt.Errorf("server store: parse subscription current_period_end: %w", parseErr)
	}
	if sub.TrialEnd, parseErr = parseOptionalTime(trialEnd); parseErr != nil {
		return Subscription{}, false, fmt.Errorf("server store: parse subscription trial_end: %w", parseErr)
	}
	if sub.UpdatedAt, parseErr = parseTime(updatedAt); parseErr != nil {
		return Subscription{}, false, fmt.Errorf("server store: parse subscription updated_at: %w", parseErr)
	}
	if sub.LastEventAt, parseErr = parseOptionalTime(lastEventAt); parseErr != nil {
		return Subscription{}, false, fmt.Errorf("server store: parse subscription last_event_at: %w", parseErr)
	}
	return sub, true, nil
}

// PutWorkspace inserts or replaces a workspace registry row.
func (s *Store) PutWorkspace(w Workspace) error {
	if strings.TrimSpace(w.ID) == "" || strings.TrimSpace(w.UserID) == "" || strings.TrimSpace(w.Name) == "" {
		return fmt.Errorf("server store: workspace id, user id, and name are required")
	}
	if w.UpdatedAt.IsZero() {
		w.UpdatedAt = time.Now().UTC()
	}
	defer s.observeDB("PutWorkspace", time.Now())
	_, err := s.db.Exec(`
INSERT INTO workspaces(id, user_id, name, color, sort, deleted, version, updated_at, device_id)
VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(user_id, id) DO UPDATE SET
  name = CASE WHEN length(workspaces.label) > 0 THEN '' ELSE excluded.name END,
  color = CASE WHEN length(workspaces.label) > 0 THEN '' ELSE excluded.color END,
  sort = excluded.sort,
  deleted = excluded.deleted,
  version = excluded.version,
  updated_at = excluded.updated_at,
  device_id = excluded.device_id`,
		w.ID, w.UserID, w.Name, w.Color, w.Sort, boolInt(w.Deleted), w.Version, formatTime(w.UpdatedAt), w.DeviceID)
	if err != nil {
		return fmt.Errorf("server store: put workspace: %w", err)
	}
	return nil
}

// AtomicPutWorkspaceInput is one version-checked workspace write: the
// registry row plus, when Dataset is non-empty, its snapshot.
type AtomicPutWorkspaceInput struct {
	// Workspace is the row to store. UserID, ID and Name are required;
	// UpdatedAt is the SERVER's stamp for this write (now when zero). Version
	// in this struct is not taken as given: the stored version is always the
	// successor of the row being replaced. Deleted is honored as passed, as
	// the old upsert did — an ordinary push carries false, and only a forced
	// push can land on a row that is currently a tombstone at all.
	Workspace Workspace
	// Dataset, when non-empty, becomes the current snapshot at the new
	// version, in the same transaction.
	Dataset []byte
	// MaxDatasetBytes rejects an oversized Dataset BEFORE any write (0 = no
	// limit). HistoryLimit bounds retained prior snapshots.
	MaxDatasetBytes int
	HistoryLimit    int
	// BaseVersion, HasBaseVersion, Force and ClientUpdatedAt feed
	// syncstate.DecidePut. HasBaseVersion is false only for older clients that
	// omitted the field; explicit zero means a versioned create.
	BaseVersion     int64
	HasBaseVersion  bool
	Force           bool
	ClientUpdatedAt time.Time
}

// AtomicPutWorkspaceResult reports the outcome of PutWorkspaceAtomic. On
// rejection Workspace is the row the server currently holds, so the caller
// can hand the client the state it must pull before retrying.
type AtomicPutWorkspaceResult struct {
	Accepted  bool
	Reason    string
	Workspace Workspace
}

// PutWorkspaceAtomic decides and writes a workspace push in ONE transaction.
//
// The old path read the row, decided in Go, upserted with no version
// condition, and wrote the snapshot in a second transaction — two devices
// pushing the same base version both succeeded and the later silently
// replaced the earlier, and an oversized snapshot was only rejected after
// the version had already advanced. Here the size is validated before any
// write, the decision (syncstate.DecidePut) runs against the row read inside
// the transaction, and the write itself is guarded:
//
//   - existing row: UPDATE … SET version = version + 1 WHERE user_id = ?
//     AND id = ? AND version = ? (the version just read). Zero rows affected
//     means a concurrent write landed after the read; the transaction is
//     rolled back and the whole decide/write is retried against fresh state,
//     so the loser gets an honest rejection instead of overwriting.
//   - new row: INSERT … ON CONFLICT DO NOTHING with version 1. Zero rows
//     affected means a concurrent create won; same retry, which now decides
//     against the winner's row.
//
// The snapshot (current row + history) is written in the same transaction,
// so a workspace version never exists without its dataset or vice versa.
func (s *Store) PutWorkspaceAtomic(in AtomicPutWorkspaceInput) (AtomicPutWorkspaceResult, error) {
	w := in.Workspace
	if strings.TrimSpace(w.ID) == "" || strings.TrimSpace(w.UserID) == "" || strings.TrimSpace(w.Name) == "" {
		return AtomicPutWorkspaceResult{}, fmt.Errorf("server store: workspace id, user id, and name are required")
	}
	// Size before anything is written — a rejected oversized push must leave
	// the stored version exactly where it was.
	if in.MaxDatasetBytes > 0 && len(in.Dataset) > in.MaxDatasetBytes {
		return AtomicPutWorkspaceResult{}, fmt.Errorf("%w: snapshot dataset is %d bytes, exceeds limit %d", errPayloadTooLarge, len(in.Dataset), in.MaxDatasetBytes)
	}
	if w.UpdatedAt.IsZero() {
		w.UpdatedAt = time.Now().UTC()
	}
	defer s.observeDB("PutWorkspaceAtomic", time.Now())

	// A guard miss retries against fresh state. The bound only matters under
	// pathological contention; each retry is a full re-decision, never a
	// blind re-write.
	const maxAttempts = 5
	createCollision := false
	for attempt := 0; attempt < maxAttempts; attempt++ {
		result, raced, createdCollision, err := s.putWorkspaceAtomicOnce(in, w, createCollision)
		if err != nil {
			return AtomicPutWorkspaceResult{}, err
		}
		if !raced {
			return result, nil
		}
		createCollision = createCollision || createdCollision
	}
	return AtomicPutWorkspaceResult{}, fmt.Errorf("server store: put workspace: concurrent writes did not settle")
}

// putWorkspaceAtomicOnce is one decide-and-write transaction. raced=true
// means the version guard missed (a concurrent write landed mid-transaction)
// and the caller should retry from a fresh read.
func (s *Store) putWorkspaceAtomicOnce(in AtomicPutWorkspaceInput, w Workspace, createCollision bool) (AtomicPutWorkspaceResult, bool, bool, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return AtomicPutWorkspaceResult{}, false, false, fmt.Errorf("server store: begin put workspace: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	current, exists, err := getWorkspaceTx(tx, w.UserID, w.ID)
	if err != nil {
		return AtomicPutWorkspaceResult{}, false, false, err
	}
	if exists && createCollision && !in.Force {
		return AtomicPutWorkspaceResult{Accepted: false, Reason: "version-stale", Workspace: current}, false, false, nil
	}
	verdict := syncstate.DecidePut(syncstate.PutInput{
		Exists:            exists,
		Deleted:           exists && current.Deleted,
		Force:             in.Force,
		ClientBaseVersion: in.BaseVersion,
		HasBaseVersion:    in.HasBaseVersion,
		CurrentVersion:    current.Version,
		ClientUpdatedAt:   in.ClientUpdatedAt,
		CurrentUpdatedAt:  current.UpdatedAt,
	})
	if !verdict.Accept {
		// Nothing was written; rolling back (via defer) is the whole point —
		// a rejection never advances the version.
		return AtomicPutWorkspaceResult{Accepted: false, Reason: verdict.Reason, Workspace: current}, false, false, nil
	}

	stored := w
	if exists {
		// Once a workspace carries a sealed label, an old /grpc PutWorkspace must
		// never bring a readable name or color back.
		if len(current.Label) > 0 {
			stored.Name = ""
			stored.Color = ""
			stored.Label = current.Label
		}
		stored.Version = current.Version + 1
		res, err := tx.Exec(`
UPDATE workspaces SET
  name = ?, color = ?, sort = ?, deleted = ?,
  version = version + 1, updated_at = ?, device_id = ?
WHERE user_id = ? AND id = ? AND version = ?`,
			stored.Name, stored.Color, stored.Sort, boolInt(stored.Deleted), formatTime(stored.UpdatedAt), stored.DeviceID,
			stored.UserID, stored.ID, current.Version)
		if err != nil {
			return AtomicPutWorkspaceResult{}, false, false, fmt.Errorf("server store: put workspace: %w", err)
		}
		affected, err := res.RowsAffected()
		if err != nil {
			return AtomicPutWorkspaceResult{}, false, false, fmt.Errorf("server store: put workspace rows: %w", err)
		}
		if affected == 0 {
			return AtomicPutWorkspaceResult{}, true, false, nil
		}
	} else {
		stored.Version = 1
		res, err := tx.Exec(`
INSERT INTO workspaces(id, user_id, name, color, sort, deleted, version, updated_at, device_id)
VALUES(?, ?, ?, ?, ?, ?, 1, ?, ?)
ON CONFLICT(user_id, id) DO NOTHING`,
			stored.ID, stored.UserID, stored.Name, stored.Color, stored.Sort, boolInt(stored.Deleted), formatTime(stored.UpdatedAt), stored.DeviceID)
		if err != nil {
			return AtomicPutWorkspaceResult{}, false, false, fmt.Errorf("server store: put workspace: %w", err)
		}
		affected, err := res.RowsAffected()
		if err != nil {
			return AtomicPutWorkspaceResult{}, false, false, fmt.Errorf("server store: put workspace rows: %w", err)
		}
		if affected == 0 {
			return AtomicPutWorkspaceResult{}, true, true, nil
		}
	}

	if len(in.Dataset) > 0 {
		if err := putSnapshotTx(tx, Snapshot{
			UserID:      stored.UserID,
			WorkspaceID: stored.ID,
			Dataset:     in.Dataset,
			Version:     stored.Version,
			UpdatedAt:   stored.UpdatedAt,
		}, in.HistoryLimit); err != nil {
			return AtomicPutWorkspaceResult{}, false, false, err
		}
	}
	if err := tx.Commit(); err != nil {
		return AtomicPutWorkspaceResult{}, false, false, fmt.Errorf("server store: commit put workspace: %w", err)
	}
	return AtomicPutWorkspaceResult{Accepted: true, Workspace: stored}, false, false, nil
}

func getWorkspaceTx(tx *sql.Tx, userID, workspaceID string) (Workspace, bool, error) {
	row := tx.QueryRow(`
SELECT id, user_id, name, color, sort, deleted, version, updated_at, device_id, label
FROM workspaces WHERE user_id = ? AND id = ?`, userID, workspaceID)
	w, err := scanWorkspace(row)
	if errors.Is(err, sql.ErrNoRows) {
		return Workspace{}, false, nil
	}
	if err != nil {
		return Workspace{}, false, err
	}
	return w, true, nil
}

// ListWorkspaces returns a user's workspaces ordered for display.
func (s *Store) ListWorkspaces(userID string, includeDeleted bool) ([]Workspace, error) {
	defer s.observeDB("ListWorkspaces", time.Now())
	query := `SELECT id, user_id, name, color, sort, deleted, version, updated_at, device_id, label FROM workspaces WHERE user_id = ?`
	args := []any{userID}
	if !includeDeleted {
		query += ` AND deleted = 0`
	}
	query += ` ORDER BY sort, name, id`
	rows, err := s.db.Query(query, args...)
	if err != nil {
		return nil, fmt.Errorf("server store: list workspaces: %w", err)
	}
	defer rows.Close()

	var out []Workspace
	for rows.Next() {
		w, err := scanWorkspace(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, w)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("server store: list workspaces rows: %w", err)
	}
	return out, nil
}

// GetWorkspace returns one workspace by id, scoped to a user.
func (s *Store) GetWorkspace(userID, workspaceID string) (Workspace, bool, error) {
	defer s.observeDB("GetWorkspace", time.Now())
	row := s.db.QueryRow(`
SELECT id, user_id, name, color, sort, deleted, version, updated_at, device_id, label
FROM workspaces WHERE user_id = ? AND id = ?`, userID, workspaceID)
	w, err := scanWorkspace(row)
	if errors.Is(err, sql.ErrNoRows) {
		return Workspace{}, false, nil
	}
	if err != nil {
		return Workspace{}, false, err
	}
	return w, true, nil
}

// SoftDeleteWorkspace marks a user's workspace as deleted.
//
// The delete is itself a versioned write: it bumps version and stamps the
// tombstone with the SERVER's time (updatedAt is that server stamp — callers
// no longer pass a client clock). Bumping matters: a push queued before the
// delete is based on the pre-delete version, so after the delete it is
// version-stale and, tombstone rule aside, cannot match. Only a live row
// transitions (deleted = 0) — deleting an already-deleted workspace reports
// false and bumps nothing, so a repeated delete cannot keep moving the
// version other devices have already learned.
func (s *Store) SoftDeleteWorkspace(userID, workspaceID string, updatedAt time.Time, deviceID string) (bool, error) {
	if updatedAt.IsZero() {
		updatedAt = time.Now().UTC()
	}
	defer s.observeDB("SoftDeleteWorkspace", time.Now())
	res, err := s.db.Exec(`
UPDATE workspaces SET deleted = 1, version = version + 1, updated_at = ?, device_id = ?
WHERE user_id = ? AND id = ? AND deleted = 0`, formatTime(updatedAt), deviceID, userID, workspaceID)
	if err != nil {
		return false, fmt.Errorf("server store: soft delete workspace: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("server store: soft delete rows affected: %w", err)
	}
	return n > 0, nil
}

// PutSnapshot stores the current dataset snapshot, retaining prior versions and
// removing plaintext history when an encrypted snapshot is accepted.
func (s *Store) PutSnapshot(snapshot Snapshot, maxBytes, historyLimit int) error {
	if strings.TrimSpace(snapshot.WorkspaceID) == "" {
		return fmt.Errorf("server store: snapshot workspace id is required")
	}
	if maxBytes > 0 && len(snapshot.Dataset) > maxBytes {
		return fmt.Errorf("%w: snapshot dataset is %d bytes, exceeds limit %d", errPayloadTooLarge, len(snapshot.Dataset), maxBytes)
	}
	if snapshot.UpdatedAt.IsZero() {
		snapshot.UpdatedAt = time.Now().UTC()
	}
	defer s.observeDB("PutSnapshot", time.Now())
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := putSnapshotTx(tx, snapshot, historyLimit); err != nil {
		return err
	}
	return tx.Commit()
}

// putSnapshotTx is PutSnapshot's body inside a caller-owned transaction, so
// PutWorkspaceAtomic can commit the workspace row and its snapshot (plus
// history) together — a version is never durable without its dataset.
// Size validation stays with the callers (each has its own limit source).
func putSnapshotTx(tx *sql.Tx, snapshot Snapshot, historyLimit int) error {
	encrypted := cryptobox.IsEnvelope(snapshot.Dataset)
	wasEncrypted, err := workspaceEncryptedTx(tx, snapshot.UserID, snapshot.WorkspaceID)
	if err != nil {
		return err
	}
	if wasEncrypted && !encrypted {
		return errWorkspaceEncryptionDowngrade
	}
	if snapshot.UpdatedAt.IsZero() {
		snapshot.UpdatedAt = time.Now().UTC()
	}
	var current Snapshot
	var updated string
	row := tx.QueryRow(`SELECT workspace_id, dataset_json, version, updated_at FROM snapshots WHERE user_id = ? AND workspace_id = ?`,
		snapshot.UserID, snapshot.WorkspaceID)
	err = row.Scan(&current.WorkspaceID, &current.Dataset, &current.Version, &updated)
	if err == nil {
		current.UpdatedAt, err = parseTime(updated)
		if err != nil {
			return fmt.Errorf("server store: parse current snapshot time: %w", err)
		}
		if _, err := tx.Exec(`INSERT INTO snapshot_history(user_id, workspace_id, dataset_json, version, updated_at) VALUES(?, ?, ?, ?, ?)`,
			snapshot.UserID, current.WorkspaceID, current.Dataset, current.Version, formatTime(current.UpdatedAt)); err != nil {
			return fmt.Errorf("server store: snapshot history: %w", err)
		}
	} else if !errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("server store: read current snapshot: %w", err)
	}

	if _, err := tx.Exec(`
INSERT INTO snapshots(user_id, workspace_id, dataset_json, version, updated_at)
VALUES(?, ?, ?, ?, ?)
ON CONFLICT(user_id, workspace_id) DO UPDATE SET
  dataset_json = excluded.dataset_json,
  version = excluded.version,
  updated_at = excluded.updated_at`,
		snapshot.UserID, snapshot.WorkspaceID, snapshot.Dataset, snapshot.Version, formatTime(snapshot.UpdatedAt)); err != nil {
		return fmt.Errorf("server store: put snapshot: %w", err)
	}
	if encrypted {
		if err := markWorkspaceEncryptedTx(tx, snapshot.UserID, snapshot.WorkspaceID); err != nil {
			return err
		}
		// Once an encrypted version is durably accepted, remove every older
		// snapshot for this workspace. Otherwise history would keep plaintext
		// copies after the current row had migrated to ciphertext. This runs in
		// the same version-checked transaction as the accepted write.
		if err := purgePlaintextSnapshotHistoryTx(tx, snapshot.UserID, snapshot.WorkspaceID); err != nil {
			return err
		}
	}
	if err := trimSnapshotHistory(tx, snapshot.UserID, snapshot.WorkspaceID, historyLimit); err != nil {
		return err
	}
	return nil
}

func purgePlaintextSnapshotHistoryTx(tx *sql.Tx, userID, workspaceID string) error {
	rows, err := tx.Query(`SELECT id, dataset_json FROM snapshot_history WHERE user_id = ? AND workspace_id = ?`, userID, workspaceID)
	if err != nil {
		return fmt.Errorf("server store: read snapshot history for encryption migration: %w", err)
	}
	type historyRow struct {
		id      int64
		dataset []byte
	}
	var plaintext []historyRow
	for rows.Next() {
		var row historyRow
		if err := rows.Scan(&row.id, &row.dataset); err != nil {
			_ = rows.Close()
			return fmt.Errorf("server store: read snapshot history row: %w", err)
		}
		if !cryptobox.IsEnvelope(row.dataset) {
			plaintext = append(plaintext, row)
		}
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return fmt.Errorf("server store: iterate snapshot history: %w", err)
	}
	if err := rows.Close(); err != nil {
		return fmt.Errorf("server store: close snapshot history rows: %w", err)
	}
	for _, row := range plaintext {
		if _, err := tx.Exec(`DELETE FROM snapshot_history WHERE id = ? AND user_id = ? AND workspace_id = ?`, row.id, userID, workspaceID); err != nil {
			return fmt.Errorf("server store: purge plaintext snapshot history: %w", err)
		}
	}
	return nil
}

// GetSnapshotForUser returns the current dataset snapshot for a workspace ONLY when
// that workspace belongs to userID. It is the tenant-scoped read used on the sync
// path: even though every caller already checks workspace ownership first, joining the
// ownership into the query itself means a snapshot can never be returned cross-tenant
// through a future caller that forgets the check. A snapshot for someone else's
// workspace reads as "not found".
func (s *Store) GetSnapshotForUser(userID, workspaceID string) (Snapshot, bool, error) {
	defer s.observeDB("GetSnapshotForUser", time.Now())
	row := s.db.QueryRow(`
SELECT sn.user_id, sn.workspace_id, sn.dataset_json, sn.version, sn.updated_at
FROM snapshots sn
JOIN workspaces w ON w.user_id = sn.user_id AND w.id = sn.workspace_id
WHERE sn.workspace_id = ? AND sn.user_id = ?`, workspaceID, userID)
	snapshot, err := scanSnapshot(row)
	if errors.Is(err, sql.ErrNoRows) {
		return Snapshot{}, false, nil
	}
	if err != nil {
		return Snapshot{}, false, err
	}
	if err := s.checkSnapshotEncryption(snapshot); err != nil {
		return Snapshot{}, false, err
	}
	return snapshot, true, nil
}

// GetSnapshot returns the current dataset snapshot for a workspace.
func (s *Store) GetSnapshot(userID, workspaceID string) (Snapshot, bool, error) {
	defer s.observeDB("GetSnapshot", time.Now())
	row := s.db.QueryRow(`SELECT user_id, workspace_id, dataset_json, version, updated_at FROM snapshots
WHERE user_id = ? AND workspace_id = ?`, userID, workspaceID)
	snapshot, err := scanSnapshot(row)
	if errors.Is(err, sql.ErrNoRows) {
		return Snapshot{}, false, nil
	}
	if err != nil {
		return Snapshot{}, false, err
	}
	return snapshot, true, nil
}

// SnapshotHistory returns retained prior snapshots newest-first.
func (s *Store) SnapshotHistory(userID, workspaceID string, limit int) ([]Snapshot, error) {
	defer s.observeDB("SnapshotHistory", time.Now())
	query := `SELECT user_id, workspace_id, dataset_json, version, updated_at FROM snapshot_history
WHERE user_id = ? AND workspace_id = ? ORDER BY version DESC, id DESC`
	args := []any{userID, workspaceID}
	if limit > 0 {
		query += ` LIMIT ?`
		args = append(args, limit)
	}
	rows, err := s.db.Query(query, args...)
	if err != nil {
		return nil, fmt.Errorf("server store: snapshot history: %w", err)
	}
	defer rows.Close()
	var out []Snapshot
	for rows.Next() {
		snapshot, err := scanSnapshot(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, snapshot)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("server store: snapshot history rows: %w", err)
	}
	return out, nil
}

// PruneSnapshotHistoryBefore removes retained prior snapshots older than before.
func (s *Store) PruneSnapshotHistoryBefore(ctx context.Context, before time.Time) (int64, error) {
	defer s.observeDB("PruneSnapshotHistoryBefore", time.Now())
	res, err := s.db.ExecContext(ctx, `DELETE FROM snapshot_history WHERE updated_at < ?`, formatTime(before.UTC()))
	if err != nil {
		return 0, fmt.Errorf("server store: prune snapshot history: %w", err)
	}
	deleted, err := res.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("server store: snapshot prune rows: %w", err)
	}
	return deleted, nil
}

// PutBlob stores bytes under a sha256 content-addressed path and records metadata.
func (s *Store) PutBlob(root string, data []byte, mime, name string, maxBytes int64) (Blob, error) {
	return s.PutBlobContext(context.Background(), root, data, mime, name, maxBytes)
}

// PutBlobContext stores bytes under a sha256 content-addressed path and observes cancellation before disk and metadata writes.
func (s *Store) PutBlobContext(ctx context.Context, root string, data []byte, mime, name string, maxBytes int64) (Blob, error) {
	return s.putBlobContext(ctx, root, data, mime, name, maxBytes, "", "")
}

// PutLinkedBlobContext stores a blob and its workspace link under one database
// write lock. Blob GC uses the same lock before removing a file, so an upload
// cannot be collected between its metadata write and its workspace link.
func (s *Store) PutLinkedBlobContext(ctx context.Context, root string, data []byte, mime, name string, maxBytes int64, userID, workspaceID string) (Blob, error) {
	if strings.TrimSpace(userID) == "" || strings.TrimSpace(workspaceID) == "" {
		return Blob{}, fmt.Errorf("server store: user and workspace IDs are required")
	}
	return s.putBlobContext(ctx, root, data, mime, name, maxBytes, userID, workspaceID)
}

func (s *Store) putBlobContext(ctx context.Context, root string, data []byte, mime, name string, maxBytes int64, userID, workspaceID string) (Blob, error) {
	if maxBytes > 0 && int64(len(data)) > maxBytes {
		return Blob{}, fmt.Errorf("server store: blob is %d bytes, exceeds limit %d", len(data), maxBytes)
	}
	if err := ctx.Err(); err != nil {
		return Blob{}, fmt.Errorf("server store: blob write canceled: %w", err)
	}
	sum := sha256.Sum256(data)
	hash := hex.EncodeToString(sum[:])
	blob := Blob{
		Hash:      hash,
		Size:      int64(len(data)),
		Mime:      strings.TrimSpace(mime),
		Name:      strings.TrimSpace(name),
		CreatedAt: time.Now().UTC(),
	}
	defer s.observeDB("PutBlob", time.Now())
	relativePath, err := blobRelativePath(hash)
	if err != nil {
		return Blob{}, err
	}
	if err := os.MkdirAll(root, 0o700); err != nil {
		return Blob{}, fmt.Errorf("server store: blob mkdir: %w", err)
	}
	confinedRoot, err := os.OpenRoot(root)
	if err != nil {
		return Blob{}, fmt.Errorf("server store: blob root: %w", err)
	}
	defer confinedRoot.Close()
	if err := confinedRoot.MkdirAll(filepath.Dir(relativePath), 0o700); err != nil {
		return Blob{}, fmt.Errorf("server store: blob mkdir: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return Blob{}, fmt.Errorf("server store: blob write canceled: %w", err)
	}
	// Pre-check workspace scope before touching disk so deleted or missing
	// workspaces fail fast without writing up to 32 MiB to disk.
	if userID != "" {
		var deleted int
		if err := s.db.QueryRowContext(ctx, `SELECT deleted FROM workspaces WHERE user_id = ? AND id = ?`, userID, workspaceID).Scan(&deleted); err != nil {
			return Blob{}, fmt.Errorf("server store: blob workspace: %w", err)
		}
		if deleted != 0 {
			return Blob{}, fmt.Errorf("server store: blob workspace is deleted")
		}
	}
	// Stage the blob payload to a temp file (non-hex name, ignored by orphan GC)
	// OUTSIDE SQLite BEGIN IMMEDIATE so up to 32 MiB of disk I/O cannot stall
	// the single SQLite connection. Inside the brief BEGIN IMMEDIATE transaction
	// (serialized against SweepOrphanBlobFiles), we atomically rename the staged
	// file into the final content-addressed path only when absent.
	tmpPath := relativePath + ".tmp." + strconv.FormatInt(time.Now().UnixNano(), 10)
	if err := confinedRoot.WriteFile(tmpPath, data, 0o600); err != nil {
		_ = confinedRoot.Remove(tmpPath)
		return Blob{}, fmt.Errorf("server store: blob write: %w", err)
	}
	cleanupTmp := func() {
		if tmpPath != "" {
			_ = confinedRoot.Remove(tmpPath)
			tmpPath = ""
		}
	}
	if err := ctx.Err(); err != nil {
		cleanupTmp()
		return Blob{}, fmt.Errorf("server store: blob write canceled: %w", err)
	}
	conn, err := s.db.Conn(ctx)
	if err != nil {
		cleanupTmp()
		return Blob{}, fmt.Errorf("server store: blob connection: %w", err)
	}
	defer conn.Close()
	if _, err := conn.ExecContext(ctx, `BEGIN IMMEDIATE`); err != nil {
		cleanupTmp()
		return Blob{}, fmt.Errorf("server store: begin blob write: %w", err)
	}
	committed, created, commitAttempted := false, false, false
	defer func() {
		if !committed {
			cleanupTmp()
			if created && !commitAttempted {
				_ = confinedRoot.Remove(relativePath)
			}
			_, _ = conn.ExecContext(context.Background(), `ROLLBACK`)
		}
	}()
	if userID != "" {
		var deleted int
		if err := conn.QueryRowContext(ctx, `SELECT deleted FROM workspaces WHERE user_id = ? AND id = ?`, userID, workspaceID).Scan(&deleted); err != nil {
			return Blob{}, fmt.Errorf("server store: blob workspace: %w", err)
		}
		if deleted != 0 {
			return Blob{}, fmt.Errorf("server store: blob workspace is deleted")
		}
	}
	if _, statErr := confinedRoot.Stat(relativePath); errors.Is(statErr, os.ErrNotExist) {
		if err := confinedRoot.Rename(tmpPath, relativePath); err != nil {
			return Blob{}, fmt.Errorf("server store: blob rename: %w", err)
		}
		tmpPath = ""
		created = true
	} else if statErr != nil {
		return Blob{}, fmt.Errorf("server store: blob stat: %w", statErr)
	} else {
		existing, err := confinedRoot.ReadFile(relativePath)
		if err != nil {
			return Blob{}, fmt.Errorf("server store: blob read before linking: %w", err)
		}
		if sum := sha256.Sum256(existing); hex.EncodeToString(sum[:]) != hash {
			return Blob{}, fmt.Errorf("server store: existing blob hash mismatch")
		}
		cleanupTmp()
	}
	if _, err := conn.ExecContext(ctx, `
INSERT INTO blobs(hash, size, mime, created_at)
VALUES(?, ?, ?, ?)
ON CONFLICT(hash) DO NOTHING`,
		blob.Hash, blob.Size, blob.Mime, formatTime(blob.CreatedAt)); err != nil {
		return Blob{}, fmt.Errorf("server store: put blob metadata: %w", err)
	}
	if userID != "" {
		if _, err := conn.ExecContext(ctx, `INSERT OR IGNORE INTO workspace_blobs(user_id, workspace_id, hash) VALUES(?, ?, ?)`, userID, workspaceID, blob.Hash); err != nil {
			return Blob{}, fmt.Errorf("server store: link workspace blob: %w", err)
		}
	}
	// Complete the transaction after the file and link have been written, even
	// if the client disconnects at this point. Cancellation was checked before
	// both writes; interrupting COMMIT could leave its outcome ambiguous.
	commitAttempted = true
	if _, err := conn.ExecContext(context.Background(), `COMMIT`); err != nil {
		return Blob{}, fmt.Errorf("server store: commit blob write: %w", err)
	}
	committed = true
	return blob, nil
}

// ReadBlob reads content-addressed blob bytes from disk.
func (s *Store) ReadBlob(root, hash string) ([]byte, error) {
	return s.ReadBlobContext(context.Background(), root, hash)
}

// ReadBlobContext reads content-addressed blob bytes from disk and observes cancellation around disk I/O.
func (s *Store) ReadBlobContext(ctx context.Context, root, hash string) ([]byte, error) {
	relativePath, err := blobRelativePath(hash)
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("server store: blob read canceled: %w", err)
	}
	if _, ok, err := s.GetBlob(hash); err != nil {
		return nil, err
	} else if !ok {
		return nil, os.ErrNotExist
	}
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("server store: blob read canceled: %w", err)
	}
	confinedRoot, err := os.OpenRoot(root)
	if err != nil {
		return nil, fmt.Errorf("server store: blob root: %w", err)
	}
	defer confinedRoot.Close()
	data, err := confinedRoot.ReadFile(relativePath)
	if err != nil {
		return nil, fmt.Errorf("server store: blob read: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("server store: blob read canceled: %w", err)
	}
	sum := sha256.Sum256(data)
	if hex.EncodeToString(sum[:]) != hash {
		return nil, fmt.Errorf("server store: blob hash mismatch")
	}
	return data, nil
}

// GetBlob returns stored blob metadata.
func (s *Store) GetBlob(hash string) (Blob, bool, error) {
	defer s.observeDB("GetBlob", time.Now())
	row := s.db.QueryRow(`SELECT hash, size, mime, created_at FROM blobs WHERE hash = ?`, hash)
	blob, err := scanBlob(row)
	if errors.Is(err, sql.ErrNoRows) {
		return Blob{}, false, nil
	}
	if err != nil {
		return Blob{}, false, err
	}
	return blob, true, nil
}

// LinkWorkspaceBlob records that a workspace snapshot references a blob hash.
func (s *Store) LinkWorkspaceBlob(userID, workspaceID, hash string) error {
	if strings.TrimSpace(userID) == "" || strings.TrimSpace(workspaceID) == "" || strings.TrimSpace(hash) == "" {
		return fmt.Errorf("server store: user id, workspace id and blob hash are required")
	}
	defer s.observeDB("LinkWorkspaceBlob", time.Now())
	if _, err := s.db.Exec(`INSERT OR IGNORE INTO workspace_blobs(user_id, workspace_id, hash) VALUES(?, ?, ?)`, userID, workspaceID, hash); err != nil {
		return fmt.Errorf("server store: link workspace blob: %w", err)
	}
	return nil
}

// UserWorkspaceBlob reports whether a user's workspace is linked to a blob.
func (s *Store) UserWorkspaceBlob(userID, workspaceID, hash string) (bool, error) {
	if strings.TrimSpace(userID) == "" || strings.TrimSpace(workspaceID) == "" || strings.TrimSpace(hash) == "" {
		return false, fmt.Errorf("server store: user id, workspace id, and blob hash are required")
	}
	defer s.observeDB("UserWorkspaceBlob", time.Now())
	var got string
	err := s.db.QueryRow(`
SELECT wb.hash
FROM workspace_blobs wb
JOIN workspaces w ON w.user_id = wb.user_id AND w.id = wb.workspace_id
WHERE wb.user_id = ? AND wb.workspace_id = ? AND wb.hash = ?`, userID, workspaceID, hash).Scan(&got)
	if err == sql.ErrNoRows {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("server store: user workspace blob: %w", err)
	}
	return true, nil
}

// UserBlobLinked reports whether any workspace owned by userID already references hash.
func (s *Store) UserBlobLinked(userID, hash string) (bool, error) {
	if strings.TrimSpace(userID) == "" || !validBlobHash(hash) {
		return false, fmt.Errorf("server store: user id and blob hash are required")
	}
	defer s.observeDB("UserBlobLinked", time.Now())
	var count int
	err := s.db.QueryRow(`
SELECT COUNT(*)
FROM workspace_blobs wb
JOIN workspaces w ON w.user_id = wb.user_id AND w.id = wb.workspace_id
WHERE w.user_id = ? AND wb.hash = ?`, userID, hash).Scan(&count)
	if err != nil {
		return false, fmt.Errorf("server store: user blob linked: %w", err)
	}
	return count > 0, nil
}

// UserBlobBytes returns distinct blob bytes currently referenced by a user's workspaces.
func (s *Store) UserBlobBytes(userID string) (int64, error) {
	if strings.TrimSpace(userID) == "" {
		return 0, fmt.Errorf("server store: user id is required")
	}
	defer s.observeDB("UserBlobBytes", time.Now())
	var total int64
	err := s.db.QueryRow(`
SELECT COALESCE(SUM(size), 0)
FROM (
  SELECT DISTINCT b.hash, b.size
  FROM blobs b
  JOIN workspace_blobs wb ON wb.hash = b.hash
  JOIN workspaces w ON w.user_id = wb.user_id AND w.id = wb.workspace_id
  WHERE w.user_id = ?
)`, userID).Scan(&total)
	if err != nil {
		return 0, fmt.Errorf("server store: user blob bytes: %w", err)
	}
	return total, nil
}

// WorkspaceBlobs returns blob metadata linked to one account's workspace.
//
// Scoped by account, not by workspace alone: ids are minted by clients and two
// accounts can hold the same one, so a workspace-only lookup would return a
// union of both households' attachments.
func (s *Store) WorkspaceBlobs(userID, workspaceID string) ([]Blob, error) {
	defer s.observeDB("WorkspaceBlobs", time.Now())
	rows, err := s.db.Query(`
SELECT b.hash, b.size, b.mime, b.created_at
FROM blobs b
JOIN workspace_blobs wb ON wb.hash = b.hash
WHERE wb.user_id = ? AND wb.workspace_id = ?
ORDER BY b.hash`, userID, workspaceID)
	if err != nil {
		return nil, fmt.Errorf("server store: workspace blobs: %w", err)
	}
	defer rows.Close()
	var out []Blob
	for rows.Next() {
		blob, err := scanBlob(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, blob)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("server store: workspace blobs rows: %w", err)
	}
	return out, nil
}

// SweepUnreferencedBlobs deletes metadata and files for blobs no workspace references.
func (s *Store) SweepUnreferencedBlobs(root string) (int, error) {
	defer s.observeDB("SweepUnreferencedBlobs", time.Now())
	rows, err := s.db.Query(`
SELECT b.hash
FROM blobs b
LEFT JOIN workspace_blobs wb ON wb.hash = b.hash
WHERE wb.hash IS NULL`)
	if err != nil {
		return 0, fmt.Errorf("server store: unreferenced blobs: %w", err)
	}
	var hashes []string
	for rows.Next() {
		var hash string
		if err := rows.Scan(&hash); err != nil {
			rows.Close()
			return 0, fmt.Errorf("server store: scan unreferenced blob: %w", err)
		}
		hashes = append(hashes, hash)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return 0, fmt.Errorf("server store: unreferenced blob rows: %w", err)
	}
	if err := rows.Close(); err != nil {
		return 0, fmt.Errorf("server store: close unreferenced blob rows: %w", err)
	}
	if len(hashes) == 0 {
		return 0, nil
	}
	confinedRoot, err := os.OpenRoot(root)
	if err != nil {
		return 0, fmt.Errorf("server store: blob gc root: %w", err)
	}
	defer confinedRoot.Close()
	deleted := 0
	for _, hash := range hashes {
		removed, err := s.sweepUnreferencedBlob(confinedRoot, hash)
		if err != nil {
			return deleted, err
		}
		if removed {
			deleted++
		}
	}
	return deleted, nil
}

func (s *Store) sweepUnreferencedBlob(root *os.Root, hash string) (bool, error) {
	relativePath, err := blobRelativePath(hash)
	if err != nil {
		return false, err
	}
	ctx := context.Background()
	conn, err := s.db.Conn(ctx)
	if err != nil {
		return false, fmt.Errorf("server store: blob gc connection: %w", err)
	}
	defer conn.Close()
	if _, err := conn.ExecContext(ctx, `BEGIN IMMEDIATE`); err != nil {
		return false, fmt.Errorf("server store: begin blob gc: %w", err)
	}
	committed := false
	defer func() {
		if !committed {
			_, _ = conn.ExecContext(context.Background(), `ROLLBACK`)
		}
	}()
	var unreferenced int
	if err := conn.QueryRowContext(ctx, `
SELECT COUNT(*) FROM blobs b
WHERE b.hash = ? AND NOT EXISTS (SELECT 1 FROM workspace_blobs wb WHERE wb.hash = b.hash)`, hash).Scan(&unreferenced); err != nil {
		return false, fmt.Errorf("server store: recheck blob references: %w", err)
	}
	if unreferenced == 0 {
		return false, nil
	}
	if err := root.Remove(relativePath); err != nil && !errors.Is(err, os.ErrNotExist) {
		return false, fmt.Errorf("server store: remove unreferenced blob %s: %w", hash, err)
	}
	if _, err := conn.ExecContext(ctx, `DELETE FROM blobs WHERE hash = ?`, hash); err != nil {
		return false, fmt.Errorf("server store: delete blob metadata: %w", err)
	}
	if _, err := conn.ExecContext(ctx, `COMMIT`); err != nil {
		return false, fmt.Errorf("server store: commit blob gc: %w", err)
	}
	committed = true
	return true, nil
}

// UserSyncSummary reports what an account actually HOLDS on this server: how many
// live workspaces it owns, the total size of their dataset snapshots, and when it
// last pushed. This is the answer to "did this person's data arrive?", which the
// usage table cannot give — usage counts metered AI requests and is never touched
// by the sync path, so it reads zero forever for an account that only syncs.
//
// Deleted (tombstoned) workspaces are excluded: they are not data the account
// still has. A user with no workspaces at all comes back as three zero values and
// a zero time, which callers render as "never synced" rather than "0 B".
func (s *Store) UserSyncSummary(userID string) (workspaces int, datasetBytes int64, lastSyncedAt time.Time, err error) {
	if s == nil || s.db == nil {
		return 0, 0, time.Time{}, fmt.Errorf("server store: not configured")
	}
	if strings.TrimSpace(userID) == "" {
		return 0, 0, time.Time{}, fmt.Errorf("server store: user id is required")
	}
	defer s.observeDB("UserSyncSummary", time.Now())
	rows, err := s.db.Query(`
SELECT w.updated_at, COALESCE(LENGTH(s.dataset_json), 0)
FROM workspaces w
LEFT JOIN snapshots s ON s.user_id = w.user_id AND s.workspace_id = w.id
WHERE w.user_id = ? AND w.deleted = 0`, userID)
	if err != nil {
		return 0, 0, time.Time{}, fmt.Errorf("server store: user sync summary: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var updatedAt string
		var size int64
		if err := rows.Scan(&updatedAt, &size); err != nil {
			return 0, 0, time.Time{}, fmt.Errorf("server store: scan user sync summary: %w", err)
		}
		workspaces++
		datasetBytes += size
		// Compared as parsed times, not lexicographically: RFC3339Nano trims
		// trailing zeros, so "…:00Z" and "…:00.5Z" do not sort as their instants do.
		// A malformed legacy row is skipped rather than fataling the whole summary.
		if t, err := parseTime(updatedAt); err == nil && t.After(lastSyncedAt) {
			lastSyncedAt = t
		}
	}
	if err := rows.Err(); err != nil {
		return 0, 0, time.Time{}, fmt.Errorf("server store: user sync summary rows: %w", err)
	}
	return workspaces, datasetBytes, lastSyncedAt, nil
}

// SnapshotBytes is the total size of every stored dataset snapshot — the figure
// that actually MOVES when someone syncs, unlike the database's own page count,
// where a 17KB dataset landing in a 284KB file is lost in the rounding.
func (s *Store) SnapshotBytes() (int64, error) {
	if s == nil || s.db == nil {
		return 0, fmt.Errorf("server store: not configured")
	}
	defer s.observeDB("SnapshotBytes", time.Now())
	var total int64
	if err := s.db.QueryRow(`SELECT COALESCE(SUM(LENGTH(dataset_json)), 0) FROM snapshots`).Scan(&total); err != nil {
		return 0, fmt.Errorf("server store: snapshot bytes: %w", err)
	}
	return total, nil
}

// StorageStats reports on-disk storage usage for the admin console's storage
// panel: the SQLite database's own size (via PRAGMA page_count/page_size —
// deliberately not the OS file path, which Store never stores, so this works
// identically for any caller regardless of how the db was opened) and the
// total size of every artifact blob's content (SUM(blobs.size); this is the
// metadata total, not a walk of the actual files on disk — SweepUnreferencedBlobs
// is what reconciles the two if they've ever drifted).
func (s *Store) StorageStats() (dbBytes, blobBytes int64, err error) {
	if s == nil || s.db == nil {
		return 0, 0, fmt.Errorf("server store: not configured")
	}
	defer s.observeDB("StorageStats", time.Now())
	var pageCount, pageSize int64
	if err := s.db.QueryRow(`PRAGMA page_count`).Scan(&pageCount); err != nil {
		return 0, 0, fmt.Errorf("server store: db page count: %w", err)
	}
	if err := s.db.QueryRow(`PRAGMA page_size`).Scan(&pageSize); err != nil {
		return 0, 0, fmt.Errorf("server store: db page size: %w", err)
	}
	if err := s.db.QueryRow(`SELECT COALESCE(SUM(size), 0) FROM blobs`).Scan(&blobBytes); err != nil {
		return 0, 0, fmt.Errorf("server store: blob size total: %w", err)
	}
	return pageCount * pageSize, blobBytes, nil
}

// PutAIKey encrypts and stores a user's provider key with AES-GCM.
func (s *Store) PutAIKey(userID, provider, key string, masterKey []byte) error {
	if strings.TrimSpace(userID) == "" || strings.TrimSpace(provider) == "" || strings.TrimSpace(key) == "" {
		return fmt.Errorf("server store: user id, provider, and key are required")
	}
	gcm, err := aesGCM(masterKey)
	if err != nil {
		return err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return fmt.Errorf("server store: ai key nonce: %w", err)
	}
	ciphertext := gcm.Seal(nil, nonce, []byte(key), []byte(userID+"|"+provider))
	defer s.observeDB("PutAIKey", time.Now())
	if _, err := s.db.Exec(`
INSERT INTO ai_keys(user_id, provider, ciphertext, nonce)
VALUES(?, ?, ?, ?)
ON CONFLICT(user_id, provider) DO UPDATE SET ciphertext = excluded.ciphertext, nonce = excluded.nonce`,
		userID, provider, ciphertext, nonce); err != nil {
		return fmt.Errorf("server store: put ai key: %w", err)
	}
	return nil
}

// DeleteAIKey removes a user's stored provider key — the Cloud AI-key "remove"
// action (§7.11). No-op-safe if the key doesn't exist.
func (s *Store) DeleteAIKey(userID, provider string) error {
	if strings.TrimSpace(userID) == "" || strings.TrimSpace(provider) == "" {
		return fmt.Errorf("server store: user id and provider are required")
	}
	defer s.observeDB("DeleteAIKey", time.Now())
	if _, err := s.db.Exec(`DELETE FROM ai_keys WHERE user_id = ? AND provider = ?`, userID, provider); err != nil {
		return fmt.Errorf("server store: delete ai key: %w", err)
	}
	return nil
}

// GetAIKey decrypts a user's provider key.
func (s *Store) GetAIKey(userID, provider string, masterKey []byte) (string, bool, error) {
	gcm, err := aesGCM(masterKey)
	if err != nil {
		return "", false, err
	}
	defer s.observeDB("GetAIKey", time.Now())
	var ciphertext, nonce []byte
	err = s.db.QueryRow(`SELECT ciphertext, nonce FROM ai_keys WHERE user_id = ? AND provider = ?`, userID, provider).Scan(&ciphertext, &nonce)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("server store: get ai key: %w", err)
	}
	plaintext, err := gcm.Open(nil, nonce, ciphertext, []byte(userID+"|"+provider))
	if err != nil {
		return "", false, fmt.Errorf("server store: decrypt ai key: %w", err)
	}
	return string(plaintext), true, nil
}

func (s *Store) RotateAIKeys(oldMasterKey, newMasterKey []byte) (int, error) {
	oldGCM, err := aesGCM(oldMasterKey)
	if err != nil {
		return 0, err
	}
	newGCM, err := aesGCM(newMasterKey)
	if err != nil {
		return 0, err
	}
	defer s.observeDB("RotateAIKeys", time.Now())
	tx, err := s.db.Begin()
	if err != nil {
		return 0, fmt.Errorf("server store: begin ai key rotation: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	rows, err := tx.Query(`SELECT user_id, provider, ciphertext, nonce FROM ai_keys ORDER BY user_id, provider`)
	if err != nil {
		return 0, fmt.Errorf("server store: read ai keys for rotation: %w", err)
	}
	type rotatedKey struct {
		userID     string
		provider   string
		ciphertext []byte
		nonce      []byte
	}
	var keys []rotatedKey
	for rows.Next() {
		var key rotatedKey
		var ciphertext, nonce []byte
		if err := rows.Scan(&key.userID, &key.provider, &ciphertext, &nonce); err != nil {
			_ = rows.Close()
			return 0, fmt.Errorf("server store: scan ai key for rotation: %w", err)
		}
		aad := []byte(key.userID + "|" + key.provider)
		plaintext, err := oldGCM.Open(nil, nonce, ciphertext, aad)
		if err != nil {
			_ = rows.Close()
			return 0, fmt.Errorf("server store: decrypt ai key for rotation: %w", err)
		}
		key.nonce = make([]byte, newGCM.NonceSize())
		if _, err := io.ReadFull(rand.Reader, key.nonce); err != nil {
			_ = rows.Close()
			return 0, fmt.Errorf("server store: ai key rotation nonce: %w", err)
		}
		key.ciphertext = newGCM.Seal(nil, key.nonce, plaintext, aad)
		keys = append(keys, key)
	}
	if err := rows.Close(); err != nil {
		return 0, fmt.Errorf("server store: close ai key rotation rows: %w", err)
	}
	if err := rows.Err(); err != nil {
		return 0, fmt.Errorf("server store: ai key rotation rows: %w", err)
	}
	for _, key := range keys {
		if _, err := tx.Exec(`UPDATE ai_keys SET ciphertext = ?, nonce = ? WHERE user_id = ? AND provider = ?`,
			key.ciphertext, key.nonce, key.userID, key.provider); err != nil {
			return 0, fmt.Errorf("server store: update rotated ai key: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("server store: commit ai key rotation: %w", err)
	}
	return len(keys), nil
}

func aesGCM(masterKey []byte) (cipher.AEAD, error) {
	if !validAESKeyLength(len(masterKey)) {
		return nil, fmt.Errorf("server store: master key must be 16, 24, or 32 bytes")
	}
	block, err := aes.NewCipher(masterKey)
	if err != nil {
		return nil, fmt.Errorf("server store: aes cipher: %w", err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("server store: aes-gcm: %w", err)
	}
	return gcm, nil
}

// AddUsage increments a user's daily request and token counters.
func (s *Store) AddUsage(userID string, day time.Time, requests, tokens int64) (Usage, error) {
	if strings.TrimSpace(userID) == "" {
		return Usage{}, fmt.Errorf("server store: user id is required")
	}
	if requests < 0 || tokens < 0 {
		return Usage{}, fmt.Errorf("server store: usage increments must be non-negative")
	}
	key := usageDay(day)
	defer s.observeDB("AddUsage", time.Now())
	if _, err := s.db.Exec(`
INSERT INTO usage(user_id, day, requests, tokens)
VALUES(?, ?, ?, ?)
ON CONFLICT(user_id, day) DO UPDATE SET
  requests = requests + excluded.requests,
  tokens = tokens + excluded.tokens`,
		userID, key, requests, tokens); err != nil {
		return Usage{}, fmt.Errorf("server store: add usage: %w", err)
	}
	usage, ok, err := s.GetUsage(userID, day)
	if err != nil {
		return Usage{}, err
	}
	if !ok {
		return Usage{}, fmt.Errorf("server store: usage row missing after increment")
	}
	return usage, nil
}

// AddAIUsage records billed tokens and their estimated cost in one database
// write after an AI completion. The request count was reserved before calling
// the upstream provider. Unknown prices mark the day's estimate incomplete
// rather than claiming a zero-dollar call.
func (s *Store) AddAIUsage(userID string, day time.Time, tokens, costNanoUSD int64, unpriced bool) (Usage, error) {
	if strings.TrimSpace(userID) == "" || tokens < 0 || costNanoUSD < 0 {
		return Usage{}, fmt.Errorf("server store: invalid AI usage increment")
	}
	var incomplete int64
	if unpriced {
		incomplete = 1
	}
	defer s.observeDB("AddAIUsage", time.Now())
	if _, err := s.db.Exec(`
INSERT INTO usage(user_id, day, tokens, estimated_cost_nano_usd, cost_incomplete)
VALUES(?, ?, ?, ?, ?)
ON CONFLICT(user_id, day) DO UPDATE SET
  tokens = tokens + excluded.tokens,
  estimated_cost_nano_usd = estimated_cost_nano_usd + excluded.estimated_cost_nano_usd,
  cost_incomplete = MAX(cost_incomplete, excluded.cost_incomplete)`,
		userID, usageDay(day), tokens, costNanoUSD, incomplete); err != nil {
		return Usage{}, fmt.Errorf("server store: add AI usage: %w", err)
	}
	usage, ok, err := s.GetUsage(userID, day)
	if err != nil {
		return Usage{}, err
	}
	if !ok {
		return Usage{}, fmt.Errorf("server store: AI usage row missing after increment")
	}
	return usage, nil
}

// ReserveAIRequest atomically checks the caller against their daily AI limits and, if
// under both, reserves one request by incrementing the day's request counter. It
// returns allowed=false WITHOUT incrementing when a limit is already reached, plus
// which limit ("requests" or "tokens") blocked it. Doing the read and the increment in
// one transaction closes the check-then-increment race where several concurrent
// requests each read an under-limit count and all proceed, pushing usage past the cap.
// A reservation whose request then fails upstream is undone with ReleaseAIRequest, so
// only requests that complete keep their slot. maxRequests/maxTokens <= 0 mean "no
// limit" for that dimension.
func (s *Store) ReserveAIRequest(userID string, day time.Time, maxRequests, maxTokens int64) (bool, string, error) {
	if strings.TrimSpace(userID) == "" {
		return false, "", fmt.Errorf("server store: user id is required")
	}
	key := usageDay(day)
	defer s.observeDB("ReserveAIRequest", time.Now())
	tx, err := s.db.Begin()
	if err != nil {
		return false, "", fmt.Errorf("server store: begin reserve ai request: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	var requests, tokens int64
	err = tx.QueryRow(`SELECT requests, tokens FROM usage WHERE user_id = ? AND day = ?`, userID, key).Scan(&requests, &tokens)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return false, "", fmt.Errorf("server store: read usage for reserve: %w", err)
	}
	if maxRequests > 0 && requests >= maxRequests {
		return false, "requests", nil
	}
	if maxTokens > 0 && tokens >= maxTokens {
		return false, "tokens", nil
	}
	if _, err := tx.Exec(`
INSERT INTO usage(user_id, day, requests, tokens)
VALUES(?, ?, 1, 0)
ON CONFLICT(user_id, day) DO UPDATE SET requests = requests + 1`, userID, key); err != nil {
		return false, "", fmt.Errorf("server store: reserve ai request: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return false, "", fmt.Errorf("server store: commit reserve ai request: %w", err)
	}
	return true, "", nil
}

// ReleaseAIRequest undoes a ReserveAIRequest slot when the request did not complete
// (upstream error / non-2xx / unparseable), decrementing the day's request counter
// without dropping below zero. Best-effort: a release failure is never fatal to the
// caller — at worst the cap is momentarily conservative, never breached.
func (s *Store) ReleaseAIRequest(userID string, day time.Time) error {
	if strings.TrimSpace(userID) == "" {
		return fmt.Errorf("server store: user id is required")
	}
	key := usageDay(day)
	defer s.observeDB("ReleaseAIRequest", time.Now())
	if _, err := s.db.Exec(`UPDATE usage SET requests = requests - 1 WHERE user_id = ? AND day = ? AND requests > 0`, userID, key); err != nil {
		return fmt.Errorf("server store: release ai request: %w", err)
	}
	return nil
}

// GetUsage returns a user's usage for the UTC day.
func (s *Store) GetUsage(userID string, day time.Time) (Usage, bool, error) {
	defer s.observeDB("GetUsage", time.Now())
	key := usageDay(day)
	var usage Usage
	err := s.db.QueryRow(`SELECT user_id, day, requests, tokens, estimated_cost_nano_usd, cost_incomplete FROM usage WHERE user_id = ? AND day = ?`, userID, key).
		Scan(&usage.UserID, &usage.Day, &usage.Requests, &usage.Tokens, &usage.EstimatedCostNanoUSD, &usage.CostIncomplete)
	if errors.Is(err, sql.ErrNoRows) {
		return Usage{}, false, nil
	}
	if err != nil {
		return Usage{}, false, fmt.Errorf("server store: get usage: %w", err)
	}
	return usage, true, nil
}

// ListUserUsage returns a user's daily usage rows on or after sinceDay, newest first —
// the per-user time series behind the admin console's usage analytics. Read-only.
func (s *Store) ListUserUsage(userID string, sinceDay time.Time) ([]Usage, error) {
	if strings.TrimSpace(userID) == "" {
		return nil, fmt.Errorf("server store: user id is required")
	}
	defer s.observeDB("ListUserUsage", time.Now())
	rows, err := s.db.Query(
		`SELECT user_id, day, requests, tokens, estimated_cost_nano_usd, cost_incomplete FROM usage WHERE user_id = ? AND day >= ? ORDER BY day DESC`,
		strings.TrimSpace(userID), usageDay(sinceDay))
	if err != nil {
		return nil, fmt.Errorf("server store: list user usage: %w", err)
	}
	defer rows.Close()
	var out []Usage
	for rows.Next() {
		var u Usage
		if err := rows.Scan(&u.UserID, &u.Day, &u.Requests, &u.Tokens, &u.EstimatedCostNanoUSD, &u.CostIncomplete); err != nil {
			return nil, fmt.Errorf("server store: scan usage: %w", err)
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

// PutSubscription upserts the current subscription state for a user. Provider
// defaults to "stripe" when unset so existing single-provider callers are
// unaffected.
func (s *Store) PutSubscription(sub Subscription) error {
	if strings.TrimSpace(sub.Provider) == "" {
		sub.Provider = "stripe"
	}
	if strings.TrimSpace(sub.UserID) == "" || strings.TrimSpace(sub.ProviderCustomer) == "" ||
		strings.TrimSpace(sub.ProviderSubscription) == "" || strings.TrimSpace(sub.Status) == "" ||
		strings.TrimSpace(sub.Plan) == "" {
		return fmt.Errorf("server store: subscription user, customer, subscription, status, and plan are required")
	}
	if sub.UpdatedAt.IsZero() {
		sub.UpdatedAt = time.Now().UTC()
	}
	defer s.observeDB("PutSubscription", time.Now())
	_, err := s.db.Exec(`
INSERT INTO subscriptions(user_id, provider, provider_customer, provider_subscription, status, plan, current_period_end, trial_end, updated_at, last_event_at)
VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(user_id) DO UPDATE SET
  provider = excluded.provider,
  provider_customer = excluded.provider_customer,
  provider_subscription = excluded.provider_subscription,
  status = excluded.status,
  plan = excluded.plan,
  current_period_end = excluded.current_period_end,
  trial_end = excluded.trial_end,
  updated_at = excluded.updated_at,
  last_event_at = excluded.last_event_at`,
		strings.TrimSpace(sub.UserID),
		strings.TrimSpace(sub.Provider),
		strings.TrimSpace(sub.ProviderCustomer),
		strings.TrimSpace(sub.ProviderSubscription),
		strings.TrimSpace(sub.Status),
		strings.TrimSpace(sub.Plan),
		formatOptionalTime(sub.CurrentPeriodEnd),
		formatOptionalTime(sub.TrialEnd),
		formatTime(sub.UpdatedAt),
		formatOptionalTime(sub.LastEventAt))
	if err != nil {
		return fmt.Errorf("server store: put subscription: %w", err)
	}
	return nil
}

// GetSubscription returns the current subscription row for a user.
func (s *Store) GetSubscription(userID string) (Subscription, bool, error) {
	defer s.observeDB("GetSubscription", time.Now())
	return scanSubscription(s.db.QueryRow(`
SELECT user_id, provider, provider_customer, provider_subscription, status, plan, current_period_end, trial_end, updated_at, last_event_at
FROM subscriptions
WHERE user_id = ?`, strings.TrimSpace(userID)))
}

// GetSubscriptionByProviderID returns a row by (provider, provider subscription
// id) for webhook updates. An empty provider matches any provider for that
// subscription id (back-compat for callers that only have the id).
func (s *Store) GetSubscriptionByProviderID(provider, providerSubscription string) (Subscription, bool, error) {
	defer s.observeDB("GetSubscriptionByProviderID", time.Now())
	provider = strings.TrimSpace(provider)
	if provider == "" {
		return scanSubscription(s.db.QueryRow(`
SELECT user_id, provider, provider_customer, provider_subscription, status, plan, current_period_end, trial_end, updated_at, last_event_at
FROM subscriptions
WHERE provider_subscription = ?`, strings.TrimSpace(providerSubscription)))
	}
	return scanSubscription(s.db.QueryRow(`
SELECT user_id, provider, provider_customer, provider_subscription, status, plan, current_period_end, trial_end, updated_at, last_event_at
FROM subscriptions
WHERE provider = ? AND provider_subscription = ?`, provider, strings.TrimSpace(providerSubscription)))
}

// RecordWebhookEventOnce records a provider webhook event id for replay dedupe and
// returns true when the event is NEW (first time seen), false when it was already
// recorded. Providers retry webhooks aggressively, so the handler applies each
// event at most once. An empty provider/event id can't be deduped and is treated
// as new (apply) — the caller falls back to the event's own idempotency.
func (s *Store) RecordWebhookEventOnce(provider, eventID string, now time.Time) (bool, error) {
	provider = strings.TrimSpace(provider)
	eventID = strings.TrimSpace(eventID)
	if provider == "" || eventID == "" {
		return true, nil
	}
	defer s.observeDB("RecordWebhookEventOnce", time.Now())
	res, err := s.db.Exec(
		`INSERT INTO webhook_events(provider, event_id, received_at) VALUES(?, ?, ?) ON CONFLICT(provider, event_id) DO NOTHING`,
		provider, eventID, formatTime(now.UTC()))
	if err != nil {
		return false, fmt.Errorf("server store: record webhook event: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("server store: webhook event rows: %w", err)
	}
	return n > 0, nil
}

// HasWebhookEvent reports whether a provider webhook event id has already been
// recorded (and therefore already applied). It is the read half of the atomic
// check-apply-record webhook flow: the handler checks this under a lock, applies the
// event, and only then calls RecordWebhookEventOnce — so a failed apply is NOT marked
// seen and the provider's retry re-applies it instead of the change being silently
// deduped away. An empty provider/event id is never "seen" (such events can't be
// deduped and always apply, matching RecordWebhookEventOnce).
func (s *Store) HasWebhookEvent(provider, eventID string) (bool, error) {
	provider = strings.TrimSpace(provider)
	eventID = strings.TrimSpace(eventID)
	if provider == "" || eventID == "" {
		return false, nil
	}
	defer s.observeDB("HasWebhookEvent", time.Now())
	var one int
	err := s.db.QueryRow(`SELECT 1 FROM webhook_events WHERE provider = ? AND event_id = ?`, provider, eventID).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("server store: has webhook event: %w", err)
	}
	return true, nil
}

// UsageWithinLimit reports whether the user has not exceeded the supplied daily limits.
func (s *Store) UsageWithinLimit(userID string, day time.Time, maxRequests, maxTokens int64) (bool, error) {
	if maxRequests < 0 || maxTokens < 0 {
		return false, fmt.Errorf("server store: usage limits must be non-negative")
	}
	usage, ok, err := s.GetUsage(userID, day)
	if err != nil {
		return false, err
	}
	if !ok {
		return true, nil
	}
	return usage.Requests <= maxRequests && usage.Tokens <= maxTokens, nil
}

func (s *Store) exportSnapshots(userID string) ([]Snapshot, error) {
	defer s.observeDB("ExportSnapshots", time.Now())
	rows, err := s.db.Query(`
SELECT s.user_id, s.workspace_id, s.dataset_json, s.version, s.updated_at
FROM snapshots s
JOIN workspaces w ON w.user_id = s.user_id AND w.id = s.workspace_id
WHERE w.user_id = ?
ORDER BY s.workspace_id`, userID)
	if err != nil {
		return nil, fmt.Errorf("server store: export snapshots: %w", err)
	}
	defer rows.Close()
	return scanSnapshots(rows, "export snapshots")
}

func (s *Store) exportBlobs(userID string) ([]Blob, error) {
	defer s.observeDB("ExportBlobs", time.Now())
	rows, err := s.db.Query(`
SELECT DISTINCT b.hash, b.size, b.mime, b.created_at
FROM blobs b
JOIN workspace_blobs wb ON wb.hash = b.hash
JOIN workspaces w ON w.user_id = wb.user_id AND w.id = wb.workspace_id
WHERE w.user_id = ?
ORDER BY b.hash`, userID)
	if err != nil {
		return nil, fmt.Errorf("server store: export blobs: %w", err)
	}
	defer rows.Close()
	return scanBlobs(rows, "export blobs")
}

func (s *Store) exportUsage(userID string) ([]Usage, error) {
	defer s.observeDB("ExportUsage", time.Now())
	rows, err := s.db.Query(`SELECT user_id, day, requests, tokens FROM usage WHERE user_id = ? ORDER BY day`, userID)
	if err != nil {
		return nil, fmt.Errorf("server store: export usage: %w", err)
	}
	defer rows.Close()
	var out []Usage
	for rows.Next() {
		var usage Usage
		if err := rows.Scan(&usage.UserID, &usage.Day, &usage.Requests, &usage.Tokens); err != nil {
			return nil, fmt.Errorf("server store: scan export usage: %w", err)
		}
		out = append(out, usage)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("server store: export usage rows: %w", err)
	}
	return out, nil
}

func (s *Store) exportSubscription(userID string) (*Subscription, error) {
	sub, ok, err := s.GetSubscription(userID)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, nil
	}
	return &sub, nil
}

func (s *Store) exportAIKeyProviders(userID string) ([]string, error) {
	defer s.observeDB("ExportAIKeyProviders", time.Now())
	rows, err := s.db.Query(`SELECT provider FROM ai_keys WHERE user_id = ? ORDER BY provider`, userID)
	if err != nil {
		return nil, fmt.Errorf("server store: export ai key providers: %w", err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var provider string
		if err := rows.Scan(&provider); err != nil {
			return nil, fmt.Errorf("server store: scan export ai provider: %w", err)
		}
		out = append(out, provider)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("server store: export ai provider rows: %w", err)
	}
	return out, nil
}

func (s *Store) exportAuditEvents(userID string) ([]AuditEvent, error) {
	defer s.observeDB("ExportAuditEvents", time.Now())
	rows, err := s.db.Query(`
SELECT id, timestamp, actor_id, action, target_type, target_id, ip, request_id, previous_hash, hash
FROM audit_events
WHERE actor_id = ?
ORDER BY id`, userID)
	if err != nil {
		return nil, fmt.Errorf("server store: export audit events: %w", err)
	}
	defer rows.Close()
	var out []AuditEvent
	for rows.Next() {
		event, err := scanAuditEvent(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, event)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("server store: export audit event rows: %w", err)
	}
	return out, nil
}

func (s *Store) exportRefreshSessionCount(userID string) (int, error) {
	defer s.observeDB("ExportRefreshSessionCount", time.Now())
	var count int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM refresh_tokens WHERE user_id = ?`, userID).Scan(&count); err != nil {
		return 0, fmt.Errorf("server store: export refresh session count: %w", err)
	}
	return count, nil
}

func trimSnapshotHistory(tx *sql.Tx, userID, workspaceID string, limit int) error {
	if limit <= 0 {
		if _, err := tx.Exec(`DELETE FROM snapshot_history WHERE user_id = ? AND workspace_id = ?`, userID, workspaceID); err != nil {
			return fmt.Errorf("server store: trim snapshot history: %w", err)
		}
		return nil
	}
	_, err := tx.Exec(`
DELETE FROM snapshot_history
WHERE user_id = ? AND workspace_id = ?
  AND id NOT IN (
    SELECT id FROM snapshot_history
    WHERE user_id = ? AND workspace_id = ?
    ORDER BY version DESC, id DESC
    LIMIT ?
  )`, userID, workspaceID, userID, workspaceID, limit)
	if err != nil {
		return fmt.Errorf("server store: trim snapshot history: %w", err)
	}
	return nil
}

type workspaceScanner interface {
	Scan(dest ...any) error
}

type snapshotScanner interface {
	Scan(dest ...any) error
}

type blobScanner interface {
	Scan(dest ...any) error
}

func scanSnapshots(rows *sql.Rows, label string) ([]Snapshot, error) {
	var out []Snapshot
	for rows.Next() {
		snapshot, err := scanSnapshot(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, snapshot)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("server store: %s rows: %w", label, err)
	}
	return out, nil
}

func scanBlobs(rows *sql.Rows, label string) ([]Blob, error) {
	var out []Blob
	for rows.Next() {
		blob, err := scanBlob(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, blob)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("server store: %s rows: %w", label, err)
	}
	return out, nil
}

func scanWorkspace(row workspaceScanner) (Workspace, error) {
	var w Workspace
	var deleted int
	var updated string
	if err := row.Scan(&w.ID, &w.UserID, &w.Name, &w.Color, &w.Sort, &deleted, &w.Version, &updated, &w.DeviceID, &w.Label); err != nil {
		return Workspace{}, err
	}
	t, err := parseTime(updated)
	if err != nil {
		return Workspace{}, fmt.Errorf("server store: parse workspace updated_at: %w", err)
	}
	w.Deleted = deleted != 0
	w.UpdatedAt = t
	return w, nil
}

func boolInt(v bool) int {
	if v {
		return 1
	}
	return 0
}

func formatTime(t time.Time) string { return t.UTC().Format(time.RFC3339Nano) }

func parseTime(s string) (time.Time, error) { return time.Parse(time.RFC3339Nano, s) }

func usageDay(t time.Time) string { return t.UTC().Format("2006-01-02") }

func formatOptionalTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return formatTime(t)
}

func parseOptionalTime(s string) (time.Time, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return time.Time{}, nil
	}
	return parseTime(s)
}

func scanSnapshot(row snapshotScanner) (Snapshot, error) {
	var snapshot Snapshot
	var updated string
	if err := row.Scan(&snapshot.UserID, &snapshot.WorkspaceID, &snapshot.Dataset, &snapshot.Version, &updated); err != nil {
		return Snapshot{}, err
	}
	t, err := parseTime(updated)
	if err != nil {
		return Snapshot{}, fmt.Errorf("server store: parse snapshot updated_at: %w", err)
	}
	snapshot.UpdatedAt = t
	return snapshot, nil
}

func scanBlob(row blobScanner) (Blob, error) {
	var blob Blob
	var created string
	if err := row.Scan(&blob.Hash, &blob.Size, &blob.Mime, &created); err != nil {
		return Blob{}, err
	}
	t, err := parseTime(created)
	if err != nil {
		return Blob{}, fmt.Errorf("server store: parse blob created_at: %w", err)
	}
	blob.CreatedAt = t
	return blob, nil
}

// AdminUserRow is a tenant-safe user record returned by the admin users list.
// It never exposes AI ciphertext, blob bytes, or other secrets.
type AdminUserRow struct {
	ID                 string `json:"id"`
	Provider           string `json:"provider"`
	Email              string `json:"email"`
	CreatedAt          string `json:"createdAt"`
	SubscriptionPlan   string `json:"subscriptionPlan,omitempty"`
	SubscriptionStatus string `json:"subscriptionStatus,omitempty"`
	// Role is what this account may DO (see UserRole); Username is its local-auth
	// login name, empty for an account that only ever activates by code.
	Role      string `json:"role"`
	Username  string `json:"username,omitempty"`
	Suspended bool   `json:"suspended,omitempty"`
	// The identity/sync columns C698 asks for in the TABLE, not only in the
	// detail view. Without them the list answers "who exists" and not "which of
	// these is the browser in front of me, and is it working" — the only
	// question anyone opens this page with when something has gone wrong.
	Workspaces int `json:"workspaces"`
	Devices    int `json:"devices"`
	// LastSyncAt is the most recent write across the account's workspaces, which
	// stands in for sync health: an account that has never written, or has not
	// written since the incident, is then visible at a glance in the list.
	LastSyncAt string `json:"lastSyncAt,omitempty"`
	// PendingDevices counts requests still awaiting a decision, so an account
	// with somebody waiting on it is not buried one page deeper.
	PendingDevices int `json:"pendingDevices,omitempty"`
}

// Account roles. Authorization on this server was, until v14, purely "is this row
// yours" -- every admitted account could do everything to its own data, and every
// account was admitted equally. These add what an account may DO:
//
//   - RoleOwner   the operator: full access, and the only role allowed to manage
//     other accounts through pkg/embed.Admin.
//   - RoleMember  an invited person: full read/write over their OWN workspaces.
//     The default, because it is exactly the access every account had
//     before roles existed.
//   - RoleViewer  read-only: may pull, may not push. For sharing a copy of the
//     books with someone who must not be able to rewrite them.
const (
	RoleOwner  = "owner"
	RoleMember = "member"
	RoleViewer = "viewer"
)

// ValidRole reports whether r is a role this server recognises. Anything else is
// rejected at the edge rather than stored and silently reinterpreted later.
func ValidRole(r string) bool {
	switch r {
	case RoleOwner, RoleMember, RoleViewer:
		return true
	}
	return false
}

// UserRole returns an account's role, defaulting to RoleMember for a missing or
// blank value. Defaulting to the LEAST privileged role would be the reflex, but it
// is wrong here: a blank role means a row that predates the column, and those
// accounts already had write access. Silently demoting them to read-only would
// break working devices with no way for the user to tell why.
func (s *Store) UserRole(userID string) (string, error) {
	if s == nil || s.db == nil {
		return "", fmt.Errorf("server store: not configured")
	}
	var role string
	err := s.db.QueryRow(`SELECT COALESCE(role, '') FROM users WHERE id = ?`, userID).Scan(&role)
	if errors.Is(err, sql.ErrNoRows) {
		return RoleMember, nil
	}
	if err != nil {
		return "", fmt.Errorf("server store: user role: %w", err)
	}
	if strings.TrimSpace(role) == "" {
		return RoleMember, nil
	}
	return role, nil
}

// ClearLocalPassword removes an account's password and recovery code (the
// username stays, so the person keeps their identity and can set a new
// credential after pairing again). Pair it with RevokeRefreshSessionsForUser:
// on its own it stops future sign-ins and recovery while leaving current
// sessions running.
func (s *Store) ClearLocalPassword(userID string) error {
	if s == nil || s.db == nil {
		return fmt.Errorf("server store: not configured")
	}
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return fmt.Errorf("server store: user id is required")
	}
	defer s.observeDB("ClearLocalPassword", time.Now())
	if _, err := s.db.Exec(`UPDATE users SET password_hash = '', recovery_code_hash = '' WHERE id = ?`, userID); err != nil {
		return fmt.Errorf("server store: clear local password: %w", err)
	}
	return nil
}

// SetUsername changes an account's login name, keeping the unique-username index
// honest by rejecting a collision as a normal error rather than a constraint panic.
func (s *Store) SetUsername(userID, username string) error {
	if s == nil || s.db == nil {
		return fmt.Errorf("server store: not configured")
	}
	userID, username = strings.TrimSpace(userID), strings.TrimSpace(username)
	if userID == "" || username == "" {
		return fmt.Errorf("server store: user id and username are required")
	}
	defer s.observeDB("SetUsername", time.Now())
	if _, err := s.db.Exec(`UPDATE users SET username = ? WHERE id = ?`, username, userID); err != nil {
		if isUniqueConstraintErr(err) {
			return fmt.Errorf("server store: username %q is already taken", username)
		}
		return fmt.Errorf("server store: set username: %w", err)
	}
	return nil
}

// SetUserRole assigns a role. Rejects unknown roles outright so a typo cannot
// quietly create an account with no effective permissions. Promoting an account
// to owner ends its open pairing codes and sessions in the same transaction.
func (s *Store) SetUserRole(userID, role string) error {
	if s == nil || s.db == nil {
		return fmt.Errorf("server store: not configured")
	}
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return fmt.Errorf("server store: user id is required")
	}
	if !ValidRole(role) {
		return fmt.Errorf("server store: unknown role %q", role)
	}
	defer s.observeDB("SetUserRole", time.Now())
	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("server store: begin set user role: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	var currentRole string
	if err := tx.QueryRow(`SELECT COALESCE(role, '') FROM users WHERE id = ?`, userID).Scan(&currentRole); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("server store: read user role: %w", err)
	}
	if _, err := tx.Exec(`UPDATE users SET role = ? WHERE id = ?`, role, userID); err != nil {
		return fmt.Errorf("server store: set user role: %w", err)
	}
	if role == RoleOwner && currentRole != RoleOwner {
		now := formatTime(time.Now().UTC())
		if _, err := tx.Exec(`UPDATE pairing_codes SET consumed_at = ? WHERE user_id = ? AND consumed_at = ''`, now, userID); err != nil {
			return fmt.Errorf("server store: end open pairing codes: %w", err)
		}
		if _, err := tx.Exec(`UPDATE refresh_tokens SET revoked_at = ? WHERE user_id = ? AND revoked_at = ''`, now, userID); err != nil {
			return fmt.Errorf("server store: end pre-promotion sessions: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("server store: commit set user role: %w", err)
	}
	return nil
}

// ListUsers returns a page of user rows joined with their current subscription
// status and plan. No secrets, AI ciphertext, or blob bytes are included.
func (s *Store) ListUsers(limit, offset int) ([]AdminUserRow, error) {
	return s.ListUsersFiltered(limit, offset, "")
}

// ListUsersFiltered is ListUsers with an optional case-insensitive username or
// email substring filter. An empty search returns every user (the ListUsers
// behavior). The search term's LIKE wildcards are escaped so an operator typing
// % or _ matches literally.
// The search matches the identifiers an operator actually has to hand when
// something is wrong (C698). An account is usually reported to them as a
// WORKSPACE id out of a client error, or a DEVICE id from a pairing request —
// neither of which was searchable, so "which account is this?" had no answer
// short of paging through every user.
func (s *Store) ListUsersFiltered(limit, offset int, search string) ([]AdminUserRow, error) {
	if limit <= 0 {
		limit = 50
	}
	// Absolute safety ceiling for a direct caller. The HTTP handler enforces a
	// tighter public page cap (200) and fetches page+1 as a has-more probe, so this
	// ceiling only needs headroom above that probe.
	if limit > 500 {
		limit = 500
	}
	if offset < 0 {
		offset = 0
	}
	defer s.observeDB("ListUsers", time.Now())
	search = strings.TrimSpace(search)
	var rows *sql.Rows
	var err error
	if search == "" {
		rows, err = s.db.Query(`
SELECT u.id, u.provider, u.email, u.created_at,
       COALESCE(sub.plan, ''), COALESCE(sub.status, ''),
       COALESCE(u.role, ''), COALESCE(u.username, ''), COALESCE(u.suspended_at, ''),
       (SELECT COUNT(*) FROM workspaces w WHERE w.user_id = u.id AND w.deleted = 0),
       (SELECT COUNT(*) FROM pending_devices pd WHERE pd.user_id = u.id),
       COALESCE((SELECT MAX(w.updated_at) FROM workspaces w WHERE w.user_id = u.id), ''),
       (SELECT COUNT(*) FROM pending_devices pd WHERE pd.user_id = u.id AND pd.status = 'pending')
FROM users u
LEFT JOIN subscriptions sub ON sub.user_id = u.id
ORDER BY u.created_at DESC, u.id
LIMIT ? OFFSET ?`, limit, offset)
	} else {
		// Escape LIKE metacharacters so operator input matches literally.
		esc := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(search)
		pattern := "%" + esc + "%"
		rows, err = s.db.Query(`
SELECT u.id, u.provider, u.email, u.created_at,
       COALESCE(sub.plan, ''), COALESCE(sub.status, ''),
       COALESCE(u.role, ''), COALESCE(u.username, ''), COALESCE(u.suspended_at, ''),
       (SELECT COUNT(*) FROM workspaces w WHERE w.user_id = u.id AND w.deleted = 0),
       (SELECT COUNT(*) FROM pending_devices pd WHERE pd.user_id = u.id),
       COALESCE((SELECT MAX(w.updated_at) FROM workspaces w WHERE w.user_id = u.id), ''),
       (SELECT COUNT(*) FROM pending_devices pd WHERE pd.user_id = u.id AND pd.status = 'pending')
FROM users u
LEFT JOIN subscriptions sub ON sub.user_id = u.id
WHERE u.email LIKE ? ESCAPE '\'
   OR u.username LIKE ? ESCAPE '\'
   OR u.id LIKE ? ESCAPE '\'
   OR EXISTS (SELECT 1 FROM workspaces w WHERE w.user_id = u.id
              AND (w.id LIKE ? ESCAPE '\' OR w.name LIKE ? ESCAPE '\' OR w.device_id LIKE ? ESCAPE '\'))
   OR EXISTS (SELECT 1 FROM pending_devices pd WHERE pd.user_id = u.id
              AND (pd.device_id LIKE ? ESCAPE '\' OR pd.label LIKE ? ESCAPE '\'))
ORDER BY u.created_at DESC, u.id
LIMIT ? OFFSET ?`, pattern, pattern, pattern, pattern, pattern, pattern, pattern, pattern, limit, offset)
	}
	if err != nil {
		return nil, fmt.Errorf("server store: list users: %w", err)
	}
	defer rows.Close()
	var out []AdminUserRow
	for rows.Next() {
		var row AdminUserRow
		var createdAt, suspendedAt, lastSync string
		if err := rows.Scan(&row.ID, &row.Provider, &row.Email, &createdAt, &row.SubscriptionPlan, &row.SubscriptionStatus,
			&row.Role, &row.Username, &suspendedAt,
			&row.Workspaces, &row.Devices, &lastSync, &row.PendingDevices); err != nil {
			return nil, fmt.Errorf("server store: scan list users: %w", err)
		}
		if t, err := parseOptionalTime(lastSync); err == nil && !t.IsZero() {
			row.LastSyncAt = formatTime(t)
		}
		if strings.TrimSpace(row.Role) == "" {
			row.Role = RoleMember // see UserRole: blank means pre-migration, not least-privileged
		}
		row.Suspended = strings.TrimSpace(suspendedAt) != ""
		t, err := parseTime(createdAt)
		if err != nil {
			return nil, fmt.Errorf("server store: parse list users created_at: %w", err)
		}
		row.CreatedAt = formatTime(t)
		out = append(out, row)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("server store: list users rows: %w", err)
	}
	return out, nil
}

// SetUserSuspended marks a user suspended (as of now) or reinstates them. Suspension
// is a soft, reversible marker: it blocks new OAuth sessions and denies the cloud
// entitlement, but deletes no data. Returns an error if the user does not exist.
func (s *Store) SetUserSuspended(userID string, suspended bool, now time.Time) error {
	return s.setUserSuspended(userID, suspended, now, nil)
}

// setUserSuspended is SetUserSuspended. A check, if there is one, can refuse in the transaction.
func (s *Store) setUserSuspended(userID string, suspended bool, now time.Time, check func(*sql.Tx) error) error {
	if strings.TrimSpace(userID) == "" {
		return fmt.Errorf("server store: suspend requires a user id")
	}
	defer s.observeDB("SetUserSuspended", time.Now())
	val := ""
	if suspended {
		val = formatTime(now)
	}
	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("server store: begin set user suspended: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if check != nil {
		if err := check(tx); err != nil {
			return err
		}
	}
	res, err := tx.Exec(`UPDATE users SET suspended_at = ? WHERE id = ?`, val, strings.TrimSpace(userID))
	if err != nil {
		return fmt.Errorf("server store: set user suspended: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("server store: set user suspended rows: %w", err)
	}
	if n == 0 {
		return fmt.Errorf("server store: user %q not found", userID)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("server store: commit set user suspended: %w", err)
	}
	return nil
}

// IsUserSuspended reports whether the user is currently suspended. A missing user
// reads as not suspended (the caller handles existence separately).
func (s *Store) IsUserSuspended(userID string) (bool, error) {
	if strings.TrimSpace(userID) == "" {
		return false, nil
	}
	defer s.observeDB("IsUserSuspended", time.Now())
	var suspendedAt string
	err := s.db.QueryRow(`SELECT suspended_at FROM users WHERE id = ?`, strings.TrimSpace(userID)).Scan(&suspendedAt)
	if err == sql.ErrNoRows {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("server store: is user suspended: %w", err)
	}
	return strings.TrimSpace(suspendedAt) != "", nil
}

// AdminOverviewStats holds cross-tenant aggregate counts for the admin overview endpoint.
type AdminOverviewStats struct {
	TotalUsers     int64 `json:"totalUsers"`
	SubsActive     int64 `json:"subsActive"`
	SubsTrialing   int64 `json:"subsTrialing"`
	SubsPastDue    int64 `json:"subsPastDue"`
	SubsCanceled   int64 `json:"subsCanceled"`
	TotalBlobBytes int64 `json:"totalBlobBytes"`
	TodayRequests  int64 `json:"todayRequests"`
	TodayTokens    int64 `json:"todayTokens"`
}

// AdminOverview returns cross-tenant aggregate statistics. Blob bytes uses a
// DISTINCT count so shared blobs are not double-counted.
func (s *Store) AdminOverview(today time.Time) (AdminOverviewStats, error) {
	defer s.observeDB("AdminOverview", time.Now())
	var stats AdminOverviewStats

	if err := s.db.QueryRow(`SELECT COUNT(*) FROM users`).Scan(&stats.TotalUsers); err != nil {
		return AdminOverviewStats{}, fmt.Errorf("server store: admin overview user count: %w", err)
	}

	subRows, err := s.db.Query(`SELECT status FROM subscriptions`)
	if err != nil {
		return AdminOverviewStats{}, fmt.Errorf("server store: admin overview subscriptions: %w", err)
	}
	defer subRows.Close()
	for subRows.Next() {
		var status string
		if err := subRows.Scan(&status); err != nil {
			return AdminOverviewStats{}, fmt.Errorf("server store: admin overview scan subscription: %w", err)
		}
		switch strings.ToLower(strings.TrimSpace(status)) {
		case "active":
			stats.SubsActive++
		case "trialing":
			stats.SubsTrialing++
		case "past_due":
			stats.SubsPastDue++
		case "canceled", "revoked":
			stats.SubsCanceled++
		}
	}
	if err := subRows.Err(); err != nil {
		return AdminOverviewStats{}, fmt.Errorf("server store: admin overview subscription rows: %w", err)
	}

	if err := s.db.QueryRow(`SELECT COALESCE(SUM(size), 0) FROM blobs`).Scan(&stats.TotalBlobBytes); err != nil {
		return AdminOverviewStats{}, fmt.Errorf("server store: admin overview blob bytes: %w", err)
	}

	dayKey := usageDay(today)
	if err := s.db.QueryRow(`
SELECT COALESCE(SUM(requests), 0), COALESCE(SUM(tokens), 0)
FROM usage
WHERE day = ?`, dayKey).Scan(&stats.TodayRequests, &stats.TodayTokens); err != nil {
		return AdminOverviewStats{}, fmt.Errorf("server store: admin overview today usage: %w", err)
	}

	return stats, nil
}

func blobPath(root, hash string) (string, error) {
	relativePath, err := blobRelativePath(hash)
	if err != nil {
		return "", err
	}
	path := filepath.Join(root, relativePath)
	rel, err := filepath.Rel(filepath.Clean(root), filepath.Clean(path))
	if err != nil {
		return "", fmt.Errorf("server store: blob path: %w", err)
	}
	if rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("server store: blob path escapes root")
	}
	return path, nil
}

func blobRelativePath(hash string) (string, error) {
	if !validBlobHash(hash) {
		return "", fmt.Errorf("server store: invalid blob hash")
	}
	return filepath.Join(hash[:2], hash[2:4], hash), nil
}

// ErrAccountDeleted is returned when something tries to act as an account that
// has been deleted. It is deliberately distinct from "not found": the account
// did exist, and a caller still holding a credential for it is exactly the case
// worth naming.
var ErrAccountDeleted = errors.New("server store: account was deleted")

// MarkAccountDeleted records a tombstone for userID. Written inside
// DeleteAccount's transaction so an account can never be removed without one.
func markAccountDeletedTx(tx *sql.Tx, userID string, now time.Time) error {
	_, err := tx.Exec(`INSERT INTO deleted_accounts(user_id, deleted_at) VALUES(?, ?)
ON CONFLICT(user_id) DO UPDATE SET deleted_at = excluded.deleted_at`, userID, formatTime(now))
	return err
}

// AccountDeleted reports whether userID names an account that was deleted.
//
// This is what stops a stale-but-unexpired access token from walking back into
// an account that no longer exists: the id is remembered even though every row
// keyed by it is gone, so ensureUserRow can refuse to recreate it and the auth
// gate can refuse to authenticate as it.
func (s *Store) AccountDeleted(userID string) (bool, error) {
	if s == nil || s.db == nil {
		return false, fmt.Errorf("server store: not configured")
	}
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return false, nil
	}
	defer s.observeDB("AccountDeleted", time.Now())
	var found string
	err := s.db.QueryRow(`SELECT user_id FROM deleted_accounts WHERE user_id = ?`, userID).Scan(&found)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("server store: account deleted lookup: %w", err)
	}
	return true, nil
}

// clearAccountTombstoneTx is ClearAccountTombstone inside a caller's
// transaction, so creating an account and forgetting that its id was once
// deleted cannot half-happen.
func clearAccountTombstoneTx(tx *sql.Tx, userID string) error {
	_, err := tx.Exec(`DELETE FROM deleted_accounts WHERE user_id = ?`, userID)
	return err
}

// ClearAccountTombstone forgets that an id was ever deleted, so the id can be
// used again by a genuinely new account.
//
// Every enrollment door calls this for the id it is about to create. Without it
// a tombstone would be permanent, which is right for a stale credential and
// wrong for the deterministic ids token mode derives from the bearer token
// (authUserFromToken): the same token always produces the same id, so deleting
// that account once would otherwise lock the deployment out of it for ever.
func (s *Store) ClearAccountTombstone(userID string) error {
	if s == nil || s.db == nil {
		return fmt.Errorf("server store: not configured")
	}
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return nil
	}
	defer s.observeDB("ClearAccountTombstone", time.Now())
	if _, err := s.db.Exec(`DELETE FROM deleted_accounts WHERE user_id = ?`, userID); err != nil {
		return fmt.Errorf("server store: clear account tombstone: %w", err)
	}
	return nil
}

// sessionSecretName is server_secrets' key for the session-signing secret.
const sessionSecretName = "session-signing-key"

// EnsureServerSessionSecret returns the server's own session-signing secret,
// generating and persisting one on first use.
//
// Persisted rather than generated per process because a fresh secret on every
// restart would invalidate every outstanding session on every deploy. Kept in
// the store rather than derived from any configured value because the only
// configured values available on a bare self-host are the bearer token and its
// hash — credentials the clients themselves hold, which would make the signing
// key public to every client (see migrateTo16).
func (s *Store) EnsureServerSessionSecret(now time.Time) (string, error) {
	if s == nil || s.db == nil {
		return "", fmt.Errorf("server store: not configured")
	}
	defer s.observeDB("EnsureServerSessionSecret", time.Now())
	var secret string
	err := s.db.QueryRow(`SELECT secret FROM server_secrets WHERE name = ?`, sessionSecretName).Scan(&secret)
	if err == nil && strings.TrimSpace(secret) != "" {
		return secret, nil
	}
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return "", fmt.Errorf("server store: read session secret: %w", err)
	}
	generated, err := randomURLToken(48)
	if err != nil {
		return "", fmt.Errorf("server store: generate session secret: %w", err)
	}
	// INSERT OR IGNORE, then re-read: two processes opening the same store race
	// here, and both must end up using the SAME secret or they will reject each
	// other's tokens. The loser of the race keeps the winner's value.
	if _, err := s.db.Exec(`INSERT OR IGNORE INTO server_secrets(name, secret, created_at) VALUES(?, ?, ?)`,
		sessionSecretName, generated, formatTime(now)); err != nil {
		return "", fmt.Errorf("server store: store session secret: %w", err)
	}
	if err := s.db.QueryRow(`SELECT secret FROM server_secrets WHERE name = ?`, sessionSecretName).Scan(&secret); err != nil {
		return "", fmt.Errorf("server store: reread session secret: %w", err)
	}
	return secret, nil
}
