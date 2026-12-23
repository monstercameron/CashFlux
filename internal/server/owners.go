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
)

// errOwnerOnly and errLastOwner refuse a change to an owner. The first is about who asks, the second
// about the server, which keeps an owner who can sign in.
var (
	errOwnerOnly = errors.New("server store: only an owner can change an owner")
	errLastOwner = errors.New("server store: the last active owner stays")
)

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
		return ownerChangeTx(tx, caller, userID, false, suspended)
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

// writeOwnerRefusal answers a change that ownerChangeTx refused, and reports whether it was one.
func writeOwnerRefusal(w http.ResponseWriter, err error) bool {
	switch {
	case errors.Is(err, errOwnerOnly):
		writeErrorJSON(w, ErrorReasonPermissionDenied, "only an owner can change an owner account or make an account an owner")
	case errors.Is(err, errLastOwner):
		writeErrorJSON(w, ErrorReasonFailedPrecondition, "this is the last active owner; make another account an owner first")
	default:
		return false
	}
	return true
}
