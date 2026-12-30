// SPDX-License-Identifier: MIT

package websync

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/backendrpc"
	"github.com/monstercameron/CashFlux/internal/conflictcheckpoint"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/device"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/connection"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/prefs"
	"github.com/monstercameron/CashFlux/internal/savedtxnview"
	"github.com/monstercameron/CashFlux/internal/serverlink"
	"github.com/monstercameron/CashFlux/internal/store"
	"github.com/monstercameron/CashFlux/internal/syncengine"
	"github.com/monstercameron/CashFlux/internal/syncstate"
	"github.com/monstercameron/CashFlux/internal/txntemplate"
)

const maxConflictDifferences = 6

func (s *Sync) Conflict(ctx context.Context) (settings.Conflict, error) {
	if err := s.syncBook(); err != nil {
		return settings.Conflict{}, nil
	}
	_ = s.ensureTabStarted(ctx)
	scope, err := s.matchingScope()
	if err != nil {
		return settings.Conflict{}, nil
	}
	stored, err := (drawerStore{drawer: s.o.Drawer}).LoadConflict(scope)
	if err != nil || stored == nil {
		return settings.Conflict{}, err
	}
	return buildConflict(*stored, s.o.Now())
}

func (s *Sync) Resolve(ctx context.Context, conflictID string, how settings.Resolution) error {
	if err := s.requireEdit(); err != nil {
		return err
	}
	s.turn.Lock()
	defer s.turn.Unlock()
	if err := s.syncBook(); err != nil {
		return err
	}

	if !s.o.AllowUpload {
		return invalid("", settings.ProblemNotHere)
	}
	if err := s.ensureTabStarted(ctx); err != nil {
		return err
	}
	scope, err := s.matchingScope()
	if err != nil {
		return err
	}
	if s.o.Tab.Who() == (connection.Who{}) {
		return invalid("", settings.ProblemNoServer)
	}
	stored, err := (drawerStore{drawer: s.o.Drawer}).LoadConflict(scope)
	if err != nil {
		return err
	}
	if stored == nil || stored.Checkpoint.ID != conflictID {
		return kernel.ErrConflict
	}

	switch how {
	case settings.ResolveCombine, settings.ResolveServer, settings.ResolveHere:
	default:
		return invalid("how", settings.ProblemUnknown)
	}

	eng, _, err := s.ensureEngine()
	if err != nil {
		return err
	}

	s.mu.Lock()
	bookID := s.activeBook
	s.mu.Unlock()
	localJSON, err := s.exportForBook(bookID)
	if err != nil {
		return fmt.Errorf("export local conflict copy: %w", err)
	}
	// Always keep both sides BEFORE applying any resolution or touching the server. If Copies is
	// nil or saving fails, refuse without changing local or server data.
	if err := s.preserveBothSides(ctx, *stored, localJSON); err != nil {
		return err
	}
	if err := s.flushUnsent(ctx, eng, scope); err != nil {
		return err
	}

	serverJSONForSummary := stored.ServerJSON
	localJSONForSummary := localJSON
	s.mu.Lock()
	s.resolving = true
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		s.resolving = false
		s.mu.Unlock()
	}()
	var settled *settings.SyncSettled
	switch how {
	case settings.ResolveCombine:
		now := s.o.Now()
		shown, shownErr := combinePreviewOfStored(*stored, now)
		renewed, renewErr := eng.RenewConflict(ctx)
		if renewErr != nil {
			return s.classifySyncError(renewErr)
		}
		current, curErr := combinePreviewOfStored(*renewed, now)
		if shownErr != nil || curErr != nil || !sameCombinePreviewState(shown, current) {
			// What Combine both would drop changed since the drawer was shown (including
			// "keeps everything" changing to dropping something): keep the renewed conflict
			// open without modifying data and tell the caller something changed.
			s.afterSyncRun(eng)
			s.notify(ctx, "sync.conflict")
			return kernel.ErrConflict
		}
		localJSONForSummary = renewed.LocalJSON
		serverJSONForSummary = renewed.ServerJSON
		if !bytes.Equal(renewed.LocalJSON, localJSON) || !bytes.Equal(renewed.ServerJSON, stored.ServerJSON) {
			if err := s.preserveBothSides(ctx, *renewed, renewed.LocalJSON); err != nil {
				return err
			}
		}
		var summary syncengine.MergeSummary
		summary, err = eng.ResolveMerge(ctx, syncengine.PreferLocal)
		if err == nil || (!errors.Is(err, syncengine.ErrCombineUnavailable) && !errors.Is(err, syncengine.ErrConflictCopyOutdated)) {
			settled = settledSummaryCombine(summary, *renewed, localJSONForSummary, serverJSONForSummary)
			s.notePaidTwice(summary.PaidTwice)
		}
	case settings.ResolveServer:
		err = eng.ResolveUseServer(ctx)
		if err == nil {
			settled = settledSummaryWholeSide(how, serverJSONForSummary, localJSONForSummary, *stored, s.o.Now())
		}
	case settings.ResolveHere:
		err = eng.ResolveKeepLocal(ctx)
		settled = settledSummaryWholeSide(how, localJSONForSummary, serverJSONForSummary, *stored, s.o.Now())
	}
	if err != nil {
		if remaining, loadErr := (drawerStore{drawer: s.o.Drawer}).LoadConflict(scope); loadErr == nil && remaining == nil && settled != nil {
			// The choice applied locally and queued its snapshot, while pushing failed (e.g. offline);
			// persist the summary so it appears as soon as sync completes.
			s.savePendingSettled(scope, settled)
		}
		return s.classifySyncError(err)
	}
	remaining, loadErr := (drawerStore{drawer: s.o.Drawer}).LoadConflict(scope)
	if loadErr != nil {
		return loadErr
	}
	if remaining == nil && settled != nil {
		s.clearPendingSettled(scope)
		s.mu.Lock()
		s.lastSettled = settled
		s.lastReplaced = 0
		s.lastReplacedNames = nil
		s.mu.Unlock()
	}
	s.afterSyncRun(eng)
	s.notify(ctx, "sync.resolve")
	if remaining != nil {
		return kernel.ErrConflict
	}
	return nil
}

func (s *Sync) preserveBothSides(ctx context.Context, stored syncengine.StoredConflict, localJSON []byte) error {
	if s.o.Copies == nil {
		return errors.New("websync: conflict copy store is unavailable")
	}
	if len(localJSON) == 0 && s.o.App != nil {
		var err error
		localJSON, err = s.o.App.ExportJSON()
		if err != nil {
			return fmt.Errorf("export local conflict copy: %w", err)
		}
	}
	if scoped, ok := s.o.Copies.(ConflictSyncCopies); ok && stored.Checkpoint.ID != "" {
		if err := scoped.KeepSyncConflictCopies(ctx, stored.Checkpoint.ID, localJSON, stored.ServerJSON); err != nil {
			return fmt.Errorf("keep conflict copies: %w", err)
		}
		return nil
	}
	if err := s.o.Copies.KeepSyncCopies(ctx, localJSON, stored.ServerJSON); err != nil {
		return fmt.Errorf("keep conflict copies: %w", err)
	}
	return nil
}

