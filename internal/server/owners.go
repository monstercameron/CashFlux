// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package server

import (
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/datasetmerge"
)

// errOwnerOnly and errLastOwner refuse a change to an owner. The first is about who asks, the second
// about the server, which keeps an owner who can sign in.
var (
	errOwnerOnly        = errors.New("server store: only an owner can change an owner")
	errLastOwner        = errors.New("server store: the last active owner stays")
	errOwnerNeedsSignIn = errors.New("server store: account needs its own sign-in before becoming an owner")
)

func hasLinkedSignInService(provider string) bool {
	return oauthAuthURL(strings.ToLower(strings.TrimSpace(provider)), OAuthProviderConfig{}) != ""
}

// accountCaller is who asks for a change to an account. ServerToken says that the request came with the
// server's own token, which counts as an owner.
type accountCaller struct {
	ID          string
	ServerToken bool
}

func callerOf(cfg Config, user AuthUser) accountCaller {
	return accountCaller{ID: user.ID, ServerToken: cfg.matchesStaticToken(user.Token)}
}

// ownerChangeTx reports why a caller may not change an account, or nil. It says something only about
// owners: accounts that are one, and accounts that the change makes one. It reads in the transaction of
// the change, so that two changes at once cannot both rest on what was true before them.
//
// As long as a server has no owner at all, every operator can give the role: that is how a server whose
// admins are listed in its settings gets its first one.
func ownerChangeTx(tx *sql.Tx, caller accountCaller, accountID string, gives, takes bool) error {
	isOwner, active, err := ownerStateTx(tx, accountID)
	if err != nil {
		return err
	}
	if !isOwner && !gives {
		return nil
	}
	if !caller.ServerToken {
		callerOwns, callerActive, err := ownerStateTx(tx, caller.ID)
		if err != nil {
			return err
		}
		if !callerOwns || !callerActive {
			var owners int
			if err := tx.QueryRow(`SELECT COUNT(*) FROM users WHERE role = ?`, RoleOwner).Scan(&owners); err != nil {
				return fmt.Errorf("server store: count owners: %w", err)
			}
			if owners > 0 {
				return errOwnerOnly
			}
		}
	}
	if takes && isOwner && active {
		return lastOwnerTx(tx, accountID)
	}
	return nil
}

// ownerStateTx reports whether an account is an owner, and whether it is active. A missing account is
// neither.
func ownerStateTx(tx *sql.Tx, accountID string) (owner, active bool, err error) {
	var role, suspendedAt string
	err = tx.QueryRow(`SELECT COALESCE(role, ''), COALESCE(suspended_at, '') FROM users WHERE id = ?`, strings.TrimSpace(accountID)).Scan(&role, &suspendedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return false, false, nil
	}
	if err != nil {
		return false, false, fmt.Errorf("server store: read owner: %w", err)
	}
	return role == RoleOwner, strings.TrimSpace(suspendedAt) == "", nil
}

