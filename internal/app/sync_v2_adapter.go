// SPDX-License-Identifier: MIT

//go:build js && wasm

package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/atrest"
	"github.com/monstercameron/CashFlux/internal/backendrpc"
	"github.com/monstercameron/CashFlux/internal/browserstore"
	"github.com/monstercameron/CashFlux/internal/conflictcheckpoint"
	"github.com/monstercameron/CashFlux/internal/cryptobox"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/id"
	"github.com/monstercameron/CashFlux/internal/rpcprotocol"
	"github.com/monstercameron/CashFlux/internal/store"
	"github.com/monstercameron/CashFlux/internal/syncengine"
	"github.com/monstercameron/CashFlux/internal/syncstate"
	"github.com/monstercameron/CashFlux/internal/uistate"
)

const (
	v2CursorKeyPrefix     = "cashflux:v2:cursor:"
	v2OutboxStoreKey      = "cashflux:v2:outbox"
	v2ConflictKeyPrefix   = "cashflux:v2:conflict:"
	v2PreCombineKeyPrefix = "cashflux:v2:pre-combine:"
)

func init() {
	// Capture durable local record transitions directly inside the IndexedDB
	// commit callback so closing or reloading the browser can never drop dirty
	// state between local commit and v2 outbox enqueue.
	onLocalDatasetCommitted = enqueueLocalCommitForV2Sync
}

var v2SyncCoord = struct {
	mu          sync.Mutex
	engine      *syncengine.Engine
	scope       conflictcheckpoint.Scope
	watchCancel context.CancelFunc
	watchWake   chan struct{}
	retryTimer  *time.Timer
}{}

func v2ScopeKey(prefix string, scope conflictcheckpoint.Scope) string {
	return prefix + scope.ServerID + ":" + scope.AccountID + ":" + scope.WorkspaceID
}

func currentV2Scope() (conflictcheckpoint.Scope, bool) {
	if browserstore.Locked() {
		return conflictcheckpoint.Scope{}, false
	}
	pr := uistate.LoadPrefs().Normalize()
	if !backendSessionReady() || !backendConnectionActive(pr) {
		return conflictcheckpoint.Scope{}, false
	}
	userID := strings.TrimSpace(signedInUserID())
	if userID == "" {
		return conflictcheckpoint.Scope{}, false
	}
	serverID := strings.TrimSpace(currentDatasetServerID())
	if serverID == "" {
		return conflictcheckpoint.Scope{}, false
	}
	wsID := strings.TrimSpace(activeWorkspaceID())
	if wsID == "" {
		wsID = defaultWSID
	}
	scope := conflictcheckpoint.Scope{
		ServerID:    serverID,
		AccountID:   userID,
		WorkspaceID: wsID,
	}
	return scope, scope.Validate() == nil
}

// v2WorkerTransport adapts cashflux.v2.BlobSync RPCs over services.wasm using
// invokeAuthed (which provides single-flight reactive token refresh and
// per-endpoint connection pooling).
type v2WorkerTransport struct{}

func (v2WorkerTransport) AppendChanges(ctx context.Context, req backendrpc.AppendChangesRequest) (backendrpc.AppendChangesResponse, error) {
	pr := uistate.LoadPrefs().Normalize()
	var resp backendrpc.AppendChangesResponse
	err := invokeAuthed(ctx, pr, backendrpc.MethodBlobSyncAppendChanges, req, &resp)
	return resp, err
}

func (v2WorkerTransport) ListChanges(ctx context.Context, req backendrpc.ListChangesRequest) (backendrpc.ListChangesResponse, error) {
	pr := uistate.LoadPrefs().Normalize()
	var resp backendrpc.ListChangesResponse
	err := invokeAuthed(ctx, pr, backendrpc.MethodBlobSyncListChanges, req, &resp)
	return resp, err
}

func (v2WorkerTransport) PutSnapshot(ctx context.Context, req backendrpc.PutSnapshotRequest) (backendrpc.PutSnapshotResponse, error) {
	pr := uistate.LoadPrefs().Normalize()
	var resp backendrpc.PutSnapshotResponse
	err := invokeAuthed(ctx, pr, backendrpc.MethodBlobSyncPutSnapshot, req, &resp)
	return resp, err
}

func (v2WorkerTransport) GetSnapshot(ctx context.Context, req backendrpc.GetSnapshotRequest) (backendrpc.GetSnapshotResponse, error) {
	pr := uistate.LoadPrefs().Normalize()
	var resp backendrpc.GetSnapshotResponse
	err := invokeAuthed(ctx, pr, backendrpc.MethodBlobSyncGetSnapshot, req, &resp)
	return resp, err
}

// v2WebCryptoCipher encrypts/decrypts v2 change batches and snapshots with the
// active App Lock passcode (using the cached session PBKDF2 key in
// datasetcrypto.go) and handles incremental attachment blob offloading.
type v2WebCryptoCipher struct {
	workspaceID string
}

func (v2WebCryptoCipher) Ready() error {
	if !loadAppLock().Active() {
		return syncengine.ErrDataProtectionRequired
	}
	if activePasscode == "" {
		return syncengine.ErrDatasetLocked
	}
	return nil
}