func (s *Sync) ensureEngine() (*syncengine.Engine, conflictcheckpoint.Scope, error) {
	scope, err := s.matchingScope()
	if err != nil {
		return nil, conflictcheckpoint.Scope{}, err
	}
	s.mu.Lock()
	bookID := s.activeBook
	if s.engine != nil && s.engineScope == scope && s.engineBook == bookID {
		eng := s.engine
		s.mu.Unlock()
		return eng, scope, nil
	}
	offline := s.offline
	s.mu.Unlock()

	eng, err := syncengine.New(syncengine.Config{
		Scope:              scope,
		DeviceID:           s.deviceID(),
		DeviceLabel:        s.o.DeviceLabel,
		Now:                s.o.Now,
		NewID:              s.o.NewID,
		Logger:             s.o.Log,
		ForOthers:          appstate.ChangesForOthers,
		HouseholdForOthers: appstate.DatasetForFile,
		OnPaidTwice:        s.notePaidTwice,
		OnStatus: func(snap syncengine.StatusSnapshot) {
			s.mu.Lock()
			if !s.isWorkspaceDeletedLocked() || snap.Phase == syncstate.PhaseWorkspaceDeleted || s.engineScope != scope {
				s.lastStatus = snap
			}
			s.mu.Unlock()
		},
		// PreserveConflict stays nil so syncengine combines disjoint changes and pauses in
		// PhaseConflict on overlapping edits instead of auto-overwriting the server copy.
		// Resolve preserves both sides via device.Device.KeepSyncCopies before any resolution.
		HasLocalDataset: func() bool {
			return s.o.App != nil && !s.isSample()
		},
		IsSample: s.isSample,
		LocalRevision: func() uint64 {
			if s.o.App == nil {
				return ^uint64(0)
			}
			return s.o.App.Rev()
		},
	}, rpcTransport{s: s}, passcodeCipher{s: s}, localAdapter{s: s, bookID: bookID, scope: scope}, drawerStore{drawer: s.o.Drawer})
	if err != nil {
		return nil, conflictcheckpoint.Scope{}, err
	}
	if offline {
		eng.NotifyOffline()
	}
	s.mu.Lock()
	s.engine = eng
	s.engineScope = scope
	s.engineBook = bookID
	s.mu.Unlock()
	return eng, scope, nil
}

func (s *Sync) exportForBook(expectedBookID string) ([]byte, error) {
	if s.o.Household != nil {
		return s.o.Household.ExportForSync(expectedBookID)
	}
	if s.o.App == nil {
		return nil, errors.New("websync: app state unavailable")
	}
	if expectedBookID != "" {
		curBook, err := s.activeBookIDStrict()
		if err != nil {
			return nil, err
		}
		if curBook != expectedBookID {
			return nil, device.ErrBookChanged
		}
	}
	return s.o.App.ExportJSON()
}

func (s *Sync) exportForScope(scope conflictcheckpoint.Scope) ([]byte, error) {
	s.mu.Lock()
	bookID := s.activeBook
	st := s.persisted
	s.mu.Unlock()
	if st.Server.ID != scope.ServerID || st.AccountID != scope.AccountID || st.WorkspaceID != scope.WorkspaceID {
		return nil, device.ErrBookChanged
	}
	return s.exportForBook(bookID)
}

// rpcTransport implements syncengine.Transport via serverlink.Calls through connection.Door.
// Already-allowed changes saved earlier by an editor are still sent even if a viewer becomes active
// before sync runs; viewers cannot make new edits and PutSnapshot remains editor-only.
type rpcTransport struct{ s *Sync }

// calls makes calls that can carry the household, and end after carryFor.
func (t rpcTransport) calls(ctx context.Context) (context.Context, context.CancelFunc, serverlink.Calls) {
	ctx, enough := t.s.limited(ctx, carryFor)
	return ctx, enough, serverlink.Calls{Door: t.s.o.Tab}
}

func (t rpcTransport) who(ctx context.Context) (connection.Who, error) {
	who := t.s.o.Tab.Who()
	if who == (connection.Who{}) {
		return connection.Who{}, syncengine.ErrIdentityUnknown
	}
	return who, nil
}

func (t rpcTransport) AppendChanges(ctx context.Context, req backendrpc.AppendChangesRequest) (backendrpc.AppendChangesResponse, error) {
	who, err := t.who(ctx)
	if err != nil {
		return backendrpc.AppendChangesResponse{}, err
	}
	var resp backendrpc.AppendChangesResponse
	ctx, enough, calls := t.calls(ctx)
	defer enough()
	err = calls.Invoke(ctx, who, backendrpc.MethodBlobSyncAppendChanges, req, &resp)
	return resp, err
}

func (t rpcTransport) ListChanges(ctx context.Context, req backendrpc.ListChangesRequest) (backendrpc.ListChangesResponse, error) {
	who, err := t.who(ctx)
	if err != nil {
		return backendrpc.ListChangesResponse{}, err
	}
	var resp backendrpc.ListChangesResponse
	ctx, enough, calls := t.calls(ctx)
	defer enough()
	err = calls.Invoke(ctx, who, backendrpc.MethodBlobSyncListChanges, req, &resp)
	return resp, err
}

func (t rpcTransport) PutSnapshot(ctx context.Context, req backendrpc.PutSnapshotRequest) (backendrpc.PutSnapshotResponse, error) {
	if !t.s.canEdit() {
		return backendrpc.PutSnapshotResponse{Accepted: false}, nil
	}
	who, err := t.who(ctx)
	if err != nil {
		return backendrpc.PutSnapshotResponse{}, err
	}
	meta := struct {
		Workspace string `json:"workspace"`
		CoversSeq int64  `json:"coversSeq"`
	}{
		Workspace: req.Workspace,
		CoversSeq: req.CoversSeq,
	}
	var resp backendrpc.PutSnapshotResponse
	ctx, enough, calls := t.calls(ctx)
	defer enough()
	err = calls.SendFile(ctx, who, backendrpc.MethodBlobSyncPutSnapshot, meta, req.Blob, &resp)
	return resp, err
}

func (t rpcTransport) ResealWorkspace(ctx context.Context, req backendrpc.ResealWorkspaceRequest) (backendrpc.ResealWorkspaceResponse, error) {
	who, err := t.who(ctx)
	if err != nil {
		return backendrpc.ResealWorkspaceResponse{}, err
	}
	var resp backendrpc.ResealWorkspaceResponse
	ctx, enough, calls := t.calls(ctx)
	defer enough()
	err = calls.Invoke(ctx, who, backendrpc.MethodBlobSyncReseal, req, &resp)
	return resp, err
}

func (t rpcTransport) GetSnapshot(ctx context.Context, req backendrpc.GetSnapshotRequest) (backendrpc.GetSnapshotResponse, error) {
	who, err := t.who(ctx)
	if err != nil {
		return backendrpc.GetSnapshotResponse{}, err
	}
	var resp backendrpc.GetSnapshotResponse
	ctx, enough, calls := t.calls(ctx)
	defer enough()
	blob, err := calls.GetFile(ctx, who, backendrpc.MethodBlobSyncGetSnapshot, req, &resp)
	if err != nil {
		return backendrpc.GetSnapshotResponse{}, err
	}
	resp.Blob = blob
	return resp, nil
}

