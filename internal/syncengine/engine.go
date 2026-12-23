// SPDX-License-Identifier: MIT

package syncengine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/monstercameron/CashFlux/internal/backendrpc"
	"github.com/monstercameron/CashFlux/internal/backoff"
	"github.com/monstercameron/CashFlux/internal/conflictcheckpoint"
	"github.com/monstercameron/CashFlux/internal/store"
	"github.com/monstercameron/CashFlux/internal/syncstate"
)

// Sentinel errors returned by platform adapters so the engine can classify
// attention-required states cleanly without string matching.
var (
	ErrDataProtectionRequired = errors.New("syncengine: data protection passcode is required")
	ErrDatasetLocked          = errors.New("syncengine: dataset is locked")
	ErrWrongPasscode          = errors.New("syncengine: dataset encrypted with a different passcode")
	ErrIdentityUnknown        = errors.New("syncengine: signed-in account is unknown")
	ErrWorkspaceDeleted       = errors.New("syncengine: remote workspace has been deleted")
	ErrOffline                = errors.New("syncengine: device is offline")
	ErrNoActiveConflict       = errors.New("syncengine: no active conflict to resolve")
	ErrNewerApp               = errors.New("syncengine: another device uses a newer version")
	ErrHeadMismatch           = errors.New("syncengine: remote head changed before push")
	ErrConflictCopyOutdated   = errors.New("client data changed since the conflict was saved; merge is paused to protect your changes")
)

// supportedSchemaVersion and supportedBatchVersion default to this build's
// schema and batch format versions; tests override them to simulate updating
// an older device to a newer CashFlux release.
var (
	supportedSchemaVersion = store.SchemaVersion
	supportedBatchVersion  = BatchFormatVersion
)

// StatusSnapshot is the observable sync status published to the UI after every
// state transition.
type StatusSnapshot struct {
	Phase        syncstate.SyncPhase `json:"state"`
	Pending      int                 `json:"pending"`
	AppliedSeq   int64               `json:"appliedSeq"`
	LastSyncedAt time.Time           `json:"lastSyncedAt,omitempty"`
	Message      string              `json:"message,omitempty"`
	ConflictID   string              `json:"conflictId,omitempty"`
	NextRetryAt  time.Time           `json:"nextRetryAt,omitempty"`
}

// Transport abstracts the cashflux.v2.BlobSync RPC surface.
type Transport interface {
	AppendChanges(ctx context.Context, req backendrpc.AppendChangesRequest) (backendrpc.AppendChangesResponse, error)
	ListChanges(ctx context.Context, req backendrpc.ListChangesRequest) (backendrpc.ListChangesResponse, error)
	PutSnapshot(ctx context.Context, req backendrpc.PutSnapshotRequest) (backendrpc.PutSnapshotResponse, error)
	GetSnapshot(ctx context.Context, req backendrpc.GetSnapshotRequest) (backendrpc.GetSnapshotResponse, error)
}

// Cipher encrypts outbound v2 batches/snapshots and decrypts inbound blobs.
type Cipher interface {
	Ready() error
	Encrypt(ctx context.Context, plain []byte) ([]byte, error)
	Decrypt(ctx context.Context, ciphertext []byte) ([]byte, error)
}

// LocalDataset abstracts the live in-memory SQLite + durable local checkpoint
// store. All Apply* methods run live in place without reloading the page.
type LocalDataset interface {
	ExportRedactedJSON() ([]byte, error)
	ApplyRemoteChanges(changes []store.RecordChange) error
	ApplyRemoteSnapshot(snapshotJSON []byte) error
}

// StateStore persists per-workspace v2 cursors, the durable outbox, and
// scope-isolated conflict checkpoints.
type StateStore interface {
	LoadCursor(scope conflictcheckpoint.Scope) (WorkspaceCursor, error)
	SaveCursor(cursor WorkspaceCursor) error
	LoadOutbox() ([]OutboxEntry, error)
	SaveOutbox(entries []OutboxEntry) error
	LoadConflict(scope conflictcheckpoint.Scope) (*StoredConflict, error)
	SaveConflict(conflict StoredConflict) error
	ClearConflict(scope conflictcheckpoint.Scope) error
}

// Config configures an Engine instance.
type Config struct {
	Scope            conflictcheckpoint.Scope
	DeviceID         string
	DeviceLabel      string
	SnapshotInterval int
	PageLimit        int
	BaseBackoff      time.Duration
	MaxBackoff       time.Duration
	Now              func() time.Time
	NewID            func() string
	Logger           *slog.Logger
	OnStatus         func(StatusSnapshot)
	// PreserveConflict enables client-authoritative resolution only when the
	// caller has durably preserved both copies and validated the current client
	// snapshot. An error leaves the conflict and outbox untouched.
	PreserveConflict func(context.Context, StoredConflict, []byte) error
	// LocalRevision detects edits made while conflict copies are being saved.
	LocalRevision func() uint64
	// SnapshotsEquivalent compares portable copies whose attachment storage
	// representation differs, without treating distinct file contents as equal.
	SnapshotsEquivalent func(context.Context, []byte, []byte) (bool, error)
	// HasLocalDataset distinguishes an established local household from an
	// empty first-run client when bootstrapping a server snapshot.
	HasLocalDataset func() bool
	// ForOthers returns changes without what belongs to this device alone. What it leaves out is not
	// queued, and not sent when it was queued before. Without it everything is sent.
	ForOthers func([]store.RecordChange) []store.RecordChange
	// HouseholdForOthers does the same for a whole household, before it is sent. Without it everything
	// is sent.
	HouseholdForOthers func([]byte) ([]byte, error)
}

// Engine is the single serialized v2 BlobSync coordinator for one workspace
// scope. Push, pull, watch wakeups, and conflict resolutions all pass through
// opMu so push and pull can never race or overwrite newer local edits.
type Engine struct {
	cfg       Config
	transport Transport
	cipher    Cipher
	local     LocalDataset
	state     StateStore

	opMu sync.Mutex

	runMu               sync.Mutex
	running             bool
	pendingRun          bool
	offline             bool
	runningCancel       context.CancelFunc
	consecutiveFailures int
	status              StatusSnapshot
	deviceCounter       uint64
	resolvingClient     bool // protected by opMu
}

// New constructs a validated v2 sync Engine.
func New(cfg Config, transport Transport, cipher Cipher, local LocalDataset, state StateStore) (*Engine, error) {
	if err := cfg.Scope.Validate(); err != nil {
		return nil, fmt.Errorf("syncengine: invalid scope: %w", err)
	}
	if cfg.DeviceID == "" {
		return nil, errors.New("syncengine: device ID is required")
	}
	if transport == nil || cipher == nil || local == nil || state == nil {
		return nil, errors.New("syncengine: transport, cipher, local dataset, and state store are required")
	}
	if cfg.SnapshotInterval <= 0 {
		cfg.SnapshotInterval = DefaultSnapshotInterval
	}
	if cfg.PageLimit <= 0 || cfg.PageLimit > 1000 {
		cfg.PageLimit = 250
	}
	if cfg.BaseBackoff <= 0 {
		cfg.BaseBackoff = 2 * time.Second
	}
	if cfg.MaxBackoff <= 0 {
		cfg.MaxBackoff = 2 * time.Minute
	}
	if cfg.Now == nil {
		cfg.Now = func() time.Time { return time.Now().UTC() }
	}
	if cfg.Logger == nil {
		cfg.Logger = slog.Default()
	}
	if cfg.ForOthers != nil {
		state = sharedState{StateStore: state, forOthers: cfg.ForOthers}
	}
	e := &Engine{
		cfg:       cfg,
		transport: transport,
		cipher:    cipher,
		local:     local,
		state:     state,
		status:    StatusSnapshot{Phase: syncstate.PhaseLocal},
	}
	return e, nil
}