func (c v2WebCryptoCipher) Encrypt(ctx context.Context, plain []byte) ([]byte, error) {
	if err := c.Ready(); err != nil {
		return nil, err
	}
	// Full snapshots need the committed artifact bytes before offloading them.
	// Otherwise a record whose bytes only exist in IndexedDB can be published as
	// a fileless snapshot even though its local metadata looks complete.
	if looksLikeFullDatasetJSON(plain) {
		return c.prepareSnapshot(ctx, plain)
	}
	plain, err := mapV2SnapshotBatch(plain, func(snapshot []byte) ([]byte, error) {
		// Snapshot batches use the same attachment and device-secret policy as
		// compacted snapshots. The outer batch is encrypted separately below.
		prepared, err := c.prepareSnapshot(ctx, snapshot)
		if err != nil {
			return nil, err
		}
		return decryptEnvelopeSync(prepared, activePasscode)
	})
	if err != nil {
		return nil, err
	}
	env, err := encryptDatasetSync(plain, activePasscode)
	if err != nil {
		return nil, err
	}
	if len(env) == 0 || !cryptobox.IsEnvelope(env) {
		return nil, errSyncEncryptEmpty
	}
	return env, nil
}

func (c v2WebCryptoCipher) prepareSnapshot(ctx context.Context, data []byte) ([]byte, error) {
	scope, ok := currentV2Scope()
	app := appstate.Default
	if !ok || scope.WorkspaceID != c.workspaceID || app == nil || tabSuperseded() {
		return nil, errors.New("sync snapshot: active workspace changed")
	}
	complete, err := app.CompleteArtifactSnapshotWithResolver(data, syncArtifactResolver(ctx, app, scope))
	if err != nil {
		return nil, fmt.Errorf("sync snapshot: %w", err)
	}
	pr := uistate.LoadPrefs().Normalize()
	prepared, err := prepareBackendSyncDataset(ctx, normalizedBackendEndpoint(pr.ServerURL), effectiveServerToken(pr), c.workspaceID, complete)
	current, valid := currentV2Scope()
	if !valid || !current.Same(scope) || appstate.Default != app || tabSuperseded() {
		return nil, errors.New("sync snapshot: active workspace changed")
	}
	return prepared, err
}

func (c v2WebCryptoCipher) Decrypt(ctx context.Context, ciphertext []byte) ([]byte, error) {
	if err := c.Ready(); err != nil {
		return nil, err
	}
	if !cryptobox.IsEnvelope(ciphertext) {
		return nil, errors.New("syncengine: server returned unencrypted bytes while data protection is active")
	}
	plain, err := decryptEnvelopeSync(ciphertext, activePasscode)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", syncengine.ErrWrongPasscode, err)
	}
	if looksLikeFullDatasetJSON(plain) {
		pr := uistate.LoadPrefs().Normalize()
		return hydrateBackendSyncDataset(ctx, normalizedBackendEndpoint(pr.ServerURL), effectiveServerToken(pr), c.workspaceID, plain)
	}
	return mapV2SnapshotBatch(plain, func(snapshot []byte) ([]byte, error) {
		pr := uistate.LoadPrefs().Normalize()
		return hydrateBackendSyncDataset(ctx, normalizedBackendEndpoint(pr.ServerURL), effectiveServerToken(pr), c.workspaceID, snapshot)
	})
}

// mapV2SnapshotBatch transforms only the nested snapshot; ordinary record
// batches retain their original bytes and an error never yields a partial batch.
func mapV2SnapshotBatch(plain []byte, transform func([]byte) ([]byte, error)) ([]byte, error) {
	batch, err := syncengine.DecodeChangeBatch(plain)
	if err != nil {
		return nil, err
	}
	if batch.Kind != syncengine.BatchKindSnapshot {
		return plain, nil
	}
	batch.SnapshotJSON, err = transform(batch.SnapshotJSON)
	if err != nil {
		return nil, err
	}
	return batch.Encode()
}

func looksLikeFullDatasetJSON(raw []byte) bool {
	if len(raw) == 0 {
		return false
	}
	var probe struct {
		SchemaVersion int `json:"schemaVersion"`
	}
	return json.Unmarshal(raw, &probe) == nil && probe.SchemaVersion > 0
}

// v2LocalDatasetAdapter applies v2 remote changes and snapshots LIVE IN PLACE
// without reloading the browser, committing unified record checkpoints and
// always clearing syncApplyPaused via defer on every path.
type v2LocalDatasetAdapter struct {
	scope conflictcheckpoint.Scope
}

// errTabSuperseded stops a sync cycle in a tab whose in-memory copy is older
// than the data another tab has since saved on this device.
var errTabSuperseded = errors.New("sync stopped: another tab has saved newer data")

// tabSuperseded reports whether another tab has saved newer data than this tab
// holds. Such a tab must not sync: it would upload an outdated dataset as a
// snapshot that claims to cover newer changes, or apply server changes onto it
// and be left read-only.
func tabSuperseded() bool {
	return staleDatasetBlocked || readDatasetGen() != datasetMyGen
}

// ExportRedactedJSON returns the open household without what belongs to this device. The engine sends it,
// compares it with the one on the server and keeps it for a conflict.
func (v2LocalDatasetAdapter) ExportRedactedJSON() ([]byte, error) {
	if tabSuperseded() {
		return nil, errTabSuperseded
	}
	a := appstate.Default
	if a == nil {
		return nil, errors.New("app state unavailable")
	}
	return a.ExportJSON()
}