// passcodeCipher implements syncengine.Cipher. When the device lock itself holds the unlocked
// passcode (LockCloser), sync uses Lock.Close and Lock.Open directly without asking again (A3).
// When the server copy uses a different passcode, serverCode overrides it.
type passcodeCipher struct{ s *Sync }

func (c passcodeCipher) Ready() error {
	if c.s.o.Cipher == nil && c.s.o.Lock == nil {
		return syncengine.ErrDataProtectionRequired
	}
	if c.s.lockLocked() {
		return syncengine.ErrDatasetLocked
	}
	code := c.s.serverCode()
	if code != "" {
		if c.s.o.Cipher == nil {
			return syncengine.ErrDataProtectionRequired
		}
		return nil
	}
	if lc, ok := c.s.o.Lock.(LockCloser); ok && lc.HasPasscode() {
		return nil
	}
	return syncengine.ErrDatasetLocked
}

func (c passcodeCipher) Encrypt(_ context.Context, plain []byte) ([]byte, error) {
	if err := c.Ready(); err != nil {
		return nil, err
	}
	code := c.s.serverCode()
	if code != "" {
		return c.s.o.Cipher.Close(plain, code)
	}
	if lc, ok := c.s.o.Lock.(LockCloser); ok {
		return lc.Close(plain)
	}
	return nil, syncengine.ErrDatasetLocked
}

func (c passcodeCipher) Decrypt(_ context.Context, ciphertext []byte) ([]byte, error) {
	if c.s.o.Cipher == nil && c.s.o.Lock == nil {
		return nil, syncengine.ErrDataProtectionRequired
	}
	if c.s.lockLocked() {
		return nil, syncengine.ErrDatasetLocked
	}
	code := c.s.serverCode()
	if code != "" {
		if c.s.o.Cipher == nil {
			return nil, syncengine.ErrDataProtectionRequired
		}
		plain, err := c.s.o.Cipher.Open(ciphertext, code)
		if err != nil {
			return nil, fmt.Errorf("%w: %v", syncengine.ErrWrongPasscode, err)
		}
		return plain, nil
	}
	if c.s.o.Lock != nil {
		plain, err := c.s.o.Lock.Open(ciphertext)
		if err != nil {
			return nil, fmt.Errorf("%w: %v", syncengine.ErrWrongPasscode, err)
		}
		return plain, nil
	}
	return nil, syncengine.ErrDatasetLocked
}

// localAdapter implements syncengine.LocalDataset bound to one local household bookID (A7).
// It never acquires Sync.turn or Engine.opMu (A1), persists received changes before returning
// so the engine cursor never moves ahead of disk (A4), and refuses if another household is open
// or if unsaved/unsent local changes arrived while syncing (A7, A10).
type localAdapter struct {
	s      *Sync
	bookID string
	scope  conflictcheckpoint.Scope
}

func (l localAdapter) ExportRedactedJSON() ([]byte, error) {
	return l.s.exportForBook(l.bookID)
}

func (l localAdapter) apply(fnAt func(base uint64) (uint64, error)) error {
	if l.s.o.App == nil {
		return errors.New("websync: app state unavailable")
	}
	ctx := context.Background()
	waiting := func() bool {
		return l.s.unsent.Waits(l.scope)
	}
	if l.s.o.Household != nil {
		run := func() error {
			err := l.s.o.Household.ApplySyncAt(ctx, l.bookID, waiting, fnAt)
			if errors.Is(err, device.ErrUnsaved) {
				return syncengine.ErrLocalWaiting
			}
			return err
		}
		if l.s.o.Alone != nil {
			err := l.s.o.Alone(ctx, run)
			if errors.Is(err, device.ErrUnsaved) {
				return syncengine.ErrLocalWaiting
			}
			return err
		}
		return run()
	}

	// Fallback path when no device.Device is wired (standalone unit tests).
	if l.bookID != "" {
		curBook, err := l.s.activeBookIDStrict()
		if err != nil {
			return err
		}
		if curBook != l.bookID {
			return device.ErrBookChanged
		}
	}
	if waiting() {
		return syncengine.ErrLocalWaiting
	}
	// Check if a local edit happened in the fallback store since the last capture.
	// The replay itself re-verifies prev inside the same SQLite write transaction and
	// returns the exact in-transaction cursor after the replay, so concurrent local
	// writes before the transaction trigger ErrLocalWaiting and writes after it stay
	// strictly above fallbackCur.
	l.s.mu.Lock()
	prev := l.s.fallbackCur
	l.s.mu.Unlock()
	if cur, err := l.s.o.App.Store().ChangeCursor(); err == nil && cur != prev {
		if _, ch, cErr := l.s.o.App.Store().ChangesSince(prev); cErr != nil || len(appstate.ChangesForOthers(ch)) > 0 {
			return syncengine.ErrLocalWaiting
		}
		prev = cur
	}
	after, err := fnAt(prev)
	if errors.Is(err, store.ErrStaleCommit) {
		return syncengine.ErrLocalWaiting
	}
	if err != nil {
		return err
	}
	l.s.mu.Lock()
	l.s.fallbackCur = after
	l.s.mu.Unlock()
	return nil
}

// DailySyncCopies keeps one safety copy per calendar day before the first combination of changes
// from another device (*device.Device). It is optional so existing Copies implementations stay valid.
type DailySyncCopies interface {
	KeepDailySyncCopy(ctx context.Context, localJSON []byte) error
}

func (l localAdapter) ApplyRemoteChanges(changes []store.RecordChange, units currency.Units) error {
	if len(changes) > 0 {
		if daily, ok := l.s.o.Copies.(DailySyncCopies); ok && !l.s.unsent.Waits(l.scope) {
			localJSON, err := l.ExportRedactedJSON()
			if err != nil {
				return err
			}
			if len(localJSON) > 0 {
				if err := daily.KeepDailySyncCopy(context.Background(), localJSON); err != nil {
					return fmt.Errorf("keep daily sync copy: %w", err)
				}
			}
		}
	}
	var replaced []syncengine.PaidTwice
	if syncengine.HasRuns(changes) {
		before, err := l.s.o.App.Store().Snapshot()
		if err != nil {
			return fmt.Errorf("read the household before a sync: %w", err)
		}
		replaced = syncengine.RunsReplacedIn(changes, &before)
	}
	if err := l.apply(func(base uint64) (uint64, error) {
		return l.s.o.App.SaveChangesOfOthersAt(changes, units, base)
	}); err != nil {
		return err
	}
	l.s.notePaidTwice(replaced)
	if repairs := syncengine.RepairsIn(changes); len(repairs) > 0 {
		ds, err := l.s.o.App.Store().Snapshot()
		if err != nil {
			return fmt.Errorf("read the household after a sync: %w", err)
		}
		l.s.notePaidTwice(syncengine.ToldIn(repairs, &ds))
	}
	return nil
}

// Units returns what the household of this adapter counts its amounts in. The answer goes with changes
// that are sent, so it is an error when another household is open, also when that one opens meanwhile.
func (l localAdapter) Units() (currency.Units, error) {
	if l.s.o.App == nil {
		return nil, errors.New("websync: app state unavailable")
	}
	if err := l.stillOpen(); err != nil {
		return nil, err
	}
	now, err := l.s.o.App.SettingsChecked()
	if err != nil {
		return nil, err
	}
	return now.TwoDecimals, l.stillOpen()
}

