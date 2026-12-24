// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package server

import (
	"errors"
	"fmt"
	"net/http"
	"time"
)

func handleAccountExport(cfg Config, store *Store) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user, ok := authorizedAccountRequest(w, r, cfg, store)
		if !ok {
			return
		}
		export, found, err := store.ExportAccount(user.ID, timeNowUTC())
		if err != nil {
			writeErrorJSON(w, ErrorReasonInternal, "account export failed")
			return
		}
		if !found {
			writeErrorJSON(w, ErrorReasonNotFound, "account not found")
			return
		}
		auditFromRequest(r, store, user, "account.export", "user", user.ID)
		writeJSON(w, export)
	}
}

func handleAccountDelete(cfg Config, store *Store) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user, ok := authorizedAccountRequest(w, r, cfg, store)
		if !ok {
			return
		}
		deleted, err := deleteOwnAccountAndSweep(cfg, store, user.ID, func() {
			auditFromRequest(r, store, user, "account.delete", "user", user.ID)
		})
		if writeOwnerRefusal(w, err) {
			return
		}
		if err != nil {
			if errors.Is(err, errBlobSweepFailed) {
				writeErrorJSON(w, ErrorReasonInternal, "blob cleanup failed")
				return
			}
			writeErrorJSON(w, ErrorReasonInternal, "account delete failed")
			return
		}
		if !deleted {
			writeErrorJSON(w, ErrorReasonNotFound, "account not found")
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
}

var errBlobSweepFailed = errors.New("blob cleanup failed")

// deleteOwnAccountAndSweep deletes userID's own account (enforcing the last
// active owner rule), records the audit event when deleted, and sweeps
// unreferenced blob files. Both DELETE /v1/account and Wire AccountDelete call
// this helper.
func deleteOwnAccountAndSweep(cfg Config, store *Store, userID string, audit func()) (bool, error) {
	deleted, err := store.deleteOwnAccount(userID)
	if err != nil || !deleted {
		return deleted, err
	}
	if audit != nil {
		audit()
	}
	if _, err := store.SweepUnreferencedBlobs(blobRoot(cfg)); err != nil {
		return true, fmt.Errorf("%w: %w", errBlobSweepFailed, err)
	}
	return true, nil
}

func authorizedAccountRequest(w http.ResponseWriter, r *http.Request, cfg Config, store *Store) (AuthUser, bool) {
	if !writeCORS(w, r, cfg) {
		writeErrorJSON(w, ErrorReasonPermissionDenied, "origin not allowed")
		return AuthUser{}, false
	}
	if store == nil {
		writeErrorJSON(w, ErrorReasonFailedPrecondition, "store is not configured")
		return AuthUser{}, false
	}
	user, ok := httpBearerUser(r, cfg, store)
	if !ok {
		writeErrorJSON(w, ErrorReasonUnauthenticated, "missing bearer token")
		return AuthUser{}, false
	}
	SetLogScope(r.Context(), LogScope{UserID: user.ID})
	return user, true
}

// accountInUse reports whether an account may do more than look at itself. It has answered the request
// when the account is suspended.
func accountInUse(w http.ResponseWriter, store *Store, userID string) bool {
	suspended, err := store.IsUserSuspended(userID)
	if err != nil {
		writeErrorJSON(w, ErrorReasonInternal, "suspension check failed")
		return false
	}
	if suspended {
		writeErrorJSON(w, ErrorReasonPermissionDenied, "account is suspended")
		return false
	}
	return true
}

func timeNowUTC() time.Time {
	return time.Now().UTC()
}