// Status returns the latest published StatusSnapshot.
func (e *Engine) Status() StatusSnapshot {
	e.runMu.Lock()
	defer e.runMu.Unlock()
	return e.status
}

func (e *Engine) setStatus(next StatusSnapshot, force bool) {
	e.runMu.Lock()
	if !force && !e.status.Phase.CanRoutineTransitionTo(next.Phase) {
		e.runMu.Unlock()
		return
	}
	e.status = next
	cb := e.cfg.OnStatus
	e.runMu.Unlock()
	if cb != nil {
		cb(next)
	}
}

// EnqueueRecords durably appends coalesced local record changes to the v2
// outbox. It never overwrites or drops any previously queued entry.
func (e *Engine) EnqueueRecords(changeID string, changes []store.RecordChange) error {
	if e.cfg.ForOthers != nil {
		changes = e.cfg.ForOthers(changes)
	}
	changes = store.CoalesceChanges(changes)
	if len(changes) == 0 {
		return nil
	}
	e.opMu.Lock()
	defer e.opMu.Unlock()

	cursor, err := e.state.LoadCursor(e.cfg.Scope)
	if err != nil {
		return e.recordStateReadFailure(err)
	}
	outbox, err := e.state.LoadOutbox()
	if err != nil {
		return e.recordStateReadFailure(err)
	}
	entry := OutboxEntry{
		ChangeID:    changeID,
		ServerID:    e.cfg.Scope.ServerID,
		AccountID:   e.cfg.Scope.AccountID,
		WorkspaceID: e.cfg.Scope.WorkspaceID,
		DeviceID:    e.cfg.DeviceID,
		BaseSeq:     cursor.AppliedSeq,
		Kind:        BatchKindRecords,
		Changes:     changes,
		QueuedAt:    e.cfg.Now(),
	}
	outbox = EnqueueOutbox(outbox, entry)
	if err := e.state.SaveOutbox(outbox); err != nil {
		return err
	}
	pending := len(OutboxForScope(outbox, e.cfg.Scope))
	cur := e.Status()
	cur.Pending = pending
	e.setStatus(cur, true)
	return nil
}

// EnqueueSnapshot durably queues a full encrypted snapshot batch (used for
// initial bootstrap or explicit replace/import operations).
func (e *Engine) EnqueueSnapshot(changeID string, snapshotJSON []byte) error {
	if len(snapshotJSON) == 0 || !json.Valid(snapshotJSON) {
		return errors.New("syncengine: snapshot JSON is invalid")
	}
	e.opMu.Lock()
	defer e.opMu.Unlock()

	cursor, err := e.state.LoadCursor(e.cfg.Scope)
	if err != nil {
		return e.recordStateReadFailure(err)
	}
	outbox, err := e.state.LoadOutbox()
	if err != nil {
		return e.recordStateReadFailure(err)
	}
	entry := OutboxEntry{
		ChangeID:     changeID,
		ServerID:     e.cfg.Scope.ServerID,
		AccountID:    e.cfg.Scope.AccountID,
		WorkspaceID:  e.cfg.Scope.WorkspaceID,
		DeviceID:     e.cfg.DeviceID,
		BaseSeq:      cursor.AppliedSeq,
		Kind:         BatchKindSnapshot,
		SnapshotJSON: append(json.RawMessage(nil), snapshotJSON...),
		QueuedAt:     e.cfg.Now(),
	}
	outbox = EnqueueOutbox(outbox, entry)
	if err := e.state.SaveOutbox(outbox); err != nil {
		return err
	}
	pending := len(OutboxForScope(outbox, e.cfg.Scope))
	cur := e.Status()
	cur.Pending = pending
	e.setStatus(cur, true)
	return nil
}

// NotifyOffline marks the device offline without clobbering attention states
// (conflict, locked, rebind, needs-data-protection, identity-unknown).
func (e *Engine) NotifyOffline() {
	e.runMu.Lock()
	e.offline = true
	cur := e.status
	cancel := e.runningCancel
	e.runMu.Unlock()
	if cancel != nil {
		cancel()
	}
	cur.Phase = syncstate.PhaseOffline
	e.setStatus(cur, false)
}

// NotifyOnline clears the offline flag and resets backoff so the next sync
// attempt runs immediately.
func (e *Engine) NotifyOnline() {
	e.runMu.Lock()
	e.offline = false
	e.consecutiveFailures = 0
	e.runMu.Unlock()
}

// NextRetryDelay returns the exponential backoff delay for the current failure
// streak, or 0 when healthy.
func (e *Engine) NextRetryDelay() time.Duration {
	e.runMu.Lock()
	failures := e.consecutiveFailures
	e.runMu.Unlock()
	if failures <= 0 {
		return 0
	}
	return backoff.Delay(failures-1, e.cfg.BaseBackoff, e.cfg.MaxBackoff)
}

// RequestSync runs SyncOnce and coalesces any concurrent requests that arrive
// while a cycle is already running (guaranteeing watch events and edits are
// never silently dropped).
func (e *Engine) RequestSync(ctx context.Context) error {
	e.runMu.Lock()
	if e.running {
		e.pendingRun = true
		e.runMu.Unlock()
		return nil
	}
	e.running = true
	e.pendingRun = false
	runCtx, cancel := context.WithCancel(ctx)
	e.runningCancel = cancel
	e.runMu.Unlock()

	defer func() {
		cancel()
		e.runMu.Lock()
		e.running = false
		e.runningCancel = nil
		e.runMu.Unlock()
	}()

	var lastErr error
	for {
		lastErr = e.SyncOnce(runCtx)
		e.runMu.Lock()
		again := e.pendingRun && ctx.Err() == nil && (lastErr == nil || (errors.Is(lastErr, context.Canceled) && !e.offline))
		e.pendingRun = false
		if again && runCtx.Err() != nil {
			cancel()
			runCtx, cancel = context.WithCancel(ctx)
			e.runningCancel = cancel
		}
		e.runMu.Unlock()
		if !again {
			return lastErr
		}
	}
}

// SyncOnce executes one serialized v2 pull → reconcile → live-apply → push →
// compaction cycle.
func (e *Engine) SyncOnce(ctx context.Context) error {
	e.opMu.Lock()
	defer e.opMu.Unlock()
	return e.syncOnceLocked(ctx)
}