func (l localAdapter) stillOpen() error {
	if l.bookID == "" {
		return nil
	}
	open, err := l.s.activeBookIDStrict()
	if err != nil {
		return err
	}
	if open != l.bookID {
		return device.ErrBookChanged
	}
	return nil
}

// ReplacedSyncCopyApplier applies an incoming whole copy in one transaction together with a
// safety copy when the copy would remove or turn back records this device has (*device.Device).
type ReplacedSyncCopyApplier interface {
	ApplySyncSnapshotAt(ctx context.Context, expectedBookID string, checkWaiting func() bool, snapshotJSON []byte, with map[string]string, apply func(base uint64) (uint64, error)) (replaced int, err error)
}

// ReplacedSyncCopies saves a safety copy before an incoming whole copy removes or turns back
// entries in fallback setups without ReplacedSyncCopyApplier (*device.Device).
type ReplacedSyncCopies interface {
	KeepReplacedSyncCopy(ctx context.Context, localJSON []byte, count int) error
}

func (l localAdapter) ApplyRemoteSnapshot(snapshotJSON []byte) error {
	return l.applySnapshot(snapshotJSON, nil, nil)
}

// ApplyChosenSnapshot implements syncengine.ChosenDataset.
func (l localAdapter) ApplyChosenSnapshot(snapshotJSON []byte, choice syncengine.Choice) error {
	return l.applySnapshot(snapshotJSON, &choice, nil)
}

// SaveAnswer implements syncengine.AnsweringDataset.
func (l localAdapter) SaveAnswer(answer syncengine.Answer) error {
	outbox, err := outboxText(answer.Outbox)
	if err != nil {
		return err
	}
	cursor, err := json.Marshal(answer.Cursor)
	if err != nil {
		return err
	}
	scope := scopeHash(l.scope)
	values := map[string]string{outboxKey: outbox, cursorPrefix + scope: string(cursor), conflictPrefix + scope: ""}
	if answer.Household == nil {
		return l.s.o.Drawer.Set(values)
	}
	return l.applySnapshot(answer.Household, nil, values)
}

// applySnapshot makes the household what snapshotJSON is, and saves with in the same step.
func (l localAdapter) applySnapshot(snapshotJSON []byte, choice *syncengine.Choice, with map[string]string) error {
	applyFn := func(base uint64) (uint64, error) {
		return l.s.o.App.ImportJSONWithBlobsAt(snapshotJSON, base)
	}
	if applier, ok := l.s.o.Household.(ReplacedSyncCopyApplier); ok {
		if l.s.o.App == nil {
			return errors.New("websync: app state unavailable")
		}
		l.s.mu.Lock()
		resolving := l.s.resolving
		joiningSample := l.s.joiningSample
		l.s.mu.Unlock()
		var beforeRaw []byte
		if !resolving && !joiningSample {
			beforeRaw, _ = l.ExportRedactedJSON()
		}
		compareJSON := snapshotJSON
		if joiningSample {
			compareJSON = nil
		}
		ctx := context.Background()
		waiting := func() bool { return l.s.unsent.Waits(l.scope) }
		var replaced int
		run := func() error {
			var err error
			replaced, err = applier.ApplySyncSnapshotAt(ctx, l.bookID, waiting, compareJSON, with, applyFn)
			if errors.Is(err, device.ErrUnsaved) {
				return syncengine.ErrLocalWaiting
			}
			return err
		}
		var err error
		if l.s.o.Alone != nil {
			err = l.s.o.Alone(ctx, run)
			if errors.Is(err, device.ErrUnsaved) {
				return syncengine.ErrLocalWaiting
			}
		} else {
			err = run()
		}
		if err != nil {
			return err
		}
		if !resolving && !joiningSample && len(beforeRaw) > 0 {
			names, explained := l.s.arrived(beforeRaw, snapshotJSON, choice)
			if len(names) > 0 || (replaced > 0 && !explained) {
				l.s.mu.Lock()
				l.s.lastReplaced = max(replaced, len(names))
				l.s.lastReplacedNames = names
				l.s.lastSettled = nil
				l.s.mu.Unlock()
			}
		}
		return nil
	}
	l.s.mu.Lock()
	joiningSample := l.s.joiningSample
	l.s.mu.Unlock()
	var localJSON []byte
	var err error
	if !joiningSample {
		localJSON, err = l.ExportRedactedJSON()
		if err != nil {
			return err
		}
	}
	replaced := 0
	if len(localJSON) > 0 {
		replaced, err = store.ReplacedRecordCount(localJSON, snapshotJSON)
		if err != nil {
			return fmt.Errorf("compare incoming sync copy: %w", err)
		}
		if replaced > 0 {
			if copier, ok := l.s.o.Copies.(ReplacedSyncCopies); ok {
				if err := copier.KeepReplacedSyncCopy(context.Background(), localJSON, replaced); err != nil {
					return fmt.Errorf("keep replaced sync copy: %w", err)
				}
			}
		}
	}
	if err := l.apply(applyFn); err != nil {
		return err
	}
	if len(with) > 0 {
		if err := l.s.o.Drawer.Set(with); err != nil {
			return err
		}
	}
	if len(localJSON) > 0 {
		names, explained := l.s.arrived(localJSON, snapshotJSON, choice)
		if len(names) > 0 || (replaced > 0 && !explained) {
			l.s.mu.Lock()
			l.s.lastReplaced = max(replaced, len(names))
			l.s.lastReplacedNames = names
			l.s.lastSettled = nil
			l.s.mu.Unlock()
		}
	}
	return nil
}

// drawerStore implements syncengine.StateStore over device.Drawer.
type drawerStore struct{ drawer device.Drawer }

func scopeHash(scope conflictcheckpoint.Scope) string {
	sum := sha256.Sum256([]byte(scope.ServerID + "\x00" + scope.AccountID + "\x00" + scope.WorkspaceID))
	return hex.EncodeToString(sum[:12])
}

func (d drawerStore) LoadCursor(scope conflictcheckpoint.Scope) (syncengine.WorkspaceCursor, error) {
	empty := syncengine.WorkspaceCursor{
		ServerID:    scope.ServerID,
		AccountID:   scope.AccountID,
		WorkspaceID: scope.WorkspaceID,
	}
	raw, err := d.drawer.Get(cursorPrefix + scopeHash(scope))
	if err != nil || raw == "" {
		return empty, err
	}
	var cur syncengine.WorkspaceCursor
	if err := json.Unmarshal([]byte(raw), &cur); err != nil {
		return empty, err
	}
	cur.ServerID = scope.ServerID
	cur.AccountID = scope.AccountID
	cur.WorkspaceID = scope.WorkspaceID
	return cur, nil
}

func (d drawerStore) SaveCursor(cursor syncengine.WorkspaceCursor) error {
	raw, err := json.Marshal(cursor)
	if err != nil {
		return err
	}
	return d.drawer.Set(map[string]string{cursorPrefix + scopeHash(cursor.Scope()): string(raw)})
}

