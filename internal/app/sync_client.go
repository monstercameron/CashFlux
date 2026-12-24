// SPDX-License-Identifier: MIT

//go:build js && wasm

package app

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand"
	"strconv"
	"strings"
	"sync"
	"syscall/js"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/atrest"
	"github.com/monstercameron/CashFlux/internal/backendrpc"
	"github.com/monstercameron/CashFlux/internal/browserstore"
	"github.com/monstercameron/CashFlux/internal/cryptobox"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/prefs"
	"github.com/monstercameron/CashFlux/internal/rpcprotocol"
	"github.com/monstercameron/CashFlux/internal/rpcworker"
	"github.com/monstercameron/CashFlux/internal/store"
	"github.com/monstercameron/CashFlux/internal/syncengine"
	"github.com/monstercameron/CashFlux/internal/syncstate"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/CashFlux/internal/workspace"
)

// importRemoteDataset replaces the local dataset with the server's copy WITHOUT
// discarding the OpenAI key held on this device.
//
// Every push to the backend goes through ExportJSONRedacted (see persist.go and
// the two upload sites below), which blanks Settings.OpenAIKey on the way out —
// deliberately, so the secret never leaves the machine. Imported binary files
// must also move into this browser's encrypted blob store before the durable
// local checkpoint is written.
//
// The incoming dataset may have been created by an older client, so retain the
// device's credential and connection settings regardless of its contents.
func importRemoteDataset(app *appstate.App, dataset []byte) ([]byte, error) {
	if lockIncomingPaused {
		return nil, syncengine.ErrLocalWaiting
	}
	pt, err := app.CursorPoint()
	if err != nil {
		return nil, err
	}
	exported, _, _, err := importRemoteDatasetAt(app, dataset, pt.Cursor)
	return exported, err
}

// importRemoteDatasetAt replaces the local dataset only if the store's change cursor still equals
// baseCursor inside the same SQLite transaction (and refuses when App Lock pauses incoming sync),
// keeping this device's OpenAI key and connection preferences. It returns the exact post-import
// cursor and revision (advancing past our own device-local writes only when no outbound edit raced).
func importRemoteDatasetAt(app *appstate.App, dataset []byte, baseCursor uint64) ([]byte, uint64, uint64, error) {
	if lockIncomingPaused {
		return nil, 0, 0, syncengine.ErrLocalWaiting
	}
	connection := uistate.LoadPrefs().Normalize()
	// appstate.KeepOwn preserves this device's OpenAI key and connection prefs during import.
	// captureUndoAuditBase skips only audit_log rows appended by captureIncrementalUndo for
	// an earlier local-only settingsState write; any concurrent household edit still fails.
	base, err := captureUndoAuditBase(app, baseCursor)
	if err != nil {
		return nil, 0, 0, err
	}
	after, rev, err := applyOthersChangesAt(app, func() (uint64, error) {
		return app.ImportJSONWithBlobsAt(dataset, base)
	})
	if err != nil {
		return nil, 0, 0, err
	}
	// A server dataset can contain older/default connection preferences. Keep
	// this page bound to its authenticated server while importing display prefs;
	// otherwise legacy hydration can disconnect before the encrypted replacement.
	remote := prefs.Default()
	if raw := uistate.SettingKVGet("cashflux:prefs"); raw != "" {
		if err := json.Unmarshal([]byte(raw), &remote); err != nil {
			return nil, 0, 0, fmt.Errorf("read imported preferences: %w", err)
		}
	}
	remote.ServerURL, remote.ServerToken, remote.ServerCSRF = connection.ServerURL, connection.ServerToken, connection.ServerCSRF
	remote.ServerMode, remote.ConnectionSegment, remote.BackendDisabled = connection.ServerMode, connection.ConnectionSegment, connection.BackendDisabled
	remote.AIDisabled, remote.AIProxyDisabled = connection.AIDisabled, connection.AIProxyDisabled
	if err := uistate.PersistPrefs(remote.Normalize()); err != nil {
		return nil, 0, 0, fmt.Errorf("keep this device's server connection after import: %w", err)
	}
	// Advance past our own device-local preference restore only when no outbound edit raced.
	after = app.AdvanceCursorPastLocalWrites(after)
	// The server snapshot intentionally has no device connection fields. Export
	// the imported store after restoring this browser's settings so the local
	// checkpoint remains able to bootstrap its saved session on the next load.
	exported, err := localDatasetExport(app)
	return exported, after, rev, err
}

const syncMetaPrefix = "cashflux:sync-meta:"
const syncDeviceIDKey = "cashflux:sync-device-id"
const syncQueueKey = "cashflux:sync-queue"
const syncStatusKey = "cashflux:sync-status"

// syncConflictPrefix stores the LAST local dataset that lost an LWW conflict (the
// server held a newer snapshot), keyed by workspace. C309: this is the recoverable
// backup so a rejected local edit is never silently lost — the user can restore it
// from Settings → Cloud sync. One slot per workspace (the latest loser).
const syncConflictPrefix = "cashflux:sync-conflict:"

type syncMeta struct {
	// LegacyPlaintext records that this scoped server copy still needs migration.
	LegacyPlaintext bool      `json:"legacyPlaintext,omitempty"`
	Server          string    `json:"server,omitempty"`
	UpdatedAt       string    `json:"updatedAt,omitempty"`
	Hash            string    `json:"hash,omitempty"`
	Version         int64     `json:"version,omitempty"`
	AuthorityHash   string    `json:"authorityHash,omitempty"`
	AuthorityAt     time.Time `json:"authorityAt,omitempty"`
	AuthorityReview bool      `json:"authorityReview,omitempty"`
	// Owner is the account this bookmark describes a conversation with.
	//
	// The key is the WORKSPACE, and workspace ids collide across accounts —
	// every install starts with "default" — so without this a second account
	// signing in on the same browser reads the first account's version, hash and
	// timestamp as its own. That is not cosmetic: ShouldApplyRemote compares the
	// server's timestamp against this one, so an inherited bookmark can make the
	// arriving account's real data look stale and be refused. Exactly that
	// happened on 2026-08-19.
	//
	// Empty means the bookmark predates ownership being recorded, and is
	// adoptable rather than foreign — the same rule syncstate.Binding.OwnedBy
	// applies to queued work, and the reason an upgrade does not strand anyone.
	Owner string `json:"owner,omitempty"`
}

type queuedSyncMutation struct {
	// UserID is the account this snapshot was queued under (C696). It is part
	// of the queue's KEY, not a label: a workspace id alone does not say whose
	// workspace it is, and queued work that outlives an identity change would
	// otherwise be pushed under a token that cannot address it. Empty means the
	// entry predates user binding or was queued while signed out.
	UserID           string `json:"userId,omitempty"`
	WorkspaceID      string `json:"workspaceId"`
	Name             string `json:"name,omitempty"`
	Color            string `json:"color,omitempty"`
	Sort             int    `json:"sort,omitempty"`
	DeviceID         string `json:"deviceId,omitempty"`
	Dataset          string `json:"dataset"`
	ClientUpdatedAt  string `json:"clientUpdatedAt"`
	Hash             string `json:"hash"`
	LastAttemptError string `json:"lastAttemptError,omitempty"`
	// Force marks work the user explicitly told us to land whatever the server
	// holds — "my copy wins". It rides the ordinary queue rather than a parallel
	// push path so it inherits the same blob upload, retry, auth refresh and
	// acknowledgement; the only thing it changes is that the server skips the
	// concurrency check and its destructive-write guard.
	//
	// It survives being written to storage on purpose: a force queued while
	// offline is still the user's decision when the connection returns.
	Force bool `json:"force,omitempty"`
	// BaseVersion is the server version this snapshot was based on, captured
	// when the edit was queued (SV0.1) — together with UserID (the owning
	// account) and WorkspaceID it is the entry's scope, and the flush pushes
	// exactly these three. Reading the version from sync meta at send time
	// let a pull or a workspace switch in between re-base a stale snapshot
	// onto a version it was never based on. Zero on entries queued before
	// this was recorded, which the server reads as "not sent" (legacy
	// comparison) rather than as version zero.
	BaseVersion int64 `json:"baseVersion,omitempty"`
	// PageID and AncestorHash prove that a later queued snapshot was built by
	// this same page on top of an upload still in flight. They are never used
	// to advance work left by another tab or a previous page load.
	PageID       string `json:"pageId,omitempty"`
	AncestorHash string `json:"ancestorHash,omitempty"`
}

// syncStateLockedDifferentPasscode is the sync status state for "the server
// copy is encrypted and the passcode known on this device does not open it"
// (SV0.1). It is deliberately distinct from "locked" (no passcode known yet,
// where entering one is the way out): here a passcode WAS tried and failed,
// so the choices are to set the matching passcode or to explicitly replace
// the server copy — see ReplaceServerCopyWithThisDevice.
const syncStateLockedDifferentPasscode = "locked-different-passcode"

// lockedDifferentPasscodeMessage is the plain-English status text for
// syncStateLockedDifferentPasscode.
const lockedDifferentPasscodeMessage = "The server copy is locked with a different passcode"

type syncStatus struct {
	State          string `json:"state"`
	LegacyConflict bool   `json:"legacyConflict,omitempty"`
	Pending        int    `json:"pending,omitempty"`
	Arrived        int    `json:"arrived,omitempty"`
	Replaced       int    `json:"replaced,omitempty"`
	LastSyncedAt   string `json:"lastSyncedAt,omitempty"`
	Message        string `json:"message,omitempty"`
	// AuthFailed is true when the server explicitly rejected the current
	// credentials (gRPC Unauthenticated), as opposed to a network/availability
	// failure. Settings' Cloud pane uses this to stop showing "Sign out" (which
	// implies an active session) once the saved token is known to be rejected —
	// a locally-saved token string is not the same thing as a working session.
	AuthFailed bool `json:"authFailed,omitempty"`
}

var syncPushMu sync.Mutex

// --- Token lifecycle (TODOS.md C423 client half, C424, C425, C427) ---
//
// A "Custom Sync" AuthService session (login/enroll/pairing) mints a rotating
// access/refresh token pair (backendrpc.TokenPairResponse) instead of the
// static self-host CASHFLUX_SERVER_TOKEN. These three keys hold that
// session's local state; a self-host static token never touches them, so
// effectiveServerToken transparently falls back to prefs.ServerToken when no
// rotated session exists.
const (
	authAccessTokenKey  = "cashflux:auth:access-token"
	authRefreshTokenKey = "cashflux:auth:refresh-token"
	authExpiresInKey    = "cashflux:auth:expires-in-seconds"
)

// proactiveRefreshTimer is the single in-flight countdown to the next
// proactive refresh (armed by storeAuthTokenPair). It is a relative timer
// (time.AfterFunc), never an absolute deadline compared against wall-clock
// time later — a device with a wrong clock cannot make it misfire either way
// (TODOS.md C423's correctness note).
var (
	proactiveRefreshMu    sync.Mutex
	proactiveRefreshTimer *time.Timer
)

// effectiveServerToken returns the bearer token every backend RPC should use:
// the locally rotated access token from a Custom Sync session when one
// exists, otherwise the static token from prefs (self-host token mode).
// One definition, in uistate, because the screens cannot import this package
// (internal/app imports internal/screens) and every Smart+ feature over there
// needs the same answer. See uistate.EffectiveServerToken.
func backendConnectionActive(pr prefs.Prefs) bool {
	return backendSessionReady() && !pr.BackendDisabled && strings.TrimSpace(pr.ServerURL) != "" && effectiveServerToken(pr) != ""
}

func effectiveServerToken(pr prefs.Prefs) string {
	if scope := outgoingRefreshScope(); scope != nil && normalizedBackendEndpoint(pr.ServerURL) != scope.Endpoint {
		// The next address may have an explicitly supplied static credential,
		// but it must never inherit this page's rotating bearer.
		return strings.TrimSpace(pr.ServerToken)
	}
	return uistate.EffectiveServerToken(pr.ServerURL, pr.ServerToken)
}

// hasRotatableSession reports whether encrypted-record mode has a token on
// hand — the signal that this device's credential can be refreshed/degraded,
// as opposed to a static self-host token, which never rotates and is left
// entirely alone by this machinery.
func hasRotatableSession() bool {
	return strings.TrimSpace(lsGet(authRefreshModeKey)) == authRefreshModeEncrypted && strings.TrimSpace(lsGet(authRefreshTokenKey)) != ""
}

// dropSharedConn tells services.wasm to cancel active operations and close its
// connection pool. Call it whenever the endpoint or bearer identity changes so
// no subsequent RPC can reuse a tunnel authenticated as the previous session.
func dropSharedConn() {
	if client := rpcworker.Default(); client != nil {
		client.ResetSession()
	}
}

// isAuthError reports whether err is the backend rejecting the bearer token
// (codes.Unauthenticated) — the trigger for the reactive refresh fallback,
// as opposed to any other RPC failure (network, quota, validation, ...),
// which a refresh cannot fix and retrying would just waste a round trip.
func isAuthError(err error) bool {
	if err == nil {
		return false
	}
	return rpcprotocol.IsCode(err, "Unauthenticated")
}

// invokeAuthed calls method in services.wasm and, on an Unauthenticated failure,
// performs the C423 reactive fallback: exactly one RefreshToken attempt via
// refreshAccessToken, then — only if that succeeded — resets the worker connection
// pool and retries the original call exactly once under the refreshed token.
func invokeAuthed(ctx context.Context, pr prefs.Prefs, method string, req, resp any) error {
	if !backendSessionReady() {
		return errors.New("sign-in must be restored before contacting the server")
	}
	if scope := outgoingRefreshScope(); scope != nil && normalizedBackendEndpoint(pr.ServerURL) != scope.Endpoint {
		return errors.New("server address changed; reopen this connection before continuing")
	}
	err := invokeWorkerRPC(ctx, pr.ServerURL, effectiveServerToken(pr), method, req, resp)
	if !isAuthError(err) {
		return err
	}
	if !refreshAccessToken(ctx, pr) {
		return err
	}
	fresh := uistate.LoadPrefs().Normalize()
	return invokeWorkerRPC(ctx, fresh.ServerURL, effectiveServerToken(fresh), method, req, resp)
}