func (e *Engine) syncOnceLocked(ctx context.Context) error {
	e.runMu.Lock()
	isOffline := e.offline
	e.runMu.Unlock()

	outbox, err := e.state.LoadOutbox()
	if err != nil {
		return e.recordStateReadFailure(err)
	}
	pending := len(OutboxForScope(outbox, e.cfg.Scope))

	cursor, err := e.state.LoadCursor(e.cfg.Scope)
	if err != nil {
		return e.recordStateReadFailure(err)
	}
	if cursor.ServerID == "" {
		cursor.ServerID = e.cfg.Scope.ServerID
		cursor.AccountID = e.cfg.Scope.AccountID
		cursor.WorkspaceID = e.cfg.Scope.WorkspaceID
	}

	// Never clobber an unresolved conflict with background sync.
	existingConflict, err := e.state.LoadConflict(e.cfg.Scope)
	if err != nil {
		return e.recordStateReadFailure(err)
	}
	if existingConflict != nil && existingConflict.Checkpoint.State == conflictcheckpoint.StateKept {
		if snapshotNewer(existingConflict.ServerJSON) {
			return e.recordNewerAppLocked(cursor)
		}
		if e.cfg.PreserveConflict != nil && !e.resolvingClient && !existingConflict.RequiresReview && !isOffline && e.cipher.Ready() == nil {
			return e.resolveClientConflictLocked(ctx, *existingConflict)
		}
		message := "Your changes conflict with another device. Review copies to choose what to keep."
		if existingConflict.RequiresReview {
			message = "Another device keeps changing the server copy. Review the preserved copies and choose which device should win."
		}
		e.setStatus(StatusSnapshot{
			Phase:      syncstate.PhaseConflict,
			Pending:    pending,
			AppliedSeq: cursor.AppliedSeq,
			ConflictID: existingConflict.Checkpoint.ID,
			Message:    message,
		}, true)
		return nil
	}

	if err := e.cipher.Ready(); err != nil {
		phase := classifyCipherError(err)
		e.setStatus(StatusSnapshot{
			Phase:      phase,
			Pending:    pending,
			AppliedSeq: cursor.AppliedSeq,
			Message:    err.Error(),
		}, true)
		return err
	}

	if isOffline {
		e.setStatus(StatusSnapshot{
			Phase:      syncstate.PhaseOffline,
			Pending:    pending,
			AppliedSeq: cursor.AppliedSeq,
		}, false)
		return ErrOffline
	}

	e.setStatus(StatusSnapshot{
		Phase:      syncstate.PhaseSyncing,
		Pending:    pending,
		AppliedSeq: cursor.AppliedSeq,
	}, true)

	const maxHeadMismatchRounds = 4
	for round := 0; ; round++ {
		// Step 1: Pull and reconcile remote changes from v2 BlobSync.
		if err := e.pullAndReconcileLocked(ctx, &cursor); err != nil {
			return e.recordFailureLocked(cursor, err)
		}

		// If pull created a conflict checkpoint, stop before pushing.
		if conflict, loadErr := e.state.LoadConflict(e.cfg.Scope); loadErr != nil {
			return e.recordStateReadFailure(loadErr)
		} else if conflict != nil && conflict.Checkpoint.State == conflictcheckpoint.StateKept {
			if e.cfg.PreserveConflict != nil && !e.resolvingClient && !conflict.RequiresReview {
				return e.resolveClientConflictLocked(ctx, *conflict)
			}
			return nil
		}

		// Step 2: Push all outbox entries for this scope (and loop if new ones
		// arrived cleanly during push). If another device appended between pull
		// and push, pull its changes and try again in this same cycle without
		// recording an error.
		err := e.pushOutboxLocked(ctx, &cursor)
		if err == nil {
			break
		}
		if errors.Is(err, ErrHeadMismatch) && round+1 < maxHeadMismatchRounds && ctx.Err() == nil {
			continue
		}
		return e.recordFailureLocked(cursor, err)
	}

	// Step 3: Upload a compacted snapshot when needed (first sync or every
	// SnapshotInterval changes).
	if err := e.maybeUploadSnapshotLocked(ctx, &cursor); err != nil {
		// Compaction failure is non-fatal to already-appended changes, but
		// log and let the next cycle retry compaction.
		e.cfg.Logger.Warn("v2 snapshot compaction skipped", "workspace", e.cfg.Scope.WorkspaceID, "err", err)
	}

	if err := e.state.SaveCursor(cursor); err != nil {
		return err
	}

	outbox, _ = e.state.LoadOutbox()
	remaining := len(OutboxForScope(outbox, e.cfg.Scope))
	e.runMu.Lock()
	e.consecutiveFailures = 0
	e.runMu.Unlock()
	e.setStatus(StatusSnapshot{
		Phase:        syncstate.PhaseSynced,
		Pending:      remaining,
		AppliedSeq:   cursor.AppliedSeq,
		LastSyncedAt: e.cfg.Now(),
	}, true)
	return nil
}

// resolveClientConflictLocked only publishes the live client after an explicit
// preservation callback succeeds. A recursive sync may discover a newer remote
// conflict; resolvingClient leaves that conflict intact for the next cycle.
func (e *Engine) resolveClientConflictLocked(ctx context.Context, conflict StoredConflict) error {
	if snapshotNewer(conflict.ServerJSON) {
		cursor, _ := e.state.LoadCursor(e.cfg.Scope)
		return e.recordNewerAppLocked(cursor)
	}
	var localRevision uint64
	if e.cfg.LocalRevision != nil {
		localRevision = e.cfg.LocalRevision()
	}
	localJSON, err := e.local.ExportRedactedJSON()
	if err == nil {
		_, err = store.Import(localJSON)
	}
	if err == nil {
		_, err = store.Import(conflict.ServerJSON)
	}
	if err == nil {
		err = CheckDestructiveGuard(conflict.ServerJSON, localJSON, false)
	}
	if err == nil {
		err = e.cfg.PreserveConflict(ctx, conflict, localJSON)
	}
	if err == nil && e.cfg.LocalRevision != nil && e.cfg.LocalRevision() != localRevision {
		err = errors.New("client data changed while protecting copies; retry with the latest data")
	}
	if err != nil {
		status := e.Status()
		status.Phase = syncstate.PhaseConflict
		status.ConflictID = conflict.Checkpoint.ID
		status.Message = "Client sync is paused while its conflict copies are protected: " + err.Error()
		e.setStatus(status, true)
		return err
	}
	cursor, err := e.state.LoadCursor(e.cfg.Scope)
	if err != nil {
		return e.recordStateReadFailure(err)
	}
	age := e.cfg.Now().Sub(cursor.LastAuthorityAt)
	if cursor.LastAuthorityHash == HashBytes(localJSON) && !cursor.LastAuthorityAt.IsZero() && age >= 0 && age < 2*time.Minute {
		conflict.LocalJSON = append(json.RawMessage(nil), localJSON...)
		conflict.RequiresReview = true
		if err := e.state.SaveConflict(conflict); err != nil {
			return e.recordStateReadFailure(err)
		}
		status := e.Status()
		status.Phase, status.ConflictID = syncstate.PhaseConflict, conflict.Checkpoint.ID
		status.Message = "Another device keeps changing the server copy. Review the preserved copies and choose which device should win."
		e.setStatus(status, true)
		return nil
	}
	e.resolvingClient = true
	defer func() { e.resolvingClient = false }()
	return e.commitResolvedDatasetLocked(ctx, localJSON, conflict.ServerHeadSeq, true)
}

// Preserve the last known pending count when protected sync state cannot be
// read. Reporting zero or synced would hide work that has not been recovered.
func (e *Engine) recordStateReadFailure(err error) error {
	status := e.Status()
	status.Phase = syncstate.PhaseError
	status.Message = err.Error()
	e.setStatus(status, true)
	return err
}

// SnapshotNewer reports whether raw JSON declares a dataset schemaVersion
// newer than this build supports.
func SnapshotNewer(raw []byte) bool {
	return snapshotNewer(raw)
}