func (d drawerStore) LoadOutbox() ([]syncengine.OutboxEntry, error) {
	raw, err := d.drawer.Get(outboxKey)
	if err != nil || raw == "" {
		return nil, err
	}
	var entries []syncengine.OutboxEntry
	if err := json.Unmarshal([]byte(raw), &entries); err != nil {
		return nil, err
	}
	return entries, nil
}

func (d drawerStore) SaveOutbox(entries []syncengine.OutboxEntry) error {
	raw, err := outboxText(entries)
	if err != nil {
		return err
	}
	return d.drawer.Set(map[string]string{outboxKey: raw})
}

func outboxText(entries []syncengine.OutboxEntry) (string, error) {
	if len(entries) == 0 {
		return "", nil
	}
	raw, err := json.Marshal(entries)
	return string(raw), err
}

// storedConflictDisk wraps syncengine.StoredConflict so LocalJSON and ServerJSON preserve their
// exact bytes (including indentation) across JSON storage instead of being compacted by json.RawMessage.
type storedConflictDisk struct {
	syncengine.StoredConflict
	LocalRaw  []byte `json:"localRaw,omitempty"`
	ServerRaw []byte `json:"serverRaw,omitempty"`
}

func (d drawerStore) LoadConflict(scope conflictcheckpoint.Scope) (*syncengine.StoredConflict, error) {
	raw, err := d.drawer.Get(conflictPrefix + scopeHash(scope))
	if err != nil || raw == "" {
		return nil, err
	}
	var rec storedConflictDisk
	if err := json.Unmarshal([]byte(raw), &rec); err != nil {
		return nil, err
	}
	out := rec.StoredConflict
	if len(rec.LocalRaw) > 0 {
		out.LocalJSON = rec.LocalRaw
	}
	if len(rec.ServerRaw) > 0 {
		out.ServerJSON = rec.ServerRaw
	}
	return &out, nil
}

func (d drawerStore) SaveConflict(conflict syncengine.StoredConflict) error {
	rec := storedConflictDisk{
		StoredConflict: conflict,
		LocalRaw:       append([]byte(nil), conflict.LocalJSON...),
		ServerRaw:      append([]byte(nil), conflict.ServerJSON...),
	}
	raw, err := json.Marshal(rec)
	if err != nil {
		return err
	}
	return d.drawer.Set(map[string]string{conflictPrefix + scopeHash(conflict.Checkpoint.Scope): string(raw)})
}

func (d drawerStore) ClearConflict(scope conflictcheckpoint.Scope) error {
	return d.drawer.Set(map[string]string{conflictPrefix + scopeHash(scope): ""})
}

type keyedDiff struct {
	id string
	d  settings.Difference
}