// lastOwnerTx returns errLastOwner when no active owner is left without the account.
func lastOwnerTx(tx *sql.Tx, accountID string) error {
	var others int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM users WHERE role = ? AND COALESCE(suspended_at, '') = '' AND id <> ?`, RoleOwner, strings.TrimSpace(accountID)).Scan(&others); err != nil {
		return fmt.Errorf("server store: count active owners: %w", err)
	}
	if others == 0 {
		return errLastOwner
	}
	return nil
}

// createLocalUserBy, updateUserIdentityBy, setUserSuspendedBy and deleteAccountBy are the changes of the
// store under the rules of ownerChangeTx.

func (s *Store) createLocalUserBy(caller accountCaller, username, passwordHash, recoveryCodeHash, role string, now time.Time) (User, error) {
	return s.createLocalUser(username, passwordHash, recoveryCodeHash, role, now, func(tx *sql.Tx) error {
		return ownerChangeTx(tx, caller, localUserID(strings.TrimSpace(username)), role == RoleOwner, false)
	})
}

func (s *Store) updateUserIdentityBy(caller accountCaller, userID, username, role string) error {
	return s.updateUserIdentity(userID, username, role, func(tx *sql.Tx) error {
		return ownerChangeTx(tx, caller, userID, role == RoleOwner, role != "" && role != RoleOwner)
	})
}

func (s *Store) setUserSuspendedBy(caller accountCaller, userID string, suspended bool, now time.Time) error {
	return s.setUserSuspended(userID, suspended, now, func(tx *sql.Tx) error {
		// The server's static token may temporarily suspend the last active owner (for example
		// during a workspace migration) because it can reinstate the account itself. Deleting or
		// demoting the last active owner stays refused for every caller.
		return ownerChangeTx(tx, caller, userID, false, suspended && !caller.ServerToken)
	})
}

func (s *Store) deleteAccountBy(caller accountCaller, userID string) (bool, error) {
	return s.deleteAccount(userID, func(tx *sql.Tx) error {
		return ownerChangeTx(tx, caller, userID, false, true)
	})
}

// deleteOwnAccount deletes the account of the person who asks. The last active owner stays while there
// are other accounts, which would be left without one.
func (s *Store) deleteOwnAccount(userID string) (bool, error) {
	return s.deleteAccount(userID, func(tx *sql.Tx) error {
		owner, active, err := ownerStateTx(tx, userID)
		if err != nil || !owner || !active {
			return err
		}
		var others int
		if err := tx.QueryRow(`SELECT COUNT(*) FROM users WHERE id <> ?`, strings.TrimSpace(userID)).Scan(&others); err != nil {
			return fmt.Errorf("server store: count other accounts: %w", err)
		}
		if others == 0 {
			return nil
		}
		return lastOwnerTx(tx, userID)
	})
}

// ownerAccountsTx reports whether caller may act on the named accounts. When any of them is an owner,
// only a saved active owner or the server's own token is allowed.
func ownerAccountsTx(tx *sql.Tx, caller accountCaller, accountIDs ...string) error {
	for _, id := range accountIDs {
		if strings.TrimSpace(id) == "" {
			continue
		}
		if err := ownerChangeTx(tx, caller, id, false, false); err != nil {
			return err
		}
	}
	return nil
}

// mayTouchAccounts checks ownerAccountsTx in a read transaction.
func (s *Store) mayTouchAccounts(caller accountCaller, accountIDs ...string) error {
	if s == nil || s.db == nil {
		return fmt.Errorf("server store: not configured")
	}
	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("server store: begin owner check: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	return ownerAccountsTx(tx, caller, accountIDs...)
}

func (s *Store) revokeRefreshSessionsBy(caller accountCaller, userID string, now time.Time) (bool, error) {
	if s == nil || s.db == nil {
		return false, fmt.Errorf("server store: not configured")
	}
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return false, fmt.Errorf("server store: refresh user is required")
	}
	defer s.observeDB("RevokeRefreshSessionsForUser", time.Now())
	tx, err := s.db.Begin()
	if err != nil {
		return false, fmt.Errorf("server store: begin revoke refresh sessions: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	var exists int
	if err := tx.QueryRow(`SELECT 1 FROM users WHERE id = ?`, userID).Scan(&exists); errors.Is(err, sql.ErrNoRows) {
		return false, nil
	} else if err != nil {
		return false, fmt.Errorf("server store: user lookup: %w", err)
	}
	if err := ownerAccountsTx(tx, caller, userID); err != nil {
		return false, err
	}
	if _, err := tx.Exec(`UPDATE refresh_tokens SET revoked_at = ? WHERE user_id = ? AND revoked_at = ''`, formatTime(now.UTC()), userID); err != nil {
		return false, fmt.Errorf("server store: revoke refresh sessions for user: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return false, fmt.Errorf("server store: commit revoke refresh sessions: %w", err)
	}
	return true, nil
}

func (s *Store) setUserPlanBy(caller accountCaller, userID, plan, status string, now time.Time) (Subscription, string, error) {
	if s == nil || s.db == nil {
		return Subscription{}, "", fmt.Errorf("server store: not configured")
	}
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return Subscription{}, "", fmt.Errorf("server store: user id is required")
	}
	defer s.observeDB("PutSubscription", time.Now())
	tx, err := s.db.Begin()
	if err != nil {
		return Subscription{}, "", fmt.Errorf("server store: begin set user plan: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := ownerAccountsTx(tx, caller, userID); err != nil {
		return Subscription{}, "", err
	}
	sub, found, err := scanSubscription(tx.QueryRow(`
SELECT user_id, provider, provider_customer, provider_subscription, status, plan, current_period_end, trial_end, updated_at, last_event_at
FROM subscriptions
WHERE user_id = ?`, userID))
	if err != nil {
		return Subscription{}, "", err
	}
	action := "setPlan"
	if !found {
		sub = Subscription{
			UserID:               userID,
			Provider:             manualProvider,
			ProviderCustomer:     "manual:" + userID,
			ProviderSubscription: "manual:" + userID,
			Status:               "active",
			Plan:                 "comp",
		}
		action = "createPlan"
	}
	if plan != "" {
		sub.Plan = plan
	}
	if status != "" {
		sub.Status = strings.ToLower(status)
	}
	sub.UpdatedAt = now.UTC()
	if strings.TrimSpace(sub.Provider) == "" {
		sub.Provider = "stripe"
	}
	if _, err := tx.Exec(`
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
		formatOptionalTime(sub.LastEventAt)); err != nil {
		return Subscription{}, "", fmt.Errorf("server store: put subscription: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return Subscription{}, "", fmt.Errorf("server store: commit set user plan: %w", err)
	}
	return sub, action, nil
}