func (v2LocalDatasetAdapter) Units() (currency.Units, error) {
	a := appstate.Default
	if a == nil {
		return nil, errors.New("app state unavailable")
	}
	settings, err := a.SettingsChecked()
	return settings.TwoDecimals, err
}

// baseCursorIfReady returns the current change cursor if this device has no unsaved or unqueued
// changes since hydratedRecordCursor; otherwise it reports waiting=true.
func baseCursorIfReady(app *appstate.App, scope conflictcheckpoint.Scope) (uint64, bool, error) {
	if unsent.Waits(scope) {
		return 0, true, nil
	}
	checkWaiting := hydratedRecordApp == app && hadLocalDataset && !uistate.SampleActive() && !hostedHydrationRequired()
	return app.BaseCursorIfClean(hydratedRecordCursor, checkWaiting)
}

func (a v2LocalDatasetAdapter) capturePreCombine(app *appstate.App) (string, []byte, error) {
	if !hadLocalDataset || uistate.SampleActive() {
		return "", nil, nil
	}
	key := v2ScopeKey(v2PreCombineKeyPrefix, a.scope)
	if lsGet(key) != "" {
		return "", nil, nil
	}
	raw, err := localDatasetExport(app)
	if err != nil {
		return "", nil, err
	}
	return key, raw, nil
}

func (a v2LocalDatasetAdapter) captureBeforeCombine(app *appstate.App) (string, []byte, *uistate.DailySyncCopyPlan, error) {
	if !hadLocalDataset || uistate.SampleActive() {
		return "", nil, nil, nil
	}
	preKey, preRaw, err := a.capturePreCombine(app)
	if err != nil {
		uistate.PostNotice(uistate.T("sync.dailyCopyFailed"), true)
		return "", nil, nil, err
	}
	export := preRaw
	if len(export) == 0 {
		export, err = localDatasetExport(app)
		if err != nil {
			uistate.PostNotice(uistate.T("sync.dailyCopyFailed"), true)
			return "", nil, nil, err
		}
	}
	daily, err := uistate.PlanDailySyncCopy(context.Background(), app, export)
	if err != nil {
		uistate.PostNotice(uistate.T("sync.dailyCopyFailed"), true)
		return "", nil, nil, err
	}
	return preKey, preRaw, daily, nil
}

func (a v2LocalDatasetAdapter) ApplyRemoteChanges(changes []store.RecordChange, units currency.Units) error {
	if len(changes) == 0 {
		return nil
	}
	if tabSuperseded() {
		return errTabSuperseded
	}
	if lockIncomingPaused {
		return syncengine.ErrLocalWaiting
	}
	app := appstate.Default
	if app == nil {
		return errors.New("app state unavailable")
	}
	baseCursor, waiting, err := baseCursorIfReady(app, a.scope)
	if err != nil {
		return err
	}
	if waiting {
		return syncengine.ErrLocalWaiting
	}
	preKey, preRaw, daily, err := a.captureBeforeCombine(app)
	if err != nil {
		return err
	}
	syncApplyPaused = true
	defer func() { syncApplyPaused = false }()

	after, rev, err := applyOthersChangesAt(app, func() (uint64, error) {
		return app.SaveChangesOfOthersAt(changes, units, baseCursor)
	})
	if errors.Is(err, store.ErrStaleCommit) {
		return syncengine.ErrLocalWaiting
	}
	if err != nil {
		return err
	}
	if err := commitLiveAppliedCheckpointWithCopyAt(app, a.scope, after, rev, preKey, preRaw, daily, "sync.dailyCopyFailed"); err != nil {
		return err
	}
	uistate.BumpDataRevision()
	markHostedHydrationReady()
	return nil
}

func (a v2LocalDatasetAdapter) captureBeforeSnapshot(app *appstate.App, snapshotJSON []byte) (string, []byte, int, *uistate.DailySyncCopyPlan, error) {
	if !hadLocalDataset || uistate.SampleActive() {
		return "", nil, 0, nil, nil
	}
	preKey, preRaw, err := a.capturePreCombine(app)
	if err != nil {
		uistate.PostNotice(uistate.T("sync.replacedCopyFailed"), true)
		return "", nil, 0, nil, err
	}
	export := preRaw
	if len(export) == 0 {
		export, err = localDatasetExport(app)
		if err != nil {
			uistate.PostNotice(uistate.T("sync.replacedCopyFailed"), true)
			return "", nil, 0, nil, err
		}
	}
	replaced, copyPlan, err := uistate.PlanReplacedSyncCopy(context.Background(), app, export, snapshotJSON)
	if err != nil {
		uistate.PostNotice(uistate.T("sync.replacedCopyFailed"), true)
		return "", nil, 0, nil, err
	}
	return preKey, preRaw, replaced, copyPlan, nil
}

func postReplacedNotice(replaced int) {
	if replaced <= 0 {
		return
	}
	if replaced == 1 {
		uistate.PostNotice(uistate.T("cloud1.replacedNoticeOne"), false)
		return
	}
	uistate.PostNotice(uistate.T("cloud1.replacedNoticeMany", replaced), false)
}