func buildConflict(stored syncengine.StoredConflict, now time.Time) (settings.Conflict, error) {
	out := settings.Conflict{ID: stored.Checkpoint.ID}
	localDS, err := store.Import(stored.LocalJSON)
	if err != nil {
		return settings.Conflict{}, fmt.Errorf("websync: read local conflict copy: %w", err)
	}
	serverDS, err := store.Import(stored.ServerJSON)
	if err != nil {
		return settings.Conflict{}, fmt.Errorf("websync: read server conflict copy: %w", err)
	}

	out.Restored = settings.RestoredSince(localDS.SettingsKV, serverDS.SettingsKV)
	if !out.Restored.At.IsZero() {
		out.Restored.At = dateutil.DayStart(out.Restored.At.In(now.Location()))
	}
	if !out.Restored.Made.IsZero() {
		out.Restored.Made = dateutil.DayStart(out.Restored.Made.In(now.Location()))
	}

	var diffs []keyedDiff
	baseCur := cmp.Or(localDS.Settings.BaseCurrency, serverDS.Settings.BaseCurrency, "USD")

	accCur := make(map[string]string, len(localDS.Accounts)+len(serverDS.Accounts))
	for _, a := range serverDS.Accounts {
		if c := cmp.Or(a.Currency, a.OpeningBalance.Currency); c != "" {
			accCur[a.ID] = c
		}
	}
	for _, a := range localDS.Accounts {
		if c := cmp.Or(a.Currency, a.OpeningBalance.Currency); c != "" {
			accCur[a.ID] = c
		}
	}
	catName := make(map[string]string, len(localDS.Categories)+len(serverDS.Categories))
	for _, c := range serverDS.Categories {
		if c.Name != "" {
			catName[c.ID] = c.Name
		}
	}
	for _, c := range localDS.Categories {
		if c.Name != "" {
			catName[c.ID] = c.Name
		}
	}

	sameDecimals := func(code string) bool {
		return localDS.Settings.TwoDecimals.Decimals(code) == serverDS.Settings.TwoDecimals.Decimals(code)
	}
	origin := newConflictOrigin(stored.PendingChanges, localDS.AuditEntries, serverDS.AuditEntries)

	diffs = append(diffs, diffTyped("account", "accounts", origin, localDS.Accounts, serverDS.Accounts,
		func(a domain.Account) string { return a.ID },
		func(a domain.Account) string { return cmp.Or(a.Name, a.ID) },
		func(l, r domain.Account) (*money.Money, *money.Money) {
			if l.OpeningBalance != r.OpeningBalance {
				lh := normMoney(l.OpeningBalance, cmp.Or(l.Currency, baseCur))
				rh := normMoney(r.OpeningBalance, cmp.Or(r.Currency, baseCur))
				if !sameDecimals(lh.Currency) || !sameDecimals(rh.Currency) {
					return nil, nil
				}
				return &lh, &rh
			}
			return nil, nil
		},
	)...)

	diffs = append(diffs, diffTyped("transaction", "transactions", origin, localDS.Transactions, serverDS.Transactions,
		func(tx domain.Transaction) string { return tx.ID },
		func(tx domain.Transaction) string { return cmp.Or(tx.Payee, tx.Desc, tx.ID) },
		func(l, r domain.Transaction) (*money.Money, *money.Money) {
			lCur := cmp.Or(l.Amount.Currency, accCur[l.AccountID], baseCur)
			rCur := cmp.Or(r.Amount.Currency, accCur[r.AccountID], baseCur)
			lh := money.New(l.Amount.Amount, lCur)
			rh := money.New(r.Amount.Amount, rCur)
			if lh != rh {
				if !sameDecimals(lh.Currency) || !sameDecimals(rh.Currency) {
					return nil, nil
				}
				return &lh, &rh
			}
			return nil, nil
		},
	)...)

	diffs = append(diffs, diffTyped("budget", "budgets", origin, localDS.Budgets, serverDS.Budgets,
		func(b domain.Budget) string { return b.ID },
		func(b domain.Budget) string { return cmp.Or(b.Name, catName[b.CategoryID], b.ID) },
		func(l, r domain.Budget) (*money.Money, *money.Money) {
			if l.Limit != r.Limit {
				lh := normMoney(l.Limit, baseCur)
				rh := normMoney(r.Limit, baseCur)
				if !sameDecimals(lh.Currency) || !sameDecimals(rh.Currency) {
					return nil, nil
				}
				return &lh, &rh
			}
			return nil, nil
		},
	)...)

	diffs = append(diffs, diffTyped("goal", "goals", origin, localDS.Goals, serverDS.Goals,
		func(g domain.Goal) string { return g.ID },
		func(g domain.Goal) string { return cmp.Or(g.Name, g.ID) },
		func(l, r domain.Goal) (*money.Money, *money.Money) {
			if l.TargetAmount != r.TargetAmount {
				lh := normMoney(l.TargetAmount, baseCur)
				rh := normMoney(r.TargetAmount, baseCur)
				if !sameDecimals(lh.Currency) || !sameDecimals(rh.Currency) {
					return nil, nil
				}
				return &lh, &rh
			}
			if l.CurrentAmount != r.CurrentAmount {
				lh := normMoney(l.CurrentAmount, baseCur)
				rh := normMoney(r.CurrentAmount, baseCur)
				if !sameDecimals(lh.Currency) || !sameDecimals(rh.Currency) {
					return nil, nil
				}
				return &lh, &rh
			}
			return nil, nil
		},
	)...)

	diffs = append(diffs, diffTyped("category", "categories", origin, localDS.Categories, serverDS.Categories,
		func(c domain.Category) string { return c.ID },
		func(c domain.Category) string { return cmp.Or(c.Name, c.ID) },
		nil,
	)...)
	diffs = append(diffs, diffTyped("member", "members", origin, localDS.Members, serverDS.Members,
		func(m domain.Member) string { return m.ID },
		func(m domain.Member) string { return cmp.Or(m.Name, m.ID) },
		nil,
	)...)

	diffs = append(diffs, diffGeneric("recurring", kernel.Recurring, origin, localDS.Recurring, serverDS.Recurring, localDS, serverDS)...)
	diffs = append(diffs, diffGeneric("rule", kernel.Rules, origin, localDS.Rules, serverDS.Rules, localDS, serverDS)...)
	diffs = append(diffs, diffGeneric("workflow", kernel.Workflows, origin, localDS.Workflows, serverDS.Workflows, localDS, serverDS)...)
	diffs = append(diffs, diffGeneric("task", kernel.Tasks, origin, localDS.Tasks, serverDS.Tasks, localDS, serverDS)...)
	diffs = append(diffs, diffGeneric("document", kernel.Documents, origin, localDS.Documents, serverDS.Documents, localDS, serverDS)...)
	diffs = append(diffs, diffGeneric("file", kernel.Artifacts, origin, localDS.Artifacts, serverDS.Artifacts, localDS, serverDS)...)
	diffs = append(diffs, diffGeneric("holding", kernel.Holdings, origin, localDS.Holdings, serverDS.Holdings, localDS, serverDS)...)
	diffs = append(diffs, diffGeneric("plan", kernel.Plans, origin, localDS.Plans, serverDS.Plans, localDS, serverDS)...)
	diffs = append(diffs, diffGeneric("field", kernel.CustomFields, origin, localDS.CustomFields, serverDS.CustomFields, localDS, serverDS)...)
	diffs = append(diffs, diffGeneric("formula", kernel.Formulas, origin, localDS.Formulas, serverDS.Formulas, localDS, serverDS)...)
	diffs = append(diffs, diffGeneric("shared", kernel.SharedExpenses, origin, localDS.SharedExpenses, serverDS.SharedExpenses, localDS, serverDS)...)
	diffs = append(diffs, diffGeneric("settlement", kernel.Settlements, origin, localDS.Settlements, serverDS.Settlements, localDS, serverDS)...)
	diffs = append(diffs, diffGeneric("earmark", kernel.Earmarks, origin, localDS.Earmarks, serverDS.Earmarks, localDS, serverDS)...)
	diffs = append(diffs, diffGeneric("event", kernel.Events, origin, localDS.Events, serverDS.Events, localDS, serverDS)...)
	diffs = append(diffs, diffGeneric("group", kernel.AccountGroups, origin, localDS.AccountGroups, serverDS.AccountGroups, localDS, serverDS)...)
	diffs = append(diffs, diffGeneric("sweep", kernel.SweepRules, origin, localDS.SweepRules, serverDS.SweepRules, localDS, serverDS)...)
	diffs = append(diffs, diffGeneric("institution", kernel.Institutions, origin, localDS.Institutions, serverDS.Institutions, localDS, serverDS)...)
	diffs = append(diffs, diffGeneric("payee", kernel.PayeeAliases, origin, localDS.PayeeAliases, serverDS.PayeeAliases, localDS, serverDS)...)
	diffs = append(diffs, diffGeneric("page", kernel.CustomPages, origin, localDS.CustomPages, serverDS.CustomPages, localDS, serverDS)...)
	diffs = append(diffs, diffGeneric("debt-rule", kernel.DebtPayeeRules, origin, localDS.DebtPayeeRules, serverDS.DebtPayeeRules, localDS, serverDS)...)
	diffs = append(diffs, diffGeneric("subscription", kernel.Cancellations, origin, localDS.SubscriptionCancellations, serverDS.SubscriptionCancellations, localDS, serverDS)...)
	diffs = append(diffs, diffGeneric("subscription", kernel.Ignores, origin, localDS.SubscriptionIgnores, serverDS.SubscriptionIgnores, localDS, serverDS)...)
	diffs = append(diffs, diffGeneric("profile", kernel.AllocProfiles, origin, localDS.AllocProfiles, serverDS.AllocProfiles, localDS, serverDS)...)
	diffs = append(diffs, diffGeneric("sale", kernel.RealizedSales, origin, localDS.RealizedSales, serverDS.RealizedSales, localDS, serverDS)...)
	diffs = append(diffs, diffGeneric("insight", kernel.SavedInsights, origin, localDS.SavedInsights, serverDS.SavedInsights, localDS, serverDS)...)
	diffs = append(diffs, diffGeneric("molecule", kernel.Molecules, origin, localDS.Molecules, serverDS.Molecules, localDS, serverDS)...)
	diffs = append(diffs, diffLinks(localDS, serverDS)...)

	ls, rs := localDS.Settings, serverDS.Settings
	ls.OpenAIKey, ls.OpenAIBaseURL = "", ""
	rs.OpenAIKey, rs.OpenAIBaseURL = "", ""
	if !sameMarshaled(ls, rs) {
		diffs = append(diffs, keyedDiff{id: "settings", d: settings.Difference{Record: "setting", Name: "Household settings"}})
	}

	viewDiffs, viewsParsed := diffSavedViews(localDS.SettingsKV["cashflux:saved-txn-views"], serverDS.SettingsKV["cashflux:saved-txn-views"])
	diffs = append(diffs, viewDiffs...)
	tmplDiffs, tmplsParsed := diffTxnTemplates(localDS.KV[txntemplate.Key], serverDS.KV[txntemplate.Key])
	diffs = append(diffs, tmplDiffs...)

	diffs = append(diffs, diffSavedValueKinds(localDS, serverDS, viewsParsed, tmplsParsed)...)
	if len(diffs) == 0 {
		diffs = fallbackDifferences(stored.CollidingKeys)
	}

	slices.SortFunc(diffs, func(a, b keyedDiff) int {
		return cmp.Or(
			cmp.Compare(a.d.Record, b.d.Record),
			cmp.Compare(a.d.Name, b.d.Name),
			cmp.Compare(a.id, b.id),
		)
	})
	diffs = slices.CompactFunc(diffs, func(a, b keyedDiff) bool { return a.d.Record == "other" && a.d == b.d })
	if len(diffs) > maxConflictDifferences {
		out.More = len(diffs) - maxConflictDifferences
		diffs = diffs[:maxConflictDifferences]
	}
	out.Differences = make([]settings.Difference, len(diffs))
	for i, k := range diffs {
		out.Differences[i] = k.d
	}
	out.CombineDrops, out.CombineBlocked = combineDropsPreview(stored, localDS, serverDS, now)
	return out, nil
}