func snapshotNewer(raw []byte) bool {
	var header struct {
		SchemaVersion int `json:"schemaVersion"`
	}
	return json.Unmarshal(raw, &header) == nil && header.SchemaVersion > supportedSchemaVersion
}

func isHeadMismatchError(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, ErrHeadMismatch) {
		return true
	}
	return strings.Contains(strings.ToLower(err.Error()), "workspace head has advanced")
}

func (e *Engine) recordNewerAppLocked(cursor WorkspaceCursor) error {
	outbox, _ := e.state.LoadOutbox()
	pending := len(OutboxForScope(outbox, e.cfg.Scope))
	e.setStatus(StatusSnapshot{
		Phase:      syncstate.PhaseNewerApp,
		Pending:    pending,
		AppliedSeq: cursor.AppliedSeq,
	}, true)
	return ErrNewerApp
}

func (e *Engine) recordFailureLocked(cursor WorkspaceCursor, err error) error {
	outbox, _ := e.state.LoadOutbox()
	pending := len(OutboxForScope(outbox, e.cfg.Scope))
	phase := classifySyncError(err)
	e.runMu.Lock()
	isOffline := e.offline
	e.runMu.Unlock()
	if isOffline && errors.Is(err, context.Canceled) {
		phase = syncstate.PhaseOffline
	}

	var nextRetry time.Time
	if phase == syncstate.PhaseError || phase == syncstate.PhaseOffline {
		e.runMu.Lock()
		e.consecutiveFailures++
		delay := backoff.Delay(e.consecutiveFailures-1, e.cfg.BaseBackoff, e.cfg.MaxBackoff)
		e.runMu.Unlock()
		nextRetry = e.cfg.Now().Add(delay)
	}
	message := err.Error()
	if phase == syncstate.PhaseNewerApp {
		message = ""
		err = ErrNewerApp
	} else if errors.Is(err, ErrHeadMismatch) {
		message = "Another device updated this workspace at the same time. Sync will try again shortly."
		err = ErrHeadMismatch
	}
	e.setStatus(StatusSnapshot{
		Phase:       phase,
		Pending:     pending,
		AppliedSeq:  cursor.AppliedSeq,
		Message:     message,
		NextRetryAt: nextRetry,
	}, true)
	return err
}

func classifyCipherError(err error) syncstate.SyncPhase {
	switch {
	case errors.Is(err, ErrDataProtectionRequired):
		return syncstate.PhaseNeedsDataProtection
	case errors.Is(err, ErrWrongPasscode):
		return syncstate.PhaseLockedDifferentPasscode
	case errors.Is(err, ErrDatasetLocked):
		return syncstate.PhaseLocked
	default:
		return syncstate.PhaseError
	}
}

func classifySyncError(err error) syncstate.SyncPhase {
	switch {
	case errors.Is(err, ErrDataProtectionRequired):
		return syncstate.PhaseNeedsDataProtection
	case errors.Is(err, ErrWrongPasscode):
		return syncstate.PhaseLockedDifferentPasscode
	case errors.Is(err, ErrDatasetLocked):
		return syncstate.PhaseLocked
	case errors.Is(err, ErrIdentityUnknown):
		return syncstate.PhaseIdentityUnknown
	case errors.Is(err, ErrOffline):
		return syncstate.PhaseOffline
	case errors.Is(err, ErrNewerApp):
		return syncstate.PhaseNewerApp
	default:
		return syncstate.PhaseError
	}
}

func (e *Engine) pullAndReconcileLocked(ctx context.Context, cursor *WorkspaceCursor) error {
	firstPage, err := e.transport.ListChanges(ctx, backendrpc.ListChangesRequest{
		Workspace: e.cfg.Scope.WorkspaceID,
		Since:     cursor.AppliedSeq,
		Limit:     e.cfg.PageLimit,
	})
	if err != nil {
		return fmt.Errorf("list v2 changes: %w", err)
	}
	if firstPage.Head == cursor.AppliedSeq {
		return nil
	}
	if firstPage.Head < cursor.AppliedSeq {
		return e.reconcileServerRollbackLocked(ctx, cursor, firstPage.Head)
	}

	outbox, err := e.state.LoadOutbox()
	if err != nil {
		return err
	}
	localPending, localHasSnapshot := FlattenedPendingChanges(outbox, e.cfg.Scope)
	localDirty := len(localPending) > 0 || localHasSnapshot

	truncated := DetectLogTruncation(cursor.AppliedSeq, firstPage.Head, firstPage.Changes)
	needsSnapshotBootstrap := truncated || cursor.AppliedSeq == 0

	if needsSnapshotBootstrap {
		snap, err := e.transport.GetSnapshot(ctx, backendrpc.GetSnapshotRequest{Workspace: e.cfg.Scope.WorkspaceID})
		if err != nil {
			return fmt.Errorf("get v2 snapshot: %w", err)
		}
		if snap.Found {
			plainSnap, err := e.cipher.Decrypt(ctx, snap.Blob)
			if err != nil {
				return fmt.Errorf("decrypt v2 snapshot: %w", err)
			}
			if snapshotNewer(plainSnap) {
				return ErrNewerApp
			}
			tailBatches, head, err := e.fetchAndDecryptChangesLocked(ctx, snap.CoversSeq, firstPage.Head, cursor)
			if err != nil {
				return err
			}
			serverJSON, err := materializeSnapshotWithBatches(plainSnap, tailBatches)
			if err != nil {
				return err
			}
			if !localDirty && e.cfg.PreserveConflict != nil && e.cfg.HasLocalDataset != nil && e.cfg.HasLocalDataset() {
				localJSON, matches, compareErr := e.compareCurrentClient(ctx, serverJSON)
				if compareErr != nil {
					return compareErr
				}
				localDirty = !matches
				if !localDirty {
					// Identical server data needs only an acknowledgment; the
					// established client remains the authoritative copy.
					cursor.AppliedSeq = head
					if snap.CoversSeq > cursor.SnapshotSeq {
						cursor.SnapshotSeq = snap.CoversSeq
						cursor.ChangesSinceSnapshot = 0
					}
					cursor.LastSyncedHash = HashBytes(localJSON)
					return e.state.SaveCursor(*cursor)
				}
			}
			if localDirty {
				return e.enterConflictLocked(*cursor, serverJSON, head, nil, localPending)
			}
			if err := e.applyRemoteSnapshotLocked(cursor, serverJSON, head, snap.CoversSeq); err != nil {
				return err
			}
			return nil
		}
		if truncated {
			return errors.New("syncengine: remote change log was pruned and no snapshot is available")
		}
	}

	// Normal incremental catch-up: decrypt firstPage + any subsequent pages.
	// Any change already in our own outbox (e.g. a prior AppendChanges that
	// committed on the server before its reply dropped) is acknowledged
	// idempotently instead of being treated as a remote conflict.
	pendingIDs := make(map[string]bool)
	for _, entry := range OutboxForScope(outbox, e.cfg.Scope) {
		pendingIDs[entry.ChangeID] = true
	}
	remoteBatches, ackedFromPull, head, err := e.decryptAndPageChangesLocked(ctx, firstPage, cursor, pendingIDs)
	if err != nil {
		return err
	}
	if len(ackedFromPull) > 0 {
		outbox = RemoveOutboxByIDs(outbox, ackedFromPull)
		if err := e.state.SaveOutbox(outbox); err != nil {
			return err
		}
		localPending, localHasSnapshot = FlattenedPendingChanges(outbox, e.cfg.Scope)
		localDirty = len(localPending) > 0 || localHasSnapshot
	}
	if len(remoteBatches) == 0 {
		// All new log entries were our own already-applied changes.
		cursor.AppliedSeq = head
		return e.state.SaveCursor(*cursor)
	}
	// An established client is authoritative even when it has no pending
	// edits. A server-only batch must be preserved before publishing that
	// client, rather than silently changing the client's records.
	if e.cfg.PreserveConflict != nil && e.cfg.HasLocalDataset != nil && e.cfg.HasLocalDataset() {
		serverJSON, err := e.buildServerPreviewLocked(ctx, cursor, remoteBatches)
		if err != nil {
			return err
		}
		if !localDirty {
			localJSON, matches, err := e.compareCurrentClient(ctx, serverJSON)
			if err != nil {
				return err
			}
			if matches {
				cursor.AppliedSeq = head
				cursor.ChangesSinceSnapshot += len(remoteBatches)
				cursor.LastSyncedHash = HashBytes(localJSON)
				return e.state.SaveCursor(*cursor)
			}
		}
		return e.enterConflictLocked(*cursor, serverJSON, head, nil, localPending)
	}

	rec := ReconcileBatches(localPending, localHasSnapshot, remoteBatches)
	if rec.HasConflict {
		serverJSON, err := e.buildServerPreviewLocked(ctx, cursor, remoteBatches)
		if err != nil {
			return err
		}
		return e.enterConflictLocked(*cursor, serverJSON, head, rec.CollidingKeys, localPending)
	}

	// Clean live-apply (either fast-forward or non-overlapping auto-merge!).
	if len(rec.ApplySnapshotJSON) > 0 {
		serverJSON, err := materializeSnapshotWithBatches(rec.ApplySnapshotJSON, []ChangeBatch{{
			Version:     BatchFormatVersion,
			ChangeID:    "tail",
			WorkspaceID: e.cfg.Scope.WorkspaceID,
			DeviceID:    "remote",
			Kind:        BatchKindRecords,
			Changes:     rec.ApplyRecords,
		}})
		if err != nil && len(rec.ApplyRecords) > 0 {
			return err
		}
		if len(rec.ApplyRecords) == 0 {
			serverJSON = rec.ApplySnapshotJSON
		}
		return e.applyRemoteSnapshotLocked(cursor, serverJSON, head, cursor.SnapshotSeq)
	}

	if len(rec.ApplyRecords) > 0 {
		if err := e.local.ApplyRemoteChanges(rec.ApplyRecords); err != nil {
			return fmt.Errorf("apply remote v2 changes: %w", err)
		}
	}
	cursor.AppliedSeq = head
	cursor.ChangesSinceSnapshot += len(remoteBatches)
	if len(localPending) == 0 {
		if exported, err := e.local.ExportRedactedJSON(); err == nil {
			cursor.LastSyncedHash = HashBytes(exported)
		}
	}
	return e.state.SaveCursor(*cursor)
}