func (a v2LocalDatasetAdapter) ApplyRemoteSnapshot(snapshotJSON []byte) error {
	if tabSuperseded() {
		return errTabSuperseded
	}
	if lockIncomingPaused {
		return syncengine.ErrLocalWaiting
	}
	app := appstate.Default
	if app == nil {
		return errors.New("app state unavailable")
	}
	baseCursor, waiting, err := baseCursorIfReady(app, a.scope)
	if err != nil {
		return err
	}
	if waiting {
		return syncengine.ErrLocalWaiting
	}
	preKey, preRaw, replaced, copyPlan, err := a.captureBeforeSnapshot(app, snapshotJSON)
	if err != nil {
		return err
	}
	syncApplyPaused = true
	defer func() { syncApplyPaused = false }()

	_, after, rev, err := importRemoteDatasetAt(app, snapshotJSON, baseCursor)
	if errors.Is(err, store.ErrStaleCommit) {
		return syncengine.ErrLocalWaiting
	}
	if err != nil {
		return err
	}
	if err := commitLiveAppliedCheckpointWithCopyAt(app, a.scope, after, rev, preKey, preRaw, copyPlan, "sync.replacedCopyFailed"); err != nil {
		return err
	}
	if replaced > 0 {
		var st syncStatus
		if raw := lsGet(syncStatusKey); raw != "" {
			_ = json.Unmarshal([]byte(raw), &st)
		}
		st.Replaced = replaced
		setSyncStatus(st)
		postReplacedNotice(replaced)
	}
	uistate.BumpDataRevision()
	markHostedHydrationReady()
	return nil
}

// commitLiveAppliedCheckpoint durably persists the current live SQLite state
// as a unified record-checkpoint + backup in browserstore (never a legacy raw
// cryptobox.Envelope) so subsequent incremental record autosaves chain cleanly
// without requiring a page reload.
func commitLiveAppliedCheckpoint(app *appstate.App, scope conflictcheckpoint.Scope) error {
	pt, err := app.CursorPoint()
	if err != nil {
		return err
	}
	return commitLiveAppliedCheckpointAt(app, scope, pt.Cursor, pt.Rev)
}

var v2CheckpointBatch = browserstore.SetSecureBatch

// commitLiveAppliedCheckpointAt persists the live household while advancing hydratedRecordCursor
// and publishDurableUndo only to cursor (the exact post-apply cursor returned inside SQLite).
// If a local edit committed between apply and export, it is written into unsent in the same
// transaction and stays strictly above hydratedRecordCursor so autosave and undo keep it.
func commitLiveAppliedCheckpointAt(app *appstate.App, scope conflictcheckpoint.Scope, cursor, revision uint64) error {
	return commitLiveAppliedCheckpointWithPreCombineAt(app, scope, cursor, revision, "", nil)
}

func commitLiveAppliedCheckpointWithPreCombineAt(app *appstate.App, scope conflictcheckpoint.Scope, cursor, revision uint64, preKey string, preRaw []byte) error {
	return commitLiveAppliedCheckpointWithPreCombineAndDailyAt(app, scope, cursor, revision, preKey, preRaw, nil)
}

func commitLiveAppliedCheckpointWithPreCombineAndDailyAt(app *appstate.App, scope conflictcheckpoint.Scope, cursor, revision uint64, preKey string, preRaw []byte, daily *uistate.DailySyncCopyPlan) error {
	return commitLiveAppliedCheckpointWithCopyAt(app, scope, cursor, revision, preKey, preRaw, daily, "sync.dailyCopyFailed")
}

func commitLiveAppliedCheckpointWithCopyAt(app *appstate.App, scope conflictcheckpoint.Scope, cursor, revision uint64, preKey string, preRaw []byte, daily *uistate.DailySyncCopyPlan, failNotice string) error {
	data, err := localDatasetExport(app)
	if err != nil {
		return err
	}
	extraChanges, extraWhole := app.OutboundChangesSince(cursor)
	ownerRaw := ""
	if scope.ServerID != "" && scope.AccountID != "" {
		if encoded, mErr := json.Marshal(syncstate.DatasetOwner{ServerID: scope.ServerID, UserID: scope.AccountID}); mErr == nil {
			ownerRaw = string(encoded)
		}
	}
	var lastErr error
	generation := datasetMyGen
	for retries := 0; retries < 3; retries++ {
		_, chainKeys, chainExpected, snapErr := verifiedChainForReplacement(generation, scope.WorkspaceID)
		if snapErr != nil {
			lastErr = snapErr
			if errors.Is(snapErr, atrest.ErrRecordChanged) && datasetMyGen != generation && datasetMyGen == readDatasetGen() {
				generation = datasetMyGen
				continue
			}
			break
		}
		nextGen := id.New()
		checkpoint := encodeRecordCheckpointGeneration(data, nextGen)
		updates := map[string]string{
			datasetStoreKey:            checkpoint,
			datasetHeadKey:             "",
			datasetCheckpointBackupKey: encodeCheckpointBackup(scope.WorkspaceID, checkpoint, ownerRaw),
		}
		if preKey != "" && len(preRaw) > 0 {
			updates[preKey] = string(preRaw)
		}
		if daily != nil {
			for k, v := range daily.Values {
				updates[k] = v
			}
		}
		if ownerRaw != "" {
			updates[datasetOwnerKey] = ownerRaw
		}
		var release func()
		if extraWhole || len(extraChanges) > 0 {
			var kept bool
			release, kept = keepUnsent(scope.WorkspaceID, ownerRaw, updates, extraChanges, extraWhole)
			if !kept {
				return syncengine.ErrLocalWaiting
			}
		}
		values, expected := prepareWorkspaceCommit(updates, generation)
		values[datasetGenKey] = nextGen
		if daily != nil {
			for k, v := range daily.Expected {
				expected[k] = v
			}
		}
		applyVerifiedChainTombstones(values, expected, chainKeys, chainExpected)
		done := make(chan error, 1)
		v2CheckpointBatch(values, expected, func(err error) { done <- err })
		err := <-done
		if release != nil {
			release()
		}
		if err == nil {
			datasetMyGen = nextGen
			hadLocalDataset = true
			hydratedRecordApp = app
			hydratedRecordCursor, hydratedRecordRevision = cursor, revision
			appliedRecords.app, appliedRecords.generation, appliedRecords.cursor = app, nextGen, cursor
			publishDurableUndo(cursor)
			if ownerRaw != "" {
				lastAcceptedOwnerClaim = acceptedOwnerClaim{app: app, workspace: scope.WorkspaceID, value: ownerRaw}
			}
			return nil
		}
		lastErr = err
		if errors.Is(err, atrest.ErrRecordChanged) && datasetMyGen != generation && datasetMyGen == readDatasetGen() {
			generation = datasetMyGen
			continue
		}
		break
	}
	if daily != nil && lastErr != nil {
		if failNotice == "" {
			failNotice = "sync.dailyCopyFailed"
		}
		uistate.PostNotice(uistate.T(failNotice), true)
	}
	return lastErr
}