// refreshAccessToken performs (or, if another tab wins the race, waits for
// and reuses the result of) a single RefreshToken round trip, guarded by the
// cross-tab Web Locks guard (TODOS.md C424) so concurrently open tabs never
// race the server for a refresh. It returns false when there is no
// rotatable session to refresh, or the refresh attempt failed.
func refreshAccessToken(ctx context.Context, pr prefs.Prefs) bool {
	scope := outgoingRefreshScope()
	if scope == nil || !backendSessionReady() || normalizedBackendEndpoint(pr.ServerURL) != scope.Endpoint {
		return false
	}
	startingAccess := strings.TrimSpace(lsGet(authAccessTokenKey))
	startingRefresh := strings.TrimSpace(lsGet(authRefreshTokenKey))
	var ok bool
	if scope.Mode == authRefreshModeCookie {
		ok = (scopedRefreshSession{*scope}).refreshCookieAccessToken(ctx, pr)
	} else {
		// Single-flight check: if another goroutine or tab already rotated the
		// token before we acquired the refresh lock, reuse it instead of
		// rotating a second time and churning streams.
		reused := false
		var refreshErr error
		ran := false
		withTokenRefreshLock(func() {
			ran = true
			switch syncstate.DecideRefresh(startingRefresh, lsGet(authRefreshTokenKey), startingAccess, lsGet(authAccessTokenKey)) {
			case syncstate.RefreshReuseStored:
				reused = true
				return
			case syncstate.RefreshSessionGone:
				refreshErr = errors.New("session signed out while waiting to refresh")
				return
			}
			// Delegate inside a direct single exchange to avoid nested lock acquisition.
			s := scopedRefreshSession{*scope}
			cred, raw, have, err := s.load()
			if err != nil {
				refreshErr = err
				return
			}
			if !have {
				refreshErr = errors.New("session refresh: no credential for this account")
				return
			}
			var pair backendrpc.TokenPairResponse
			err = invokeWorkerRPC(ctx, scope.Endpoint, "refresh", backendrpc.MethodAuthRefreshToken, backendrpc.RefreshTokenRequest{RefreshToken: cred.Token}, &pair)
			if err != nil && isAuthError(err) {
				// Re-read stored credential in case another tab rotated it.
				if latest, latestRaw, stillHave, loadErr := s.load(); loadErr == nil && stillHave && latest.Token != "" && latest.Token != cred.Token {
					cred, raw = latest, latestRaw
					err = invokeWorkerRPC(ctx, scope.Endpoint, "refresh", backendrpc.MethodAuthRefreshToken, backendrpc.RefreshTokenRequest{RefreshToken: cred.Token}, &pair)
				}
			}
			if err != nil {
				refreshErr = err
				return
			}
			if strings.TrimSpace(pair.AccessToken) == "" || strings.TrimSpace(pair.RefreshToken) == "" || pair.ExpiresInSeconds <= 0 {
				refreshErr = errors.New("session refresh: server returned an incomplete token pair")
				return
			}
			done := make(chan error, 1)
			s.saveThen(pair.RefreshToken, raw, func(err error) { done <- err })
			if err := <-done; err != nil {
				refreshErr = err
				return
			}
			browserstore.SetMemory(authRefreshTokenKey, pair.RefreshToken)
			uistate.SetAuthAccessToken(scope.Endpoint, pair.AccessToken)
			browserstore.SetMemory(authExpiresInKey, strconv.FormatInt(pair.ExpiresInSeconds, 10))
			browserstore.SetMemory(authRefreshModeKey, scope.Mode)
			uistate.BumpAuthRevision()
		})
		if !ran {
			return false
		}
		if refreshErr != nil {
			if isAuthError(refreshErr) {
				degradeToLocalOnly()
			} else {
				logSyncError("token refresh failed", refreshErr)
			}
			return false
		}
		ok = true
		if reused {
			return true
		}
	}
	if ok {
		restoreTokenLifecycleOnBoot()
		// services.wasm pools connections per endpoint and attaches bearer
		// tokens per RPC, so routine token rotation does NOT call
		// dropSharedConn() (avoiding killing sibling in-flight RPCs). Only
		// refresh long-lived watch streams with the new bearer.
		stopBackendWatch()
		startBackendWatch()
		startV2Watch()
	}
	return ok
}

// refreshCookieAccessToken is the fixed-account runtime counterpart of the
// legacy cookie adapter. Publishing access stays behind the account check;
// refreshAccessToken rearms the timer and watch only after the lock settles.
func (s scopedRefreshSession) refreshCookieAccessToken(ctx context.Context, pr prefs.Prefs) bool {
	if s.scope.Mode != authRefreshModeCookie || normalizedBackendEndpoint(pr.ServerURL) != s.scope.Endpoint {
		return false
	}
	startingAccess := strings.TrimSpace(lsGet(authAccessTokenKey))
	ok := false
	withTokenRefreshLock(func() {
		switch syncstate.DecideRefresh("", "", startingAccess, lsGet(authAccessTokenKey)) {
		case syncstate.RefreshReuseStored:
			ok = true
			return
		case syncstate.RefreshSessionGone:
			ok = false
			return
		}
		ok = doCookieRefreshForAccount(ctx, pr, s.scope.AccountID)
	})
	return ok
}

func storeAuthTokenPair(endpoint string, pair backendrpc.TokenPairResponse) {
	if strings.TrimSpace(pair.AccessToken) != "" {
		uistate.SetAuthAccessToken(endpoint, pair.AccessToken)
	}
	if strings.TrimSpace(pair.RefreshToken) != "" {
		browserstore.SetMemory(authRefreshTokenKey, pair.RefreshToken)
	}
	if pair.ExpiresInSeconds > 0 {
		browserstore.SetMemory(authExpiresInKey, strconv.FormatInt(pair.ExpiresInSeconds, 10))
		armProactiveRefresh(pair.ExpiresInSeconds)
	}
	stopBackendWatch()
	startBackendWatch()
	startV2Watch()
}

