// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package server

import (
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
		deleted, err := store.deleteOwnAccount(user.ID)
		if writeOwnerRefusal(w, err) {
			return
		}
		if err != nil {
			writeErrorJSON(w, ErrorReasonInternal, "account delete failed")
			return
		}
		if !deleted {
			writeErrorJSON(w, ErrorReasonNotFound, "account not found")
			return
		}
		auditFromRequest(r, store, user, "account.delete", "user", user.ID)
		if _, err := store.SweepUnreferencedBlobs(blobRoot(cfg)); err != nil {
			writeErrorJSON(w, ErrorReasonInternal, "blob cleanup failed")
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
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
