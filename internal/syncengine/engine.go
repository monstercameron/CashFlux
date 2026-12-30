// SPDX-License-Identifier: MIT

package syncengine

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/monstercameron/CashFlux/internal/backendrpc"
	"github.com/monstercameron/CashFlux/internal/backoff"
	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/cancelwatch"
	"github.com/monstercameron/CashFlux/internal/conflictcheckpoint"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/ledger"
	"github.com/monstercameron/CashFlux/internal/reconcile"
	"github.com/monstercameron/CashFlux/internal/repay"
	"github.com/monstercameron/CashFlux/internal/rpcprotocol"
	"github.com/monstercameron/CashFlux/internal/smoothing"
	"github.com/monstercameron/CashFlux/internal/store"
	"github.com/monstercameron/CashFlux/internal/syncstate"
	"github.com/monstercameron/CashFlux/internal/txnclassify"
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
	ErrLocalWaiting           = errors.New("syncengine: changes on this device come first")
	ErrNoActiveConflict       = errors.New("syncengine: no active conflict to resolve")
	// ErrNewerApp means a device sent changes or a household that this version cannot keep in full.
	ErrNewerApp = errors.New("Another device uses a newer version of CashFlux. Update this one to sync. Your changes here are kept on this device.")
	// ErrChangesOutOfOrder means the server repeated changes, left some out, or went back.
	ErrChangesOutOfOrder    = errors.New("the server did not send the next changes in order, so nothing was changed on this device; CashFlux tries again later")
	ErrConflictCopyOutdated = errors.New("client data changed since the conflict was saved; merge is paused to protect your changes")
	// ErrCombineUnavailable means colliding commands on both devices no longer have enough history
	// values to roll back either side cleanly, so the person must choose one whole copy.
	ErrCombineUnavailable = errors.New("syncengine: history on both devices is no longer complete enough to combine safely")
	errHistoryMismatch    = errors.New("syncengine: server history changed during read")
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
	// Arrived is how many record changes from another device were applied during the last sync cycle.
	Arrived int `json:"arrived,omitempty"`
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
	// ApplyRemoteChanges saves records that count their amounts in units. When the household counts one
	// of their currencies otherwise, it saves nothing and the error is store.ErrOtherDecimals.
	ApplyRemoteChanges(changes []store.RecordChange, units currency.Units) error
	// Units are what the household counts its amounts in.
	Units() (currency.Units, error)
	ApplyRemoteSnapshot(snapshotJSON []byte) error
}

// ChosenDataset is a LocalDataset that tells a person what a choice on another device took.
type ChosenDataset interface {
	// ApplyChosenSnapshot is ApplyRemoteSnapshot for a copy that says what went by the choice.
	ApplyChosenSnapshot(snapshotJSON []byte, choice Choice) error
}

// AnsweringDataset is a LocalDataset that saves an answer to a question in one step.
type AnsweringDataset interface {
	SaveAnswer(answer Answer) error
}

// Answer is all that changes on this device when a person answers a question of sync. The question is gone with
// it. If only a part of it were saved when the app closes, the household would have the answer while the
// changes from before still wait, and the next answer would send something that nobody chose.
type Answer struct {
	Household []byte // nil when it stays as it is
	Outbox    []OutboxEntry
	Cursor    WorkspaceCursor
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
	// OnPaidTwice hears of bills that one device booked and that somebody paid by hand on another one, when their
	// changes came together without a question. ResolveMerge returns those that it finds.
	OnPaidTwice func([]PaidTwice)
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
	// IsSample reports whether the open local dataset is the sample household.
	// While true, nothing is ever seeded or uploaded to the server.
	IsSample func() bool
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
	units, err := e.local.Units()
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
		TwoDecimals: units,
		Version:     BatchFormatVersion,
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
	return e.enqueueSnapshotLocked(changeID, snapshotJSON)
}