func (s *Store) transferWorkspaceBy(caller accountCaller, sourceUserID, targetUserID, workspaceID string, now time.Time, requireTargetLocked bool) (MigrationResult, error) {
	return s.transferWorkspace(sourceUserID, targetUserID, workspaceID, now, requireTargetLocked, func(tx *sql.Tx) error {
		return ownerAccountsTx(tx, caller, sourceUserID, targetUserID)
	})
}

func (s *Store) replaceWorkspaceSnapshotBy(caller accountCaller, sourceUserID, sourceWorkspaceID, targetUserID, targetWorkspaceID string, now time.Time, requireTargetLocked bool) (MigrationResult, error) {
	return s.replaceWorkspaceSnapshot(sourceUserID, sourceWorkspaceID, targetUserID, targetWorkspaceID, now, requireTargetLocked, func(tx *sql.Tx) error {
		return ownerAccountsTx(tx, caller, sourceUserID, targetUserID)
	})
}

func (s *Store) mergeWorkspaceSnapshotBy(caller accountCaller, sourceUserID, sourceWorkspaceID, targetUserID, targetWorkspaceID string, policy datasetmerge.Policy, now time.Time, requireLocked bool) (MigrationResult, datasetmerge.Report, error) {
	return s.mergeWorkspaceSnapshot(sourceUserID, sourceWorkspaceID, targetUserID, targetWorkspaceID, policy, now, requireLocked, func(tx *sql.Tx) error {
		return ownerAccountsTx(tx, caller, sourceUserID, targetUserID)
	})
}

func (s *Store) rollbackWorkspaceSnapshotBy(caller accountCaller, userID, workspaceID string, version int64, now time.Time) (MigrationResult, error) {
	return s.rollbackWorkspaceSnapshot(userID, workspaceID, version, now, func(tx *sql.Tx, ownerID string) error {
		return ownerAccountsTx(tx, caller, ownerID)
	})
}

// ownerRefusalOpError is the single source of the owner-rule refusal reasons
// and plain-English messages shared by legacy HTTP handlers and Wire procedures.
func ownerRefusalOpError(err error) *adminOpError {
	switch {
	case errors.Is(err, errOwnerOnly):
		return newAdminOpErr(ErrorReasonPermissionDenied, "only an owner can change an owner account or make an account an owner")
	case errors.Is(err, errLastOwner):
		return newAdminOpErr(ErrorReasonFailedPrecondition, "this is the last active owner; make another account an owner first")
	case errors.Is(err, errOwnerNeedsSignIn):
		return newAdminOpErr(ErrorReasonFailedPrecondition, "this account needs a password or a linked sign-in service before it can be made an owner")
	default:
		return nil
	}
}

// writeOwnerRefusal answers a change that ownerChangeTx refused, and reports whether it was one.
func writeOwnerRefusal(w http.ResponseWriter, err error) bool {
	if oe := ownerRefusalOpError(err); oe != nil {
		oe.writeHTTP(w)
		return true
	}
	return false
}