func (e *Engine) snapshotsEquivalent(ctx context.Context, local, remote []byte) (bool, error) {
	if e.cfg.SnapshotsEquivalent != nil {
		return e.cfg.SnapshotsEquivalent(ctx, local, remote)
	}
	return HashBytes(local) == HashBytes(remote), nil
}

func (e *Engine) compareCurrentClient(ctx context.Context, server []byte) ([]byte, bool, error) {
	if err := ctx.Err(); err != nil {
		return nil, false, err
	}
	var revision uint64
	if e.cfg.LocalRevision != nil {
		revision = e.cfg.LocalRevision()
	}
	local, err := e.local.ExportRedactedJSON()
	if err != nil {
		return nil, false, fmt.Errorf("inspect existing local dataset: %w", err)
	}
	matches, err := e.snapshotsEquivalent(ctx, local, server)
	if err != nil {
		return nil, false, fmt.Errorf("compare client and server copies: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return nil, false, err
	}
	if e.cfg.LocalRevision != nil && e.cfg.LocalRevision() != revision {
		return nil, false, errors.New("client data changed while comparing copies; retry with the latest data")
	}
	return local, matches, nil
}

func (e *Engine) applyRemoteSnapshotLocked(cursor *WorkspaceCursor, serverJSON []byte, head, snapshotSeq int64) error {
	if snapshotNewer(serverJSON) {
		return ErrNewerApp
	}
	prevJSON, _ := e.local.ExportRedactedJSON()
	if cursor.AppliedSeq > 0 {
		if err := CheckDestructiveGuard(prevJSON, serverJSON, false); err != nil {
			return fmt.Errorf("destructive remote snapshot blocked: %w", err)
		}
	}
	if err := e.local.ApplyRemoteSnapshot(serverJSON); err != nil {
		return fmt.Errorf("apply remote v2 snapshot: %w", err)
	}
	cursor.AppliedSeq = head
	if snapshotSeq > cursor.SnapshotSeq {
		cursor.SnapshotSeq = snapshotSeq
		cursor.ChangesSinceSnapshot = 0
	}
	cursor.LastSyncedHash = HashBytes(serverJSON)
	return e.state.SaveCursor(*cursor)
}

// reconcileServerRollbackLocked handles a server whose head dropped below our
// last applied sequence (for example after restoring an older server backup).
// The server's log is treated as diverged: read its current copy and enter the
// existing conflict path so both safety copies are preserved and nothing is
// silently replaced.
func (e *Engine) reconcileServerRollbackLocked(ctx context.Context, cursor *WorkspaceCursor, serverHead int64) error {
	outbox, err := e.state.LoadOutbox()
	if err != nil {
		return err
	}
	localPending, _ := FlattenedPendingChanges(outbox, e.cfg.Scope)

	snap, err := e.transport.GetSnapshot(ctx, backendrpc.GetSnapshotRequest{Workspace: e.cfg.Scope.WorkspaceID})
	if err != nil {
		return fmt.Errorf("get v2 snapshot after server rollback: %w", err)
	}
	var serverJSON []byte
	head := serverHead
	switch {
	case snap.Found:
		plainSnap, err := e.cipher.Decrypt(ctx, snap.Blob)
		if err != nil {
			return fmt.Errorf("decrypt v2 snapshot after server rollback: %w", err)
		}
		if snapshotNewer(plainSnap) {
			return ErrNewerApp
		}
		tailBatches, tailHead, err := e.fetchAndDecryptChangesLocked(ctx, snap.CoversSeq, serverHead, &WorkspaceCursor{})
		if err != nil {
			return err
		}
		head = tailHead
		serverJSON, err = materializeSnapshotWithBatches(plainSnap, tailBatches)
		if err != nil {
			return err
		}
	case serverHead > 0:
		batches, fetchedHead, err := e.fetchAndDecryptChangesLocked(ctx, 0, serverHead, &WorkspaceCursor{})
		if err != nil {
			return err
		}
		if len(batches) == 0 {
			return errors.New("syncengine: remote change log was pruned and no snapshot is available")
		}
		head = fetchedHead
		serverJSON, err = materializeSnapshotWithBatches(nil, batches)
		if err != nil {
			return err
		}
	default:
		db, err := store.NewMemory()
		if err != nil {
			return fmt.Errorf("syncengine: open empty preview store: %w", err)
		}
		defer db.Close()
		serverJSON, err = exportJSONFromStore(db)
		if err != nil {
			return fmt.Errorf("syncengine: export empty preview dataset: %w", err)
		}
	}
	return e.enterConflictLocked(*cursor, serverJSON, head, nil, localPending)
}

func (e *Engine) fetchAndDecryptChangesLocked(ctx context.Context, since, knownHead int64, cursor *WorkspaceCursor) ([]ChangeBatch, int64, error) {
	head := knownHead
	var all []ChangeBatch
	pos := since
	for {
		page, err := e.transport.ListChanges(ctx, backendrpc.ListChangesRequest{
			Workspace: e.cfg.Scope.WorkspaceID,
			Since:     pos,
			Limit:     e.cfg.PageLimit,
		})
		if err != nil {
			return nil, head, fmt.Errorf("list v2 tail changes: %w", err)
		}
		if page.Head > head {
			head = page.Head
		}
		if len(page.Changes) == 0 {
			break
		}
		for _, ch := range page.Changes {
			pos = ch.Seq
			if cursor.HasAcked(ch.ChangeID) {
				continue
			}
			plain, err := e.cipher.Decrypt(ctx, ch.Blob)
			if err != nil {
				return nil, head, fmt.Errorf("decrypt v2 change seq %d: %w", ch.Seq, err)
			}
			batch, err := DecodeChangeBatch(plain)
			if err != nil {
				if errors.Is(err, ErrNewerApp) {
					return nil, head, ErrNewerApp
				}
				return nil, head, fmt.Errorf("decode v2 change seq %d: %w", ch.Seq, err)
			}
			all = append(all, batch)
		}
		if pos >= head {
			break
		}
	}
	return all, head, nil
}

func (e *Engine) decryptAndPageChangesLocked(ctx context.Context, firstPage backendrpc.ListChangesResponse, cursor *WorkspaceCursor, pendingIDs map[string]bool) ([]ChangeBatch, map[string]bool, int64, error) {
	head := firstPage.Head
	var all []ChangeBatch
	var ackedFromPull map[string]bool
	pos := cursor.AppliedSeq
	page := firstPage
	for {
		for _, ch := range page.Changes {
			pos = ch.Seq
			if cursor.HasAcked(ch.ChangeID) {
				continue
			}
			if pendingIDs[ch.ChangeID] {
				cursor.RecordAck(ch.ChangeID, ch.Seq)
				if ackedFromPull == nil {
					ackedFromPull = make(map[string]bool)
				}
				ackedFromPull[ch.ChangeID] = true
				continue
			}
			plain, err := e.cipher.Decrypt(ctx, ch.Blob)
			if err != nil {
				return nil, ackedFromPull, head, fmt.Errorf("decrypt v2 change seq %d: %w", ch.Seq, err)
			}
			batch, err := DecodeChangeBatch(plain)
			if err != nil {
				if errors.Is(err, ErrNewerApp) {
					return nil, ackedFromPull, head, ErrNewerApp
				}
				return nil, ackedFromPull, head, fmt.Errorf("decode v2 change seq %d: %w", ch.Seq, err)
			}
			all = append(all, batch)
		}
		if pos >= head || len(page.Changes) == 0 {
			break
		}
		var err error
		page, err = e.transport.ListChanges(ctx, backendrpc.ListChangesRequest{
			Workspace: e.cfg.Scope.WorkspaceID,
			Since:     pos,
			Limit:     e.cfg.PageLimit,
		})
		if err != nil {
			return nil, ackedFromPull, head, fmt.Errorf("list next v2 change page: %w", err)
		}
		if page.Head > head {
			head = page.Head
		}
	}
	return all, ackedFromPull, head, nil
}

func (e *Engine) buildServerPreviewLocked(ctx context.Context, cursor *WorkspaceCursor, remoteBatches []ChangeBatch) ([]byte, error) {
	// Prefer authoritative server snapshot + tail so local unpushed edits
	// cannot pollute the server copy shown in the conflict diff.
	snap, err := e.transport.GetSnapshot(ctx, backendrpc.GetSnapshotRequest{Workspace: e.cfg.Scope.WorkspaceID})
	if err == nil && snap.Found {
		plainSnap, decErr := e.cipher.Decrypt(ctx, snap.Blob)
		if decErr == nil {
			if snapshotNewer(plainSnap) {
				return nil, ErrNewerApp
			}
			tail, _, tailErr := e.fetchAndDecryptChangesLocked(ctx, snap.CoversSeq, cursor.AppliedSeq, &WorkspaceCursor{})
			if errors.Is(tailErr, ErrNewerApp) {
				return nil, ErrNewerApp
			}
			if tailErr == nil {
				if preview, matErr := materializeSnapshotWithBatches(plainSnap, tail); matErr == nil {
					return preview, nil
				} else if errors.Is(matErr, ErrNewerApp) {
					return nil, ErrNewerApp
				}
			}
		}
	}
	// Fallback when no server snapshot exists yet: start from local dataset
	// with remote batches applied on top in a disposable SQLite store.
	localJSON, err := e.local.ExportRedactedJSON()
	if err != nil {
		return nil, err
	}
	return materializeSnapshotWithBatches(localJSON, remoteBatches)
}

func (e *Engine) enterConflictLocked(cursor WorkspaceCursor, serverJSON []byte, serverHead int64, colliding []RecordKey, localPending []store.RecordChange) error {
	if snapshotNewer(serverJSON) {
		return ErrNewerApp
	}
	localJSON, err := e.local.ExportRedactedJSON()
	if err != nil {
		return fmt.Errorf("export local dataset for conflict checkpoint: %w", err)
	}
	_, counts, _ := DatasetToCheckpointSnapshot(localJSON)
	if counts == nil {
		counts = map[string]int{}
	}
	e.deviceCounter++
	checkpointID := e.nextID()
	cp := conflictcheckpoint.Checkpoint{
		ID:    checkpointID,
		Scope: e.cfg.Scope,
		CreatedAt: conflictcheckpoint.RevisionOrder{
			DatasetRevision: uint64(max(serverHead, 0)),
			DeviceCounter:   e.deviceCounter,
		},
		CreatedWallTime: e.cfg.Now(),
		Origin:          conflictcheckpoint.OriginRejectedPush,
		BaseVersion:     uint64(max(cursor.AppliedSeq, 0)),
		DeviceLabel:     e.cfg.DeviceLabel,
		RecordCounts:    counts,
		State:           conflictcheckpoint.StateKept,
	}
	stored := StoredConflict{
		Checkpoint:     cp,
		LocalJSON:      append(json.RawMessage(nil), localJSON...),
		ServerJSON:     append(json.RawMessage(nil), serverJSON...),
		ServerHeadSeq:  serverHead,
		CollidingKeys:  colliding,
		PendingChanges: localPending,
	}
	if err := e.state.SaveConflict(stored); err != nil {
		return fmt.Errorf("save conflict checkpoint: %w", err)
	}
	outbox, _ := e.state.LoadOutbox()
	pending := len(OutboxForScope(outbox, e.cfg.Scope))
	e.setStatus(StatusSnapshot{
		Phase:      syncstate.PhaseConflict,
		Pending:    pending,
		AppliedSeq: cursor.AppliedSeq,
		ConflictID: checkpointID,
		Message:    "Your changes conflict with another device. Review copies to choose what to keep.",
	}, true)
	return nil
}

func (e *Engine) pushOutboxLocked(ctx context.Context, cursor *WorkspaceCursor) error {
	for {
		outbox, err := e.state.LoadOutbox()
		if err != nil {
			return err
		}
		mine := OutboxForScope(outbox, e.cfg.Scope)
		if len(mine) == 0 {
			// Durable dirty safety net: if this workspace has never synced yet
			// (AppliedSeq == 0) and has local content differing from last synced
			// hash, seed it automatically so edits can never be stranded.
			if cursor.AppliedSeq == 0 {
				localJSON, expErr := e.local.ExportRedactedJSON()
				if expErr == nil && len(localJSON) > 0 {
					h := HashBytes(localJSON)
					if h != cursor.LastSyncedHash {
						seedEntry := OutboxEntry{
							ChangeID:     e.nextID(),
							ServerID:     e.cfg.Scope.ServerID,
							AccountID:    e.cfg.Scope.AccountID,
							WorkspaceID:  e.cfg.Scope.WorkspaceID,
							DeviceID:     e.cfg.DeviceID,
							BaseSeq:      0,
							Kind:         BatchKindSnapshot,
							SnapshotJSON: localJSON,
							QueuedAt:     e.cfg.Now(),
						}
						outbox = EnqueueOutbox(outbox, seedEntry)
						if err := e.state.SaveOutbox(outbox); err != nil {
							return err
						}
						mine = OutboxForScope(outbox, e.cfg.Scope)
					}
				}
			}
			if len(mine) == 0 {
				return nil
			}
		}

		wireBatch := make([]backendrpc.BlobChange, 0, len(mine))
		attemptedIDs := make(map[string]bool, len(mine))
		for _, entry := range mine {
			if entry.Kind == BatchKindSnapshot {
				if entry.SnapshotJSON, err = e.householdForOthers(entry.SnapshotJSON); err != nil {
					return err
				}
			}
			batch := entry.ToBatch()
			plain, err := batch.Encode()
			if err != nil {
				return err
			}
			enc, err := e.cipher.Encrypt(ctx, plain)
			if err != nil {
				return fmt.Errorf("encrypt v2 change batch %s: %w", entry.ChangeID, err)
			}
			wireBatch = append(wireBatch, backendrpc.BlobChange{
				ChangeID: entry.ChangeID,
				DeviceID: entry.DeviceID,
				Blob:     enc,
			})
			attemptedIDs[entry.ChangeID] = true
		}

		expectedHead := cursor.AppliedSeq
		resp, err := e.transport.AppendChanges(ctx, backendrpc.AppendChangesRequest{
			Workspace:    e.cfg.Scope.WorkspaceID,
			Changes:      wireBatch,
			ExpectedHead: &expectedHead,
		})
		if err != nil {
			if isHeadMismatchError(err) {
				return ErrHeadMismatch
			}
			// Reload outbox before marking attempts so concurrent new edits are
			// never overwritten or lost.
			latest, loadErr := e.state.LoadOutbox()
			if loadErr == nil {
				_ = e.state.SaveOutbox(MarkOutboxAttempt(latest, attemptedIDs, err.Error()))
			}
			return fmt.Errorf("append v2 changes: %w", err)
		}
		if len(resp.Seqs) != len(mine) {
			return fmt.Errorf("append v2 changes: server returned %d seqs for %d changes", len(resp.Seqs), len(mine))
		}

		gap := false
		for i, entry := range mine {
			seq := resp.Seqs[i]
			if seq > cursor.AppliedSeq+1 {
				gap = true
			}
			cursor.RecordAck(entry.ChangeID, seq)
		}
		latest, err := e.state.LoadOutbox()
		if err != nil {
			return err
		}
		if err := e.state.SaveOutbox(RemoveOutboxByIDs(latest, attemptedIDs)); err != nil {
			return err
		}
		if err := e.state.SaveCursor(*cursor); err != nil {
			return err
		}
		if gap {
			// An older server ignored ExpectedHead and assigned a sequence after
			// unseen remote changes. Stop before maybeUploadSnapshotLocked so no
			// snapshot can cover or replace the unseen entries; the next cycle
			// pulls them from cursor.AppliedSeq.
			return ErrHeadMismatch
		}
	}
}

// householdForOthers returns a household as it may be sent. One that cannot be read is not sent, because
// nobody can say what is in it.
func (e *Engine) householdForOthers(household []byte) ([]byte, error) {
	if e.cfg.HouseholdForOthers == nil {
		return household, nil
	}
	out, err := e.cfg.HouseholdForOthers(household)
	if err != nil {
		return nil, fmt.Errorf("prepare household for sync: %w", err)
	}
	return out, nil
}

func (e *Engine) maybeUploadSnapshotLocked(ctx context.Context, cursor *WorkspaceCursor) error {
	if cursor.AppliedSeq <= cursor.SnapshotSeq {
		return nil
	}
	if cursor.SnapshotSeq > 0 && cursor.ChangesSinceSnapshot < e.cfg.SnapshotInterval {
		return nil
	}
	localJSON, err := e.local.ExportRedactedJSON()
	if err != nil {
		return err
	}
	if localJSON, err = e.householdForOthers(localJSON); err != nil {
		return err
	}
	enc, err := e.cipher.Encrypt(ctx, localJSON)
	if err != nil {
		return err
	}
	resp, err := e.transport.PutSnapshot(ctx, backendrpc.PutSnapshotRequest{
		Workspace: e.cfg.Scope.WorkspaceID,
		CoversSeq: cursor.AppliedSeq,
		Blob:      enc,
	})
	if err != nil {
		return err
	}
	if resp.Accepted {
		cursor.SnapshotSeq = cursor.AppliedSeq
		cursor.ChangesSinceSnapshot = 0
		cursor.LastSyncedHash = HashBytes(localJSON)
	}
	return nil
}

// ResolveKeepLocal resolves an active conflict using the current live copy, not
// the potentially older copy captured when the conflict was first detected.
func (e *Engine) ResolveKeepLocal(ctx context.Context) error {
	e.opMu.Lock()
	defer e.opMu.Unlock()

	conflict, err := e.state.LoadConflict(e.cfg.Scope)
	if err != nil {
		return err
	}
	if conflict == nil {
		return ErrNoActiveConflict
	}
	if snapshotNewer(conflict.ServerJSON) {
		cursor, _ := e.state.LoadCursor(e.cfg.Scope)
		return e.recordNewerAppLocked(cursor)
	}
	if err := e.cipher.Ready(); err != nil {
		return err
	}
	localJSON, err := e.local.ExportRedactedJSON()
	if err != nil {
		return fmt.Errorf("export current local dataset: %w", err)
	}
	return e.commitResolvedDatasetLocked(ctx, localJSON, conflict.ServerHeadSeq, false)
}

// ResolveUseServer resolves an active conflict by live-applying the server copy
// in place, clearing conflicting outbox entries, and advancing the cursor.
func (e *Engine) ResolveUseServer(ctx context.Context) error {
	e.opMu.Lock()
	defer e.opMu.Unlock()

	conflict, err := e.state.LoadConflict(e.cfg.Scope)
	if err != nil {
		return err
	}
	if conflict == nil {
		return ErrNoActiveConflict
	}
	if snapshotNewer(conflict.ServerJSON) {
		cursor, _ := e.state.LoadCursor(e.cfg.Scope)
		return e.recordNewerAppLocked(cursor)
	}
	if err := e.local.ApplyRemoteSnapshot(conflict.ServerJSON); err != nil {
		return fmt.Errorf("apply server conflict copy: %w", err)
	}
	outbox, err := e.state.LoadOutbox()
	if err != nil {
		return err
	}
	if err := e.state.SaveOutbox(ClearOutboxForScope(outbox, e.cfg.Scope)); err != nil {
		return err
	}
	cursor, err := e.state.LoadCursor(e.cfg.Scope)
	if err != nil {
		return err
	}
	cursor.ServerID = e.cfg.Scope.ServerID
	cursor.AccountID = e.cfg.Scope.AccountID
	cursor.WorkspaceID = e.cfg.Scope.WorkspaceID
	if conflict.ServerHeadSeq != cursor.AppliedSeq {
		if conflict.ServerHeadSeq < cursor.AppliedSeq {
			cursor.AckedChangeIDs = nil
			if cursor.SnapshotSeq > conflict.ServerHeadSeq {
				cursor.SnapshotSeq = 0
			}
			cursor.ChangesSinceSnapshot = 0
		}
		cursor.AppliedSeq = conflict.ServerHeadSeq
	}
	cursor.LastSyncedHash = HashBytes(conflict.ServerJSON)
	if err := e.state.SaveCursor(cursor); err != nil {
		return err
	}
	if err := e.state.ClearConflict(e.cfg.Scope); err != nil {
		return err
	}
	e.setStatus(StatusSnapshot{
		Phase:        syncstate.PhaseSynced,
		Pending:      0,
		AppliedSeq:   cursor.AppliedSeq,
		LastSyncedAt: e.cfg.Now(),
	}, true)
	return nil
}

// ResolveMerge resolves an active conflict by performing a record-level merge
// of local and server copies, live-applying the merged dataset in place, and
// publishing it to v2 BlobSync.
func (e *Engine) ResolveMerge(ctx context.Context, prefer MergePreference) (MergeSummary, error) {
	e.opMu.Lock()
	defer e.opMu.Unlock()

	conflict, err := e.state.LoadConflict(e.cfg.Scope)
	if err != nil {
		return MergeSummary{}, err
	}
	if conflict == nil {
		return MergeSummary{}, ErrNoActiveConflict
	}
	if snapshotNewer(conflict.ServerJSON) {
		cursor, _ := e.state.LoadCursor(e.cfg.Scope)
		return MergeSummary{}, e.recordNewerAppLocked(cursor)
	}
	if err := e.cipher.Ready(); err != nil {
		return MergeSummary{}, err
	}
	var revision uint64
	if e.cfg.LocalRevision != nil {
		revision = e.cfg.LocalRevision()
	}
	current, err := e.local.ExportRedactedJSON()
	if err != nil {
		return MergeSummary{}, fmt.Errorf("inspect current client before merge: %w", err)
	}
	if HashBytes(current) != HashBytes(conflict.LocalJSON) {
		return MergeSummary{}, ErrConflictCopyOutdated
	}
	mergedJSON, summary, err := MergeDatasets(conflict.LocalJSON, conflict.ServerJSON, conflict.PendingChanges, conflict.CollidingKeys, prefer)
	if err != nil {
		return MergeSummary{}, err
	}
	if e.cfg.LocalRevision != nil && e.cfg.LocalRevision() != revision {
		return MergeSummary{}, ErrConflictCopyOutdated
	}
	if err := e.local.ApplyRemoteSnapshot(mergedJSON); err != nil {
		return summary, fmt.Errorf("apply merged dataset: %w", err)
	}
	if err := e.commitResolvedDatasetLocked(ctx, mergedJSON, conflict.ServerHeadSeq, false); err != nil {
		return summary, err
	}
	return summary, nil
}

func (e *Engine) commitResolvedDatasetLocked(ctx context.Context, resolvedJSON []byte, serverHead int64, automatic bool) error {
	cursor, err := e.state.LoadCursor(e.cfg.Scope)
	if err != nil {
		return err
	}
	cursor.ServerID = e.cfg.Scope.ServerID
	cursor.AccountID = e.cfg.Scope.AccountID
	cursor.WorkspaceID = e.cfg.Scope.WorkspaceID
	if serverHead != cursor.AppliedSeq {
		if serverHead < cursor.AppliedSeq {
			cursor.AckedChangeIDs = nil
			cursor.SnapshotSeq = 0
			cursor.ChangesSinceSnapshot = 0
		}
		cursor.AppliedSeq = serverHead
	}
	if automatic {
		cursor.LastAuthorityHash, cursor.LastAuthorityAt = HashBytes(resolvedJSON), e.cfg.Now()
	} else {
		cursor.LastAuthorityHash, cursor.LastAuthorityAt = "", time.Time{}
	}
	outbox, err := e.state.LoadOutbox()
	if err != nil {
		return err
	}
	outbox = ClearOutboxForScope(outbox, e.cfg.Scope)
	outbox = EnqueueOutbox(outbox, OutboxEntry{
		ChangeID:     e.nextID(),
		ServerID:     e.cfg.Scope.ServerID,
		AccountID:    e.cfg.Scope.AccountID,
		WorkspaceID:  e.cfg.Scope.WorkspaceID,
		DeviceID:     e.cfg.DeviceID,
		BaseSeq:      cursor.AppliedSeq,
		Kind:         BatchKindSnapshot,
		SnapshotJSON: append(json.RawMessage(nil), resolvedJSON...),
		QueuedAt:     e.cfg.Now(),
	})
	if err := e.state.SaveOutbox(outbox); err != nil {
		return err
	}
	if err := e.state.SaveCursor(cursor); err != nil {
		return err
	}
	if err := e.state.ClearConflict(e.cfg.Scope); err != nil {
		return err
	}
	return e.syncOnceLocked(ctx)
}

func (e *Engine) nextID() string {
	if e.cfg.NewID != nil {
		return e.cfg.NewID()
	}
	e.deviceCounter++
	return fmt.Sprintf("%s-%d-%d", e.cfg.DeviceID, e.cfg.Now().UnixNano(), e.deviceCounter)
}

func materializeSnapshotWithBatches(baseSnapshotJSON []byte, batches []ChangeBatch) ([]byte, error) {
	if snapshotNewer(baseSnapshotJSON) {
		return nil, ErrNewerApp
	}
	if len(batches) == 0 {
		return baseSnapshotJSON, nil
	}
	db, err := store.NewMemory()
	if err != nil {
		return nil, fmt.Errorf("syncengine: open preview store: %w", err)
	}
	defer db.Close()
	if len(baseSnapshotJSON) > 0 {
		if err := loadJSONIntoStore(db, baseSnapshotJSON); err != nil {
			return nil, fmt.Errorf("syncengine: import preview snapshot: %w", err)
		}
	}
	for _, b := range batches {
		if b.Kind == BatchKindSnapshot {
			if snapshotNewer(b.SnapshotJSON) {
				return nil, ErrNewerApp
			}
			if err := loadJSONIntoStore(db, b.SnapshotJSON); err != nil {
				return nil, fmt.Errorf("syncengine: import batch snapshot: %w", err)
			}
			continue
		}
		if err := db.ReplayChanges(b.Changes); err != nil {
			return nil, fmt.Errorf("syncengine: replay preview batch %s: %w", b.ChangeID, err)
		}
	}
	out, err := exportJSONFromStore(db)
	if err != nil {
		return nil, fmt.Errorf("syncengine: export preview dataset: %w", err)
	}
	return out, nil
}