// enqueueSnapshotLocked appends a validated snapshot batch while the caller
// holds e.opMu so check-and-enqueue callers cannot race with SyncOnce.
func (e *Engine) enqueueSnapshotLocked(changeID string, snapshotJSON []byte) error {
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
		Version:      BatchFormatVersion,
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

// moveUnsent prepares outbox entries for batches under opMu and hands them to commit so the
// outbox and the caller's unsent record update together in one transaction.
func (e *Engine) moveUnsent(
	batches []UnsentBatch,
	household func() ([]byte, error),
	commit func(entries []OutboxEntry, moved map[string]bool, forOthers func([]store.RecordChange) []store.RecordChange) (pending int, applied bool, err error),
) error {
	if len(batches) == 0 {
		return nil
	}
	e.opMu.Lock()
	defer e.opMu.Unlock()

	cursor, err := e.state.LoadCursor(e.cfg.Scope)
	if err != nil {
		return e.recordStateReadFailure(err)
	}
	var needUnits, needWhole bool
	for _, b := range batches {
		if b.Whole {
			needWhole = true
		} else {
			needUnits = true
		}
	}
	var units currency.Units
	if needUnits {
		units, err = e.local.Units()
		if err != nil {
			return e.recordStateReadFailure(err)
		}
	}
	var snapshotJSON []byte
	if needWhole {
		snapshotJSON, err = household()
		if err != nil {
			return err
		}
		if len(snapshotJSON) == 0 || !json.Valid(snapshotJSON) {
			return errors.New("syncengine: snapshot JSON is invalid")
		}
	}
	now := e.cfg.Now()
	entries := make([]OutboxEntry, 0, len(batches))
	moved := make(map[string]bool, len(batches))
	for _, b := range batches {
		moved[b.ID] = true
		if b.Whole {
			entries = append(entries, OutboxEntry{
				ChangeID:     b.ID,
				ServerID:     e.cfg.Scope.ServerID,
				AccountID:    e.cfg.Scope.AccountID,
				WorkspaceID:  e.cfg.Scope.WorkspaceID,
				DeviceID:     e.cfg.DeviceID,
				BaseSeq:      cursor.AppliedSeq,
				Kind:         BatchKindSnapshot,
				SnapshotJSON: append(json.RawMessage(nil), snapshotJSON...),
				Version:      BatchFormatVersion,
				QueuedAt:     now,
			})
			continue
		}
		changes := b.Changes
		if e.cfg.ForOthers != nil {
			changes = e.cfg.ForOthers(changes)
		}
		changes = store.CoalesceChanges(changes)
		if len(changes) == 0 {
			continue
		}
		entries = append(entries, OutboxEntry{
			ChangeID:    b.ID,
			ServerID:    e.cfg.Scope.ServerID,
			AccountID:   e.cfg.Scope.AccountID,
			WorkspaceID: e.cfg.Scope.WorkspaceID,
			DeviceID:    e.cfg.DeviceID,
			BaseSeq:     cursor.AppliedSeq,
			Kind:        BatchKindRecords,
			Changes:     changes,
			TwoDecimals: units,
			Version:     BatchFormatVersion,
			QueuedAt:    now,
		})
	}
	pending, applied, err := commit(entries, moved, e.cfg.ForOthers)
	if err != nil {
		return err
	}
	if applied {
		cur := e.Status()
		cur.Pending = pending
		e.setStatus(cur, true)
	}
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
		if store.Newer(existingConflict.ServerJSON) {
			return e.recordNewerAppLocked(cursor)
		}
		if e.cfg.PreserveConflict != nil && !e.resolvingClient && !existingConflict.RequiresReview && !isOffline && e.cipher.Ready() == nil {
			return e.resolveClientConflictLocked(ctx, *existingConflict)
		}
		if !isOffline && e.cipher.Ready() == nil {
			if renewed, renewErr := e.renewConflictLocked(ctx, existingConflict, true); renewErr == nil && renewed != nil {
				existingConflict = renewed
			}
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

	refusedAt := int64(-1)
	arrived := 0
	for { // again as long as others send changes between the two steps; each round has less to send
		// Step 1: Pull and reconcile remote changes from v2 BlobSync.
		n, err := e.pullLocked(ctx, &cursor)
		if err != nil {
			return e.recordFailureLocked(cursor, err)
		}
		arrived += n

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
		// arrived cleanly during push).
		behind, err := e.pushOutboxLocked(ctx, &cursor)
		if err != nil {
			return e.recordFailureLocked(cursor, err)
		}
		if !behind {
			break
		}
		if refusedAt == cursor.AppliedSeq && len(cursor.Ahead) == 0 {
			return e.recordFailureLocked(cursor, errors.New("syncengine: the server has changes that it does not hand out"))
		}
		refusedAt = cursor.AppliedSeq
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

	outbox, loadErr := e.state.LoadOutbox()
	if loadErr != nil {
		return e.recordStateReadFailure(loadErr)
	}
	remaining := len(OutboxForScope(outbox, e.cfg.Scope))
	e.runMu.Lock()
	e.consecutiveFailures = 0
	e.runMu.Unlock()
	e.setStatus(StatusSnapshot{
		Phase:        syncstate.PhaseSynced,
		Pending:      remaining,
		AppliedSeq:   cursor.AppliedSeq,
		LastSyncedAt: e.cfg.Now(),
		Arrived:      arrived,
	}, true)
	return nil
}

// resolveClientConflictLocked only publishes the live client after an explicit
// preservation callback succeeds. A recursive sync may discover a newer remote
// conflict; resolvingClient leaves that conflict intact for the next cycle.
func (e *Engine) resolveClientConflictLocked(ctx context.Context, conflict StoredConflict) error {
	if store.Newer(conflict.ServerJSON) {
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
	// Keep conflict.PendingChanges on the outbox snapshot so if another device overtakes this
	// push and forces review, the next conflict still knows what this device had waiting.
	return e.commitResolvedDatasetLocked(ctx, localJSON, false, conflict.ServerHeadSeq, conflict.ServerHeadHash, conflict.RequiresReview, true, conflict.PendingChanges,
		keptWhole(localJSON, conflict.ServerJSON, conflict.CollidingKeys, conflict.PendingChanges))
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

func (e *Engine) recordNewerAppLocked(cursor WorkspaceCursor) error {
	pending := e.pendingCountLogged()
	e.setStatus(StatusSnapshot{
		Phase:      syncstate.PhaseNewerApp,
		Pending:    pending,
		AppliedSeq: cursor.AppliedSeq,
		Message:    ErrNewerApp.Error(),
	}, true)
	return ErrNewerApp
}

func (e *Engine) pendingCountLogged() int {
	outbox, err := e.state.LoadOutbox()
	if err != nil {
		e.cfg.Logger.Warn("syncengine: load outbox failed while recording status", "workspace", e.cfg.Scope.WorkspaceID, "err", err)
		return e.Status().Pending
	}
	return len(OutboxForScope(outbox, e.cfg.Scope))
}

func (e *Engine) recordFailureLocked(cursor WorkspaceCursor, err error) error {
	if isWorkspaceDeletedError(err) {
		err = ErrWorkspaceDeleted
	}
	pending := e.pendingCountLogged()
	phase := classifySyncError(err)
	e.runMu.Lock()
	isOffline := e.offline
	e.runMu.Unlock()
	if isOffline && errors.Is(err, context.Canceled) {
		phase = syncstate.PhaseOffline
	}

	var nextRetry time.Time
	if phase == syncstate.PhaseError || phase == syncstate.PhaseOffline || phase == syncstate.PhaseSyncing {
		e.runMu.Lock()
		e.consecutiveFailures++
		delay := backoff.Delay(e.consecutiveFailures-1, e.cfg.BaseBackoff, e.cfg.MaxBackoff)
		e.runMu.Unlock()
		nextRetry = e.cfg.Now().Add(delay)
	}
	message := err.Error()
	if phase == syncstate.PhaseNewerApp {
		message = ErrNewerApp.Error()
		err = ErrNewerApp
	}
	if phase == syncstate.PhaseWorkspaceDeleted {
		message = ErrWorkspaceDeleted.Error()
		err = ErrWorkspaceDeleted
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

func isWorkspaceDeletedError(err error) bool {
	if errors.Is(err, ErrWorkspaceDeleted) {
		return true
	}
	var said *rpcprotocol.Error
	if errors.As(err, &said) {
		if said.Reason == "WORKSPACE_DELETED" {
			return true
		}
		if said.Code == "FailedPrecondition" && strings.Contains(strings.ToLower(said.Message), "workspace has been deleted") {
			return true
		}
	}
	return false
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
	case errors.Is(err, ErrWorkspaceDeleted):
		return syncstate.PhaseWorkspaceDeleted
	case errors.Is(err, ErrOffline):
		return syncstate.PhaseOffline
	case errors.Is(err, ErrLocalWaiting):
		return syncstate.PhaseSyncing
	case errors.Is(err, ErrNewerApp), errors.Is(err, store.ErrNewer):
		return syncstate.PhaseNewerApp
	default:
		return syncstate.PhaseError
	}
}

// pullLocked looks for the changes of others. When the server tidied its log up to a newer snapshot while
// this device was reading, the rest is in that snapshot, so it begins again.
func (e *Engine) pullLocked(ctx context.Context, cursor *WorkspaceCursor) (int, error) {
	retriedMismatch := false
	for known := cursor.AppliedSeq; ; {
		n, err := e.pullAndReconcileLocked(ctx, cursor)
		if errors.Is(err, errHistoryMismatch) && !retriedMismatch {
			retriedMismatch = true
			page, listErr := e.transport.ListChanges(ctx, backendrpc.ListChangesRequest{
				Workspace: e.cfg.Scope.WorkspaceID,
				Since:     cursor.AppliedSeq,
				Limit:     1,
			})
			if listErr != nil {
				return 0, fmt.Errorf("list v2 changes: %w", listErr)
			}
			if rbErr := e.reconcileServerRollbackLocked(ctx, cursor, page.Head, page.HeadHash); errors.Is(rbErr, errHistoryMismatch) {
				return 0, ErrChangesOutOfOrder
			} else {
				return 0, rbErr
			}
		}
		if !errors.Is(err, ErrChangesOutOfOrder) {
			return n, err
		}
		snap, snapErr := e.transport.GetSnapshot(ctx, backendrpc.GetSnapshotRequest{Workspace: e.cfg.Scope.WorkspaceID})
		if snapErr != nil {
			return 0, fmt.Errorf("get v2 snapshot: %w", snapErr)
		}
		if !snap.Found || snap.CoversSeq <= known {
			return 0, err
		}
		known = snap.CoversSeq
	}
}

func (e *Engine) pullAndReconcileLocked(ctx context.Context, cursor *WorkspaceCursor) (int, error) {
	firstPage, err := e.transport.ListChanges(ctx, backendrpc.ListChangesRequest{
		Workspace: e.cfg.Scope.WorkspaceID,
		Since:     cursor.AppliedSeq,
		Limit:     e.cfg.PageLimit,
	})
	if err != nil {
		return 0, fmt.Errorf("list v2 changes: %w", err)
	}
	if firstPage.Head < cursor.AppliedSeq {
		return 0, e.reconcileServerRollbackLocked(ctx, cursor, firstPage.Head, firstPage.HeadHash)
	}
	if cursor.AppliedSeq > 0 && cursor.AppliedHash != "" && firstPage.HeadHash != "" && !firstPage.SinceHashUnknown && firstPage.SinceHash != cursor.AppliedHash {
		return 0, e.reconcileServerRollbackLocked(ctx, cursor, firstPage.Head, firstPage.HeadHash)
	}
	if firstPage.Head == cursor.AppliedSeq {
		if len(cursor.Ahead) > 0 {
			return 0, ErrChangesOutOfOrder // the server took them past this
		}
		if cursor.AppliedSeq > 0 && cursor.AppliedHash == "" && firstPage.HeadHash != "" {
			hash := firstPage.SinceHash
			if hash == "" {
				hash = firstPage.HeadHash
			}
			cursor.AppliedHash = hash
			return 0, e.state.SaveCursor(*cursor)
		}
		return 0, nil
	}

	outbox, err := e.state.LoadOutbox()
	if err != nil {
		return 0, err
	}
	localPending, localHasSnapshot := FlattenedPendingChanges(outbox, e.cfg.Scope)
	resolvedPending, hasUnexplainedSnapshot := FlattenedPendingWithResolved(outbox, e.cfg.Scope)
	localDirty := len(localPending) > 0 || localHasSnapshot || len(cursor.Ahead) > 0

	truncated := DetectLogTruncation(cursor.AppliedSeq, firstPage.Head, firstPage.Changes)
	needsSnapshotBootstrap := truncated || cursor.AppliedSeq == 0

	if needsSnapshotBootstrap {
		snap, err := e.transport.GetSnapshot(ctx, backendrpc.GetSnapshotRequest{Workspace: e.cfg.Scope.WorkspaceID})
		if err != nil {
			return 0, fmt.Errorf("get v2 snapshot: %w", err)
		}
		if snap.Found {
			plainSnap, err := e.cipher.Decrypt(ctx, snap.Blob)
			if err != nil {
				return 0, fmt.Errorf("decrypt v2 snapshot: %w", err)
			}
			if store.Newer(plainSnap) {
				return 0, ErrNewerApp
			}
			tailBatches, head, headHash, err := e.fetchAndDecryptChangesLocked(ctx, snap.CoversSeq, snap.CoversHash, firstPage.Head, firstPage.HeadHash)
			if err != nil {
				return 0, err
			}
			serverJSON, err := materializeSnapshotWithBatches(plainSnap, tailBatches)
			if err != nil {
				return 0, err
			}
			if !localDirty && e.cfg.PreserveConflict != nil && e.cfg.HasLocalDataset != nil && e.cfg.HasLocalDataset() {
				localJSON, matches, compareErr := e.compareCurrentClient(ctx, serverJSON)
				if compareErr != nil {
					return 0, compareErr
				}
				localDirty = !matches
				if !localDirty {
					// Identical server data needs only an acknowledgment; the
					// established client remains the authoritative copy.
					cursor.reachedWithHash(head, headHash)
					if snap.CoversSeq > cursor.SnapshotSeq {
						cursor.SnapshotSeq = snap.CoversSeq
						cursor.ChangesSinceSnapshot = 0
					}
					cursor.LastSyncedHash = HashBytes(localJSON)
					return 0, e.state.SaveCursor(*cursor)
				}
			}
			if localDirty {
				// Keep this device's known waiting changes (including ResolvedChanges from an
				// earlier resolution snapshot) even when the server log was pruned; only initial
				// joins (AppliedSeq == 0) or unexplained whole-copy snapshots have no ancestor diff.
				var pending []store.RecordChange
				if !hasUnexplainedSnapshot && cursor.AppliedSeq > 0 {
					pending = resolvedPending
				}
				return 0, e.enterConflictLocked(*cursor, serverJSON, head, headHash, nil, pending)
			}
			if err := e.applyRemoteSnapshotLocked(cursor, serverJSON, nil, head, headHash, snap.CoversSeq); err != nil {
				return 0, err
			}
			return 0, nil
		}
		if truncated {
			return 0, errors.New("syncengine: remote change log was pruned and no snapshot is available")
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
	log, taken, head, headHash, err := e.readLogLocked(ctx, firstPage, *cursor, pendingIDs)
	if err != nil {
		return 0, err
	}
	if len(taken) > 0 {
		// Marked before they leave the outbox: when the app is closed in between, they must not come
		// back as the changes of somebody else.
		for id := range taken {
			cursor.sentAhead(id)
		}
		if err := e.state.SaveCursor(*cursor); err != nil {
			return 0, err
		}
		outbox = RemoveOutboxByIDs(outbox, taken)
		if err := e.state.SaveOutbox(outbox); err != nil {
			return 0, err
		}
		localPending, localHasSnapshot = FlattenedPendingChanges(outbox, e.cfg.Scope)
	}
	localDirty = len(localPending) > 0 || localHasSnapshot
	var all, remoteBatches []ChangeBatch
	var filteredLog []logEntry
	var sent []store.RecordChange // after a change of others that this device did not know
	for _, entry := range log {
		if e.cfg.ForOthers != nil && entry.batch.Kind == BatchKindRecords {
			entry.batch.Changes = e.cfg.ForOthers(entry.batch.Changes)
		}
		filteredLog = append(filteredLog, entry)
		all = append(all, entry.batch)
		if entry.own {
			sent = append(sent, entry.batch.Changes...)
		} else if entry.batch.Kind == BatchKindSnapshot || len(entry.batch.Changes) > 0 {
			remoteBatches = append(remoteBatches, entry.batch)
		}
	}
	if len(remoteBatches) == 0 {
		// All new log entries were our own already-applied changes (or device-only values from an older version).
		cursor.reachedWithHash(head, headHash)
		return 0, e.state.SaveCursor(*cursor)
	}
	resolvedPending, hasUnexplainedSnapshot = FlattenedPendingWithResolved(outbox, e.cfg.Scope)
	var unseen []store.RecordChange
	if !hasUnexplainedSnapshot {
		unseen = flatten(append(sent, resolvedPending...))
	}
	// An established client is authoritative even when it has no pending
	// edits. A server-only batch must be preserved before publishing that
	// client, rather than silently changing the client's records.
	if e.cfg.PreserveConflict != nil && e.cfg.HasLocalDataset != nil && e.cfg.HasLocalDataset() {
		serverJSON, upTo, upToHash, err := e.buildServerPreviewLocked(ctx, head, headHash, all)
		if err != nil {
			return 0, err
		}
		if !localDirty {
			localJSON, matches, err := e.compareCurrentClient(ctx, serverJSON)
			if err != nil {
				return 0, err
			}
			if matches {
				cursor.reachedWithHash(upTo, upToHash)
				cursor.LastSyncedHash = HashBytes(localJSON)
				return 0, e.state.SaveCursor(*cursor)
			}
		}
		return 0, e.enterConflictLocked(*cursor, serverJSON, upTo, upToHash, nil, unseen)
	}

	rec := ReconcileBatches(localPending, localHasSnapshot, remoteBatches)
	if keys, both := crossed(filteredLog); both {
		keySet := make(map[RecordKey]struct{}, len(keys))
		for _, k := range keys {
			keySet[k] = struct{}{}
		}
		remoteChanges := allRemoteChanges(remoteBatches)
		toApply, gaveWay := settleWorkedOut(unseen, remoteChanges, keySet)
		if !rec.HasConflict && len(rec.ApplySnapshotJSON) == 0 && !logHasSnapshot(filteredLog) && (len(keySet) == 0 || allAutoMergeableKeys(keySet)) {
			if apply, rewrite, remaining, err := reconcileAutoMergeableChanges(unseen, toApply, keySet); err == nil && len(remaining) == 0 {
				maps.Copy(rewrite, gaveWay)
				for _, k := range keys {
					keySet[k] = struct{}{}
				}
				resendCrossedServerValues(rewrite, remoteChanges, allRemoteChanges(all), keySet)
				rec.ApplyRecords = apply
				rec.RewritePending = rewrite
			} else {
				rec.HasConflict = true
				rec.CollidingKeys = append(rec.CollidingKeys, keys...)
			}
		} else {
			rec.HasConflict = true
			rec.CollidingKeys = append(rec.CollidingKeys, keys...)
		}
	}
	if rec.HasConflict {
		serverJSON, upTo, upToHash, err := e.buildServerPreviewLocked(ctx, head, headHash, all)
		if err != nil {
			return 0, err
		}
		return 0, e.enterConflictLocked(*cursor, serverJSON, upTo, upToHash, rec.CollidingKeys, unseen)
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
			TwoDecimals: rec.Units,
		}})
		if err != nil && len(rec.ApplyRecords) > 0 {
			return 0, err
		}
		if len(rec.ApplyRecords) == 0 {
			serverJSON = rec.ApplySnapshotJSON
		}
		if err := e.applyRemoteSnapshotLocked(cursor, serverJSON, rec.Choice, head, headHash, cursor.SnapshotSeq); err != nil {
			return 0, err
		}
		return len(rec.ApplyRecords), nil
	}

	if len(rec.ApplyRecords) > 0 {
		switch err := e.local.ApplyRemoteChanges(rec.ApplyRecords, rec.Units); {
		case errors.Is(err, store.ErrOtherDecimals):
			// Both sides began to use a currency by themselves and count it differently. Neither can take
			// the records of the other, so a person chooses a copy.
			serverJSON, upTo, upToHash, previewErr := e.buildServerPreviewLocked(ctx, head, headHash, all)
			if previewErr != nil {
				return 0, errors.Join(err, previewErr)
			}
			return 0, e.enterConflictLocked(*cursor, serverJSON, upTo, upToHash, nil, unseen)
		case err != nil:
			return 0, fmt.Errorf("apply remote v2 changes: %w", err)
		}
	}
	var postRepaired []store.RecordChange
	if len(rec.ApplyRecords) > 0 && slices.ContainsFunc(rec.ApplyRecords, mayNeedRepair) {
		var repErr error
		postRepaired, repErr = e.repairAfterReceiveLocked(rec.ApplyRecords, rec.Units, unseen, allRemoteChanges(remoteBatches), localPending)
		if repErr != nil {
			return 0, repErr
		}
		postRepaired, rec.RewritePending = intoPending(postRepaired, localPending, rec.RewritePending)
	}
	if len(rec.RewritePending) > 0 {
		outbox = e.applyOutboxRewrites(outbox, rec.RewritePending, head)
	}
	if len(postRepaired) > 0 {
		outbox = EnqueueOutbox(outbox, OutboxEntry{
			ChangeID:    e.nextID(),
			ServerID:    e.cfg.Scope.ServerID,
			AccountID:   e.cfg.Scope.AccountID,
			WorkspaceID: e.cfg.Scope.WorkspaceID,
			DeviceID:    e.cfg.DeviceID,
			BaseSeq:     head,
			Kind:        BatchKindRecords,
			Changes:     postRepaired,
			TwoDecimals: rec.Units,
			Version:     BatchFormatVersion,
			QueuedAt:    e.cfg.Now(),
		})
	}
	if len(rec.RewritePending) > 0 || len(postRepaired) > 0 {
		if err := e.state.SaveOutbox(outbox); err != nil {
			return 0, err
		}
	}
	cursor.reachedWithHash(head, headHash)
	if len(localPending) == 0 && len(rec.RewritePending) == 0 && len(postRepaired) == 0 {
		if exported, err := e.local.ExportRedactedJSON(); err == nil {
			cursor.LastSyncedHash = HashBytes(exported)
		}
	}
	if err := e.state.SaveCursor(*cursor); err != nil {
		return 0, err
	}
	return len(rec.ApplyRecords), nil
}

// repairAfterReceiveLocked makes the records fit together again after changes of others were applied. own are the
// changes of this device that the others did not know, and others theirs.
func (e *Engine) repairAfterReceiveLocked(applied []store.RecordChange, units currency.Units, own, others, unsent []store.RecordChange) ([]store.RecordChange, error) {
	raw, err := e.local.ExportRedactedJSON()
	if err != nil {
		return nil, fmt.Errorf("export dataset for post-receive repair: %w", err)
	}
	ds, err := store.Import(raw)
	if err != nil {
		return nil, fmt.Errorf("import dataset for post-receive repair: %w", err)
	}
	here, there, err := sidesOf(ds, own, others)
	if err != nil {
		return nil, err
	}
	repaired, err := repairBudgetStarts(raw, ds, applied, e.cfg.Now())
	if err != nil {
		return nil, err
	}
	if err := moneyBackAsStored(raw, &ds); err != nil {
		return nil, err
	}
	if err := categoriesAsStored(raw, &ds); err != nil {
		return nil, err
	}
	turnedCh, turned, err := repairForms(&ds, here, there, func() (store.Dataset, store.Dataset, error) { return wholeSides(ds, own, others) })
	if err != nil {
		return nil, err
	}
	e.tellPaidTwice(turned)
	groups, err := repairGroups(&ds)
	if err != nil {
		return nil, err
	}
	repaired = slices.Concat(repaired, turnedCh, groups)
	goneCh, err := repairGone(&ds, newlyNamed(goneFrom(&ds, applied), applied))
	if err != nil {
		return nil, err
	}
	repaired = append(repaired, goneCh...)
	did, _ := parseAddedAudits(lastChanges(own))
	theyDid, _ := parseAddedAudits(lastChanges(others))
	stay := func(string) bool { return true }
	gaveWay, way, err := giveWay(&ds, did, theyDid, stay)
	if err != nil {
		return nil, err
	}
	repaired = append(repaired, gaveWay...)
	waits, _ := parseAddedAudits(lastChanges(unsent))
	runs, twice, err := repairRuns(&ds, did, theyDid, recordAfter(lastChanges(own)), recordAfter(lastChanges(others)), stay, waits)
	if err != nil {
		return nil, err
	}
	e.tellPaidTwice(append(way.twice, twice...))
	workedOut, sides, err := workOutAgain(&ds, here, there, did, theyDid, stay, way.gone)
	if err != nil {
		return nil, err
	}
	loanCh, err := repairLoans(&ds, e.cfg.Now(), sides...)
	if err != nil {
		return nil, err
	}
	saidCh, err := repairSaid(&ds, here, there)
	if err != nil {
		return nil, err
	}
	repaired = slices.Concat(repaired, workedOut, loanCh, saidCh)
	if changesTouchBillDebts(applied) {
		billCh, err := repairBillDebts(&ds)
		if err != nil {
			return nil, err
		}
		repaired = append(repaired, billCh...)
	}
	moneyBack, err := repairMoneyBack(&ds)
	if err != nil {
		return nil, err
	}
	badRefunds, err := repairRefundLinks(&ds)
	if err != nil {
		return nil, err
	}
	repaired = slices.Concat(repaired, moneyBack, badRefunds)
	if changesTouchGoals(applied) || len(repaired) > 0 {
		goalCh, err := repairGoals(&ds, goalSides(sides, did, theyDid)...)
		if err != nil {
			return nil, err
		}
		repaired = append(repaired, goalCh...)
	}
	if changesTouchSetAside(applied) || len(repaired) > 0 {
		setAsideCh, err := repairSetAsideGoals(&ds, e.cfg.Now())
		if err != nil {
			return nil, err
		}
		repaired = append(repaired, setAsideCh...)
	}
	forgotten, err := forgetGivenWay(&ds, did, theyDid, waits, theirPaidList(ds, own, others))
	if err != nil {
		return nil, err
	}
	repaired = slices.Concat(repaired, runs, forgotten)
	if changesTouchStatements(applied) || changesTouchStatements(repaired) {
		opened, told, err := repairStatements(&ds, here, there)
		if err != nil {
			return nil, err
		}
		e.tellPaidTwice(told)
		repaired = append(repaired, opened...)
	}
	if len(repaired) == 0 {
		return nil, nil
	}
	if err := e.local.ApplyRemoteChanges(repaired, units); err != nil {
		return nil, fmt.Errorf("apply post-receive repairs: %w", err)
	}
	return repaired, nil
}

func changesTouchSetAside(changes []store.RecordChange) bool {
	return slices.ContainsFunc(changes, func(c store.RecordChange) bool {
		switch c.Table {
		case transactionTable, accountTable, recurringTable, linkTable, goalTable, kernel.Values.Table(), kernel.Cancellations.Table():
			return true
		}
		return false
	})
}

// repairSetAsideGoals keeps debt-following set-aside goals in step with the merged debt balance,
// archive state, and settled due dates after concurrent changes arrive from another device.
func repairSetAsideGoals(ds *store.Dataset, now time.Time) ([]store.RecordChange, error) {
	if !slices.ContainsFunc(ds.Goals, smoothing.IsSmoothingGoal) {
		return nil, nil
	}
	marked := cancelwatch.Mark(ds.Recurring, ds.SubscriptionCancellations)
	hasDebtBill := slices.ContainsFunc(ds.Goals, func(g domain.Goal) bool {
		id := smoothing.SmoothingRecurringID(g)
		if id == "" {
			return false
		}
		j := slices.IndexFunc(marked, func(item domain.Recurring) bool { return item.ID == id })
		return j >= 0 && marked[j].RemovedOn.IsZero() && marked[j].Smooths() && marked[j].PaysAccountID != ""
	})
	if !hasDebtBill {
		return nil, nil
	}
	asOf := now
	if maxAt := maxAuditEntryTime(ds.AuditEntries); maxAt.After(asOf) {
		asOf = maxAt
	}
	home, err := setAsideHousehold(ds, marked, asOf)
	if err != nil {
		return nil, err
	}
	pausedForever := time.Date(dateutil.LastYear, 12, 31, 0, 0, 0, 0, time.UTC)
	var out []store.RecordChange
	for i, goal := range ds.Goals {
		if !smoothing.IsSmoothingGoal(goal) {
			continue
		}
		id := smoothing.SmoothingRecurringID(goal)
		j := slices.IndexFunc(marked, func(item domain.Recurring) bool { return item.ID == id })
		if j < 0 {
			continue
		}
		item := marked[j]
		if !item.RemovedOn.IsZero() || !item.Smooths() || item.PaysAccountID == "" {
			continue
		}
		updated, paidOff, err := syncSetAsideGoalState(ds, home, item, goal)
		if err != nil {
			return nil, err
		}
		if item.Paused || !item.CancelledOn.IsZero() || paidOff {
			updated.PausedUntil = pausedForever
		} else if updated.PausedUntil.Equal(pausedForever) {
			updated.PausedUntil = time.Time{}
		}
		change, err := changeOf(goalTable, goal.ID, goal, updated)
		if err != nil {
			return nil, err
		}
		if string(change.Before) == string(change.After) {
			continue
		}
		ds.Goals[i] = updated
		out = append(out, change)
	}
	if len(out) == 0 {
		return nil, nil
	}
	touched := recordTimes(ds.AuditEntries)
	return addRepairEntries(ds, sortedChanges(out), func(k RecordKey) time.Time { return touched[k] })
}

func setAsideHousehold(ds *store.Dataset, marked []domain.Recurring, now time.Time) (repay.Household, error) {
	today := dateutil.CalendarDayUTC(now)
	items := slices.DeleteFunc(slices.Clone(marked), func(item domain.Recurring) bool { return !item.RemovedOn.IsZero() })
	active := slices.DeleteFunc(slices.Clone(ds.Accounts), func(a domain.Account) bool { return a.Archived })
	byID := make(map[string]domain.Transaction, len(ds.Transactions))
	rows := map[string][]domain.Transaction{}
	for _, row := range ds.Transactions {
		byID[row.ID] = row
		rows[row.AccountID] = append(rows[row.AccountID], row)
	}
	dates, err := kernelread.DueDatesOf(ds.KV[bills.PaidKey], ds.TxnLinks, func(key string) (bool, error) {
		_, booked := ds.KV[key]
		return booked, nil
	}, func(id string) (domain.Transaction, bool, error) {
		row, there := byID[id]
		return row, there, nil
	})
	if err != nil {
		return repay.Household{}, err
	}
	balances, err := ledger.BalancesThrough(ds.Accounts, ds.Transactions, today)
	if err != nil {
		return repay.Household{}, err
	}
	rates := kernelread.Rates(ds.Settings)
	accounts, lent := repay.WithBills(active, items, rates)
	return repay.Household{
		Accounts: accounts,
		Lent:     lent,
		Items:    items,
		Rates:    rates,
		Refunds:  repay.Refunds(ds.TxnLinks),
		Rows:     func(accountID string) []domain.Transaction { return rows[accountID] },
		Stated: func(account domain.Account) (int64, bool) {
			bal, ok := balances[account.ID]
			if !ok {
				return 0, false
			}
			return reconcile.Stated(bal.Amount, reconcile.ConventionFor(account)), true
		},
		Today:   today,
		Now:     now,
		Dealt:   dates.Settled,
		DealtOn: func(billID string, due time.Time) (time.Time, error) { return dates.SettledOn(billID, due, now) },
	}, nil
}

func syncSetAsideGoalState(ds *store.Dataset, home repay.Household, item domain.Recurring, goal domain.Goal) (domain.Goal, bool, error) {
	next := kernelread.ByDay(item)
	paidOff := false
	if !next.NextDue.IsZero() {
		if txnclassify.PaysArchived(item, ds.Accounts) {
			paidOff = true
		} else {
			settled := func(billID string, due time.Time) (bool, error) {
				over, err := home.NothingLeft(billID, due)
				if err != nil || over {
					paidOff = over
					return false, err
				}
				return home.Settled(billID, due)
			}
			advanced, err := kernelread.Next(next, settled)
			if err != nil {
				return goal, false, err
			}
			if !advanced.NextDue.IsZero() {
				next = advanced
			}
		}
	}
	goal.TargetDate = next.DayOf(next.NextDue)
	return goal, paidOff, nil
}

func (e *Engine) tellPaidTwice(found []PaidTwice) {
	if e.cfg.OnPaidTwice != nil && len(found) > 0 {
		e.cfg.OnPaidTwice(found)
	}
}

// theirPaidList returns the list of what is paid as the others have it. ds is after both.
func theirPaidList(ds store.Dataset, own, others []store.RecordChange) string {
	k := RecordKey{Table: valueTable, ID: bills.PaidKey}
	raw, changed := json.RawMessage(nil), false
	if c, wrote := lastChanges(others)[k]; wrote {
		raw, changed = c.After, true
	} else if at := slices.IndexFunc(own, func(c store.RecordChange) bool { return c.Table == k.Table && c.ID == k.ID }); at >= 0 {
		raw, changed = own[at].Before, true
	}
	if !changed {
		return ds.KV[k.ID]
	}
	list, _ := rawToString(raw)
	return list
}

// intoPending takes the changes out of repaired that only correct an entry of the history that this device has not
// sent. It is sent as it is now, or not at all, and nobody else ever sees the first one.
func intoPending(repaired, pending []store.RecordChange, rewrite map[RecordKey]*store.RecordChange) ([]store.RecordChange, map[RecordKey]*store.RecordChange) {
	waits := lastChanges(pending)
	rest := repaired[:0:0]
	for _, c := range repaired {
		k := RecordKey{Table: c.Table, ID: c.ID}
		first, unsent := waits[k]
		if next := rewrite[k]; next != nil { // an entry of this very meeting
			first, unsent = *next, true
		}
		if k.Table != auditLogTable || !unsent || first.Before != nil {
			rest = append(rest, c)
			continue
		}
		if rewrite == nil {
			rewrite = map[RecordKey]*store.RecordChange{}
		}
		rewrite[k] = nil
		if c.After != nil {
			rewrite[k] = &store.RecordChange{Table: k.Table, ID: k.ID, After: c.After}
		}
	}
	return rest, rewrite
}

func logHasSnapshot(log []logEntry) bool {
	for _, entry := range log {
		if entry.batch.Kind == BatchKindSnapshot {
			return true
		}
	}
	return false
}

func allRemoteChanges(batches []ChangeBatch) []store.RecordChange {
	var out []store.RecordChange
	for _, b := range batches {
		out = append(out, store.CoalesceChanges(b.Changes)...)
	}
	return out
}

// resendCrossedServerValues ensures that every crossed auto-merged key whose joined value differs
// from the last value in the server log (because this device's own batch landed after the remote
// batch) is re-sent so the server and all other devices converge to the joined value.
func resendCrossedServerValues(rewrite map[RecordKey]*store.RecordChange, remoteChanges, allLogChanges []store.RecordChange, crossedKeys map[RecordKey]struct{}) {
	lastOnServer := lastChanges(allLogChanges)
	for _, rc := range flatten(remoteChanges) {
		rk := RecordKey{Table: rc.Table, ID: rc.ID}
		if _, isCrossed := crossedKeys[rk]; !isCrossed {
			continue
		}
		repl, exists := rewrite[rk]
		if !exists {
			continue
		}
		last, hasLast := lastOnServer[rk]
		if repl == nil {
			if !hasLast || !bytes.Equal(rc.After, last.After) {
				resend := store.RecordChange{Table: rc.Table, ID: rc.ID, Before: last.After, After: rc.After}
				rewrite[rk] = &resend
			}
			continue
		}
		if hasLast {
			if bytes.Equal(repl.After, last.After) {
				rewrite[rk] = nil
			} else {
				updated := *repl
				updated.Before = last.After
				rewrite[rk] = &updated
			}
		}
	}
}

func (e *Engine) applyOutboxRewrites(outbox []OutboxEntry, rewrite map[RecordKey]*store.RecordChange, baseSeq int64) []OutboxEntry {
	written := make(map[RecordKey]bool, len(rewrite))
	out := make([]OutboxEntry, 0, len(outbox)+1)
	for _, entry := range outbox {
		if entry.ServerID != e.cfg.Scope.ServerID || entry.AccountID != e.cfg.Scope.AccountID || entry.WorkspaceID != e.cfg.Scope.WorkspaceID || entry.Kind != BatchKindRecords {
			out = append(out, entry)
			continue
		}
		kept := make([]store.RecordChange, 0, len(entry.Changes))
		for _, c := range entry.Changes {
			rk := RecordKey{Table: c.Table, ID: c.ID}
			repl, match := rewrite[rk]
			if !match {
				kept = append(kept, c)
				continue
			}
			if repl != nil && !written[rk] {
				kept = append(kept, *repl)
				written[rk] = true
			}
		}
		if len(kept) == 0 {
			continue
		}
		entry.Changes = kept
		out = append(out, entry)
	}
	var extra []store.RecordChange
	extraKeys := make([]RecordKey, 0, len(rewrite))
	for rk, repl := range rewrite {
		if repl != nil && !written[rk] {
			extraKeys = append(extraKeys, rk)
		}
	}
	slices.SortFunc(extraKeys, func(a, b RecordKey) int {
		if a.Table != b.Table {
			return strings.Compare(a.Table, b.Table)
		}
		return strings.Compare(a.ID, b.ID)
	})
	for _, rk := range extraKeys {
		extra = append(extra, *rewrite[rk])
		written[rk] = true
	}
	if len(extra) > 0 {
		out = EnqueueOutbox(out, OutboxEntry{
			ChangeID:    e.nextID(),
			ServerID:    e.cfg.Scope.ServerID,
			AccountID:   e.cfg.Scope.AccountID,
			WorkspaceID: e.cfg.Scope.WorkspaceID,
			DeviceID:    e.cfg.DeviceID,
			BaseSeq:     baseSeq,
			Kind:        BatchKindRecords,
			Changes:     extra,
			Version:     BatchFormatVersion,
			QueuedAt:    e.cfg.Now(),
		})
	}
	return out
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

func (e *Engine) applyRemoteSnapshotLocked(cursor *WorkspaceCursor, serverJSON []byte, choice *Choice, head int64, headHash string, snapshotSeq int64) error {
	if store.Newer(serverJSON) {
		return ErrNewerApp
	}
	prevJSON, expErr := e.local.ExportRedactedJSON()
	if expErr != nil && cursor.AppliedSeq > 0 {
		return fmt.Errorf("export local dataset before remote snapshot: %w", expErr)
	}
	if cursor.AppliedSeq > 0 {
		if err := CheckDestructiveGuard(prevJSON, serverJSON, false); err != nil {
			// Turn a large remote drop into a normal conflict with copies and the usual question
			// instead of failing forever in PhaseError. Any device previously stuck on this error
			// also enters conflict cleanly on its next sync.
			return e.enterConflictLocked(*cursor, serverJSON, head, headHash, nil, nil)
		}
	}
	apply := e.local.ApplyRemoteSnapshot
	if local, tells := e.local.(ChosenDataset); tells && choice != nil {
		apply = func(snapshotJSON []byte) error { return local.ApplyChosenSnapshot(snapshotJSON, *choice) }
	}
	if err := apply(serverJSON); err != nil {
		if errors.Is(err, store.ErrNewer) {
			return ErrNewerApp
		}
		return fmt.Errorf("apply remote v2 snapshot: %w", err)
	}
	cursor.reachedWithHash(head, headHash)
	if snapshotSeq > cursor.SnapshotSeq {
		cursor.SnapshotSeq = snapshotSeq
		cursor.ChangesSinceSnapshot = 0
	}
	cursor.LastSyncedHash = HashBytes(serverJSON)
	return e.state.SaveCursor(*cursor)
}

// readChangesLocked gives every change after since to each, in order, up to the head of the log, which
// it returns together with the chain hash at that sequence when the server supplies fingerprints.
// The numbers of a log have no gaps, so a page has to go on exactly where the one before it ended.
// A page that repeats, skips or lacks changes, and a head that goes back, end it with
// ErrChangesOutOfOrder: a part of the changes must never pass for all of them. A page whose sinceHash
// disagrees with the prior known chain hash ends it with errHistoryMismatch. page is the first page
// when the caller has it already, and known/knownHash the head the caller knows of.
func (e *Engine) readChangesLocked(ctx context.Context, since int64, sinceHash string, known int64, knownHash string, page *backendrpc.ListChangesResponse, each func(backendrpc.BlobChange) error) (int64, string, error) {
	pos, posHash := since, sinceHash
	head, headHash := known, knownHash
	for {
		if err := ctx.Err(); err != nil {
			return head, headHash, fmt.Errorf("list v2 changes: %w", err)
		}
		if page == nil {
			next, err := e.transport.ListChanges(ctx, backendrpc.ListChangesRequest{
				Workspace: e.cfg.Scope.WorkspaceID,
				Since:     pos,
				Limit:     e.cfg.PageLimit,
			})
			if err != nil {
				return head, headHash, fmt.Errorf("list v2 changes: %w", err)
			}
			page = &next
		}
		if page.Head < head || len(page.Changes) == 0 && pos < page.Head {
			return head, headHash, ErrChangesOutOfOrder
		}
		if pos > 0 && posHash != "" && page.HeadHash != "" && !page.SinceHashUnknown && page.SinceHash != posHash {
			return page.Head, page.HeadHash, errHistoryMismatch
		}
		head = page.Head
		headHash = page.HeadHash
		for _, ch := range page.Changes {
			if ch.Seq != pos+1 {
				return head, headHash, ErrChangesOutOfOrder
			}
			pos = ch.Seq
			posHash = ch.ChainHash
			if err := each(ch); err != nil {
				return head, headHash, err
			}
		}
		if pos >= head {
			// A change can join the log between the server's two looks at it, and is then past the head.
			if posHash == "" && pos == head && headHash != "" {
				posHash = headHash
			}
			return pos, posHash, nil
		}
		page = nil
	}
}

func (e *Engine) openChangeLocked(ctx context.Context, ch backendrpc.BlobChange) (ChangeBatch, error) {
	plain, err := e.cipher.Decrypt(ctx, ch.Blob)
	if err != nil {
		return ChangeBatch{}, fmt.Errorf("decrypt v2 change seq %d: %w", ch.Seq, err)
	}
	batch, err := DecodeChangeBatch(plain)
	if err != nil {
		if errors.Is(err, ErrNewerApp) {
			return ChangeBatch{}, err // a person reads this one
		}
		return ChangeBatch{}, fmt.Errorf("decode v2 change seq %d: %w", ch.Seq, err)
	}
	return batch, nil
}

func (e *Engine) fetchAndDecryptChangesLocked(ctx context.Context, since int64, sinceHash string, knownHead int64, knownHash string) ([]ChangeBatch, int64, string, error) {
	var all []ChangeBatch
	head, headHash, err := e.readChangesLocked(ctx, since, sinceHash, knownHead, knownHash, nil, func(ch backendrpc.BlobChange) error {
		batch, err := e.openChangeLocked(ctx, ch)
		all = append(all, batch)
		return err
	})
	if err != nil {
		return nil, head, headHash, err
	}
	return all, head, headHash, nil
}

// readLogLocked reads the changes after cursor. The device's own ones at the start are left out: they
// are applied already, and nobody else had a say before them. taken are the ones of pending that the
// server has, though its answer did not arrive.
func (e *Engine) readLogLocked(ctx context.Context, firstPage backendrpc.ListChangesResponse, cursor WorkspaceCursor, pending map[string]bool) (log []logEntry, taken map[string]bool, head int64, headHash string, err error) {
	taken = make(map[string]bool)
	missing := make(map[string]bool)
	for _, id := range cursor.Ahead {
		missing[id] = true
	}
	head, headHash, err = e.readChangesLocked(ctx, cursor.AppliedSeq, cursor.AppliedHash, firstPage.Head, firstPage.HeadHash, &firstPage, func(ch backendrpc.BlobChange) error {
		delete(missing, ch.ChangeID)
		if pending[ch.ChangeID] {
			taken[ch.ChangeID] = true
		}
		own := pending[ch.ChangeID] || cursor.HasAcked(ch.ChangeID)
		if own && len(log) == 0 {
			return nil
		}
		batch, err := e.openChangeLocked(ctx, ch)
		log = append(log, logEntry{batch: batch, own: own})
		return err
	})
	if err == nil && len(missing) > 0 {
		err = ErrChangesOutOfOrder // it took them, and does not show them
	}
	if err != nil {
		return nil, nil, head, headHash, err
	}
	return log, taken, head, headHash, nil
}

// buildServerPreviewLocked is the server's copy, and the number and hash up to which it has every
// change: head, or a later one. log are the changes that this device has just read. Without the
// server's word it is an error, because the data of this device must not pass for the server's.
func (e *Engine) buildServerPreviewLocked(ctx context.Context, head int64, headHash string, log []ChangeBatch) ([]byte, int64, string, error) {
	snap, err := e.transport.GetSnapshot(ctx, backendrpc.GetSnapshotRequest{Workspace: e.cfg.Scope.WorkspaceID})
	if err != nil {
		return nil, 0, "", fmt.Errorf("get v2 snapshot: %w", err)
	}
	if !snap.Found {
		// Start from the local dataset with the log applied on top, in its order.
		localJSON, err := e.local.ExportRedactedJSON()
		if err != nil {
			return nil, 0, "", err
		}
		copied, err := materializeSnapshotWithBatches(localJSON, log)
		if !errors.Is(err, store.ErrOtherDecimals) {
			return copied, head, headHash, err
		}
		// This device counts a currency otherwise. The log by itself has the server's copy when it holds
		// a whole one.
		whole, upTo, upToHash, readErr := e.fetchAndDecryptChangesLocked(ctx, 0, "", head, headHash)
		if readErr != nil || !slices.ContainsFunc(whole, func(b ChangeBatch) bool { return b.Kind == BatchKindSnapshot }) {
			return nil, 0, "", errors.Join(err, readErr)
		}
		copied, err = materializeSnapshotWithBatches(nil, whole)
		return copied, upTo, upToHash, err
	}
	plain, err := e.cipher.Decrypt(ctx, snap.Blob)
	if err != nil {
		return nil, 0, "", fmt.Errorf("decrypt v2 snapshot: %w", err)
	}
	if store.Newer(plain) {
		return nil, 0, "", ErrNewerApp
	}
	tail, upTo, upToHash, err := e.fetchAndDecryptChangesLocked(ctx, snap.CoversSeq, snap.CoversHash, head, headHash)
	if err != nil {
		return nil, 0, "", err
	}
	copied, err := materializeSnapshotWithBatches(plain, tail)
	return copied, upTo, upToHash, err
}

// reconcileServerRollbackLocked handles the case where the server log head moved
// backward below cursor.AppliedSeq OR the chain hash at cursor.AppliedSeq no longer
// matches cursor.AppliedHash (e.g., server restored from an older backup and another
// device wrote first). It reads the server's current state without advancing past it
// and enters a review-required conflict with localPending=nil so a merge combines full
// snapshots without dropping records synced since the backup or silently overwriting the server.
func (e *Engine) reconcileServerRollbackLocked(ctx context.Context, cursor *WorkspaceCursor, serverHead int64, serverHeadHash string) error {
	snap, err := e.transport.GetSnapshot(ctx, backendrpc.GetSnapshotRequest{Workspace: e.cfg.Scope.WorkspaceID})
	if err != nil {
		return fmt.Errorf("get v2 snapshot after server rollback: %w", err)
	}
	var serverJSON []byte
	head := serverHead
	headHash := serverHeadHash
	switch {
	case snap.Found:
		plainSnap, err := e.cipher.Decrypt(ctx, snap.Blob)
		if err != nil {
			return fmt.Errorf("decrypt v2 snapshot after server rollback: %w", err)
		}
		if store.Newer(plainSnap) {
			return ErrNewerApp
		}
		tailBatches, tailHead, tailHash, err := e.fetchAndDecryptChangesLocked(ctx, snap.CoversSeq, snap.CoversHash, serverHead, serverHeadHash)
		if err != nil {
			return err
		}
		head = tailHead
		headHash = tailHash
		serverJSON, err = materializeSnapshotWithBatches(plainSnap, tailBatches)
		if err != nil {
			return err
		}
	case serverHead > 0:
		batches, fetchedHead, fetchedHash, err := e.fetchAndDecryptChangesLocked(ctx, 0, "", serverHead, serverHeadHash)
		if err != nil {
			return err
		}
		if len(batches) == 0 {
			return errors.New("syncengine: remote change log was pruned and no snapshot is available")
		}
		head = fetchedHead
		headHash = fetchedHash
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
		headHash = ""
	}
	// Server history rolled back or diverged, so cursor.AppliedSeq is no longer an ancestor of
	// the server copy; nil pending forces whole-copy comparison with review required.
	return e.enterConflictWithReviewLocked(*cursor, serverJSON, head, headHash, nil, nil, true)
}

func (e *Engine) enterConflictLocked(cursor WorkspaceCursor, serverJSON []byte, serverHead int64, serverHeadHash string, colliding []RecordKey, localPending []store.RecordChange) error {
	return e.enterConflictWithReviewLocked(cursor, serverJSON, serverHead, serverHeadHash, colliding, localPending, false)
}

func (e *Engine) enterConflictWithReviewLocked(cursor WorkspaceCursor, serverJSON []byte, serverHead int64, serverHeadHash string, colliding []RecordKey, localPending []store.RecordChange, requiresReview bool) error {
	if store.Newer(serverJSON) {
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
		ServerHeadHash: serverHeadHash,
		CollidingKeys:  colliding,
		PendingChanges: localPending,
		RequiresReview: requiresReview,
	}
	if err := e.state.SaveConflict(stored); err != nil {
		return fmt.Errorf("save conflict checkpoint: %w", err)
	}
	e.runMu.Lock()
	e.consecutiveFailures = 0
	e.runMu.Unlock()
	pending := e.pendingCountLogged()
	e.setStatus(StatusSnapshot{
		Phase:      syncstate.PhaseConflict,
		Pending:    pending,
		AppliedSeq: cursor.AppliedSeq,
		ConflictID: checkpointID,
		Message:    "Your changes conflict with another device. Review copies to choose what to keep.",
	}, true)
	return nil
}

// FetchRemote downloads and decrypts the full remote household at the current
// server head without reading, modifying, or uploading the local dataset,
// outbox, or cursor. When the server household is empty (head 0 and no
// snapshot), it returns (nil, 0, 0, nil).
func (e *Engine) FetchRemote(ctx context.Context) (serverJSON []byte, head, snapshotSeq int64, err error) {
	e.opMu.Lock()
	defer e.opMu.Unlock()

	if err := e.cipher.Ready(); err != nil {
		return nil, 0, 0, err
	}
	e.runMu.Lock()
	isOffline := e.offline
	e.runMu.Unlock()
	if isOffline {
		return nil, 0, 0, ErrOffline
	}

	snap, err := e.transport.GetSnapshot(ctx, backendrpc.GetSnapshotRequest{Workspace: e.cfg.Scope.WorkspaceID})
	if err != nil {
		if isWorkspaceDeletedError(err) {
			return nil, 0, 0, ErrWorkspaceDeleted
		}
		return nil, 0, 0, fmt.Errorf("get v2 snapshot: %w", err)
	}
	var base []byte
	if snap.Found {
		if base, err = e.cipher.Decrypt(ctx, snap.Blob); err != nil {
			return nil, 0, 0, fmt.Errorf("decrypt v2 snapshot: %w", err)
		}
		snapshotSeq = snap.CoversSeq
	}
	page, err := e.transport.ListChanges(ctx, backendrpc.ListChangesRequest{Workspace: e.cfg.Scope.WorkspaceID, Since: snapshotSeq, Limit: e.cfg.PageLimit})
	if err != nil {
		return nil, 0, 0, fmt.Errorf("list v2 changes: %w", err)
	}
	if page.Head < snapshotSeq || DetectLogTruncation(snapshotSeq, page.Head, page.Changes) {
		return nil, 0, 0, ErrChangesOutOfOrder // the snapshot was replaced in between, or the server lost changes
	}
	var tail []ChangeBatch
	if head = snapshotSeq; page.Head > snapshotSeq {
		if head, _, err = e.readChangesLocked(ctx, snapshotSeq, snap.CoversHash, page.Head, page.HeadHash, &page, func(ch backendrpc.BlobChange) error {
			batch, err := e.openChangeLocked(ctx, ch)
			tail = append(tail, batch)
			return err
		}); err != nil {
			if errors.Is(err, errHistoryMismatch) {
				return nil, 0, 0, ErrChangesOutOfOrder
			}
			return nil, 0, 0, err
		}
	}
	if serverJSON, err = materializeSnapshotWithBatches(base, tail); err != nil {
		return nil, 0, 0, err
	}
	return serverJSON, head, snapshotSeq, nil
}

// pushOutboxLocked sends what waits in the outbox. behind is true when others sent changes since this
// device looked: it has to look again before it is up to date.
func (e *Engine) pushOutboxLocked(ctx context.Context, cursor *WorkspaceCursor) (behind bool, err error) {
	for {
		outbox, err := e.state.LoadOutbox()
		if err != nil {
			return false, err
		}
		mine := OutboxForScope(outbox, e.cfg.Scope)
		if len(mine) == 0 {
			// Durable dirty safety net: if this workspace has never synced yet
			// (AppliedSeq == 0) and has local content differing from last synced
			// hash, seed it automatically so edits can never be stranded.
			if cursor.AppliedSeq == 0 && !e.isSample() {
				localJSON, expErr := e.local.ExportRedactedJSON()
				if expErr != nil {
					return false, fmt.Errorf("export initial snapshot: %w", expErr)
				}
				if len(localJSON) > 0 {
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
							Version:      BatchFormatVersion,
							QueuedAt:     e.cfg.Now(),
						}
						outbox = EnqueueOutbox(outbox, seedEntry)
						if err := e.state.SaveOutbox(outbox); err != nil {
							return false, err
						}
						mine = OutboxForScope(outbox, e.cfg.Scope)
					}
				}
			}
			if len(mine) == 0 {
				return false, nil
			}
		}

		if parts, changed, err := splitLarge(outbox, maxRecordsPlain, e.nextID); err != nil {
			return false, err
		} else if changed {
			if err := e.state.SaveOutbox(parts); err != nil {
				return false, err
			}
			mine = OutboxForScope(parts, e.cfg.Scope)
		}

		// A whole household goes alone: the server takes more than a change may hold only when it is one.
		whole := mine[0].Kind == BatchKindSnapshot
		wireBatch := make([]backendrpc.BlobChange, 0, len(mine))
		attemptedIDs := make(map[string]bool, len(mine))
		size := 0
		for i, entry := range mine {
			if i > 0 && (whole || entry.Kind == BatchKindSnapshot) {
				break
			}
			if entry.Kind == BatchKindSnapshot {
				if entry.SnapshotJSON, err = e.householdForOthers(entry.SnapshotJSON); err != nil {
					return false, err
				}
			}
			batch := entry.ToBatch()
			plain, err := batch.Encode()
			if err != nil {
				return false, err
			}
			if size += len(plain); i > 0 && size > maxRequestPlain {
				break
			}
			enc, err := e.cipher.Encrypt(ctx, plain)
			if err != nil {
				return false, fmt.Errorf("encrypt v2 change batch %s: %w", entry.ChangeID, err)
			}
			wireBatch = append(wireBatch, backendrpc.BlobChange{
				ChangeID: entry.ChangeID,
				DeviceID: entry.DeviceID,
				Blob:     enc,
			})
			attemptedIDs[entry.ChangeID] = true
		}

		mine = mine[:len(wireBatch)] // the others go with the next request

		request := backendrpc.AppendChangesRequest{Workspace: e.cfg.Scope.WorkspaceID, Changes: wireBatch}
		if whole {
			// It replaces everything before it, so it may only follow what this device has seen.
			seen := cursor.AppliedSeq
			request.Snapshot, request.ExpectedHead, request.ExpectedHash = true, &seen, cursor.AppliedHash
		} else if cursor.AppliedSeq > 0 && cursor.AppliedHash != "" {
			// Verify the history at AppliedSeq still matches without blocking concurrent appends.
			seen := cursor.AppliedSeq
			request.BaseSeq, request.BaseHash = &seen, cursor.AppliedHash
		}
		resp, err := e.transport.AppendChanges(ctx, request)
		if err != nil {
			// Reload outbox before marking attempts so concurrent new edits are
			// never overwritten or lost.
			latest, loadErr := e.state.LoadOutbox()
			if loadErr == nil {
				_ = e.state.SaveOutbox(MarkOutboxAttempt(latest, attemptedIDs, err.Error()))
			}
			return false, fmt.Errorf("append v2 changes: %w", err)
		}
		if resp.Stale {
			return true, nil
		}
		if len(resp.Seqs) != len(mine) {
			return false, fmt.Errorf("append v2 changes: server returned %d seqs for %d changes", len(resp.Seqs), len(mine))
		}

		for i, entry := range mine {
			seqHash := ""
			if i < len(resp.SeqHashes) {
				seqHash = resp.SeqHashes[i]
			} else if resp.Head > 0 && resp.Seqs[i] == resp.Head && resp.HeadHash != "" {
				seqHash = resp.HeadHash
			}
			cursor.RecordAckWithHash(entry.ChangeID, resp.Seqs[i], seqHash)
			if entry.Kind == BatchKindSnapshot { // as a snapshot, the server need not keep it in the log
				cursor.ChangesSinceSnapshot = e.cfg.SnapshotInterval
			}
		}
		// First the mark, then the outbox: when the app is closed in between, they are sent again, and
		// the server knows them. The other way round they would come back as the changes of somebody else.
		if err := e.state.SaveCursor(*cursor); err != nil {
			return false, err
		}
		latest, err := e.state.LoadOutbox()
		if err != nil {
			return false, err
		}
		if err := e.state.SaveOutbox(RemoveOutboxByIDs(latest, attemptedIDs)); err != nil {
			return false, err
		}
		if len(cursor.Ahead) > 0 {
			return true, nil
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

func (e *Engine) isSample() bool {
	return e.cfg.IsSample != nil && e.cfg.IsSample()
}

func (e *Engine) maybeUploadSnapshotLocked(ctx context.Context, cursor *WorkspaceCursor) error {
	if e.isSample() {
		return nil
	}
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
	if store.Newer(conflict.ServerJSON) {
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
	cursor, err := e.state.LoadCursor(e.cfg.Scope)
	if err != nil {
		return err
	}
	outbox, err := e.state.LoadOutbox()
	if err != nil {
		return err
	}
	resolvedPending, hasUnexplained := FlattenedPendingWithResolved(outbox, e.cfg.Scope)
	// Keep this device's waiting changes on the replacement snapshot so that if the server moves
	// on and refuses "Keep this device's", a subsequent conflict or "Combine both" still knows
	// every change this device had waiting.
	var keepPending []store.RecordChange
	if !hasUnexplained && !conflict.RequiresReview && cursor.AppliedSeq > 0 {
		keepPending = mergePendingChanges(conflict.PendingChanges, resolvedPending)
	}
	return e.commitResolvedDatasetLocked(ctx, localJSON, false, conflict.ServerHeadSeq, conflict.ServerHeadHash, conflict.RequiresReview, false, keepPending,
		keptWhole(localJSON, conflict.ServerJSON, conflict.CollidingKeys, keepPending))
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
	if store.Newer(conflict.ServerJSON) {
		cursor, _ := e.state.LoadCursor(e.cfg.Scope)
		return e.recordNewerAppLocked(cursor)
	}
	outbox, err := e.state.LoadOutbox()
	if err != nil {
		return err
	}
	cursor, err := e.state.LoadCursor(e.cfg.Scope)
	if err != nil {
		return err
	}
	cursor.ServerID = e.cfg.Scope.ServerID
	cursor.AccountID = e.cfg.Scope.AccountID
	cursor.WorkspaceID = e.cfg.Scope.WorkspaceID
	if conflict.ServerHeadSeq < cursor.AppliedSeq || conflict.RequiresReview || (conflict.ServerHeadHash != "" && cursor.AppliedHash != "" && conflict.ServerHeadHash != cursor.AppliedHash) {
		cursor.rewindToHash(conflict.ServerHeadSeq, conflict.ServerHeadHash)
	} else {
		cursor.reachedWithHash(conflict.ServerHeadSeq, conflict.ServerHeadHash)
	}
	cursor.LastSyncedHash = HashBytes(conflict.ServerJSON)
	if err := e.saveAnswerLocked(Answer{Household: conflict.ServerJSON, Outbox: ClearOutboxForScope(outbox, e.cfg.Scope), Cursor: cursor}); err != nil {
		return fmt.Errorf("apply server conflict copy: %w", err)
	}
	e.setStatus(StatusSnapshot{
		Phase:        syncstate.PhaseSynced,
		Pending:      0,
		AppliedSeq:   cursor.AppliedSeq,
		LastSyncedAt: e.cfg.Now(),
	}, true)
	return nil
}

// RenewConflict refreshes an active stored conflict from the live local data, current unsent
// changes, and the newest server copy so "Combine both" can merge current data after later edits on
// either device instead of refusing forever or merging an outdated snapshot.
func (e *Engine) RenewConflict(ctx context.Context) (*StoredConflict, error) {
	e.opMu.Lock()
	defer e.opMu.Unlock()

	conflict, err := e.state.LoadConflict(e.cfg.Scope)
	if err != nil {
		return nil, err
	}
	if conflict == nil {
		return nil, ErrNoActiveConflict
	}
	return e.renewConflictLocked(ctx, conflict, true)
}

func (e *Engine) renewConflictLocked(ctx context.Context, conflict *StoredConflict, rotateID bool) (*StoredConflict, error) {
	if store.Newer(conflict.ServerJSON) {
		cursor, _ := e.state.LoadCursor(e.cfg.Scope)
		return nil, e.recordNewerAppLocked(cursor)
	}
	if err := e.cipher.Ready(); err != nil {
		return nil, err
	}
	cursor, err := e.state.LoadCursor(e.cfg.Scope)
	if err != nil {
		return nil, err
	}
	if cursor.ServerID == "" {
		cursor.ServerID = e.cfg.Scope.ServerID
		cursor.AccountID = e.cfg.Scope.AccountID
		cursor.WorkspaceID = e.cfg.Scope.WorkspaceID
	}
	outbox, err := e.state.LoadOutbox()
	if err != nil {
		return nil, err
	}
	resolvedPending, hasUnexplainedSnapshot := FlattenedPendingWithResolved(outbox, e.cfg.Scope)

	localJSON, err := e.local.ExportRedactedJSON()
	if err != nil {
		return nil, fmt.Errorf("export current local dataset for conflict renewal: %w", err)
	}

	serverJSON := []byte(conflict.ServerJSON)
	serverHead := conflict.ServerHeadSeq
	serverHeadHash := conflict.ServerHeadHash
	colliding := conflict.CollidingKeys
	pendingChanges := conflict.PendingChanges
	requiresReview := conflict.RequiresReview

	firstPage, err := e.transport.ListChanges(ctx, backendrpc.ListChangesRequest{
		Workspace: e.cfg.Scope.WorkspaceID,
		Since:     cursor.AppliedSeq,
		Limit:     e.cfg.PageLimit,
	})
	if err != nil {
		return nil, fmt.Errorf("list v2 changes for conflict renewal: %w", err)
	}

	rollback := firstPage.Head < cursor.AppliedSeq ||
		(cursor.AppliedSeq > 0 && cursor.AppliedHash != "" && firstPage.HeadHash != "" && !firstPage.SinceHashUnknown && firstPage.SinceHash != cursor.AppliedHash)
	truncated := DetectLogTruncation(cursor.AppliedSeq, firstPage.Head, firstPage.Changes)

	switch {
	case rollback:
		snap, sErr := e.transport.GetSnapshot(ctx, backendrpc.GetSnapshotRequest{Workspace: e.cfg.Scope.WorkspaceID})
		if sErr != nil {
			return nil, fmt.Errorf("get v2 snapshot for conflict renewal: %w", sErr)
		}
		switch {
		case snap.Found:
			plainSnap, dErr := e.cipher.Decrypt(ctx, snap.Blob)
			if dErr != nil {
				return nil, fmt.Errorf("decrypt v2 snapshot for conflict renewal: %w", dErr)
			}
			if store.Newer(plainSnap) {
				return nil, e.recordNewerAppLocked(cursor)
			}
			tailBatches, head, headHash, fErr := e.fetchAndDecryptChangesLocked(ctx, snap.CoversSeq, snap.CoversHash, firstPage.Head, firstPage.HeadHash)
			if fErr != nil {
				return nil, fErr
			}
			serverJSON, err = materializeSnapshotWithBatches(plainSnap, tailBatches)
			if err != nil {
				return nil, err
			}
			serverHead, serverHeadHash = head, headHash
		case firstPage.Head > 0:
			batches, head, headHash, fErr := e.fetchAndDecryptChangesLocked(ctx, 0, "", firstPage.Head, firstPage.HeadHash)
			if fErr != nil {
				return nil, fErr
			}
			serverJSON, err = materializeSnapshotWithBatches(nil, batches)
			if err != nil {
				return nil, err
			}
			serverHead, serverHeadHash = head, headHash
		default:
			db, mErr := store.NewMemory()
			if mErr != nil {
				return nil, mErr
			}
			defer db.Close()
			serverJSON, err = exportJSONFromStore(db)
			if err != nil {
				return nil, err
			}
			serverHead, serverHeadHash = 0, ""
		}
		// Server rolled back or restored, so cursor.AppliedSeq is no longer on the server's
		// timeline; whole-copy comparison and explicit review are required.
		colliding, pendingChanges, requiresReview = nil, nil, true

	case firstPage.Head == cursor.AppliedSeq:
		// Server did not advance since our common ancestor; preserve known waiting changes unless
		// this is an initial join (AppliedSeq == 0), a review-only rollback, or an unexplained copy.
		if hasUnexplainedSnapshot || requiresReview || cursor.AppliedSeq == 0 {
			pendingChanges = nil
		} else {
			pendingChanges = mergePendingChanges(conflict.PendingChanges, resolvedPending)
		}
		colliding = nil

	case truncated || cursor.AppliedSeq == 0:
		snap, sErr := e.transport.GetSnapshot(ctx, backendrpc.GetSnapshotRequest{Workspace: e.cfg.Scope.WorkspaceID})
		if sErr != nil {
			return nil, fmt.Errorf("get v2 snapshot for conflict renewal: %w", sErr)
		}
		if snap.Found {
			plainSnap, dErr := e.cipher.Decrypt(ctx, snap.Blob)
			if dErr != nil {
				return nil, fmt.Errorf("decrypt v2 snapshot for conflict renewal: %w", dErr)
			}
			if store.Newer(plainSnap) {
				return nil, e.recordNewerAppLocked(cursor)
			}
			tailBatches, head, headHash, fErr := e.fetchAndDecryptChangesLocked(ctx, snap.CoversSeq, snap.CoversHash, firstPage.Head, firstPage.HeadHash)
			if fErr != nil {
				return nil, fErr
			}
			serverJSON, err = materializeSnapshotWithBatches(plainSnap, tailBatches)
			if err != nil {
				return nil, err
			}
			serverHead, serverHeadHash = head, headHash
			colliding = nil
			// Even when the server pruned older log entries (e.g. after 30 days offline), this
			// device still knows its own waiting changes; drop pending only for initial joins
			// (AppliedSeq == 0), rollback reviews, or unexplained whole-copy outbox entries.
			if hasUnexplainedSnapshot || requiresReview || cursor.AppliedSeq == 0 {
				pendingChanges = nil
			} else {
				pendingChanges = mergePendingChanges(conflict.PendingChanges, resolvedPending)
			}
		} else if !truncated {
			batches, head, headHash, fErr := e.fetchAndDecryptChangesLocked(ctx, 0, "", firstPage.Head, firstPage.HeadHash)
			if fErr != nil {
				return nil, fErr
			}
			serverJSON, err = materializeSnapshotWithBatches(nil, batches)
			if err != nil {
				return nil, err
			}
			serverHead, serverHeadHash = head, headHash
			// Only reached when cursor.AppliedSeq == 0 (first sync with no common ancestor yet).
			colliding, pendingChanges = nil, nil
		} else {
			return nil, errors.New("syncengine: remote change log was pruned and no snapshot is available")
		}

	default:
		pendingIDs := make(map[string]bool)
		for _, entry := range OutboxForScope(outbox, e.cfg.Scope) {
			pendingIDs[entry.ChangeID] = true
		}
		log, taken, head, headHash, lErr := e.readLogLocked(ctx, firstPage, cursor, pendingIDs)
		if lErr != nil {
			return nil, lErr
		}
		if len(taken) > 0 {
			for id := range taken {
				cursor.sentAhead(id)
			}
			if err := e.state.SaveCursor(cursor); err != nil {
				return nil, err
			}
			outbox = RemoveOutboxByIDs(outbox, taken)
			if err := e.state.SaveOutbox(outbox); err != nil {
				return nil, err
			}
			resolvedPending, hasUnexplainedSnapshot = FlattenedPendingWithResolved(outbox, e.cfg.Scope)
		}
		var all, remoteBatches []ChangeBatch
		var filteredLog []logEntry
		var sent []store.RecordChange
		for _, entry := range log {
			if e.cfg.ForOthers != nil && entry.batch.Kind == BatchKindRecords {
				entry.batch.Changes = e.cfg.ForOthers(entry.batch.Changes)
			}
			filteredLog = append(filteredLog, entry)
			all = append(all, entry.batch)
			if entry.own {
				sent = append(sent, entry.batch.Changes...)
			} else if entry.batch.Kind == BatchKindSnapshot || len(entry.batch.Changes) > 0 {
				remoteBatches = append(remoteBatches, entry.batch)
			}
		}
		rec := ReconcileBatches(resolvedPending, hasUnexplainedSnapshot, remoteBatches)
		if keys, both := crossed(filteredLog); both {
			rec.CollidingKeys = append(rec.CollidingKeys, keys...)
		}
		var upTo int64
		var upToHash string
		serverJSON, upTo, upToHash, err = e.buildServerPreviewLocked(ctx, head, headHash, all)
		if err != nil {
			return nil, err
		}
		serverHead, serverHeadHash = upTo, upToHash
		colliding = rec.CollidingKeys
		if hasUnexplainedSnapshot || requiresReview {
			// Unexplained whole-copy outbox or rollback review cannot be represented as a clean
			// ancestor diff, so whole-copy comparison applies.
			pendingChanges = nil
		} else {
			pendingChanges = flatten(append(sent, resolvedPending...))
		}
	}

	if store.Newer(serverJSON) {
		return nil, e.recordNewerAppLocked(cursor)
	}

	_, counts, _ := DatasetToCheckpointSnapshot(localJSON)
	if counts == nil {
		counts = map[string]int{}
	}
	updated := *conflict
	changed := conflict.ServerHeadSeq != serverHead ||
		conflict.ServerHeadHash != serverHeadHash ||
		!sameJSONCopy(conflict.LocalJSON, localJSON) ||
		!sameJSONCopy(conflict.ServerJSON, serverJSON)
	if changed && rotateID {
		e.deviceCounter++
		updated.Checkpoint.ID = e.nextID()
	}
	updated.Checkpoint.RecordCounts = counts
	updated.LocalJSON = append(json.RawMessage(nil), localJSON...)
	updated.ServerJSON = append(json.RawMessage(nil), serverJSON...)
	updated.ServerHeadSeq = serverHead
	updated.ServerHeadHash = serverHeadHash
	updated.CollidingKeys = colliding
	updated.PendingChanges = pendingChanges
	updated.RequiresReview = requiresReview
	if err := e.state.SaveConflict(updated); err != nil {
		return nil, fmt.Errorf("save renewed conflict checkpoint: %w", err)
	}
	return &updated, nil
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
	if store.Newer(conflict.ServerJSON) {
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
	if !sameJSONCopy(current, conflict.LocalJSON) {
		return MergeSummary{}, ErrConflictCopyOutdated
	}
	mergedJSON, summary, resolvedChanges, err := mergeDatasetsWithChangesAt(conflict.LocalJSON, conflict.ServerJSON, conflict.PendingChanges, conflict.CollidingKeys, prefer, e.cfg.Now())
	if err != nil {
		return MergeSummary{}, err
	}
	if e.cfg.LocalRevision != nil && e.cfg.LocalRevision() != revision {
		return MergeSummary{}, ErrConflictCopyOutdated
	}
	choice := combined(mergedJSON, conflict.ServerJSON, conflict.CollidingKeys, conflict.PendingChanges)
	if err := e.commitResolvedDatasetLocked(ctx, mergedJSON, true, conflict.ServerHeadSeq, conflict.ServerHeadHash, conflict.RequiresReview, false, resolvedChanges, choice); err != nil {
		return summary, err
	}
	return summary, nil
}

// sameJSONCopy reports whether a and b are valid JSON representing equal data after
// canonical JSON compaction (matching json.Marshal of StoredConflict's json.RawMessage).
func sameJSONCopy(a, b []byte) bool {
	ca, errA := json.Marshal(json.RawMessage(a))
	cb, errB := json.Marshal(json.RawMessage(b))
	return errA == nil && errB == nil && HashBytes(ca) == HashBytes(cb)
}

// saveAnswerLocked saves an answer, all of it or nothing where the household is on a disk.
func (e *Engine) saveAnswerLocked(answer Answer) error {
	if local, ok := e.local.(AnsweringDataset); ok {
		return local.SaveAnswer(answer)
	}
	if answer.Household != nil {
		if err := e.local.ApplyRemoteSnapshot(answer.Household); err != nil {
			return err
		}
	}
	if err := e.state.SaveOutbox(answer.Outbox); err != nil {
		return err
	}
	if err := e.state.SaveCursor(answer.Cursor); err != nil {
		return err
	}
	return e.state.ClearConflict(e.cfg.Scope)
}

// commitResolvedDatasetLocked saves resolvedJSON as the answer to a question and sends it. replaces says
// that it is something else than the household that this device has.
func (e *Engine) commitResolvedDatasetLocked(ctx context.Context, resolvedJSON []byte, replaces bool, serverHead int64, serverHeadHash string, requiresReview, automatic bool, resolvedChanges []store.RecordChange, choice *Choice) error {
	cursor, err := e.state.LoadCursor(e.cfg.Scope)
	if err != nil {
		return err
	}
	cursor.ServerID = e.cfg.Scope.ServerID
	cursor.AccountID = e.cfg.Scope.AccountID
	cursor.WorkspaceID = e.cfg.Scope.WorkspaceID
	if serverHead < cursor.AppliedSeq || requiresReview || (serverHeadHash != "" && cursor.AppliedHash != "" && serverHeadHash != cursor.AppliedHash) {
		cursor.rewindToHash(serverHead, serverHeadHash)
	} else {
		cursor.reachedWithHash(serverHead, serverHeadHash)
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
		ChangeID:        e.nextID(),
		ServerID:        e.cfg.Scope.ServerID,
		AccountID:       e.cfg.Scope.AccountID,
		WorkspaceID:     e.cfg.Scope.WorkspaceID,
		DeviceID:        e.cfg.DeviceID,
		BaseSeq:         cursor.AppliedSeq,
		Kind:            BatchKindSnapshot,
		SnapshotJSON:    append(json.RawMessage(nil), resolvedJSON...),
		ResolvedChanges: resolvedChanges,
		Choice:          choice,
		Version:         BatchFormatVersion,
		QueuedAt:        e.cfg.Now(),
	})
	answer := Answer{Outbox: outbox, Cursor: cursor}
	if replaces {
		answer.Household = resolvedJSON
	}
	if err := e.saveAnswerLocked(answer); err != nil {
		return fmt.Errorf("save the answer: %w", err)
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

// mergePendingChanges combines previously recorded waiting changes with current outbox changes
// without losing either prior sent-ahead changes or newer local edits.
func mergePendingChanges(prior, current []store.RecordChange) []store.RecordChange {
	switch {
	case len(prior) == 0:
		return current
	case len(current) == 0:
		return prior
	default:
		combined := make([]store.RecordChange, 0, len(prior)+len(current))
		combined = append(combined, prior...)
		combined = append(combined, current...)
		return flatten(combined)
	}
}

func materializeSnapshotWithBatches(baseSnapshotJSON []byte, batches []ChangeBatch) ([]byte, error) {
	if store.Newer(baseSnapshotJSON) {
		return nil, ErrNewerApp
	}
	if len(batches) == 0 {
		return baseSnapshotJSON, nil
	}
	for i, b := range slices.Backward(batches) {
		if b.Kind == BatchKindSnapshot { // nothing before it counts any more
			baseSnapshotJSON, batches = b.SnapshotJSON, batches[i+1:]
			break
		}
	}
	if store.Newer(baseSnapshotJSON) {
		return nil, ErrNewerApp
	}
	db, err := store.NewMemory()
	if err != nil {
		return nil, fmt.Errorf("syncengine: open preview store: %w", err)
	}
	defer db.Close()
	if len(baseSnapshotJSON) > 0 {
		if err := loadJSONIntoStore(db, baseSnapshotJSON); err != nil {
			if errors.Is(err, store.ErrNewer) {
				return nil, ErrNewerApp
			}
			return nil, fmt.Errorf("syncengine: import preview snapshot: %w", err)
		}
	}
	for _, b := range batches {
		if changes := store.CoalesceChanges(b.Changes); len(changes) > 0 {
			if err := db.ReplayFrom(changes, b.units()); err != nil {
				return nil, fmt.Errorf("syncengine: replay preview batch %s: %w", b.ChangeID, err)
			}
		}
	}
	out, err := exportJSONFromStore(db)
	if err != nil {
		return nil, fmt.Errorf("syncengine: export preview dataset: %w", err)
	}
	return out, nil
}