// armProactiveRefresh (re)starts the local countdown to the next proactive
// refresh, firing at ~80% of the server-issued lifetime (TODOS.md C423): a
// pure relative time.AfterFunc duration, derived only from the
// server-supplied expiresInSeconds — never an absolute expiry timestamp
// compared against time.Now() later, which a skewed device clock could get
// wrong in either direction (refreshing needlessly early, or never firing
// because "now" never appears to reach a bad deadline).
func armProactiveRefresh(expiresInSeconds int64) {
	if expiresInSeconds <= 0 {
		return
	}
	d := time.Duration(float64(expiresInSeconds) * 0.8 * float64(time.Second))
	if d <= 0 {
		return
	}
	proactiveRefreshMu.Lock()
	defer proactiveRefreshMu.Unlock()
	if proactiveRefreshTimer != nil {
		proactiveRefreshTimer.Stop()
	}
	proactiveRefreshTimer = time.AfterFunc(d, func() {
		pr := uistate.LoadPrefs().Normalize()
		if !backendSessionReady() || (!hasRotatableSession() && !hasCookieSession()) {
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		refreshAccessToken(ctx, pr)
	})
}

// stopProactiveRefreshTimer cancels the pending countdown, if any — part of
// dropping to local-only (degradeToLocalOnly) and of tearing down sync
// (stopBackendWatch's caller sites), so a stale timer never fires a refresh
// attempt for a session that no longer exists.
func stopProactiveRefreshTimer() {
	proactiveRefreshMu.Lock()
	defer proactiveRefreshMu.Unlock()
	if proactiveRefreshTimer != nil {
		proactiveRefreshTimer.Stop()
		proactiveRefreshTimer = nil
	}
}

// degradeToLocalOnly is the C427 graceful-degrade path: the refresh token
// itself came back rejected (expired/revoked), so there is no credential
// left worth keeping. It clears every locally stored credential (the
// rotated session AND, since a rotatable session implies this was never the
// static self-host token, the prefs-level ServerToken/BackendDisabled too),
// tears down the watch, and settles the sync chip on "local" — silently, no
// error dialog. The encrypted dataset already on disk is untouched and
// fully usable; only cloud sync stops.
// clearAuthSession tears down every locally held credential for the current
// Custom Sync session: the rotated access/refresh pair, the refresh countdown,
// and the live watch. It deliberately touches no prefs — callers decide whether
// this is a user-initiated sign-out (toggle stays on, ready for a new code) or
// the C427 forced degrade (backend switched off entirely).
//
// Sign-out has to come through here. Clearing only prefs.ServerToken stops sync
// (BackendActive goes false) but leaves a WORKING refresh token sitting in
// storage — a credential the user believes they just revoked, recoverable by
// anything that can read this origin's storage.
func clearAuthSession() {
	lsRemove(authAccessTokenKey)
	lsRemove(uistate.AuthAccessTokenOriginKey)
	lsRemove(authRefreshTokenKey)
	lsRemove(authExpiresInKey)
	// Forget WHO the session belonged to as well. Leaving it behind meant the
	// next person to sign in on this browser inherited the previous account's
	// id until the page happened to reload, and their edits were queued under
	// it. The QUEUE is deliberately not cleared: unpushed work is the user's
	// data, and signing out is not a request to discard it.
	clearSignedInUserID()
	stopProactiveRefreshTimer()
	stopBackendWatch()
	// The shared tunnel is authenticated as the session that just ended. Leaving it
	// open would keep a live, credentialed socket to the server after sign-out.
	dropSharedConn()
}

func degradeToLocalOnly() {
	pr := uistate.LoadPrefs()
	endPageSessionReporting(pr, false, func(err error) {
		if err != nil {
			logSyncError("remove rejected sign-in failed", err)
			return
		}
		pr.ServerToken, pr.ServerCSRF = "", ""
		pr.BackendDisabled = true
		uistate.PersistPrefs(pr.Normalize())
		setSyncStatus(syncStatus{State: "local"})
		reloadAfterIdentityChange("session ended: refresh credential rejected")
	})
}

// restoreTokenLifecycleOnBoot rearms the proactive refresh countdown for a
// session that already had a rotated token pair when this page loaded (e.g.
// a reload mid-session). It restarts the countdown from the FULL
// server-issued duration rather than trying to account for time already
// elapsed in a prior page load — consistent with never trusting a stored
// wall-clock deadline; the reactive fallback covers the (rare) case where
// that restarted countdown undershoots and the access token expires before
// it fires.
func restoreTokenLifecycleOnBoot() {
	if !hasRotatableSession() && !hasCookieSession() {
		return
	}
	raw := strings.TrimSpace(lsGet(authExpiresInKey))
	if raw == "" {
		return
	}
	seconds, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || seconds <= 0 {
		return
	}
	armProactiveRefresh(seconds)
}

func startBackendSync() {
	if !backendSessionReady() {
		return
	}
	// Don't wire up auto-sync (or its visibility/focus/online listeners) when the
	// backend is off or unconfigured — otherwise the app dials a websocket on load
	// and surfaces connection errors the user can't act on (C81 follow-up).
	if !backendConnectionActive(uistate.LoadPrefs().Normalize()) {
		return
	}
	// Keep account-session lifecycle and metadata watch behavior available, but
	// publish the protection status immediately. Dataset pushes and pulls have
	// their own hard gates below.
	requireDatasetEncryption()
	restoreTokenLifecycleOnBoot()
	// Credentials rotate, and they rotate in whichever tab happened to get there
	// first. Every other tab is left holding a bearer that is about to stop
	// working, a socket authenticated with it, and possibly a sticky "your
	// credentials were rejected" flag from the 401 it earned on the way. React to
	// the change instead of waiting for a reload (2026-08-18).
	uistate.WatchAuthAcrossTabs(func() {
		// A newer credential exists, so any earlier rejection is stale. Leaving
		// AuthFailed set is what kept a recovered tab insisting the user had to
		// sign in again.
		if st := loadSyncStatus(); st.AuthFailed {
			st.AuthFailed = false
			st.Message = ""
			setSyncStatus(st)
		}
		// The pooled connections are keyed by endpoint AND bearer; the live ones
		// are authenticated as the credential that just got replaced.
		dropSharedConn()
		stopBackendWatch()
		startBackendWatch()
		flushBackendSyncQueue()
	})
	wireSyncLifecycleListeners()
	// C696 + SV0.1: learn which account this session belongs to BEFORE
	// anything is pushed, and sequence the first flush after that answer.
	// Queued work written while signed out is adopted by the current account;
	// work belonging to a DIFFERENT one is left alone and surfaces as a
	// decision rather than as an endless retry.
	//
	// This used to launch adoptIdentityForSync twice (two near-identical
	// goroutines) and flush immediately, racing them: after an in-page
	// account switch the flush could run while the recorded user ID still
	// named the previous account, sending their queued snapshots under the
	// new token. Sign-in/out now ends in a reload (reloadAfterIdentityChange)
	// so this boot path is the one place identity is established; the single
	// adoption below therefore runs first, in the same goroutine as the flush
	// and pull it gates. A slow /v1/me delays only sync, never boot — and
	// while it is outstanding the fail-closed queue (syncstate.PushableEntry)
	// pushes nothing under a stale or unknown identity.
	go func() {
		pr := uistate.LoadPrefs().Normalize()
		if !adoptIdentityForSync(pr.ServerURL, effectiveServerToken(pr)) {
			markHostedHydrationError("CashFlux could not confirm your signed-in account. Check your connection and try again.")
			return
		}
		startV2Watch()
		startBackendWatch()
		// Reconcile the account's workspace registry first, then pull the
		// authoritative workspace snapshot so hosted first-open hydration,
		// App Lock prompts, legacy migration, and existing v1 accounts resolve
		// before handing off to incremental v2 BlobSync.
		mergeRemoteWorkspaces(func() { pullActiveWorkspaceFromBackend(true) })
	}()
}

// syncListenersWired guards the one-time registration of the page lifecycle
// listeners, so enabling the backend at RUNTIME (not just boot) gets the same
// visibility/focus/online/offline reconciliation as a fresh load — without
// double-registering on repeated toggles.
var syncListenersWired bool

// wireSyncLifecycleListeners registers the visibility/focus/online/offline
// listeners that trigger reconciling pulls and reflect connectivity. Idempotent:
// the guard means it runs at most once whether reached from boot or a runtime
// enable.
func wireSyncLifecycleListeners() {
	if syncListenersWired {
		return
	}
	syncListenersWired = true
	cb := js.FuncOf(func(js.Value, []js.Value) any {
		if js.Global().Get("document").Get("visibilityState").String() == "visible" {
			wakeSync()
		}
		return nil
	})
	js.Global().Call("addEventListener", "visibilitychange", cb)
	js.Global().Call("addEventListener", "focus", cb)
	js.Global().Call("addEventListener", "online", js.FuncOf(func(js.Value, []js.Value) any {
		if eng, ok := ensureV2Engine(); ok {
			eng.NotifyOnline()
		}
		wakeV2Watch()
		requestV2Sync()
		return nil
	}))
	js.Global().Call("addEventListener", "offline", js.FuncOf(func(js.Value, []js.Value) any {
		if eng, ok := ensureV2Engine(); ok {
			eng.NotifyOffline()
			return nil
		}
		st := loadSyncStatus()
		if !syncstate.NormalizePhase(st.State).CanRoutineTransitionTo(syncstate.PhaseOffline) {
			return nil
		}
		st.State = string(syncstate.PhaseOffline)
		st.Pending = pendingSyncCount()
		setSyncStatus(st)
		return nil
	}))
}

// pushBlockedReason reports why this device must not send its local dataset right
// now, or "" when pushing is safe. Both cases protect the SERVER's copy from being
// overwritten by local data that isn't the user's real data — a hazard with teeth,
// because pushes are last-write-wins on a client-supplied timestamp, so a device
// holding demo data always wins against a device holding a year of real records.
//
//   - The seeded sample. A browser signing in for the first time boots the demo
//     dataset BEFORE it ever contacts the server. Nothing of the user's is lost by
//     never uploading it, and uploading it can destroy everything: sign in on a new
//     browser, have the pull fail or defer, touch anything, and the sample would go
//     up with time.Now() and win.
//   - A snapshot we could not read. State "locked" means the server holds an
//     encrypted dataset this device has no passcode for. It is still the account's
//     real data; overwriting it with whatever this device happens to hold, because
//     we could not decrypt it, is the worst possible response to that situation.
//
// Both clear themselves: personalising the sample drops the flag, and unlocking
// (or setting the matching passcode) re-pulls and clears "locked".
func pushBlockedReason() string { return pushBlockedReasonAllowing(false) }

// pushBlockedReasonAllowing is pushBlockedReason with one explicit exception:
// when allowLockedDifferent is true, a server copy locked with a DIFFERENT
// passcode does not block. That exception exists for exactly one caller —
// the user-confirmed "replace the server copy" action (SV0.1) — where
// overwriting a copy this device cannot read is the decision the user just
// made by name. The no-passcode "locked" state still blocks even there:
// with no passcode tried, "cannot read it" is not yet a fact, and the sample
// and foreign-dataset guards block unconditionally everywhere.
func pushBlockedReasonAllowing(allowLockedDifferent bool) string {
	if uistate.SampleActive() {
		return "local dataset is the seeded sample"
	}
	if hostedHydrationRequired() {
		return "account data must be loaded from the server first"
	}
	// The dataset loaded here belongs to a DIFFERENT account. Pushing it would
	// write one household's records over another's under a timestamp that looks
	// perfectly legitimate — which is exactly what happened on 2026-08-19. The
	// data is not touched; only the push stops, until a pull replaces it with
	// this account's own copy (which then claims it).
	if datasetIsForeign() {
		return "this device is holding another account's data"
	}
	switch loadSyncStatus().State {
	case "locked":
		return "server snapshot is encrypted and this device cannot read it"
	case syncStateLockedDifferentPasscode:
		if !allowLockedDifferent {
			return "server snapshot is locked with a different passcode"
		}
	}
	return ""
}

// settleSampleSyncStatus replaces a "syncing" or "synced" readout with the
// truth while this device holds the seeded sample: pushBlockedReason refuses to
// upload it, so a requested sync would otherwise appear to run forever.
func settleSampleSyncStatus() {
	if !uistate.SampleActive() {
		return
	}
	next, changed := syncstate.SettleSampleSync(syncstate.NormalizePhase(loadSyncStatus().State))
	if changed {
		setSyncStatus(syncStatus{State: string(next), Pending: pendingSyncCount()})
	}
}

// requireDatasetEncryption is the final policy check shared by every dataset
// sync path. The server must never receive plaintext, even for legacy queues.
func requireDatasetEncryption() bool {
	decision := syncstate.DecideEncryptedUpload(datasetEncryptionActive())
	if decision.Allowed {
		return true
	}
	message := decision.Message
	if legacyWorkspaceNeedsProtection() {
		message = uistate.T("migration.syncNeeded")
	}
	setSyncStatus(syncStatus{
		State:   string(decision.Status),
		Pending: pendingSyncCount(),
		Message: message,
	})
	return false
}

// yieldToBrowser hands the main thread back to JavaScript for one macrotask.
//
// Go on wasm is SINGLE-THREADED: `go func()` does not move work to another thread,
// because there isn't one. A goroutine runs on the same thread as the renderer,
// inside whatever JS callback the scheduler happened to be in, and only a BLOCKING
// operation returns control to the event loop. CPU-bound work — a SQLite import, a
// dataset export, JSON of any size — therefore freezes the page for exactly as long
// as it runs, no matter how many goroutines it is spread across.
//
// Blocking on a channel fed by setTimeout is the one portable way to say "let the
// browser breathe": the Go scheduler finds every goroutine parked, returns to JS,
// and the browser gets to paint a frame and — critically here — deliver the
// WebSocket open/message events that pending RPCs are waiting on. Without a yield
// between the dial and the heavy work that follows it, a sync can starve the very
// connection it is trying to use, then time out blaming the network.
//
// It yields to requestIdleCallback rather than setTimeout, because those two mean
// different things. setTimeout(0) says "run me in the next task", which can still be
// ahead of a frame the browser has already queued — so sync work resumes with a
// render pending behind it. requestIdleCallback says "run me when the browser has
// finished everything it wanted to do this frame, and has time left over". That is
// the scheduling contract this app needs: RENDERING WINS, always. Networking and the
// crypto/serialisation around it are background reconciliation, and no part of them
// is worth a dropped frame.
//
// The idleTimeout cap is the safety valve. A page under permanent load never goes
// idle, and without a deadline sync would simply stop happening rather than merely
// yielding — so after that long the callback runs regardless. It bounds the worst
// case at "sync is late", never "sync is dead".
//
// Not free: each call costs at least a frame. Use it between phases of long work,
// never inside a tight loop.
func yieldToBrowser() {
	done := make(chan struct{}, 1)
	var cb js.Func
	cb = js.FuncOf(func(js.Value, []js.Value) any {
		cb.Release()
		done <- struct{}{}
		return nil
	})
	if ric := js.Global().Get("requestIdleCallback"); !ric.IsUndefined() && ric.Type() == js.TypeFunction {
		js.Global().Call("requestIdleCallback", cb, map[string]any{"timeout": idleTimeoutMS})
	} else {
		// Safari and friends: one macrotask is the best available approximation.
		js.Global().Call("setTimeout", cb, 0)
	}
	<-done
}

// idleTimeoutMS bounds how long a yield will wait for a quiet frame before running
// anyway. Long enough that a busy burst — a page transition, a big list rendering —
// finishes first; short enough that a user who leaves the app under load still gets
// their data reconciled while they are looking at it.
const idleTimeoutMS = 1500

// wakeSync reconciles with the server after the page becomes usable again,
// collapsing the burst of events that means "the user came back".
//
// visibilitychange and focus both fire on a tab switch, and each previously ran a
// flush AND a pull — and every one of those dials its OWN WebSocket, because each
// sync function opens a connection and closes it again. A few tab switches
// therefore produced dozens of connections, all racing, all with 15-20s deadlines.
// That is how a server log ends up with 279 accepted connections and the client
// reports "WebSocket is closed before the connection is established": the sockets
// connect fine, but the main thread is too busy to process their open events before
// the dial contexts expire, and each expiry schedules more retries.
//
// The window only has to outlast the burst, not rate-limit real use: a genuine
// second visit a second later still reconciles.
func wakeSync() {
	if !backendSessionReady() {
		return
	}
	wakeMu.Lock()
	if time.Since(lastWakeAt) < wakeCoalesceWindow {
		wakeMu.Unlock()
		return
	}
	lastWakeAt = time.Now()
	wakeMu.Unlock()

	if hostedHydrationRequired() {
		if !hostedHydrationPullHeld() {
			pullActiveWorkspaceFromBackend(true)
		}
		return
	}
	wakeV2Watch()
	requestV2Sync()
}

// wakeCoalesceWindow is how long after one wake-up another is treated as the same
// event. Comfortably longer than the gap between visibilitychange and focus, far
// shorter than any interval a person would notice.
const wakeCoalesceWindow = 750 * time.Millisecond

var (
	wakeMu     sync.Mutex
	lastWakeAt time.Time
)

// pullInFlight guards against stacking pulls. Every trigger — a wake-up, a watch
// event, a sign-in, a boot — previously started its own goroutine and its own
// dial, even while an identical pull was already running. They all fetch the same
// workspace, so the extra ones cost a connection each and change nothing.
var (
	pullMu       sync.Mutex
	pullInFlight bool
)

func pushActiveWorkspaceToBackend(dataset []byte, updatedAt time.Time) {
	if syncApplyPaused {
		return
	}
	pr := uistate.LoadPrefs().Normalize()
	if !backendConnectionActive(pr) {
		return
	}
	if reason := pushBlockedReason(); reason != "" {
		if app := appstate.Default; app != nil {
			app.Log().Info("backend sync push skipped to protect the server copy", "reason", reason)
		}
		settleSampleSyncStatus()
		return
	}
	r := loadRegistry()
	w, ok := r.Active()
	if !ok {
		return
	}
	hash := datasetHash(dataset)
	meta := loadSyncMeta(w.ID)
	if meta.Hash == hash {
		return
	}
	// SV0.1: capture the scope NOW — workspace, owning account and the server
	// version this edit is based on. The flush pushes exactly these, never
	// re-reads them at send time, so a later workspace or account switch (in
	// this tab or another) cannot re-aim this snapshot.
	scope := syncstate.CaptureScope(w.ID, signedInUserID(), meta.Version)
	enqueueSyncMutation(queuedSyncMutation{
		UserID:          scope.OwnerUserID,
		WorkspaceID:     scope.WorkspaceID,
		Name:            w.Name,
		Color:           w.Color,
		Sort:            workspaceSort(r, w.ID),
		DeviceID:        syncDeviceID(),
		Dataset:         string(dataset),
		ClientUpdatedAt: updatedAt.UTC().Format(time.RFC3339Nano),
		Hash:            hash,
		BaseVersion:     scope.BaseVersion,
	})
	flushBackendSyncQueue()
}

// A pulled snapshot is only authoritative on this device after its protected
// checkpoint and sync bookmark commit together. Keep the record writer and
// queued pushes from publishing the in-memory import in that interval.
var syncApplyPaused bool

// ForcePushActiveWorkspace asks the user to keep this device's copy. It queues
// the dataset against the latest server version, so an intervening server write
// still produces a conflict instead of being overwritten silently.
//
// This is available before a conflict occurs, and the conflict recovery action
// uses the same version-checked path after the user confirms.
//
// The version check and destructive-write guard remain active. The explicit
// confirmation makes the user aware that their saved changes will be sent, but
// it does not authorize overwriting a server version they have not seen.
//
// What it does NOT bypass is pushBlockedReason, and that distinction is the
// whole safety of the feature. It has no business overruling the guards that
// say this device is not holding pushable data at all:
//
//   - the local dataset is the seeded sample, so sending it would write demo data
//     over a real household;
//   - the dataset belongs to a DIFFERENT ACCOUNT, which is the 2026-08-19
//     incident exactly, and a button that skipped it would reopen the bug
//     that release was written to close;
//   - the server's snapshot is encrypted and unreadable here. The sole
//     exception is ReplaceServerCopyWithThisDevice, where the snapshot was
//     tried with this device's passcode, could not be decrypted, and the user
//     confirmed the replacement by name — see pushBlockedReasonAllowing.
//
// A refusal is stated rather than silent: the user pressed a button that means
// "keep my copy", and nothing happening looks identical to a broken button.
func ForcePushActiveWorkspace() {
	uistate.ConfirmModalLabeled(
		"Keep this device's copy for the active workspace? CashFlux will check the current server version before sending.",
		"Keep my copy", true, func(ok bool) {
			if ok {
				queueActiveWorkspaceAtServerVersion(false)
			}
		})
}

// ReplaceServerCopyWithThisDevice is the way out of the
// syncStateLockedDifferentPasscode state (SV0.1): the server copy cannot be
// decrypted with the passcode this device knows, so the user may choose to
// replace it with this device's data. It is behind a named confirmation — the
// confirm button itself says "Replace the server copy" — and it is the ONLY
// Force path allowed besides ForcePushActiveWorkspace's explicit user
// action: no retry, rejection handler or device-ID comparison may force.
func ReplaceServerCopyWithThisDevice() {
	if loadSyncStatus().State != syncStateLockedDifferentPasscode {
		return
	}
	uistate.ConfirmModalLabeled(
		"The server copy is locked with a different passcode, so this device cannot read it. Replace the server copy with this device's data? The unreadable server copy will be overwritten and cannot be recovered here.",
		"Replace the server copy", true, func(ok bool) {
			if !ok {
				return
			}
			queueActiveWorkspaceAtServerVersion(true)
		})
}

// setSyncNewerAppStatus records the newer-app attention state with the single
// i18n copy shared across the Cloud hero and sync status chip.
func setSyncNewerAppStatus() {
	setSyncStatus(syncStatus{
		State:   string(syncstate.PhaseNewerApp),
		Pending: pendingSyncCount(),
		Message: uistate.T("cloud1.newerAppHint"),
	})
}

// remoteDatasetIsNewer inspects a server snapshot (decrypting first when
// encrypted and unlocked) and reports whether a newer version of CashFlux
// wrote it.
func remoteDatasetIsNewer(dataset []byte) bool {
	if len(dataset) == 0 {
		return false
	}
	plain := dataset
	if cryptobox.IsEnvelope(dataset) {
		if activePasscode == "" {
			return false
		}
		decrypted, err := decryptEnvelopeSync(dataset, activePasscode)
		if err != nil {
			return false
		}
		plain = decrypted
	}
	return store.Newer(plain)
}

func queueActiveWorkspaceAtServerVersion(force bool) {
	if syncApplyPaused {
		return
	}
	if loadSyncStatus().State == string(syncstate.PhaseNewerApp) {
		setSyncNewerAppStatus()
		return
	}
	pr := uistate.LoadPrefs().Normalize()
	if !backendConnectionActive(pr) {
		return
	}
	if reason := pushBlockedReasonAllowing(force); reason != "" {
		if app := appstate.Default; app != nil {
			app.Log().Warn("force push refused", "reason", reason)
		}
		setSyncStatus(syncStatus{State: "error", Message: uistate.T("sync.forceRefused", reason)})
		return
	}
	r := loadRegistry()
	w, ok := r.Active()
	if !ok {
		return
	}
	app := appstate.Default
	if app == nil {
		return
	}
	dataset, err := app.ExportJSONRedacted()
	if err != nil {
		setSyncStatus(syncStatus{State: "error", Message: customSyncErrorMessage(err, "could not read this device's data")})
		return
	}
	if !requireDatasetEncryption() {
		meta := loadSyncMeta(w.ID)
		scope := syncstate.CaptureScope(w.ID, signedInUserID(), meta.Version)
		enqueueSyncMutation(queuedSyncMutation{
			UserID: scope.OwnerUserID, WorkspaceID: scope.WorkspaceID,
			Name: w.Name, Color: w.Color, Sort: workspaceSort(r, w.ID),
			DeviceID: syncDeviceID(), Dataset: string(dataset),
			ClientUpdatedAt: time.Now().UTC().Format(time.RFC3339Nano),
			Hash:            datasetHash(dataset), Force: force, BaseVersion: scope.BaseVersion,
		})
		requireDatasetEncryption() // enqueueSyncMutation marks the queue as syncing
		return
	}
	// Clear the dedup hash as well as marking the item forced: the hash guard sits
	// in pushActiveWorkspaceToBackend, and a force whose bytes match this device's
	// last successful push would otherwise be dropped before it was ever queued.
	workspaceID, ownerUserID := w.ID, signedInUserID()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	go func() {
		defer cancel()
		var current backendrpc.GetWorkspaceResponse
		if err := invokeAuthed(ctx, pr, backendrpc.MethodSyncGetWorkspace,
			backendrpc.GetWorkspaceRequest{ID: workspaceID}, &current); err != nil {
			logSyncError("could not check server version before keeping local copy", err)
			setSyncStatus(syncStatus{State: "error", Message: customSyncErrorMessage(err, "could not check the server version"), AuthFailed: isAuthError(err)})
			return
		}
		if !syncstate.PushableEntry(syncstate.ScopedEntry{WorkspaceID: workspaceID, OwnerUserID: ownerUserID}, signedInUserID()) {
			return
		}
		if current.Found && remoteDatasetIsNewer(current.Dataset) {
			setSyncNewerAppStatus()
			return
		}
		latestRegistry := loadRegistry()
		active, ok := latestRegistry.Active()
		if !ok || active.ID != workspaceID {
			return
		}
		meta := loadSyncMeta(workspaceID)
		meta.Hash = ""
		meta.Version = 0
		if current.Found {
			meta.Version = current.Workspace.Version
		}
		saveSyncMeta(workspaceID, meta)
		if force {
			app.Log().Warn("confirmed replacement of unreadable server copy", "workspace", workspaceID, "device", syncDeviceID())
		}
		scope := syncstate.CaptureScope(workspaceID, ownerUserID, meta.Version)
		enqueueSyncMutation(queuedSyncMutation{
			UserID: scope.OwnerUserID, WorkspaceID: scope.WorkspaceID,
			Name: active.Name, Color: active.Color, Sort: workspaceSort(latestRegistry, workspaceID),
			DeviceID: syncDeviceID(), Dataset: string(dataset),
			ClientUpdatedAt: time.Now().UTC().Format(time.RFC3339Nano),
			Hash:            datasetHash(dataset), Force: force, BaseVersion: scope.BaseVersion,
		})
		flushBackendSyncQueue()
	}()
}

func requestBackendSyncNow() {
	if syncApplyPaused || !backendSessionReady() {
		return
	}
	if hostedHydrationRequired() {
		if !hostedHydrationPullHeld() {
			pullActiveWorkspaceFromBackend(true)
		}
		return
	}
	if eng, ok := ensureV2Engine(); ok {
		refreshRebindStatus()
		eng.NotifyOnline()
		wakeV2Watch()
		requestV2Sync()
		return
	}
	if app := appstate.Default; app != nil {
		if dataset, err := app.ExportJSONRedacted(); err == nil {
			pushActiveWorkspaceToBackend(dataset, time.Now().UTC())
		} else {
			logSyncError("backend sync export failed", err)
		}
	}
	flushBackendSyncQueue()
	pullActiveWorkspaceFromBackend(true)
}

// forceBackendResyncActiveWorkspace re-pushes the active workspace's current
// dataset even though its plaintext content is unchanged. It exists for the
// encryption-mode toggle: enabling/disabling the passcode lock changes the FORM the
// server should store (plaintext↔envelope) but not the plaintext hash, so the normal
// dedup guard in pushActiveWorkspaceToBackend would skip the push. Clearing the
// sync-meta hash forces the next push through; prepareBackendSyncDataset then
// (re)encrypts or (re)plaintexts per the now-current mode.
func forceBackendResyncActiveWorkspace() {
	if syncApplyPaused || !backendConnectionActive(uistate.LoadPrefs().Normalize()) {
		return
	}
	r := loadRegistry()
	w, ok := r.Active()
	if !ok {
		return
	}
	meta := loadSyncMeta(w.ID)
	meta.Hash = ""
	saveSyncMeta(w.ID, meta)
	app := appstate.Default
	if app == nil {
		return
	}
	if redacted, err := app.ExportJSONRedacted(); err == nil {
		pushActiveWorkspaceToBackend(redacted, time.Now().UTC())
	}
}

// forceBackendSeedActiveWorkspace is the empty-account variant of
// forceBackendResyncActiveWorkspace. Sync metadata lives on the device and a
// user can sign into a brand-new server account while that workspace still
// carries an UpdatedAt from a previous account. Once GetWorkspace has proved
// this account has no row, clear that stale server identity as well as the
// content hash so flushBackendSyncQueue performs its create-before-blobs seed
// path instead of sending artifact blobs to a workspace that does not exist.
func forceBackendSeedActiveWorkspace() {
	r := loadRegistry()
	w, ok := r.Active()
	if !ok {
		return
	}
	meta := loadSyncMeta(w.ID)
	meta.Hash = ""
	meta.UpdatedAt = ""
	meta.Version = 0
	saveSyncMeta(w.ID, meta)
	forceBackendResyncActiveWorkspace()
}

func flushBackendSyncQueue() {
	if syncApplyPaused || !backendSessionReady() {
		return
	}
	pr := uistate.LoadPrefs().Normalize()
	if !backendConnectionActive(pr) {
		return
	}
	if !requireDatasetEncryption() {
		return
	}
	// A hosted first-open may have an unreadable local checkpoint and an older
	// pending queue entry. Resolve the signed-in account's workspace and pull its
	// authoritative snapshot before sending anything from that queue.
	if hostedHydrationRequired() {
		return
	}
	go func() {
		yieldToBrowser() // rendering first: never start a push inside a frame
		defer timePhase("flush.total")()
		syncPushMu.Lock()
		defer syncPushMu.Unlock()
		if syncApplyPaused {
			return
		}
		// Only upload queue entries that have actually committed. The legacy
		// synchronous cache can also contain tentative, not-yet-durable edits.
		browserstore.Barrier()
		queue, queueErr := loadDurableSyncQueue()
		if queueErr != nil {
			setSyncStatus(syncStatus{State: "error", Message: uistate.T("sync.error")})
			if app := appstate.Default; app != nil {
				app.Log().Error("sync queue read failed", "err", queueErr)
			}
			return
		}
		if len(queue) == 0 {
			setSyncStatus(syncStatus{State: "synced", LastSyncedAt: time.Now().UTC().Format(time.RFC3339Nano)})
			settleSampleSyncStatus()
			return
		}
		// C696: refuse to start a push that cannot succeed. `workspace not
		// found` means the signed-in account does not own this workspace, and
		// no amount of retrying changes that — the old loop re-attempted it on
		// every tick, wake and watch event, which is why the settings page
		// could sit at "1 change waiting to upload" indefinitely with nothing
		// on either side about to change. The work is KEPT; what stops is the
		// pointless retry, replaced by a decision the user can act on.
		// An authoritative refusal (rebind) and an unresolved identity both
		// stop the queue — see uploadDecision. SV0.1 made the second one stop
		// too: while we cannot say who is signed in, nothing is pushable, and
		// the parked work is reported as waiting rather than sent on spec.
		switch uploadDecision() {
		case syncstate.UploadRebind:
			refreshRebindStatus()
			refreshParkedQueueStatus()
			return
		case syncstate.UploadSignIn:
			refreshParkedQueueStatus()
			return
		}
		// Push only what this account owns, by the scope captured at enqueue.
		// Another identity's stranded snapshot stays queued (parked) until
		// that account signs in again or the user rebinds it (C696, SV0.1).
		queue = pushableQueue(queue)
		if len(queue) == 0 {
			refreshParkedQueueStatus()
			return
		}
		setSyncStatus(syncStatus{State: "syncing", Pending: len(queue)})
		ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
		defer cancel()
		for _, item := range queue {
			if syncApplyPaused {
				return
			}
			maybeYield() // a queue of any length must not cost the user a click
			// Re-check the captured scope against the identity at SEND time
			// (SV0.1). The queue was filtered above, but an account switch in
			// another tab during a long flush must park the remaining entries
			// rather than send them under the new token.
			if !syncstate.PushableEntry(scopedEntry(item), signedInUserID()) {
				if app := appstate.Default; app != nil {
					app.Log().Warn("backend sync push parked: queued scope no longer matches the signed-in account",
						"workspace", item.WorkspaceID, "owner", item.UserID)
				}
				continue
			}
			// A first-ever push has to create the workspace row BEFORE any artifact
			// blob is uploaded. UploadBlob deliberately refuses a blob for a workspace
			// the caller doesn't own yet (storage attribution and cross-tenant read
			// scoping both hang off that check), and PutWorkspace is the only thing
			// that creates the row — so a dataset with attachments used to deadlock on
			// its very first sync: every blob rejected NotFound, the push abandoned
			// before PutWorkspace, and therefore the row that would have unblocked it
			// never written. This put carries no Dataset, so the server creates the row
			// and skips the snapshot write; the real push follows immediately below. It
			// runs only until this workspace has synced once.
			if meta := loadSyncMeta(item.WorkspaceID); strings.TrimSpace(meta.UpdatedAt) == "" && strings.TrimSpace(item.Name) != "" {
				var ensured backendrpc.PutWorkspaceResponse
				if err := invokeAuthed(ctx, pr, backendrpc.MethodSyncPutWorkspace, backendrpc.PutWorkspaceRequest{
					Workspace: backendrpc.Workspace{
						ID:       item.WorkspaceID,
						Name:     item.Name,
						Color:    item.Color,
						Sort:     item.Sort,
						DeviceID: item.DeviceID,
					},
					ClientUpdatedAt: item.ClientUpdatedAt,
				}, &ensured); err != nil {
					item.LastAttemptError = err.Error()
					upsertQueuedSyncMutation(item)
					setSyncStatus(syncStatus{State: "error", Pending: pendingSyncCount(), Message: customSyncErrorMessage(err, "sync failed"), AuthFailed: isAuthError(err)})
					logSyncError("backend workspace create failed", err)
					return
				}
				// Creating the row advances its version. The queued dataset was based
				// on version zero, but this client has now seen and owns the accepted
				// create. Rebase only on that exact response; another device can still
				// write between create and push, in which case the push must conflict.
				if ensured.Accepted {
					if ensured.Version < 1 {
						setSyncStatus(syncStatus{State: "error", Pending: pendingSyncCount(), Message: uistate.T("cloud1.missingVersion")})
						return
					}
					item.BaseVersion = ensured.Version
					if strings.TrimSpace(ensured.UpdatedAt) != "" {
						item.ClientUpdatedAt = ensured.UpdatedAt
					}
				}
			}
			// The connection is up; let the browser deliver its events and paint
			// before this goroutine spends the thread on import/encrypt/export.
			yieldToBrowser()
			app := appstate.Default
			if app == nil {
				setSyncStatus(syncStatus{State: "error", Pending: pendingSyncCount(), Message: uistate.T("cloud1.localDataUnavailable")})
				return
			}
			var resolveArtifact func(domain.Artifact) ([]byte, error)
			if scope, ok := currentV2Scope(); ok && scope.WorkspaceID == item.WorkspaceID && syncstate.PushableEntry(scopedEntry(item), scope.AccountID) {
				resolveArtifact = syncArtifactResolver(ctx, app, scope)
			}
			complete, err := app.CompleteArtifactSnapshotWithResolver([]byte(item.Dataset), resolveArtifact)
			if err != nil {
				item.LastAttemptError = err.Error()
				upsertQueuedSyncMutation(item)
				setSyncStatus(syncStatus{State: "error", Pending: pendingSyncCount(), Message: uistate.T("cloud1.localFileUnavailable")})
				logSyncError("backend artifact bytes unavailable", err)
				return
			}
			dataset, err := prepareBackendSyncDataset(ctx, pr.ServerURL, effectiveServerToken(pr), item.WorkspaceID, complete)
			if err != nil {
				item.LastAttemptError = err.Error()
				upsertQueuedSyncMutation(item)
				setSyncStatus(syncStatus{State: "error", Pending: pendingSyncCount(), Message: customSyncErrorMessage(err, "artifact blob upload failed"), AuthFailed: isAuthError(err)})
				logSyncError("backend artifact blob upload failed", err)
				return
			}
			// BaseVersion is the version THIS EDIT was based on, captured when
			// it was queued (SV0.1) — not whatever version sync meta holds at
			// send time. The server accepts while it still holds that version,
			// which is what removes the wall clock from the decision. Reading
			// meta here instead let an intervening pull silently re-base this
			// snapshot onto a version it never saw, turning a real conflict
			// into an accepted overwrite.
			base := item.BaseVersion
			var resp backendrpc.PutWorkspaceResponse
			err = pushWorkspaceRPC(ctx, pr, backendrpc.PutWorkspaceRequest{
				Workspace: backendrpc.Workspace{
					ID:       item.WorkspaceID,
					Name:     item.Name,
					Color:    item.Color,
					Sort:     item.Sort,
					DeviceID: item.DeviceID,
				},
				Dataset:         dataset,
				ClientUpdatedAt: item.ClientUpdatedAt,
				BaseVersion:     base,
				Force:           item.Force,
			}, &resp)
			if err != nil {
				item.LastAttemptError = err.Error()
				upsertQueuedSyncMutation(item)
				reason := customSyncErrorMessage(err, "sync failed")
				// A workspace this account cannot address is terminal for that
				// binding, not a transient failure. Say so once and stop, so the
				// user gets a decision instead of an indefinitely spinning queue.
				if syncstate.IsWorkspaceNotFound(reason) {
					setSyncStatus(syncStatus{State: syncStateRebind, Pending: pendingSyncCount(), Message: reason})
					logSyncError("backend sync push refused: workspace belongs to another account", err)
					return
				}
				setSyncStatus(syncStatus{State: "error", Pending: pendingSyncCount(), Message: reason, AuthFailed: isAuthError(err)})
				logSyncError("backend sync push failed", err)
				return
			}
			// Preserve both copies and retry the current client with a checked
			// server version. Never remove the queued edit or pull over the live
			// client merely because the server rejected an older version.
			if !resp.Accepted {
				if err := reconcileLegacyClientConflict(ctx, pr, item); err != nil {
					if errors.Is(err, syncengine.ErrNewerApp) {
						setSyncNewerAppStatus()
						return
					}
					setSyncStatus(syncStatus{State: "conflict", LegacyConflict: true, Pending: pendingSyncCount(), Message: err.Error()})
					logSyncError("client-first sync paused", err)
				}
				return
			}
			// Accepted: only now is it safe to drop the local mutation from the queue.
			if cryptobox.IsEnvelope(dataset) {
				lsSet(encryptedWorkspaceKeyFor(datasetServerIDForURL(pr.ServerURL), item.UserID, item.WorkspaceID), "true")
			}
			// Acknowledge against the entry's CAPTURED owner, not whoever is
			// signed in at ack time, so the ack can never clear a different
			// scope's entry (SV0.1); the bookmark is stamped for that owner too.
			removeQueuedSyncMutationFor(item.UserID, item.WorkspaceID, item.Hash)
			rebaseQueuedSuccessorAfterAck(item, resp.Version)
			if backup, ok := loadConflictBackup(item.WorkspaceID); ok && backup.Hash == item.Hash {
				clearConflictBackup(item.WorkspaceID)
			}
			previous := loadSyncMeta(item.WorkspaceID)
			next := syncMetaAfterAck(previous, syncMeta{UpdatedAt: resp.UpdatedAt, Version: resp.Version, Hash: item.Hash, Owner: item.UserID, Server: currentDatasetServerID()})
			saveSyncMeta(item.WorkspaceID, next)
			// The server took this dataset as this account's, which settles who
			// owns the copy on this device.
			if err := claimDatasetForCurrentUser(); err != nil {
				setSyncStatus(syncStatus{State: "error", Pending: pendingSyncCount(), Message: uistate.T("cloud1.ownerSaveFailed")})
				logSyncError("save accepted dataset owner failed", err)
				return
			}
			// The server took it — the one moment worth announcing in the top bar.
			// Deliberately NOT the setSyncStatus below, which also fires for a flush
			// that found an empty queue and uploaded nothing.
			noteSyncActivity()
		}
		setSyncStatus(syncStatus{State: "synced", Pending: pendingSyncCount(), LastSyncedAt: time.Now().UTC().Format(time.RFC3339Nano)})
	}()
}

// watchMu guards watchCancel, the cancel func for the single live watch loop.
// A cancelable, restartable watch is what makes runtime pref changes take effect
// without a full page reload: toggling the backend off cancels the loop, and
// changing the server URL/token restarts it against the new endpoint.
var (
	watchMu     sync.Mutex
	watchCancel context.CancelFunc
)

// startBackendWatch (re)starts the workspace watch loop. It cancels any prior
// loop first so there is never more than one, and starts a fresh one only when
// the backend is active — so it doubles as the restart primitive after a pref
// change. Safe to call repeatedly.
func startBackendWatch() {
	if !backendSessionReady() {
		return
	}
	watchMu.Lock()
	defer watchMu.Unlock()
	if watchCancel != nil {
		watchCancel()
		watchCancel = nil
	}
	if !backendConnectionActive(uistate.LoadPrefs().Normalize()) {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	watchCancel = cancel
	go runBackendWatch(ctx)
}

// stopBackendWatch cancels the live watch loop (if any), tearing down its stream
// and connection promptly (the loop's ctx-bound RecvMsg unblocks on cancel).
func stopBackendWatch() {
	stopV2Watch()
	cancelV2Retry()
	watchMu.Lock()
	defer watchMu.Unlock()
	if watchCancel != nil {
		watchCancel()
		watchCancel = nil
	}
}

func restartBackendSync() {
	if !backendConnectionActive(uistate.LoadPrefs().Normalize()) {
		stopBackendWatch()
		dropSharedConn()
		return
	}
	wireSyncLifecycleListeners()
	if signedInUserID() != "" {
		resumeBackendSync()
		return
	}
	// A sign-in made while sync was off (an access code) reloads into a boot that
	// skips sync, so nobody has asked who this session is. Switching sync on has
	// to ask first, or every queued upload stays parked until the next reload.
	go func() {
		pr := uistate.LoadPrefs().Normalize()
		if !adoptIdentityForSync(pr.ServerURL, effectiveServerToken(pr)) {
			return
		}
		resumeBackendSync()
		requestBackendSyncNow()
		flushBackendSyncQueue()
	}()
}

// resumeBackendSync starts the live watches and pulls the account's workspaces.
// The caller has already established which account the session belongs to.
func resumeBackendSync() {
	// Somebody switched sync on or chose another server, so the troubles of before do not count.
	v2WatchPace.Works()
	backendWatchPace.Works()
	startV2Watch()
	startBackendWatch()
	mergeRemoteWorkspaces(func() { pullActiveWorkspaceFromBackend(true) })
}

// runBackendWatch is the watch loop body: it dials the bridge, subscribes, and
// reads live events until cancelled, reconnecting with capped backoff+jitter. It
// re-reads prefs each iteration and binds every RPC to ctx, so a pref change
// (via restartBackendSync) or a disable takes effect immediately rather than at
// the next page reload.
func runBackendWatch(ctx context.Context) {
	// firstConnect skips the reconcile pull on the very first successful
	// subscribe, because startBackendSync already pulled at boot — only
	// RE-connects need to reconcile the gap.
	firstConnect := true
	for {
		if !waitForWatch(ctx, &backendWatchPace, nil) {
			return
		}
		// Re-read prefs each iteration so a runtime URL/token change is picked up on
		// the next (re)connect, and a disable exits the loop.
		pr := uistate.LoadPrefs().Normalize()
		if !backendConnectionActive(pr) {
			return
		}
		stream, err := openWatchStream(ctx, pr.ServerURL, effectiveServerToken(pr),
			backendrpc.MethodSyncWatchWorkspaces, backendrpc.WatchWorkspacesRequest{IncludeDeleted: true})
		if err == nil {
			// Reconcile on every RE-subscribe: the server streams only FUTURE
			// events and silently drops on a full send buffer, so a client that
			// was briefly disconnected (or whose buffer overflowed) would miss
			// other devices' changes with no signal. Pulling the active workspace
			// now closes that gap — the push stream alone is best-effort.
			if !firstConnect {
				pullActiveWorkspaceFromBackend(true)
			}
			firstConnect = false
			healthy := time.AfterFunc(watchHealthyAfter, func() { watchWorks(&backendWatchPace) })
			err = readBackendWatch(stream)
			healthy.Stop()
		} else {
			logSyncError("backend sync watch failed", err)
		}
		if ctx.Err() != nil {
			return // ended on purpose, which is no failure
		}
		watchEnded(ctx, pr, &backendWatchPace, err)
	}
}

// readBackendWatch reads live workspace events until the stream ends, pulling the
// active workspace whenever another device changes it. It returns why the stream ended.
func readBackendWatch(stream *rpcworker.Stream) error {
	for {
		var event backendrpc.WatchWorkspacesResponse
		if err := stream.Recv(&event); err != nil {
			logSyncError("backend sync watch closed", err)
			return err
		}
		watchWorks(&backendWatchPace)
		if strings.TrimSpace(event.Workspace.ID) == "" || event.Workspace.DeviceID == syncDeviceID() {
			continue
		}
		r := loadRegistry()
		active, ok := r.Active()
		if ok && active.ID == event.Workspace.ID {
			pullActiveWorkspaceFromBackend(true)
		}
	}
}

// mergeRemoteWorkspaces adds any workspace this account owns on the server that
// this device has never heard of. Without it a device signing in fresh hydrates
// exactly ONE workspace — pullActiveWorkspaceFromBackend is singular, and nothing
// in the client had ever called ListWorkspaces — so a household with three
// workspaces silently became a household with one on every new browser.
//
// It only touches the REGISTRY, never the active dataset: each added workspace
// gets an explicitly empty bundle, so switching to it boots a clean slate that
// the boot-time pull then fills from the server. (An empty bundle rather than no
// bundle for the same reason createWorkspace does it: a missing dataset key makes
// boot seed the demo sample, which would look like a clone of whatever workspace
// the user just came from.)
// mergedRemoteWorkspaces ensures the workspace-list reconciliation runs at most
// once per page load. It answers "does this account own workspaces this device has
// never heard of?", which cannot change without either a sign-in or a reload — and
// it costs a dial, so running it on every restartBackendSync (a toggle, a URL
// change, a sign-in) added a connection to an already-crowded burst for an answer
// that had not changed.
var mergedRemoteWorkspaces bool

// mergingRemoteWorkspaces is the in-flight half of that guard. Now that the
// latch above is only set once the list SUCCEEDS, the latch alone no longer
// keeps two overlapping calls (boot and a sign-in landing together) from both
// dialling; this does.
var mergingRemoteWorkspaces bool

// listRemoteWorkspaces is the hosted bootstrap RPC seam. The production path
// uses the services worker; wasm tests replace it with a deterministic fake.
var hostedBootstrapWorkspaceListRPC = func(ctx context.Context, pr prefs.Prefs, out *backendrpc.ListWorkspacesResponse) error {
	return invokeAuthed(ctx, pr, backendrpc.MethodSyncListWorkspaces, backendrpc.ListWorkspacesRequest{}, out)
}

var remoteWorkspaceListTimeout = 15 * time.Second

// mergeRemoteWorkspaces reconciles the account's remote workspaces into this
// device's registry, then runs done — which is how the caller sequences the pull
// AFTER the reconciliation rather than racing it. done runs exactly once on
// every exit path, including the guarded no-op and every error, because a caller
// that never gets its callback would simply never pull.
//
// It does not run done when it has decided to ADOPT a remote workspace: that
// path reloads the page, and the reload's own boot does the pull.
func mergeRemoteWorkspaces(done func()) {
	finish := func() {
		if done != nil {
			done()
		}
	}
	pr := uistate.LoadPrefs().Normalize()
	if !backendConnectionActive(pr) || mergedRemoteWorkspaces || mergingRemoteWorkspaces {
		finish()
		return
	}
	mergingRemoteWorkspaces = true
	go func() {
		defer func() { mergingRemoteWorkspaces = false }()
		ctx, cancel := context.WithTimeout(context.Background(), remoteWorkspaceListTimeout)
		defer cancel()
		var resp backendrpc.ListWorkspacesResponse
		if err := hostedBootstrapWorkspaceListRPC(ctx, pr, &resp); err != nil {
			logSyncError("backend workspace list failed", err)
			if hostedHydrationRequired() {
				markHostedHydrationWorkspaceListError(customSyncErrorMessage(err, uistate.T("hostedFirstOpen.checkFailed")))
				return
			}
			finish()
			return
		}
		// Latched only on SUCCESS. Latching before the call meant a list that
		// failed — which is the ordinary shape of boot on a page that is not
		// signed in yet — permanently disabled reconciliation, so the sign-in
		// that followed moments later never got the one pass that decides which
		// workspace to open. The failure is the case that most needs a retry.
		mergedRemoteWorkspaces = true
		if hostedHydrationRequired() && !hasLiveRemoteWorkspace(resp.Workspaces) {
			markHostedHydrationEmptyAccount()
			return
		}
		r := loadRegistry()
		added := 0
		for _, w := range resp.Workspaces {
			id := strings.TrimSpace(w.ID)
			if id == "" || w.Deleted || r.Has(id) {
				continue
			}
			name := strings.TrimSpace(w.Name)
			if name == "" {
				name = id
			}
			r = r.Add(id, name)
			if strings.TrimSpace(w.Color) != "" {
				r = r.SetColor(id, w.Color)
			} else {
				r = r.SetColor(id, paletteColor(len(r.Workspaces)))
			}
			if data, err := store.Export(store.EmptyDataset()); err == nil {
				saveBlob(id, map[string]string{datasetStoreKey: string(data)})
			}
			added++
		}
		if added > 0 {
			saveRegistry(r)
			uistate.PostNotice(uistate.T("sync.workspacesAdded", added), false)
			if app := appstate.Default; app != nil {
				app.Log().Info("backend sync added remote workspaces to this device", "count", added)
			}
		}
		// Merging the account's workspaces into the switcher is not the same as
		// OPENING one. A browser signing in for the first time is sitting on its
		// own local workspace, whose id the account has never heard of — so the
		// pull that follows finds nothing, seeds this empty workspace to the
		// server as a brand new one, and leaves the person looking at an empty
		// app with their real records filed behind the workspace switcher they
		// have no reason to open. That reads exactly like "sync did not bring my
		// data down", and it litters the account with junk workspaces besides.
		if adoptRemoteWorkspaceIfUntouched(resp.Workspaces) {
			return // the switch reloads the page; boot pulls the adopted workspace
		}
		finish()
	}()
}

func hasLiveRemoteWorkspace(workspaces []backendrpc.Workspace) bool {
	for _, workspace := range workspaces {
		if strings.TrimSpace(workspace.ID) != "" && !workspace.Deleted {
			return true
		}
	}
	return false
}

// adoptRemoteWorkspaceIfUntouched opens one of the account's own workspaces when
// the one this device currently has open is demonstrably not the user's work.
// Reports whether it switched (which reloads the page).
//
// Every condition below is a guard against destroying something. The local
// workspace must never have synced, must hold no data the user typed, and must
// be unknown to the account — under those three there is provably nothing on
// this device to lose, because the only thing being replaced is an empty or
// sample workspace the app itself invented.
func adoptRemoteWorkspaceIfUntouched(remote []backendrpc.Workspace) bool {
	r := loadRegistry()
	active, ok := r.Active()
	if !ok {
		return false
	}
	// Has synced before: this device and the account have a history, and which
	// workspace is open is a decision that was already made.
	hasSynced := strings.TrimSpace(loadSyncMeta(active.ID).UpdatedAt) != ""
	// Holds the user's own records. The seeded demo does not count — it is what
	// the app invented, not what the user typed — which is the same distinction
	// pullActiveWorkspaceFromBackend draws before applying a remote snapshot.
	hasUserData := hadLocalDataset && !uistate.SampleActive()
	candidates := make([]syncstate.RemoteWorkspace, 0, len(remote))
	for _, w := range remote {
		candidates = append(candidates, syncstate.RemoteWorkspace{
			ID: w.ID, UpdatedAt: w.UpdatedAt, Deleted: w.Deleted,
		})
	}
	target := syncstate.AdoptTarget(active.ID, hasSynced, hasUserData, candidates)
	if target == "" {
		return false
	}
	if !loadRegistry().Has(target) {
		return false // the merge above should have added it; never switch to a workspace that is not there
	}
	if app := appstate.Default; app != nil {
		app.Log().Info("backend sync opened the account's workspace on this device",
			"from", active.ID, "to", target)
	}
	switchWorkspace(target)
	return true
}

func pullActiveWorkspaceFromBackend(reloadOnApply bool) {
	if lockIncomingPaused || hostedHydrationPullHeld() {
		return
	}
	if hostedHydrationRequired() && mergingRemoteWorkspaces && !mergedRemoteWorkspaces {
		// A reconnect may arrive while ListWorkspaces is still locating the
		// account's workspace. Its completion callback owns the first pull;
		// asking for this install's "default" now would race remote adoption.
		return
	}
	if !backendSessionReady() {
		markHostedHydrationError("CashFlux could not verify your session. Retry after signing in.")
		return
	}
	pr := uistate.LoadPrefs().Normalize()
	if !backendConnectionActive(pr) {
		markHostedHydrationError("CashFlux is not connected to your server. Check your connection and retry.")
		return
	}
	r := loadRegistry()
	w, ok := r.Active()
	if !ok {
		markHostedHydrationError("CashFlux could not find the workspace to open. Reload this page and retry.")
		return
	}
	requestedOwner := signedInUserID()
	pullWorkspaceID := w.ID
	pullMu.Lock()
	if pullInFlight {
		pullMu.Unlock()
		return // an identical pull is already running; a second one changes nothing
	}
	pullInFlight = true
	pullMu.Unlock()
	markHostedHydrationLoading()

	go func() {
		repeat := false
		defer func() {
			pullMu.Lock()
			pullInFlight = false
			pullMu.Unlock()
			if repeat {
				pullActiveWorkspaceFromBackend(reloadOnApply)
			}
		}()
		yieldToBrowser() // rendering first: never dial from inside a frame
		defer timePhase("pull.total")()
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		var resp backendrpc.GetWorkspaceResponse
		pullRPC := hostedPullWorkspaceRPC
		if pullRPC == nil {
			pullRPC = func(ctx context.Context, pr prefs.Prefs, req backendrpc.GetWorkspaceRequest, resp *backendrpc.GetWorkspaceResponse) error {
				return invokeAuthed(ctx, pr, backendrpc.MethodSyncGetWorkspace, req, resp)
			}
		}
		err := pullRPC(ctx, pr, backendrpc.GetWorkspaceRequest{ID: w.ID}, &resp)
		if err != nil {
			logSyncError("backend sync pull failed", err)
			setSyncStatus(syncStatus{State: "error", Pending: pendingSyncCount(), Message: customSyncErrorMessage(err, "pull failed"), AuthFailed: isAuthError(err)})
			markHostedHydrationError(customSyncErrorMessage(err, "CashFlux could not load your server data."))
			return
		}
		pulledWorkspaceID := w.ID
		if strings.TrimSpace(resp.Workspace.ID) != "" {
			pulledWorkspaceID = resp.Workspace.ID
		}
		if allowed, reason := syncstate.CheckPullScope(pulledWorkspaceID, activeWorkspaceID(), requestedOwner, signedInUserID()); !allowed {
			if app := appstate.Default; app != nil {
				app.Log().Warn("backend sync pull discarded because its scope changed", "reason", reason,
					"pulledWorkspace", pulledWorkspaceID, "activeWorkspace", activeWorkspaceID(),
					"requestedOwner", requestedOwner, "signedInOwner", signedInUserID())
			}
			markHostedHydrationReady()
			repeat = syncstate.PullWorthRepeating(requestedOwner, signedInUserID())
			return
		}
		if !resp.Found || len(resp.Dataset) == 0 {
			if hostedHydrationRequired() {
				// A hosted first-open must wait for the person's start/import
				// choice. Reconnects must neither hide that choice nor seed an
				// invented workspace while existing data is still being located.
				markHostedHydrationEmptyAccount()
				return
			}
			// The server holds no snapshot for this workspace at all — the shape of a
			// freshly activated device against an empty account. Seed it with what
			// this device already has instead of waiting for the user's next edit to
			// trigger the very first upload: without this, a device that signs in and
			// then only READS its data sits on "Synced" indefinitely while the server
			// stays empty, which reads as sync being broken. Safe by construction —
			// there is nothing on the server to lose an LWW race against.
			markHostedHydrationReady()
			if pulledWorkspaceID != pullWorkspaceID || activeWorkspaceID() != pullWorkspaceID || requestedOwner != signedInUserID() {
				return
			}
			forceBackendSeedActiveWorkspace()
			return
		}
		// Same reason as the push path: hydrating decrypts, downloads blobs and
		// imports into SQLite, all of it CPU on the renderer's thread.
		yieldToBrowser()
		payload := resp.Dataset
		// A device with App Lock never imports an unprotected copy. A device
		// without it may: accounts that synced before encryption was required
		// still hold a legacy plaintext snapshot, and refusing it locks the owner
		// out of their own data. Uploads stay encrypted-only (SEC6), so the first
		// App Lock setup replaces that legacy copy with an encrypted one.
		isEnv := cryptobox.IsEnvelope(payload)
		if (loadAppLock().Active() || serverWorkspaceWasEncrypted(w.ID)) && !isEnv {
			message := "The server returned an unprotected copy. CashFlux did not load it."
			setSyncStatus(syncStatus{State: "error", Pending: pendingSyncCount(), Message: message})
			markHostedHydrationError(message)
			return
		}
		if isEnv {
			rememberServerWorkspaceEncrypted(w.ID)
		}
		if isEnv && activePasscode != "" {
			decrypted, decryptErr := decryptEnvelopeSync(payload, activePasscode)
			if decryptErr != nil {
				if app := appstate.Default; app != nil {
					app.Log().Warn("backend snapshot could not be decrypted with this device's passcode", "workspace", w.ID, "err", decryptErr)
				}
				setSyncStatus(syncStatus{State: syncStateLockedDifferentPasscode, Pending: pendingSyncCount(), Message: lockedDifferentPasscodeMessage})
				markHostedHydrationLocked(resp.Dataset, "")
				return
			}
			payload = decrypted
		}
		dataset, err := hydrateBackendSyncDataset(ctx, pr.ServerURL, effectiveServerToken(pr), w.ID, payload)
		if errors.Is(err, errSyncDatasetLocked) {
			// The snapshot is encrypted and the app is locked. Don't apply or drop it —
			// the server keeps it, and onAppUnlocked re-pulls once the passcode is known.
			setSyncStatus(syncStatus{State: "locked", Pending: pendingSyncCount(), Message: "unlock to sync encrypted data"})
			markHostedHydrationLocked(resp.Dataset, "")
			return
		}
		if errors.Is(err, syncengine.ErrNewerApp) {
			setSyncNewerAppStatus()
			markHostedHydrationError(uistate.T("cloud1.newerAppHint"))
			return
		}
		if err != nil {
			logSyncError("backend artifact blob download failed", err)
			setSyncStatus(syncStatus{State: "error", Pending: pendingSyncCount(), Message: customSyncErrorMessage(err, "artifact blob download failed"), AuthFailed: isAuthError(err)})
			markHostedHydrationError(customSyncErrorMessage(err, "CashFlux could not decrypt or download your server data."))
			return
		}
		if allowed, reason := syncstate.CheckPullScope(pulledWorkspaceID, activeWorkspaceID(), requestedOwner, signedInUserID()); !allowed {
			if app := appstate.Default; app != nil {
				app.Log().Warn("hydrated backend snapshot discarded because its scope changed", "reason", reason,
					"pulledWorkspace", pulledWorkspaceID, "activeWorkspace", activeWorkspaceID(),
					"requestedOwner", requestedOwner, "signedInOwner", signedInUserID())
			}
			markHostedHydrationReady()
			return
		}
		// Capture the base cursor before ShouldApplyRemote / foreign-dataset checks so any edit
		// made after the decision causes importRemoteDatasetAt to return store.ErrStaleCommit.
		var (
			baseCursor uint64
			hasBase    bool
		)
		if app := appstate.Default; app != nil {
			if pt, cErr := app.CursorPoint(); cErr == nil {
				baseCursor, hasBase = pt.Cursor, true
			}
		}
		meta := loadSyncMeta(w.ID)
		localUpdatedAt, hasLocalMeta := parseSyncMetaTime(meta)
		remoteUpdatedAt, err := time.Parse(time.RFC3339Nano, resp.Workspace.UpdatedAt)
		if err != nil {
			logSyncError("backend sync timestamp parse failed", err)
			markHostedHydrationError("CashFlux received an invalid server-data timestamp.")
			return
		}
		// The seeded demo is not "local data" for the purposes of this decision. Once
		// it has been autosaved, hadLocalDataset is true, and a device that has never
		// synced has no local meta either — the combination ShouldApplyRemote reads as
		// "unsynced local work, keep it" and refuses the remote snapshot. On a browser
		// signing in for the first time that means it sits on demo data forever while
		// the account's real records wait on the server. There is nothing to protect:
		// sample data is what the app invented, not what the user typed.
		// A foreign dataset is NOT "unsynced local work to protect". Treating it
		// as such is what let an inherited copy beat the arriving account's server
		// snapshot on timestamp and survive to be pushed back. It is parked first,
		// so nothing is destroyed by being overruled.
		localIsUsers := hadLocalDataset && !uistate.SampleActive()
		if datasetIsForeign() {
			if err := stashForeignDataset(); err != nil {
				logSyncError("previous account's dataset could not be preserved", err)
				message := "CashFlux could not keep the previous account's saved changes. Download or recover that copy before replacing it."
				setSyncStatus(syncStatus{State: "error", Message: message})
				markHostedHydrationError(message)
				return
			}
			localIsUsers = false
		}
		// An established household on this device is authoritative. A newer
		// legacy server timestamp must not replace it; resolve any divergence
		// through the same preserved, version-checked client-first path.
		if localIsUsers {
			if !cryptobox.IsEnvelope(resp.Dataset) && !datasetEncryptionActive() {
				meta.LegacyPlaintext, meta.Server = true, currentDatasetServerID()
				saveSyncMeta(w.ID, meta)
				if hostedHydrationRequired() || hostedDocument() {
					markHostedLegacyProtection()
				} else {
					requireDatasetEncryption()
				}
				return
			}
			markHostedHydrationReady()
			if pendingSyncCount() > 0 {
				flushBackendSyncQueue()
			} else if meta.Version != resp.Workspace.Version {
				item := queuedSyncMutation{UserID: requestedOwner, WorkspaceID: w.ID, Name: w.Name, Color: w.Color, Sort: workspaceSort(r, w.ID), DeviceID: syncDeviceID()}
				observedVersion := resp.Workspace.Version
				go func() {
					syncPushMu.Lock()
					defer syncPushMu.Unlock()
					if pendingSyncCount() > 0 {
						flushBackendSyncQueue()
						return
					}
					if observedVersion > 0 && loadSyncMeta(w.ID).Version >= observedVersion {
						return
					}
					ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
					defer cancel()
					// Another device can publish an identical snapshot at a newer
					// version. Acknowledge it without republishing, otherwise two
					// authoritative clients can endlessly trigger each other.
					scope, valid := currentV2Scope()
					app := appstate.Default
					owner := datasetOwner()
					if !valid || app == nil || scope.WorkspaceID != w.ID || owner.ServerID != scope.ServerID || owner.UserID != scope.AccountID || tabSuperseded() {
						setSyncStatus(syncStatus{State: "conflict", LegacyConflict: true, Pending: pendingSyncCount(), Message: uistate.T("sync.clientOwnerUnverified")})
						return
					}
					local, pt, compareErr := app.ExportRedactedWithCursor()
					var matches bool
					if compareErr == nil {
						matches, compareErr = syncSnapshotsEquivalent(ctx, app, scope, local, dataset)
					}
					current, stillValid := currentV2Scope()
					if compareErr == nil && (!stillValid || !current.Same(scope) || appstate.Default != app || app.CursorMoved(pt) || tabSuperseded()) {
						compareErr = errors.New("client data changed while comparing copies; retry with the latest data")
					}
					if compareErr != nil {
						setSyncStatus(syncStatus{State: "conflict", LegacyConflict: true, Pending: pendingSyncCount(), Message: compareErr.Error()})
						logSyncError("client-first comparison paused", compareErr)
						return
					}
					if pendingSyncCount() > 0 {
						flushBackendSyncQueue()
						return
					}
					if matches {
						currentMeta := loadSyncMeta(w.ID)
						currentMeta.Version, currentMeta.UpdatedAt, currentMeta.Hash = observedVersion, resp.Workspace.UpdatedAt, datasetHash(local)
						currentMeta.Owner, currentMeta.Server = scope.AccountID, scope.ServerID
						saveSyncMeta(w.ID, currentMeta)
						noteSyncActivity()
						return
					}
					if err := reconcileLegacyClientConflict(ctx, pr, item); err != nil {
						if errors.Is(err, syncengine.ErrNewerApp) {
							setSyncNewerAppStatus()
							return
						}
						setSyncStatus(syncStatus{State: "conflict", LegacyConflict: true, Pending: pendingSyncCount(), Message: err.Error()})
						logSyncError("client-first sync paused", err)
					}
				}()
			} else if app := appstate.Default; app != nil {
				// A missing queue must not strand edits when the server still has
				// the version this client last saw. Normal enqueue retains scope
				// and makes the server's compare-and-swap the final guard.
				if local, err := app.ExportJSONRedacted(); err == nil && datasetHash(local) != meta.Hash {
					pushActiveWorkspaceToBackend(local, time.Now().UTC())
				}
			}
			requestV2Sync()
			return
		}
		if !syncstate.ShouldApplyRemote(localUpdatedAt, hasLocalMeta, localIsUsers, remoteUpdatedAt, true) {
			if !cryptobox.IsEnvelope(resp.Dataset) && !datasetEncryptionActive() {
				// Remember the migration requirement without rebasing unsynced
				// local work onto a version it has never imported.
				meta.LegacyPlaintext, meta.Server = true, currentDatasetServerID()
				saveSyncMeta(w.ID, meta)
				if hostedHydrationRequired() || hostedDocument() {
					markHostedLegacyProtection()
				} else {
					requireDatasetEncryption()
				}
			} else {
				markHostedHydrationReady()
				requestV2Sync()
			}
			return
		}
		app := appstate.Default
		if app == nil {
			markHostedHydrationError("CashFlux could not open its local data store.")
			return
		}
		if lockIncomingPaused {
			return
		}
		if !hasBase {
			markHostedHydrationError("CashFlux could not read its local data store.")
			return
		}
		syncApplyPaused = true
		committedPushJob++
		localDataset, appliedCursor, appliedRev, err := importRemoteDatasetAt(app, dataset, baseCursor)
		if err != nil {
			syncApplyPaused = false
			if errors.Is(err, syncengine.ErrLocalWaiting) {
				return
			}
			logSyncError("backend sync import failed", err)
			if errors.Is(err, store.ErrStaleCommit) {
				setSyncStatus(syncStatus{State: "error", Message: uistate.T("sync.localChangedDuringLoad")})
				return
			}
			markHostedHydrationError("CashFlux could not import your server data.")
			return
		}
		if allowed, reason := syncstate.CheckPullScope(pulledWorkspaceID, activeWorkspaceID(), requestedOwner, signedInUserID()); !allowed {
			syncApplyPaused = false
			if app := appstate.Default; app != nil {
				app.Log().Warn("backend snapshot import abandoned because its scope changed", "reason", reason,
					"pulledWorkspace", pulledWorkspaceID, "activeWorkspace", activeWorkspaceID(),
					"requestedOwner", requestedOwner, "signedInOwner", signedInUserID())
			}
			markHostedHydrationReady()
			return
		}
		// What just replaced the local dataset is the account's real data, so the
		// "you're viewing sample data" banner — and the "Start fresh" button sitting
		// next to it — must not survive the hydrate. Nothing else in the sync path
		// cleared this flag, so a freshly signed-in browser showed a wipe affordance
		// over freshly arrived real records.
		uistate.SetSampleActive(false)
		// Hash the durable local form, which retains this browser's connection.
		// The shared server form deliberately omits those device-only fields.
		meta = syncMeta{UpdatedAt: resp.Workspace.UpdatedAt, Version: resp.Workspace.Version, Hash: datasetHash(localDataset), Owner: requestedOwner}
		meta.LegacyPlaintext = !cryptobox.IsEnvelope(resp.Dataset)
		meta.Server = datasetServerIDForURL(pr.ServerURL)
		if hostedHydrationRequired() || (hostedDocument() && meta.LegacyPlaintext && !datasetEncryptionActive()) {
			// The financial shell is still unmounted. Persist the authoritative
			// snapshot first, then release the hosted gate without a reload so the
			// user's just-entered App Lock passcode remains in memory.
			markHostedHydrationApplying()
			done := func() {
				markHostedHydrationReady()
				requestV2Sync()
			}
			if meta.LegacyPlaintext && !datasetEncryptionActive() {
				done = markHostedLegacyProtection
			}
			saveSyncedDatasetAtThen(w.ID, localDataset, meta, appliedCursor, appliedRev, true, func(bool) { done() })
			return
		}
		// Live in-place apply: persist the dataset and sync metadata together,
		// then bump data revision so all open views refresh smoothly without
		// reloading the browser or discarding UI state.
		saveSyncedDatasetAtThen(w.ID, localDataset, meta, appliedCursor, appliedRev, true, func(bool) {
			uistate.BumpDataRevision()
			requestV2Sync()
		})
	}()
}

// hostedPullWorkspaceRPC is the read side of workspace hydration. Keeping this
// boundary injectable lets wasm tests verify hosted first-open behavior without
// opening a real services-worker connection.
var hostedPullWorkspaceRPC func(context.Context, prefs.Prefs, backendrpc.GetWorkspaceRequest, *backendrpc.GetWorkspaceResponse) error

// hostedPushWorkspaceRPC keeps the real queue/encryption/CAS path in migration
// tests, replacing only the network boundary.
var hostedPushWorkspaceRPC func(context.Context, prefs.Prefs, backendrpc.PutWorkspaceRequest, *backendrpc.PutWorkspaceResponse) error

func pushWorkspaceRPC(ctx context.Context, pr prefs.Prefs, req backendrpc.PutWorkspaceRequest, resp *backendrpc.PutWorkspaceResponse) error {
	if hostedPushWorkspaceRPC != nil {
		return hostedPushWorkspaceRPC(ctx, pr, req, resp)
	}
	return invokeAuthed(ctx, pr, backendrpc.MethodSyncPutWorkspace, req, resp)
}

func workspaceSort(r workspace.Registry, id string) int {
	for i, w := range r.Workspaces {
		if w.ID == id {
			return i
		}
	}
	return 0
}

func datasetHash(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func syncMetaKey(workspaceID string) string { return syncMetaPrefix + workspaceID }

// loadSyncMeta returns this account's sync bookmark for a workspace.
//
// A bookmark belonging to a DIFFERENT account reads as absent rather than being
// deleted: it is still the truth about that account's last exchange with the
// server, and it becomes correct again the moment they sign back in.
func loadSyncMeta(workspaceID string) syncMeta {
	var meta syncMeta
	if raw := lsGet(syncMetaKey(workspaceID)); raw != "" {
		_ = json.Unmarshal([]byte(raw), &meta)
	}
	if syncstate.DatasetForeign(meta.Owner, signedInUserID()) {
		return syncMeta{}
	}
	return meta
}

// saveSyncMeta records the bookmark, stamped with the account it belongs to.
func saveSyncMeta(workspaceID string, meta syncMeta) {
	if meta.Owner == "" {
		meta.Owner = signedInUserID()
	}
	if data, err := json.Marshal(meta); err == nil {
		lsSet(syncMetaKey(workspaceID), string(data))
	}
}

func syncMetaAfterAck(previous, next syncMeta) syncMeta {
	if previous.Server == next.Server && previous.Owner == next.Owner && previous.AuthorityHash != "" && previous.AuthorityHash == next.Hash {
		next.AuthorityHash, next.AuthorityAt, next.AuthorityReview = previous.AuthorityHash, previous.AuthorityAt, previous.AuthorityReview
	}
	return next
}

// saveSyncedDatasetThen persists a pulled dataset and the metadata that proves
// where it came from before continuing. It captures the cursor and revision
// belonging to the data before starting the asynchronous write.
func saveSyncedDatasetThen(workspaceID string, dataset []byte, meta syncMeta, done func()) {
	var (
		pt        appstate.CursorPoint
		hasCursor bool
	)
	if app := appstate.Default; app != nil {
		if cur, err := app.CursorPoint(); err == nil {
			pt, hasCursor = cur, true
		}
	}
	saveSyncedDatasetAtThen(workspaceID, dataset, meta, pt.Cursor, pt.Rev, hasCursor, func(bool) {
		if done != nil {
			done()
		}
	})
}

// saveSyncedDatasetAtThen persists dataset and meta using the cursor and revision captured before
// the write, never reading ChangeCursor inside the async callback. Any local edit made while the
// save ran is included in unsent in the same transaction when possible, stays strictly above
// hydratedRecordCursor, and is reported via done(localChanged) so callers do not reload over it.
func saveSyncedDatasetAtThen(workspaceID string, dataset []byte, meta syncMeta, appliedCursor, appliedRev uint64, hasCursor bool, done func(localChanged bool)) {
	app := appstate.Default
	data, err := json.Marshal(meta)
	if err != nil {
		syncApplyPaused = false
		return
	}
	payload := dataset
	if datasetEncryptionActive() {
		payload, err = encryptDatasetSync(dataset, activePasscode)
		if err != nil {
			syncApplyPaused = false
			if app := appstate.Default; app != nil {
				app.Log().Error("backend sync local encryption failed; snapshot not persisted", "err", err)
			}
			setSyncStatus(syncStatus{State: "error", Message: "could not encrypt synced data on this device"})
			markHostedHydrationError("CashFlux decrypted your server data but could not protect it with App Lock on this device.")
			return
		}
	}
	owner := currentDatasetOwner()
	if meta.Server != "" && meta.Owner != "" {
		if owner.ServerID != meta.Server || owner.UserID != meta.Owner {
			syncApplyPaused = false
			setSyncStatus(syncStatus{State: syncStateIdentityUnknown, AuthFailed: true, Message: uistate.T("sync.identityUnknown")})
			return
		}
		owner = syncstate.DatasetOwner{ServerID: meta.Server, UserID: meta.Owner}
	}
	ownerRaw := ""
	if owner.ServerID != "" && owner.UserID != "" {
		encoded, err := json.Marshal(owner)
		if err != nil {
			syncApplyPaused = false
			return
		}
		ownerRaw = string(encoded)
	}
	var attempt func(string, int)
	attempt = func(generation string, retries int) {
		go func() {
			_, chainKeys, chainExpected, snapErr := verifiedChainForReplacement(generation, workspaceID)
			if snapErr != nil {
				if errors.Is(snapErr, atrest.ErrRecordChanged) && retries < 3 && appstate.Default == app && activeWorkspaceID() == workspaceID && signedInUserID() == meta.Owner && datasetMyGen != generation && datasetMyGen == readDatasetGen() {
					attempt(datasetMyGen, retries+1)
					return
				}
				syncApplyPaused = false
				logSyncError("backend sync local replacement failed", snapErr)
				message := uistate.T("sync.localReplacementFailed")
				setSyncStatus(syncStatus{State: "error", Message: message})
				markHostedHydrationError(message)
				return
			}
			updates := map[string]string{datasetStoreKey: string(payload), syncMetaKey(workspaceID): string(data)}
			if ownerRaw != "" {
				updates[datasetOwnerKey] = ownerRaw
			}
			var release func()
			if hasCursor && appstate.Default == app && activeWorkspaceID() == workspaceID {
				if outbound, whole := app.OutboundChangesSince(appliedCursor); whole || len(outbound) > 0 {
					var kept bool
					release, kept = keepUnsent(workspaceID, ownerRaw, updates, outbound, whole)
					if !kept {
						syncApplyPaused = false
						message := uistate.T("sync.localReplacementFailed")
						setSyncStatus(syncStatus{State: "error", Message: message})
						markHostedHydrationError(message)
						return
					}
				}
			}
			values, expected := prepareWorkspaceCommit(updates, generation)
			applyVerifiedChainTombstones(values, expected, chainKeys, chainExpected)
			browserstore.SetSecureBatch(values, expected, func(err error) {
				if release != nil {
					release()
				}
				if err != nil {
					// An autosave already in flight when the pull began may own the
					// generation that won this CAS. Retry only when this same page
					// adopted that generation; a different tab's write stays foreign.
					if errors.Is(err, atrest.ErrRecordChanged) && retries < 3 && appstate.Default == app && activeWorkspaceID() == workspaceID && signedInUserID() == meta.Owner && datasetMyGen != generation && datasetMyGen == readDatasetGen() {
						attempt(datasetMyGen, retries+1)
						return
					}
					syncApplyPaused = false
					logSyncError("backend sync local replacement failed", err)
					message := uistate.T("sync.localReplacementFailed")
					setSyncStatus(syncStatus{State: "error", Message: message})
					markHostedHydrationError(message)
					return
				}
				datasetMyGen = values[datasetGenKey]
				hadLocalDataset = true
				localChanged := !hasCursor
				if appstate.Default == app && activeWorkspaceID() == workspaceID {
					if hasCursor {
						hydratedRecordApp = app
						hydratedRecordCursor = appliedCursor
						hydratedRecordRevision = appliedRev
						appliedRecords.app, appliedRecords.generation, appliedRecords.cursor = app, values[datasetGenKey], appliedCursor
						if app.CursorMoved(appstate.CursorPoint{Cursor: appliedCursor, Rev: appliedRev}) {
							localChanged = true
						}
					}
					if ownerRaw != "" {
						lastAcceptedOwnerClaim = acceptedOwnerClaim{app: app, workspace: workspaceID, value: ownerRaw}
					}
				}
				syncApplyPaused = false
				noteSyncActivity()
				if !localChanged {
					setSyncStatus(syncStatus{State: "synced", Pending: pendingSyncCount(), LastSyncedAt: time.Now().UTC().Format(time.RFC3339Nano)})
				}
				if done != nil {
					done(localChanged)
				}
			})
		}()
	}
	attempt(datasetMyGen, 0)
}

// pendingCount caches the queue LENGTH so callers that only want a number never
// deserialize the queue to get it.
//
// Twelve call sites asked for pendingSyncCount() — every "Pending: N" in a
// status update, on paths that run per render and per sync event. Each one parsed
// the whole queue, and a queue entry carries a FULL COPY of the dataset as a
// string, so counting one pending change meant unmarshalling a megabyte of JSON.
// The queue is per-device state owned by this tab, so an in-memory count cannot
// drift from it the way a second persisted key could.
var (
	pendingCountMu    sync.Mutex
	pendingCountVal   int
	pendingCountKnown bool
)

// setPendingCount records the authoritative length after any queue write or read.
func setPendingCount(n int) {
	pendingCountMu.Lock()
	pendingCountVal, pendingCountKnown = n, true
	pendingCountMu.Unlock()
}

// pendingSyncCount returns how many mutations are waiting to upload, parsing the
// stored queue only on the first call of a session.
func pendingSyncCount() int {
	pendingCountMu.Lock()
	if pendingCountKnown {
		n := pendingCountVal
		pendingCountMu.Unlock()
		return n
	}
	pendingCountMu.Unlock()
	return len(loadSyncQueue()) // cold: pay the parse once, loadSyncQueue caches it
}

func loadSyncQueue() []queuedSyncMutation {
	var queue []queuedSyncMutation
	if raw := lsGet(syncQueueKey); raw != "" {
		_ = json.Unmarshal([]byte(raw), &queue)
	}
	setPendingCount(len(queue))
	return queue
}

// loadDurableSyncQueue is for worker goroutines, after the write barrier. A
// locked/unreadable queue is an error, never an empty queue that looks synced.
func loadDurableSyncQueue() ([]queuedSyncMutation, error) {
	raw, present, err := browserstore.GetSecure(syncQueueKey)
	if err != nil {
		return nil, err
	}
	if !present {
		return nil, nil
	}
	var queue []queuedSyncMutation
	if err := json.Unmarshal([]byte(raw), &queue); err != nil {
		return nil, fmt.Errorf("decode protected sync queue: %w", err)
	}
	return queue, nil
}

func saveSyncQueue(queue []queuedSyncMutation) {
	// Every write is also the authoritative count, so pendingSyncCount never has to
	// re-parse to answer "how many are waiting?".
	setPendingCount(len(queue))
	if len(queue) == 0 {
		lsRemove(syncQueueKey)
		return
	}
	if data, err := json.Marshal(queue); err == nil {
		lsSet(syncQueueKey, string(data))
	}
}

// saveConflictBackup stores a rejected local mutation as the recoverable backup for
// its workspace (C309). One slot per workspace — the latest conflict overwrites the
// previous, since the user's most recent local edit is the one worth recovering.
func saveConflictBackup(item queuedSyncMutation) {
	if data, err := json.Marshal(item); err == nil {
		lsSet(syncConflictPrefix+item.WorkspaceID, string(data))
	}
}

// loadConflictBackup returns the recoverable local mutation that last lost an LWW
// conflict for a workspace, and whether one exists.
func loadConflictBackup(workspaceID string) (queuedSyncMutation, bool) {
	raw := lsGet(syncConflictPrefix + workspaceID)
	if raw == "" {
		return queuedSyncMutation{}, false
	}
	var item queuedSyncMutation
	if err := json.Unmarshal([]byte(raw), &item); err != nil {
		return queuedSyncMutation{}, false
	}
	// The backup is keyed by workspace, and workspace ids collide across
	// accounts. Restoring one account's rejected dataset into another's
	// household would be the same data-crossing this whole change exists to
	// stop — and it would arrive looking like the user's own recovered work.
	// The entry is kept, not deleted: it is that account's only copy.
	if syncstate.DatasetForeign(item.UserID, signedInUserID()) {
		return queuedSyncMutation{}, false
	}
	return item, true
}

// clearConflictBackup discards the recoverable backup once the user restores or
// dismisses it.
func clearConflictBackup(workspaceID string) {
	lsRemove(syncConflictPrefix + workspaceID)
}

// restoreConflictBackup re-applies a backed-up local mutation that previously lost an
// LWW conflict: it re-stamps the client timestamp to now (so it wins the next LWW
// round against the snapshot that beat it), re-enqueues it, clears the backup, and
// kicks a flush. Returns false if there is no backup for the workspace. (C309)
func restoreConflictBackup(workspaceID string) bool {
	item, ok := loadConflictBackup(workspaceID)
	if !ok {
		return false
	}
	item.ClientUpdatedAt = time.Now().UTC().Format(time.RFC3339Nano)
	item.LastAttemptError = ""
	enqueueSyncMutation(item)
	clearConflictBackup(workspaceID)
	flushBackendSyncQueue()
	return true
}

// hasConflictBackup reports whether a recoverable conflict backup exists for the
// active workspace (drives the Settings restore affordance).
func hasConflictBackup(workspaceID string) bool {
	_, ok := loadConflictBackup(workspaceID)
	return ok
}

// resolveConflictKeepLocal asks for explicit confirmation, then requeues the
// stashed snapshot against the latest server version. It never uses Force;
// the server's version check remains the conflict guard.
func resolveConflictKeepLocal() {
	if resolveV2ConflictKeepLocal() {
		return
	}
	pr := uistate.LoadPrefs().Normalize()
	if !backendConnectionActive(pr) {
		return
	}
	r := loadRegistry()
	w, ok := r.Active()
	if !ok {
		return
	}
	item, ok := loadConflictBackup(w.ID)
	if !ok {
		// Nothing stashed — conflict may have already been resolved; reset status.
		setSyncStatus(syncStatus{State: "synced", LastSyncedAt: time.Now().UTC().Format(time.RFC3339Nano)})
		return
	}
	uistate.ConfirmModalLabeled(
		"Keep this device's saved changes for the active workspace? CashFlux will check the current server version before sending.",
		"Keep my copy", true, func(confirmed bool) {
			if !confirmed {
				return
			}
			queueConflictBackupAtCurrentVersion(pr, w.ID, item)
		})
}

func queueConflictBackupAtCurrentVersion(pr prefs.Prefs, workspaceID string, item queuedSyncMutation) {
	if !requireDatasetEncryption() {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		var current backendrpc.GetWorkspaceResponse
		if err := invokeAuthed(ctx, pr, backendrpc.MethodSyncGetWorkspace,
			backendrpc.GetWorkspaceRequest{ID: workspaceID}, &current); err != nil {
			setSyncStatus(syncStatus{State: "error", Message: customSyncErrorMessage(err, "could not check the server version"), AuthFailed: isAuthError(err)})
			logSyncError("conflict resolve-keep version check failed", err)
			return
		}
		if activeWorkspaceID() != workspaceID || !syncstate.PushableEntry(scopedEntry(item), signedInUserID()) {
			setSyncStatus(syncStatus{State: "conflict", Message: uistate.T("sync.savedChangeInactive")})
			return
		}
		if current.Found && remoteDatasetIsNewer(current.Dataset) {
			setSyncNewerAppStatus()
			return
		}
		if tabSuperseded() {
			setSyncStatus(syncStatus{State: "conflict", Message: uistate.T("sync.clientTabOutdated")})
			return
		}
		item, err := refreshConflictBackupFromLive(appstate.Default, item)
		if err != nil {
			setSyncStatus(syncStatus{State: "conflict", Message: err.Error()})
			return
		}
		item.BaseVersion = current.Workspace.Version
		meta := loadSyncMeta(workspaceID)
		meta.AuthorityHash, meta.AuthorityAt, meta.AuthorityReview = "", time.Time{}, false
		saveSyncMeta(workspaceID, meta)
		item.Force = false
		item.ClientUpdatedAt = time.Now().UTC().Format(time.RFC3339Nano)
		item.LastAttemptError = ""
		enqueueSyncMutation(item)
		flushBackendSyncQueue()
	}()
}

func refreshConflictBackupFromLive(app *appstate.App, item queuedSyncMutation) (queuedSyncMutation, error) {
	item, _, err := refreshConflictBackupFromLiveWithCursor(app, item)
	return item, err
}

func refreshConflictBackupFromLiveWithCursor(app *appstate.App, item queuedSyncMutation) (queuedSyncMutation, uint64, error) {
	if app == nil {
		return item, 0, errors.New("current client data is unavailable")
	}
	local, pt, err := app.ExportRedactedWithCursor()
	if err != nil {
		return item, 0, fmt.Errorf("read current client copy: %w", err)
	}
	item.Dataset, item.Hash = string(local), datasetHash(local)
	return item, pt.Cursor, nil
}

// preserveLiveCopyForResolve exports the live local copy into the workspace conflict backup and
// returns the pre-export cursor so importRemoteDatasetAt refuses to replace any edit made after
// the backup copy was taken.
func preserveLiveCopyForResolve(app *appstate.App, workspaceID, workspaceName, owner string) (uint64, error) {
	item, ok := loadConflictBackup(workspaceID)
	if !ok {
		item = queuedSyncMutation{
			UserID:          owner,
			WorkspaceID:     workspaceID,
			Name:            workspaceName,
			DeviceID:        syncDeviceID(),
			ClientUpdatedAt: time.Now().UTC().Format(time.RFC3339Nano),
		}
	}
	item, cursor, err := refreshConflictBackupFromLiveWithCursor(app, item)
	if err != nil {
		return 0, err
	}
	saveConflictBackup(item)
	return cursor, nil
}

// resolveConflictUseServer pulls the current server snapshot, applies it
// locally, and discards the stashed local dataset ONLY after a successful
// import — so the stash is never lost due to a mid-operation failure. Called by
// SyncConflictHost's "Use server version" action. (C309 / #464)
func resolveConflictUseServer() {
	if lockIncomingPaused {
		return
	}
	if resolveV2ConflictUseServer() {
		return
	}
	pr := uistate.LoadPrefs().Normalize()
	if !backendConnectionActive(pr) {
		return
	}
	if !requireDatasetEncryption() {
		return
	}
	r := loadRegistry()
	w, ok := r.Active()
	if !ok {
		return
	}
	wID := w.ID
	requestedOwner := signedInUserID()
	go func() {
		setSyncStatus(syncStatus{State: "syncing"})
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		var resp backendrpc.GetWorkspaceResponse
		err := invokeAuthed(ctx, pr, backendrpc.MethodSyncGetWorkspace, backendrpc.GetWorkspaceRequest{ID: wID}, &resp)
		if err != nil {
			setSyncStatus(syncStatus{State: "conflict", Message: customSyncErrorMessage(err, "pull failed"), AuthFailed: isAuthError(err)})
			logSyncError("conflict resolve-server pull failed", err)
			return
		}
		pulledWorkspaceID := wID
		if strings.TrimSpace(resp.Workspace.ID) != "" {
			pulledWorkspaceID = resp.Workspace.ID
		}
		if allowed, reason := syncstate.CheckPullScope(pulledWorkspaceID, activeWorkspaceID(), requestedOwner, signedInUserID()); !allowed {
			if app := appstate.Default; app != nil {
				app.Log().Warn("conflict server snapshot discarded because its scope changed", "reason", reason,
					"pulledWorkspace", pulledWorkspaceID, "activeWorkspace", activeWorkspaceID(),
					"requestedOwner", requestedOwner, "signedInOwner", signedInUserID())
			}
			return
		}
		if !resp.Found || len(resp.Dataset) == 0 {
			// Server has no snapshot — treat as resolved (nothing to pull).
			clearConflictBackup(wID)
			setSyncStatus(syncStatus{State: "synced", LastSyncedAt: time.Now().UTC().Format(time.RFC3339Nano)})
			return
		}
		payload := resp.Dataset
		if (loadAppLock().Active() || serverWorkspaceWasEncrypted(wID)) && !cryptobox.IsEnvelope(payload) {
			message := "The server returned an unprotected copy. CashFlux did not load it."
			setSyncStatus(syncStatus{State: "error", Pending: pendingSyncCount(), Message: message})
			return
		}
		if cryptobox.IsEnvelope(payload) && activePasscode != "" {
			decrypted, decryptErr := decryptEnvelopeSync(payload, activePasscode)
			if decryptErr != nil {
				setSyncStatus(syncStatus{State: syncStateLockedDifferentPasscode, Message: lockedDifferentPasscodeMessage})
				return
			}
			payload = decrypted
		}
		dataset, err := hydrateBackendSyncDataset(ctx, pr.ServerURL, effectiveServerToken(pr), wID, payload)
		if errors.Is(err, errSyncDatasetLocked) {
			// Can't apply the server copy while locked — keep the conflict and tell the
			// user to unlock first; the choice re-runs once the passcode is known.
			setSyncStatus(syncStatus{State: "locked", Message: "unlock to resolve with server copy"})
			return
		}
		if allowed, reason := syncstate.CheckPullScope(pulledWorkspaceID, activeWorkspaceID(), requestedOwner, signedInUserID()); !allowed {
			if app := appstate.Default; app != nil {
				app.Log().Warn("hydrated conflict snapshot discarded because its scope changed", "reason", reason,
					"pulledWorkspace", pulledWorkspaceID, "activeWorkspace", activeWorkspaceID(),
					"requestedOwner", requestedOwner, "signedInOwner", signedInUserID())
			}
			return
		}
		if errors.Is(err, syncengine.ErrNewerApp) {
			setSyncNewerAppStatus()
			return
		}
		if err != nil {
			setSyncStatus(syncStatus{State: "conflict", Message: customSyncErrorMessage(err, "pull failed"), AuthFailed: isAuthError(err)})
			logSyncError("conflict resolve-server hydrate failed", err)
			return
		}
		app := appstate.Default
		if app == nil {
			setSyncStatus(syncStatus{State: "conflict"})
			return
		}
		if lockIncomingPaused {
			return
		}
		// Export the live local copy into the conflict backup and capture its base cursor BEFORE
		// importing the server copy. If any edit lands after export, ImportJSONWithBlobsAt rejects
		// with store.ErrStaleCommit and leaves the backup and live household untouched.
		baseCursor, bErr := preserveLiveCopyForResolve(app, wID, w.Name, requestedOwner)
		if bErr != nil {
			setSyncStatus(syncStatus{State: "conflict", Message: customSyncErrorMessage(bErr, "import failed")})
			return
		}
		syncApplyPaused = true
		committedPushJob++
		localDataset, appliedCursor, appliedRev, err := importRemoteDatasetAt(app, dataset, baseCursor)
		if err != nil {
			syncApplyPaused = false
			if errors.Is(err, syncengine.ErrLocalWaiting) {
				return
			}
			if errors.Is(err, store.ErrStaleCommit) {
				setSyncStatus(syncStatus{State: "conflict", Message: uistate.T("sync.localChangedDuringLoad")})
				return
			}
			setSyncStatus(syncStatus{State: "conflict", Message: customSyncErrorMessage(err, "import failed"), AuthFailed: isAuthError(err)})
			logSyncError("conflict resolve-server import failed", err)
			return
		}
		if allowed, reason := syncstate.CheckPullScope(pulledWorkspaceID, activeWorkspaceID(), requestedOwner, signedInUserID()); !allowed {
			syncApplyPaused = false
			if app := appstate.Default; app != nil {
				app.Log().Warn("conflict snapshot import abandoned because its scope changed", "reason", reason,
					"pulledWorkspace", pulledWorkspaceID, "activeWorkspace", activeWorkspaceID(),
					"requestedOwner", requestedOwner, "signedInOwner", signedInUserID())
			}
			return
		}
		meta := syncMeta{
			UpdatedAt: resp.Workspace.UpdatedAt,
			Version:   resp.Workspace.Version,
			Hash:      datasetHash(localDataset),
			Owner:     requestedOwner,
			Server:    datasetServerIDForURL(pr.ServerURL),
		}
		// Retain the recovery copy and the old generation until the replacement
		// is durable; an in-memory import alone cannot acknowledge resolution.
		saveSyncedDatasetAtThen(wID, localDataset, meta, appliedCursor, appliedRev, true, func(localChanged bool) {
			clearConflictBackup(wID)
			if localChanged {
				uistate.PostNotice(uistate.T("sync.keptOpenToSaveLocalEdit"), true)
				uistate.BumpDataRevision()
				return
			}
			uistate.PostNotice(uistate.T("sync.conflictResolvedUseServer"), false)
			reloadPage()
		})
	}()
}

func enqueueSyncMutation(item queuedSyncMutation) {
	item.PageID = currentSyncPageID()
	item.AncestorHash = ""
	upsertQueuedSyncMutation(item)
	setSyncStatus(syncStatus{State: "syncing", Pending: pendingSyncCount()})
}

var syncPageNonce string

func currentSyncPageID() string {
	if syncPageNonce == "" {
		syncPageNonce = randomUUIDSafe(js.Global().Get("crypto"))
		if syncPageNonce == "" {
			syncPageNonce = fmt.Sprintf("page-%d-%d", time.Now().UnixNano(), rand.Int63())
		}
	}
	return syncPageNonce
}

func queuedLineage(item queuedSyncMutation) syncstate.UploadLineage {
	return syncstate.UploadLineage{
		UserID: item.UserID, WorkspaceID: item.WorkspaceID, PageID: item.PageID,
		Hash: item.Hash, AncestorHash: item.AncestorHash, BaseVersion: item.BaseVersion,
	}
}

func rebaseQueuedSuccessorAfterAck(accepted queuedSyncMutation, version int64) {
	queue := loadSyncQueue()
	for i := range queue {
		if !accepted.Force && !queue[i].Force && syncstate.CanRebaseQueuedSuccessor(queuedLineage(accepted), queuedLineage(queue[i]), version) {
			queue[i].BaseVersion = version
			queue[i].AncestorHash = ""
			saveSyncQueue(queue)
			return
		}
	}
}

func upsertQueuedSyncMutation(item queuedSyncMutation) {
	queue := loadSyncQueue()
	// Stamp the current account on new work so the queue can later tell whose
	// it is. Entries queued while signed out stay unowned and are adopted at
	// the next sign-in (adoptIdentityForSync).
	if strings.TrimSpace(item.UserID) == "" {
		item.UserID = signedInUserID()
	}
	if item.PageID != "" && item.AncestorHash == "" && !item.Force {
		for _, prior := range queue {
			if prior.UserID == item.UserID && prior.WorkspaceID == item.WorkspaceID && prior.PageID == item.PageID && !prior.Force && prior.BaseVersion == item.BaseVersion && prior.Hash != item.Hash {
				item.AncestorHash = prior.AncestorHash
				if item.AncestorHash == "" {
					item.AncestorHash = prior.Hash
				}
				break
			}
		}
	}
	pending := make([]syncstate.PendingMutation, 0, len(queue))
	for _, q := range queue {
		pending = append(pending, syncstate.PendingMutation{UserID: q.UserID, WorkspaceID: q.WorkspaceID, Hash: q.Hash, UpdatedAt: q.ClientUpdatedAt})
	}
	pending = syncstate.UpsertPending(pending, syncstate.PendingMutation{UserID: item.UserID, WorkspaceID: item.WorkspaceID, Hash: item.Hash, UpdatedAt: item.ClientUpdatedAt})
	next := make([]queuedSyncMutation, 0, len(pending))
	for _, p := range pending {
		if p.UserID == item.UserID && p.WorkspaceID == item.WorkspaceID && p.Hash == item.Hash {
			next = append(next, item)
			continue
		}
		for _, q := range queue {
			if q.UserID == p.UserID && q.WorkspaceID == p.WorkspaceID && q.Hash == p.Hash {
				next = append(next, q)
				break
			}
		}
	}
	saveSyncQueue(next)
}

// removeQueuedSyncMutationFor drops only the acknowledged queue entry in the
// scope captured when it was queued. Acknowledging work for one account must
// never clear another account's entry, even when workspace IDs and hashes match.
func removeQueuedSyncMutationFor(userID, workspaceID, hash string) {
	queue := loadSyncQueue()
	saveSyncQueue(withoutQueuedSyncMutation(queue, userID, workspaceID, hash))
}

func withoutQueuedSyncMutation(queue []queuedSyncMutation, userID, workspaceID, hash string) []queuedSyncMutation {
	next := make([]queuedSyncMutation, 0, len(queue))
	for _, item := range queue {
		if item.UserID == userID && item.WorkspaceID == workspaceID && item.Hash == hash {
			continue
		}
		next = append(next, item)
	}
	return next
}

func setSyncStatus(status syncStatus) {
	if status.State == "" {
		status.State = "local" // C5: unset = local-only, not "synced"
	}
	if data, err := json.Marshal(status); err == nil {
		lsSet(syncStatusKey, string(data))
	}
	// C324: make the chip reactive. setSyncStatus is called from background
	// goroutines (watch/flush/pull); bumping the captured revision atom triggers a
	// re-render so the chip reflects the new state without waiting for an unrelated
	// render. Captured during SyncChip's render; no-op until the chip has mounted.
	if syncStatusCaptured {
		capturedSyncRev.Set(capturedSyncRev.Get() + 1)
	}
}

func loadSyncStatus() syncStatus {
	var status syncStatus
	if raw := lsGet(syncStatusKey); raw != "" {
		_ = json.Unmarshal([]byte(raw), &status)
	}
	// C320 (supersedes C5): the chip reflects CLOUD sync. If no backend is configured
	// (the default local-first session, OR a backend that was configured then turned
	// off), there is nothing to report — force an empty state so SyncChip stays
	// invisible. This also discards a stale "synced" left in localStorage from a
	// previously-active backend, which would otherwise read as a false "Synced".
	if !backendSessionReady() {
		return syncStatus{State: syncStateIdentityUnknown, AuthFailed: true, Message: uistate.T("sync.identityUnknown")}
	}
	if !backendConnectionActive(uistate.LoadPrefs().Normalize()) {
		status.State = ""
		return status
	}
	if status.State == "" {
		if pending := pendingSyncCount(); pending > 0 {
			status.State = "offline"
			status.Pending = pending
		} else {
			// C5: a session that never cloud-synced is LOCAL, not "synced" — defaulting
			// to "synced" rendered a misleading "Synced" chip on a local-first session
			// (and defeated SyncChip's "invisible until cloud sync is in use" intent).
			// Real cloud syncs set State="synced" explicitly (see setSyncStatus callers).
			status.State = "local"
		}
	}
	return status
}

func syncStatusLabel() string {
	status := loadSyncStatus()
	switch status.State {
	case string(syncstate.StatusNeedsDataProtection):
		return syncstate.DataProtectionMessage
	case "syncing":
		return "Syncing"
	case "offline":
		if status.Pending > 0 {
			return "Offline - " + strconv.Itoa(status.Pending) + " queued"
		}
		return "Offline"
	case "error":
		return "Sync error"
	case syncStateRebind:
		return "Needs your decision"
	case "locked":
		return uistate.T("sync.locked")
	case syncStateLockedDifferentPasscode:
		return uistate.T("sync.lockedDifferentPasscode")
	case syncStateIdentityUnknown:
		return uistate.T("sync.identityUnknownLabel")
	case string(syncstate.PhaseSampleData):
		return uistate.T("sync.sampleData")
	case "conflict":
		return "Newer server copy available"
	case "local", "":
		// C320: local-first / no backend configured — no cloud "Synced" claim.
		return "Saved on this device"
	default:
		if status.Pending > 0 {
			return strconv.Itoa(status.Pending) + " queued"
		}
		return "Synced"
	}
}

func syncDeviceID() string {
	if id := strings.TrimSpace(lsGet(syncDeviceIDKey)); id != "" {
		return id
	}
	id := ""
	crypto := js.Global().Get("crypto")
	if !crypto.IsUndefined() && !crypto.IsNull() {
		// Call it AS A METHOD of crypto. Getting the function and .Invoke()ing it
		// detaches it from its receiver, and crypto.randomUUID is spec'd to throw
		// TypeError "Illegal invocation" on a null/wrong `this` — which surfaces here
		// as a Go panic that takes the whole wasm app down, on the one path that
		// reaches this function before any device id has been stored (a device's very
		// first sync push, right after it signs in). The recover below is a second
		// belt: a hostile/patched crypto is never worth crashing the app over when a
		// timestamp id does the job.
		id = randomUUIDSafe(crypto)
	}
	if strings.TrimSpace(id) == "" {
		id = "browser-" + time.Now().UTC().Format("20060102150405.000000000")
	}
	lsSet(syncDeviceIDKey, id)
	return id
}

// randomUUIDSafe returns crypto.randomUUID() as a string, or "" if the call is
// unavailable or throws. Any JS exception from syscall/js arrives as a Go panic, so
// the recover here is what keeps an id-generation failure from killing the wasm app
// — the caller has a perfectly good timestamp fallback.
func randomUUIDSafe(crypto js.Value) (id string) {
	defer func() {
		if r := recover(); r != nil {
			id = ""
		}
	}()
	if crypto.Get("randomUUID").Type() != js.TypeFunction {
		return ""
	}
	return crypto.Call("randomUUID").String()
}

func parseSyncMetaTime(meta syncMeta) (time.Time, bool) {
	if strings.TrimSpace(meta.UpdatedAt) == "" {
		return time.Time{}, false
	}
	t, err := time.Parse(time.RFC3339Nano, meta.UpdatedAt)
	if err != nil {
		return time.Time{}, false
	}
	return t.UTC(), true
}

func logSyncError(msg string, err error) {
	if app := appstate.Default; app != nil && err != nil {
		app.Log().Warn(msg, "err", err)
	}
}