// v2BrowserStateStore persists v2 cursors, durable outbox, and scoped conflict
// checkpoints in CashFlux's encrypted browserstore.
type v2BrowserStateStore struct{}

// V2 state transitions must not acknowledge a write while it is merely queued
// in the browser cache. These functions run on sync goroutines; IndexedDB's
// completion callback runs outside its serial writer.
var v2SecureWrite = browserstore.SetSecure
var v2SecureRemove = browserstore.RemoveSecure

func awaitV2Write(key, value string) error {
	done := make(chan error, 1)
	v2SecureWrite(key, value, func(err error) { done <- err })
	return <-done
}

func awaitV2Remove(key string) error {
	done := make(chan error, 1)
	v2SecureRemove(key, func(err error) { done <- err })
	return <-done
}

func (v2BrowserStateStore) LoadCursor(scope conflictcheckpoint.Scope) (syncengine.WorkspaceCursor, error) {
	if browserstore.Locked() {
		return syncengine.WorkspaceCursor{}, atrest.ErrLocked
	}
	raw := lsGet(v2ScopeKey(v2CursorKeyPrefix, scope))
	if strings.TrimSpace(raw) == "" {
		return syncengine.WorkspaceCursor{
			ServerID:    scope.ServerID,
			AccountID:   scope.AccountID,
			WorkspaceID: scope.WorkspaceID,
		}, nil
	}
	var c syncengine.WorkspaceCursor
	if err := json.Unmarshal([]byte(raw), &c); err != nil {
		return syncengine.WorkspaceCursor{}, fmt.Errorf("sync cursor is unreadable: %w", err)
	}
	if !c.Scope().Same(scope) || c.AppliedSeq < 0 || c.SnapshotSeq < 0 {
		return syncengine.WorkspaceCursor{}, errors.New("sync cursor has an invalid scope or sequence")
	}
	return c, nil
}

func (v2BrowserStateStore) SaveCursor(c syncengine.WorkspaceCursor) error {
	if browserstore.Locked() {
		return atrest.ErrLocked
	}
	raw, err := json.Marshal(c)
	if err != nil {
		return err
	}
	return awaitV2Write(v2ScopeKey(v2CursorKeyPrefix, c.Scope()), string(raw))
}

func (v2BrowserStateStore) LoadOutbox() ([]syncengine.OutboxEntry, error) {
	if browserstore.Locked() {
		return nil, atrest.ErrLocked
	}
	raw := lsGet(v2OutboxStoreKey)
	if strings.TrimSpace(raw) == "" {
		return nil, nil
	}
	var out []syncengine.OutboxEntry
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return nil, fmt.Errorf("sync queue is unreadable: %w", err)
	}
	if out == nil {
		return nil, errors.New("sync queue is invalid")
	}
	seen := make(map[string]bool, len(out))
	for _, entry := range out {
		if entry.ServerID == "" || entry.AccountID == "" || entry.WorkspaceID == "" || seen[entry.ChangeID] {
			return nil, errors.New("sync queue contains an invalid scope or duplicate change")
		}
		if err := entry.ToBatch().Validate(); err != nil {
			return nil, fmt.Errorf("sync queue contains an invalid change: %w", err)
		}
		seen[entry.ChangeID] = true
	}
	return out, nil
}

func (v2BrowserStateStore) SaveOutbox(entries []syncengine.OutboxEntry) error {
	if browserstore.Locked() {
		return atrest.ErrLocked
	}
	if len(entries) == 0 {
		return awaitV2Remove(v2OutboxStoreKey)
	}
	raw, err := json.Marshal(entries)
	if err != nil {
		return err
	}
	return awaitV2Write(v2OutboxStoreKey, string(raw))
}