func normMoney(m money.Money, fallbackCur string) money.Money {
	if m.Currency == "" {
		return money.New(m.Amount, fallbackCur)
	}
	return m
}

func sameMarshaled(a, b any) bool {
	ab, errA := json.Marshal(a)
	bb, errB := json.Marshal(b)
	return errA == nil && errB == nil && bytes.Equal(ab, bb)
}

func diffTyped[T any](
	record, table string,
	origin conflictOrigin,
	localItems, serverItems []T,
	getID func(T) string,
	getName func(T) string,
	getAmounts func(l, r T) (*money.Money, *money.Money),
) []keyedDiff {
	lMap := make(map[string]T, len(localItems))
	for _, item := range localItems {
		lMap[getID(item)] = item
	}
	rMap := make(map[string]T, len(serverItems))
	for _, item := range serverItems {
		rMap[getID(item)] = item
	}
	var out []keyedDiff
	for id, li := range lMap {
		ri, ok := rMap[id]
		if !ok {
			d := settings.Difference{Record: record, Name: getName(li)}
			if origin.addedHere(table, id) {
				d.NewHere = true
			} else {
				d.GoneThere = true
			}
			out = append(out, keyedDiff{id: id, d: d})
			continue
		}
		if !sameMarshaled(li, ri) {
			d := settings.Difference{Record: record, Name: cmp.Or(getName(li), getName(ri), id)}
			if getAmounts != nil {
				d.Here, d.There = getAmounts(li, ri)
			}
			out = append(out, keyedDiff{id: id, d: d})
		}
	}
	for id, ri := range rMap {
		if _, ok := lMap[id]; !ok {
			d := settings.Difference{Record: record, Name: getName(ri)}
			if origin.deletedHere(table, id) {
				d.GoneHere = true
			} else {
				d.NewThere = true
			}
			out = append(out, keyedDiff{id: id, d: d})
		}
	}
	return out
}

// nameParts are the parts that hold what a person calls a record, the best one first.
var nameParts = []string{"name", "title", "payee", "desc", "description", "filename", "label", "display", "subName", "RenameDesc", "Match", "ticker", "text", "note", "key"}

// diffGeneric compares the records of one kind. One without a name of its own is told as a difference in
// what it belongs to, and as another saved setting when nobody can say what that is.
func diffGeneric[T any](record string, of kernel.Collection[T], origin conflictOrigin, localItems, serverItems []T, datasets ...store.Dataset) []keyedDiff {
	type side struct {
		name, owner string
		raw         []byte
	}
	read := func(items []T) map[string]side {
		out := make(map[string]side, len(items))
		for _, item := range items {
			raw, err := json.Marshal(item)
			if err != nil || of.ID(item) == "" {
				continue
			}
			parts, x := partsOf(raw), side{raw: raw}
			for _, key := range nameParts {
				if _ = json.Unmarshal(parts[key], &x.name); x.name != "" {
					break
				}
			}
			if x.name == "" {
				x.owner = partsOwner(parts, datasets...)
			}
			out[of.ID(item)] = x
		}
		return out
	}
	local, server := read(localItems), read(serverItems)
	var out []keyedDiff
	for id := range allKeys(local, server) {
		l, here := local[id]
		r, there := server[id]
		if here && there && bytes.Equal(l.raw, r.raw) {
			continue
		}
		d := settings.Difference{Record: record, Name: cmp.Or(l.name, r.name)}
		switch {
		case d.Name != "":
			d.NewHere = here && !there && origin.addedHere(of.Table(), id)
			d.GoneThere = here && !there && !d.NewHere
			d.GoneHere = there && !here && origin.deletedHere(of.Table(), id)
			d.NewThere = there && !here && !d.GoneHere
		case l.owner != "" || r.owner != "":
			d.Name = cmp.Or(l.owner, r.owner)
		default:
			id, d.Record, d.Name = "kind:other", "other", "Other saved settings"
		}
		out = append(out, keyedDiff{id: id, d: d})
	}
	return out
}

func allKeys[V any](a, b map[string]V) map[string]bool {
	out := make(map[string]bool, len(a)+len(b))
	for id := range a {
		out[id] = true
	}
	for id := range b {
		out[id] = true
	}
	return out
}

type valueKind struct {
	record string
	label  string
}

// diffLinks tells a link between payments, or to an event or a bill, as a difference in its payment. A
// payment that is told already is not told again.
func diffLinks(local, server store.Dataset) []keyedDiff {
	theirs := make(map[string]domain.Transaction, len(server.Transactions))
	for _, tx := range server.Transactions {
		theirs[tx.ID] = tx
	}
	same := make(map[string]string, len(local.Transactions)) // payments that both have alike, by name
	for _, tx := range local.Transactions {
		if other, ok := theirs[tx.ID]; ok && sameMarshaled(tx, other) {
			same[tx.ID] = cmp.Or(tx.Payee, tx.Desc)
		}
	}
	byID := func(all []domain.TxnLink) map[string]domain.TxnLink {
		out := make(map[string]domain.TxnLink, len(all))
		for _, link := range all {
			out[link.ID] = link
		}
		return out
	}
	here, there := byID(local.TxnLinks), byID(server.TxnLinks)
	told := map[string]bool{}
	var out []keyedDiff
	for id := range allKeys(here, there) {
		l, inHere := here[id]
		r, inThere := there[id]
		payment := cmp.Or(l.Primary(), r.Primary())
		name := same[payment]
		if inHere && inThere && sameMarshaled(l, r) || name == "" || told[payment] {
			continue
		}
		told[payment] = true
		out = append(out, keyedDiff{id: "link:" + payment, d: settings.Difference{Record: "transaction", Name: name}})
	}
	return out
}