func (v2BrowserStateStore) LoadConflict(scope conflictcheckpoint.Scope) (*syncengine.StoredConflict, error) {
	if browserstore.Locked() {
		return nil, atrest.ErrLocked
	}
	raw := lsGet(v2ScopeKey(v2ConflictKeyPrefix, scope))
	if strings.TrimSpace(raw) == "" {
		return nil, nil
	}
	var c syncengine.StoredConflict
	if err := json.Unmarshal([]byte(raw), &c); err != nil {
		return nil, fmt.Errorf("sync conflict is unreadable: %w", err)
	}
	if !c.Checkpoint.Scope.Same(scope) || c.Checkpoint.ID == "" || c.Checkpoint.State != conflictcheckpoint.StateKept || c.ServerHeadSeq < 0 || !json.Valid(c.LocalJSON) || !json.Valid(c.ServerJSON) {
		return nil, errors.New("sync conflict has invalid scope or contents")
	}
	return &c, nil
}

func (v2BrowserStateStore) SaveConflict(c syncengine.StoredConflict) error {
	if browserstore.Locked() {
		return atrest.ErrLocked
	}
	raw, err := json.Marshal(c)
	if err != nil {
		return err
	}
	return awaitV2Write(v2ScopeKey(v2ConflictKeyPrefix, c.Checkpoint.Scope), string(raw))
}

func (v2BrowserStateStore) ClearConflict(scope conflictcheckpoint.Scope) error {
	if browserstore.Locked() {
		return atrest.ErrLocked
	}
	return awaitV2Remove(v2ScopeKey(v2ConflictKeyPrefix, scope))
}

func activeV2Conflict() *syncengine.StoredConflict {
	scope, ok := currentV2Scope()
	if !ok {
		return nil
	}
	c, _ := (v2BrowserStateStore{}).LoadConflict(scope)
	return c
}

func activeV2ConflictComparison() (conflictcheckpoint.Comparison, bool) {
	c := activeV2Conflict()
	if c == nil {
		return conflictcheckpoint.Comparison{}, false
	}
	cmp, err := syncengine.CompareDatasetSnapshots(c.LocalJSON, c.ServerJSON)
	if err != nil || !cmp.Available {
		return conflictcheckpoint.Comparison{}, false
	}
	return cmp, true
}

// newV2EngineForScope constructs a v2 syncengine.Engine matching internal/websync:
// PreserveConflict stays nil so disjoint edits combine cleanly and overlapping edits
// pause in PhaseConflict with both copies kept instead of republishing whole copies.
func newV2EngineForScope(
	scope conflictcheckpoint.Scope,
	transport syncengine.Transport,
	cipher syncengine.Cipher,
	local syncengine.LocalDataset,
	state syncengine.StateStore,
) (*syncengine.Engine, error) {
	return syncengine.New(syncengine.Config{
		Scope:              scope,
		DeviceID:           syncDeviceID(),
		DeviceLabel:        "This browser",
		NewID:              id.New,
		ForOthers:          appstate.ChangesForOthers,
		HouseholdForOthers: appstate.DatasetForFile,
		OnStatus:           publishV2SyncStatus,
		HasLocalDataset:    func() bool { return hadLocalDataset && !uistate.SampleActive() },
		IsSample:           uistate.SampleActive,
		SnapshotsEquivalent: func(ctx context.Context, local, remote []byte) (bool, error) {
			app := appstate.Default
			if app == nil {
				return false, errors.New("app state unavailable")
			}
			return syncSnapshotsEquivalent(ctx, app, scope, local, remote)
		},
		LocalRevision: func() uint64 {
			if app := appstate.Default; app != nil {
				return app.Rev()
			}
			return ^uint64(0)
		},
	}, transport, cipher, local, state)
}

func ensureV2Engine() (*syncengine.Engine, bool) {
	scope, ok := currentV2Scope()
	if !ok {
		return nil, false
	}
	v2SyncCoord.mu.Lock()
	defer v2SyncCoord.mu.Unlock()
	if v2SyncCoord.engine != nil && v2SyncCoord.scope == scope {
		return v2SyncCoord.engine, true
	}
	eng, err := newV2EngineForScope(scope, v2WorkerTransport{}, v2WebCryptoCipher{workspaceID: scope.WorkspaceID}, v2LocalDatasetAdapter{scope: scope}, v2BrowserStateStore{})
	if err != nil {
		return nil, false
	}
	v2SyncCoord.engine = eng
	v2SyncCoord.scope = scope
	return eng, true
}

func publishV2SyncStatus(snap syncengine.StatusSnapshot) {
	cur := loadSyncStatus()
	next := syncStatus{
		State:   string(snap.Phase),
		Pending: snap.Pending,
		Message: snap.Message,
	}
	if snap.Phase == syncstate.PhaseSynced && snap.Arrived > 0 {
		next.Arrived = snap.Arrived
	} else if snap.Phase == syncstate.PhaseSynced || snap.Phase == syncstate.PhaseSyncing {
		next.Arrived = cur.Arrived
	}
	if snap.Phase == syncstate.PhaseSynced || snap.Phase == syncstate.PhaseSyncing {
		next.Replaced = cur.Replaced
	}
	if snap.Phase == syncstate.PhaseNewerApp {
		// These screens know no such state and would say "Synced". The message says what to do.
		next.State = string(syncstate.PhaseError)
	}
	if !snap.LastSyncedAt.IsZero() {
		next.LastSyncedAt = snap.LastSyncedAt.UTC().Format(time.RFC3339Nano)
	} else {
		next.LastSyncedAt = cur.LastSyncedAt
	}
	// A queued upload that only the user can place (C696) outlives any cycle of
	// this engine, which never reads that queue. Reporting the cycle's result
	// over it would say "Synced" while that work is still stranded.
	if uploadDecision() == syncstate.UploadRebind {
		next.State, next.Message, next.Pending = syncStateRebind, uistate.T("sync.rebindReason"), pendingSyncCount()
	}
	if next.State == string(syncstate.PhaseSynced) && pendingSyncCount() > 0 {
		next.State, next.Pending = "syncing", pendingSyncCount()
	}
	if cur.LegacyConflict && cur.State == "conflict" && snap.Phase == syncstate.PhaseSynced && next.State != syncStateRebind {
		next.State, next.Message, next.Pending, next.LegacyConflict = cur.State, cur.Message, pendingSyncCount(), true
	}
	// The stream found out that the person has to sign in again. A round that failed says less.
	if cur.AuthFailed && v2WatchPace.SignInAgain() && (snap.Phase == syncstate.PhaseSyncing || snap.Phase == syncstate.PhaseError) {
		next.AuthFailed, next.Message = true, cur.Message
	}
	if next.State == string(syncstate.PhaseSynced) {
		noteSyncActivity()
	}
	setSyncStatus(next)
	debtsHearOfSync(snap.Phase)
	if (snap.Phase == syncstate.PhaseError || snap.Phase == syncstate.PhaseSyncing) && !snap.NextRetryAt.IsZero() {
		scheduleV2Retry(time.Until(snap.NextRetryAt))
	} else if snap.Phase == syncstate.PhaseSynced || snap.Phase == syncstate.PhaseConflict || snap.Phase == syncstate.PhaseNewerApp {
		cancelV2Retry()
	}
}

func scheduleV2Retry(delay time.Duration) {
	if delay < time.Second {
		delay = time.Second
	}
	v2SyncCoord.mu.Lock()
	if v2SyncCoord.retryTimer != nil {
		v2SyncCoord.retryTimer.Stop()
	}
	v2SyncCoord.retryTimer = time.AfterFunc(delay, func() {
		requestV2Sync()
	})
	v2SyncCoord.mu.Unlock()
}

func cancelV2Retry() {
	v2SyncCoord.mu.Lock()
	if v2SyncCoord.retryTimer != nil {
		v2SyncCoord.retryTimer.Stop()
		v2SyncCoord.retryTimer = nil
	}
	v2SyncCoord.mu.Unlock()
}

func enqueueLocalCommitForV2Sync(workspace string, full bool, changes []store.RecordChange, fullDataset []byte) error {
	if browserstore.Locked() || syncApplyPaused {
		return nil
	}
	eng, ok := ensureV2Engine()
	if !ok {
		return nil
	}
	if pushBlockedReason() != "" {
		return nil
	}
	if workspace != activeWorkspaceID() {
		return nil
	}
	if len(changes) > 0 {
		if err := eng.EnqueueRecords(id.New(), changes); err != nil {
			logSyncError("enqueue v2 record batch failed", err)
			return err
		}
	} else if full && len(fullDataset) > 0 {
		if err := eng.EnqueueSnapshot(id.New(), fullDataset); err != nil {
			logSyncError("enqueue v2 snapshot batch failed", err)
			return err
		}
	} else {
		return nil
	}
	requestV2Sync()
	return nil
}

func requestV2Sync() {
	if browserstore.Locked() || syncApplyPaused || tabSuperseded() {
		return
	}
	scope, _ := currentV2Scope()
	eng, ok := ensureV2Engine()
	if !ok {
		return
	}
	if pushBlockedReason() != "" {
		settleSampleSyncStatus()
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
		defer cancel()
		if err := syncV2(ctx, eng, scope); err != nil {
			if errors.Is(err, syncengine.ErrLocalWaiting) {
				return // it goes on as soon as they are saved
			}
			if isUnimplementedRPC(err) {
				// Fallback gracefully if pointed at an older v1-only server.
				flushBackendSyncQueue()
				pullActiveWorkspaceFromBackend(true)
				return
			}
			logSyncError("v2 sync cycle failed", err)
		}
	}()
}

func isUnimplementedRPC(err error) bool { return rpcprotocol.IsCode(err, "Unimplemented") }

func startV2Watch() {
	scope, ok := currentV2Scope()
	if !ok {
		return
	}
	stopV2Watch()
	ctx, cancel := context.WithCancel(context.Background())
	wake := make(chan struct{}, 1)
	v2SyncCoord.mu.Lock()
	v2SyncCoord.watchCancel = cancel
	v2SyncCoord.watchWake = wake
	v2SyncCoord.mu.Unlock()
	go runV2WatchLoop(ctx, scope, wake)
	if browserstore.GetString(v2ScopeKey(v2UnsentKeyPrefix, scope)) != "" {
		requestV2Sync() // what was saved before the sign-in was confirmed
	}
}