func classifySavedKey(key string) valueKind {
	switch {
	case key == "cashflux:saved-txn-views":
		return valueKind{record: "saved-views", label: "Saved transaction views"}
	case key == "cashflux:txntemplates":
		return valueKind{record: "templates", label: "Transaction templates"}
	case key == "cashflux:tasksuggest:dismissed" || key == "cashflux:rulesuggest:dismissed":
		return valueKind{record: "suggestions", label: "Dismissed suggestions"}
	case key == prefs.StorageKey:
		return valueKind{record: "prefs", label: "Preferences"}
	case key == "cashflux:look" || key == "cashflux:theme" || key == "cashflux:hidden-modules" ||
		key == "cashflux:active-lang" || key == "cashflux:languages" || strings.HasPrefix(key, "cashflux:nav-menu:"):
		return valueKind{record: "appearance", label: "Appearance and menu"}
	case key == "cashflux:layout" || key == "cashflux:board" || key == "cashflux:dash-preset" ||
		key == "cashflux:hidden-widgets" || key == "cashflux:widget-config" || key == "cashflux:accounts-grouping" ||
		key == "cashflux:reports" || key == "cashflux:report-range" || key == "cashflux:saved-reports" ||
		key == "cashflux:todo-views" || strings.HasPrefix(key, "cashflux:networth"):
		return valueKind{record: "layout", label: "Page layout and display"}
	case strings.HasPrefix(key, "cashflux:notify:") || key == "cashflux:notifhistory" || key == "cashflux:wins-seen":
		return valueKind{record: "alerts", label: "Alerts and reminders"}
	case key == "cashflux:occurrences:paid" || key == "cashflux:billmatch:refused" ||
		strings.HasPrefix(key, "cashflux:bills:") || strings.HasPrefix(key, "cashflux:subs:") ||
		key == "cashflux:subs-detect-prefs" || strings.HasPrefix(key, "recurring-occurrence:"):
		return valueKind{record: "bills", label: "Bills and subscriptions"}
	case strings.HasPrefix(key, "cashflux:budgets:") || strings.HasPrefix(key, "cashflux:allocate:") ||
		strings.HasPrefix(key, "cashflux:planning:") || key == "cashflux:retirement-plan" ||
		key == "cashflux:taxes" || key == "cashflux:tax-plan" || strings.HasPrefix(key, "cashflux:debt:") ||
		strings.HasPrefix(key, "cashflux:goals:") || strings.HasPrefix(key, "cashflux:invest:") ||
		key == "cashflux:keep" || key == "cashflux:standing-instructions" || strings.HasPrefix(key, "plan."):
		return valueKind{record: "planning", label: "Budgets and planning settings"}
	case strings.HasPrefix(key, "cashflux:import") || strings.HasPrefix(key, "cashflux:apart") ||
		strings.HasPrefix(key, "cashflux:gone:") || key == "cashflux:flag-verdicts" ||
		key == "cashflux:review-resolutions":
		return valueKind{record: "imports", label: "Import and review history"}
	default:
		return valueKind{record: "other", label: "Other saved settings"}
	}
}

func diffSavedViews(localRaw, serverRaw string) ([]keyedDiff, bool) {
	if localRaw == serverRaw {
		return nil, true
	}
	parse := func(raw string) (map[string]savedtxnview.SavedTxnView, bool) {
		out := map[string]savedtxnview.SavedTxnView{}
		if strings.TrimSpace(raw) == "" || strings.TrimSpace(raw) == "null" {
			return out, true
		}
		var m map[string]string
		if json.Unmarshal([]byte(raw), &m) != nil {
			return nil, false
		}
		for id, enc := range m {
			var v savedtxnview.SavedTxnView
			if json.Unmarshal([]byte(enc), &v) != nil {
				return nil, false
			}
			if v.ID == "" {
				v.ID = id
			}
			out[id] = v
		}
		return out, true
	}
	lm, okL := parse(localRaw)
	rm, okR := parse(serverRaw)
	if !okL || !okR {
		return nil, false
	}
	var out []keyedDiff
	for id, lv := range lm {
		rv, ok := rm[id]
		if !ok {
			out = append(out, keyedDiff{id: id, d: settings.Difference{Record: "view", Name: cmp.Or(lv.Name, id), GoneThere: true}})
			continue
		}
		if !sameMarshaled(lv, rv) {
			out = append(out, keyedDiff{id: id, d: settings.Difference{Record: "view", Name: cmp.Or(lv.Name, rv.Name, id)}})
		}
	}
	for id, rv := range rm {
		if _, ok := lm[id]; !ok {
			out = append(out, keyedDiff{id: id, d: settings.Difference{Record: "view", Name: cmp.Or(rv.Name, id), GoneHere: true}})
		}
	}
	return out, true
}

func diffTxnTemplates(localRaw, serverRaw string) ([]keyedDiff, bool) {
	if localRaw == serverRaw {
		return nil, true
	}
	parse := func(raw string) ([]domain.TxnTemplate, bool) {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" || trimmed == "null" {
			return nil, true
		}
		var s txntemplate.Store
		if json.Unmarshal([]byte(trimmed), &s) != nil {
			return nil, false
		}
		return s.Items, true
	}
	li, okL := parse(localRaw)
	ri, okR := parse(serverRaw)
	if !okL || !okR {
		return nil, false
	}
	return diffTyped("template", "", conflictOrigin{}, li, ri,
		func(t domain.TxnTemplate) string { return t.ID },
		func(t domain.TxnTemplate) string { return cmp.Or(t.Name, t.ID) },
		nil,
	), true
}

func diffSavedValueKinds(localDS, serverDS store.Dataset, skipViews, skipTemplates bool) []keyedDiff {
	seen := make(map[string]valueKind)
	addKind := func(k valueKind) {
		seen[k.record] = k
	}
	if !sameMarshaled(localDS.Placements, serverDS.Placements) {
		addKind(valueKind{record: "layout", label: "Page layout and display"})
	}
	compareMap := func(lm, rm map[string]string, isSettings bool) {
		keys := make(map[string]struct{}, len(lm)+len(rm))
		for k := range lm {
			keys[k] = struct{}{}
		}
		for k := range rm {
			keys[k] = struct{}{}
		}
		for k := range keys {
			if appstate.OfDevice(k) || settings.IsRestored(k) || k == "cashflux:category-merges" {
				continue
			}
			if isSettings && skipViews && k == "cashflux:saved-txn-views" {
				continue
			}
			if !isSettings && skipTemplates && k == txntemplate.Key {
				continue
			}
			lv, rv := lm[k], rm[k]
			if k == prefs.StorageKey {
				lv = prefs.WithoutConnection(lv)
				rv = prefs.WithoutConnection(rv)
			}
			table := "appkv"
			if isSettings {
				table = "settingskv"
			}
			if syncengine.SameSavedListValue(table, k, lv, rv) {
				continue
			}
			if lv != rv {
				addKind(classifySavedKey(k))
			}
		}
	}
	compareMap(localDS.KV, serverDS.KV, false)
	compareMap(localDS.SettingsKV, serverDS.SettingsKV, true)

	out := make([]keyedDiff, 0, len(seen))
	for _, k := range seen {
		out = append(out, keyedDiff{id: "kind:" + k.record, d: settings.Difference{Record: k.record, Name: k.label}})
	}
	return out
}

func fallbackDifferences(colliding []syncengine.RecordKey) []keyedDiff {
	seen := make(map[string]valueKind)
	for _, k := range colliding {
		switch k.Table {
		case "appkv", "settingskv":
			if !appstate.OfDevice(k.ID) {
				vk := classifySavedKey(k.ID)
				seen[vk.record] = vk
			}
		case "placements":
			seen["layout"] = valueKind{record: "layout", label: "Page layout and display"}
		case "settings":
			seen["setting"] = valueKind{record: "setting", label: "Household settings"}
		case "audit_log":
			seen["history"] = valueKind{record: "history", label: "Activity history"}
		default:
			seen["other"] = valueKind{record: "other", label: "Other saved settings"}
		}
	}
	if len(seen) == 0 {
		seen["other"] = valueKind{record: "other", label: "Other saved settings"}
	}
	out := make([]keyedDiff, 0, len(seen))
	for _, k := range seen {
		out = append(out, keyedDiff{id: "kind:" + k.record, d: settings.Difference{Record: k.record, Name: k.label}})
	}
	return out
}