func stopV2Watch() {
	v2SyncCoord.mu.Lock()
	cancel := v2SyncCoord.watchCancel
	v2SyncCoord.watchCancel = nil
	v2SyncCoord.watchWake = nil
	v2SyncCoord.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func wakeV2Watch() {
	v2SyncCoord.mu.Lock()
	wake := v2SyncCoord.watchWake
	v2SyncCoord.mu.Unlock()
	if wake != nil {
		select {
		case wake <- struct{}{}:
		default:
		}
	}
}

func runV2WatchLoop(ctx context.Context, scope conflictcheckpoint.Scope, wake <-chan struct{}) {
	for {
		if !waitForWatch(ctx, &v2WatchPace, wake) || browserstore.Locked() {
			return
		}
		pr := uistate.LoadPrefs().Normalize()
		if !backendSessionReady() || !backendConnectionActive(pr) {
			return
		}
		cursor, _ := (v2BrowserStateStore{}).LoadCursor(scope)
		stream, err := openWatchStream(ctx, normalizedBackendEndpoint(pr.ServerURL), effectiveServerToken(pr),
			backendrpc.MethodBlobSyncWatch, backendrpc.WatchRequest{
				Workspace: scope.WorkspaceID,
				Since:     cursor.AppliedSeq,
			})
		if isUnimplementedRPC(err) {
			// Older server without v2 BlobSync; stop v2 watch cleanly.
			return
		}
		if err == nil {
			healthy := time.AfterFunc(watchHealthyAfter, func() { watchWorks(&v2WatchPace) })
			for {
				var ev backendrpc.WatchEvent
				if err = stream.Recv(&ev); err != nil {
					stream.Cancel()
					break
				}
				watchWorks(&v2WatchPace)
				if ev.Workspace == scope.WorkspaceID {
					requestV2Sync()
				}
			}
			healthy.Stop()
		}
		if ctx.Err() != nil {
			return // ended on purpose, which is no failure
		}
		watchEnded(ctx, pr, &v2WatchPace, err)
	}
}

func preserveAndResolveV2Conflict(ctx context.Context, eng *syncengine.Engine, resolve func() error) error {
	if tabSuperseded() {
		return errTabSuperseded
	}
	return eng.ResolveAfterPreserve(ctx, func(conflict syncengine.StoredConflict, localJSON []byte) error {
		return preserveV2Conflict(ctx, conflict, localJSON)
	}, func() error {
		return firstUnsent(eng, resolve)
	})
}

func resolveV2ConflictKeepLocal() bool {
	if activeV2Conflict() == nil {
		return false
	}
	eng, ok := ensureV2Engine()
	if !ok {
		return false
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
		defer cancel()
		if err := preserveAndResolveV2Conflict(ctx, eng, func() error { return eng.ResolveKeepLocal(ctx) }); err != nil {
			logSyncError("resolve v2 conflict keep local failed", err)
			uistate.PostNotice(uistate.T("cloud1.keepLocalFailed", err.Error()), true)
			return
		}
		uistate.PostNotice(uistate.T("cloud1.keepLocalDone"), false)
	}()
	return true
}

func resolveV2ConflictUseServer() bool {
	if activeV2Conflict() == nil {
		return false
	}
	eng, ok := ensureV2Engine()
	if !ok {
		return false
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
		defer cancel()
		if err := preserveAndResolveV2Conflict(ctx, eng, func() error { return eng.ResolveUseServer(ctx) }); err != nil {
			logSyncError("resolve v2 conflict use server failed", err)
			uistate.PostNotice(uistate.T("cloud1.useServerFailed", err.Error()), true)
			return
		}
		uistate.PostNotice(uistate.T("cloud1.useServerDone"), false)
	}()
	return true
}

func resolveV2ConflictMerge(prefer syncengine.MergePreference) bool {
	if activeV2Conflict() == nil {
		return false
	}
	eng, ok := ensureV2Engine()
	if !ok {
		return false
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
		defer cancel()
		if err := preserveAndResolveV2Conflict(ctx, eng, func() error { _, err := eng.ResolveMerge(ctx, prefer); return err }); err != nil {
			logSyncError("resolve v2 conflict merge failed", err)
			uistate.PostNotice(uistate.T("cloud1.mergeFailed", err.Error()), true)
			return
		}
		uistate.PostNotice(uistate.T("cloud1.mergeDone"), false)
	}()
	return true
}

func clearV2ScopeState(workspaceID string) {
	scope, ok := currentV2Scope()
	if !ok {
		return
	}
	scope.WorkspaceID = strings.TrimSpace(workspaceID)
	if scope.Validate() != nil {
		return
	}
	lsRemove(v2ScopeKey(v2CursorKeyPrefix, scope))
	lsRemove(v2ScopeKey(v2ConflictKeyPrefix, scope))
	lsRemove(v2ScopeKey(v2UnsentKeyPrefix, scope))
	lsRemove(v2ScopeKey(v2PreCombineKeyPrefix, scope))
	st := v2BrowserStateStore{}
	if outbox, err := st.LoadOutbox(); err == nil {
		_ = st.SaveOutbox(syncengine.ClearOutboxForScope(outbox, scope))
	}
}
