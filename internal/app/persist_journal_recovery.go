// SPDX-License-Identifier: MIT

//go:build js && wasm

package app

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/atrest"
	"github.com/monstercameron/CashFlux/internal/browserstore"
	"github.com/monstercameron/CashFlux/internal/cryptobox"
	"github.com/monstercameron/CashFlux/internal/id"
	"github.com/monstercameron/CashFlux/internal/saved"
)

const datasetCheckpointBackupKey = saved.BackupKey
const journalRecoveryPrefix = saved.RecoveryPrefix
const datasetRecoverySourceKey = saved.SourceKey

var errNoDatasetCheckpoint = saved.ErrNoCheckpoint

// encodeCheckpointBackup binds the backup to the owner of the loaded dataset
// unless the caller captured another one.
func encodeCheckpointBackup(workspace, checkpoint string, owner ...string) string {
	boundOwner := browserstore.GetString(datasetOwnerKey)
	if len(owner) > 0 {
		boundOwner = owner[0]
	}
	return saved.Backup{Workspace: workspace, Checkpoint: checkpoint, Owner: boundOwner}.Encode()
}

type durableDatasetSnapshot struct {
	browserstore.SecureSnapshot
	workspace string
}

// saved is the snapshot in the form that internal/saved reads.
func (s durableDatasetSnapshot) saved() saved.Snapshot {
	return saved.Snapshot{Values: s.Values, Errors: s.Errors, Workspace: s.workspace, Open: openLegacyCheckpoint, Stored: s.EncodedRecord}
}

// openLegacyCheckpoint undoes the passcode encryption of early versions.
func openLegacyCheckpoint(raw string) (string, error) {
	if !cryptobox.IsEnvelope([]byte(raw)) {
		return raw, nil
	}
	if activePasscode == "" {
		return "", errSyncDatasetLocked
	}
	plain, err := decryptEnvelopeSync([]byte(raw), activePasscode)
	if err != nil {
		return "", fmt.Errorf("open legacy checkpoint: %w", err)
	}
	return string(plain), nil
}

func recoverDatasetSnapshot(s durableDatasetSnapshot) (string, bool, error) {
	portable, _, repair, err := s.saved().Recover()
	return portable, repair, err
}

func recoverDatasetSnapshotParsed(s durableDatasetSnapshot) (string, *appstate.ParsedDataset, bool, error) {
	return s.saved().Recover()
}

func hasUnclaimedJournal(s durableDatasetSnapshot, claimed map[string]bool) bool {
	return s.saved().HasUnclaimed(claimed)
}

func snapshotRecoveryCopy(s durableDatasetSnapshot) string { return s.saved().Copy() }

var hydratedDatasetState struct {
	app      *appstate.App
	snapshot durableDatasetSnapshot
}

// retainedHydrationSnapshot is what hydration keeps for the record writer: the
// authenticated values it reads its checkpoint, head and journal from. The
// ciphertexts (another full copy of the encrypted household) are only needed
// for the hydration repair's own compare-and-swap, which has finished.
func retainedHydrationSnapshot(s durableDatasetSnapshot) durableDatasetSnapshot {
	return durableDatasetSnapshot{s.SecureSnapshot.WithoutCiphertexts(), s.workspace}
}

// Metadata and immutable journal records are read in one transaction. In
// particular, compaction cannot tombstone a node between head and record reads.
var hydrationWaitLimit = 90 * time.Second

func readDurableDatasetSnapshot() (durableDatasetSnapshot, error) {
	ctx, cancel := context.WithTimeout(context.Background(), hydrationWaitLimit)
	defer cancel()
	return readDurableDatasetSnapshotContext(ctx)
}

func readDurableDatasetSnapshotContext(ctx context.Context, recovery ...bool) (durableDatasetSnapshot, error) {
	scope := recordWorkspace()
	for range 3 {
		keys := []string{datasetStoreKey, datasetHeadKey, datasetGenKey, datasetOwnerKey, workspacesKey, datasetRecoverySourceKey}
		prefixes := []string{saved.WorkspacePrefix(scope)}
		if len(recovery) > 0 && recovery[0] {
			keys = append(keys, datasetCheckpointBackupKey)
		}
		if len(recovery) > 1 && recovery[1] {
			prefixes = append(prefixes, quarantinePrefix, journalRecoveryPrefix)
		}
		snapshot, err := browserstore.ReadSecureSnapshotContext(ctx, keys, prefixes)
		result := durableDatasetSnapshot{snapshot, scope}
		if err != nil {
			return result, err
		}
		for _, key := range []string{workspacesKey, datasetOwnerKey} {
			if err := snapshot.Errors[key]; err != nil {
				return result, err
			}
		}
		actual, err := saved.Workspace(snapshot.Values[workspacesKey])
		if err != nil {
			return result, err
		}
		if actual == scope {
			if len(recovery) == 0 && snapshot.Values[datasetStoreKey] == "" {
				// A missing live checkpoint is an actual recovery case. Read
				// its backup coherently instead of seeding over it.
				return readDurableDatasetSnapshotContext(ctx, true)
			}
			return result, nil
		}
		scope = actual
	}
	return durableDatasetSnapshot{}, errors.New("the workspace changed while reading saved data")
}

// hydrateDurableDataset repairs only under the exact checkpoint/head/generation
// CAS it read. The recovery copy and repaired checkpoint commit together before
// hydration releases autosave. A concurrent winner forces a fresh snapshot.
func hydrateDurableDataset(app *appstate.App, s durableDatasetSnapshot) error {
	ctx, cancel := context.WithTimeout(context.Background(), hydrationWaitLimit)
	defer cancel()
	for range 3 {
		if appstate.Default != app || recordWorkspace() != s.workspace {
			return appstate.ErrStaleDataset
		}
		app.Log().Info("dataset hydration stage", "stage", "replay", "status", "started", "workspace", s.workspace)
		portable, parsed, repair, err := recoverDatasetSnapshotParsed(s)
		// The backup is deliberately excluded from normal hydration. Only an
		// unreadable checkpoint or a repair needs its bytes and ciphertext CAS.
		if err != nil || repair {
			if _, have := s.EncodedRecord(datasetCheckpointBackupKey); !have && s.Errors[datasetCheckpointBackupKey] == nil {
				extended, readErr := browserstore.ExtendSecureSnapshotContext(ctx, s.SecureSnapshot, []string{datasetCheckpointBackupKey}, []string{datasetHeadKey, datasetGenKey, datasetOwnerKey, workspacesKey})
				if errors.Is(readErr, atrest.ErrRecordChanged) {
					next, retryErr := readDurableDatasetSnapshotContext(ctx)
					if retryErr != nil {
						return retryErr
					}
					if next.workspace != s.workspace || next.Values[datasetOwnerKey] != s.Values[datasetOwnerKey] {
						return appstate.ErrStaleDataset
					}
					s = next
					continue
				}
				if readErr != nil {
					return readErr
				}
				s.SecureSnapshot = extended
				// A valid live checkpoint already supplied the replayed
				// dataset. The added backup is only a guarded repair input.
				if err != nil {
					portable, parsed, repair, err = recoverDatasetSnapshotParsed(s)
				}
			}
		}
		if err != nil {
			return err
		}
		app.Log().Info("dataset hydration stage", "stage", "replay", "status", "complete", "repair", repair)
		if err := ctx.Err(); err != nil {
			return err
		}
		if repair {
			app.Log().Info("dataset hydration stage", "stage", "repair", "status", "started")
			key := journalRecoveryPrefix + id.New()
			fix := s.saved().Repair(portable, id.New(), key)
			done := make(chan error, 1)
			browserstore.SetSecureSnapshotBatchContext(ctx, fix.Values, s.SecureSnapshot, fix.Conditions, func(err error) { done <- err })
			if err := awaitHydrationCommit(ctx, done); err != nil {
				if ctx.Err() != nil {
					return fmt.Errorf("journal repair paused: %w", err)
				}
				next, readErr := readDurableDatasetSnapshotContext(ctx)
				if readErr != nil {
					return readErr
				}
				if next.workspace != s.workspace || next.Values[datasetOwnerKey] != s.Values[datasetOwnerKey] {
					return appstate.ErrStaleDataset
				}
				if next.Values[datasetGenKey] == s.Values[datasetGenKey] {
					return fmt.Errorf("retain journal recovery: %w", err)
				}
				s = next
				continue
			}
			app.Log().Info("dataset hydration stage", "stage", "repair", "status", "complete")
			app.Log().Warn("saved dataset recovered; unchained records retained", "key", key, "workspace", s.workspace)
			quarantineRaw, quarantineAvailable = fix.Copy, true
			s.saved().Repaired(fix)
		}
		if appstate.Default != app || recordWorkspace() != s.workspace {
			return appstate.ErrStaleDataset
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		app.Log().Info("dataset hydration stage", "stage", "import", "status", "started")
		if parsed != nil {
			err = app.ImportParsedDataset(parsed)
		} else {
			err = app.ImportJSON([]byte(portable))
		}
		if err != nil {
			return fmt.Errorf("load recovered dataset: %w", err)
		}
		app.Log().Info("dataset hydration stage", "stage", "import", "status", "complete")
		hydratedRecordApp = app
		hydratedRecordCursor, _ = app.Store().ChangeCursor()
		hydratedRecordRevision = app.Rev()
		hydratedDatasetState.app, hydratedDatasetState.snapshot = app, retainedHydrationSnapshot(s)
		datasetMyGen = s.Values[datasetGenKey]
		for _, key := range []string{datasetStoreKey, datasetHeadKey, datasetGenKey} {
			browserstore.SetMemory(key, s.Values[key])
		}
		return nil
	}
	return appstate.ErrStaleDataset
}

func loadJournalRecoveryCopies(snapshots ...durableDatasetSnapshot) {
	// Names are sufficient for the recovery affordance. Authentication and
	// scope checks happen when the user requests the download.
	for _, key := range browserstore.Keys() {
		if strings.HasPrefix(key, journalRecoveryPrefix) {
			quarantineAvailable = true
			showQuarantineBanner()
			return
		}
	}
}

func recoveryCopyMatchesScope(copy recordRecovery, workspace, owner string, hosted bool) bool {
	return copy.Fits(workspace, owner, hosted)
}

// Old quarantine bundles have no generation field, but their authenticated head
// still binds every legacy record to the original checkpoint. Automatic recovery
// is limited to one unambiguous non-sample household in the current workspace.
// Distinct viable households require a user choice; timestamps never pick one.
func tryRecoverQuarantinedDataset(app *appstate.App, live durableDatasetSnapshot) bool {
	livePortable, sample := live.saved().Sample()
	if !sample {
		return false
	}
	ctxRead, cancelRead := context.WithTimeout(context.Background(), hydrationWaitLimit)
	defer cancelRead()
	recovery, readErr := readDurableDatasetSnapshotContext(ctxRead, true, true)
	if readErr != nil || recovery.workspace != live.workspace || recovery.Values[datasetGenKey] != live.Values[datasetGenKey] {
		return false
	}
	live = recovery
	choice := live.saved().Choose(quarantinePrefix, livePortable, hostedDocument())
	if choice.Several {
		app.Log().Warn("multiple saved households are available for recovery; no automatic replacement was made")
	}
	if choice.Portable == "" {
		return false
	}
	generation := id.New()
	// Preserve the complete sample checkpoint/journal too. It can contain edits
	// made while the old application still displayed the sample-data banner.
	fix := live.saved().Restore(choice, browserstore.GetString(datasetOwnerKey), generation, journalRecoveryPrefix+id.New())
	ctx, cancel := context.WithTimeout(context.Background(), hydrationWaitLimit)
	defer cancel()
	done := make(chan error, 1)
	browserstore.SetSecureSnapshotBatchContext(ctx, fix.Values, live.SecureSnapshot, fix.Conditions, func(err error) { done <- err })
	if err := awaitHydrationCommit(ctx, done); err != nil {
		app.Log().Warn("saved quarantine recovery was not applied", "err", err)
		return false
	}
	for key, value := range fix.Values {
		live.Values[key] = value
	}
	if err := app.ImportJSON([]byte(choice.Portable)); err != nil {
		app.Log().Error("load retained household", "err", err)
		return false
	}
	datasetQuarantined, quarantinePending = false, false
	hadLocalDataset, hydrationSucceeded = true, true
	hydratedRecordApp, hydratedRecordRevision = app, app.Rev()
	hydratedRecordCursor, _ = app.Store().ChangeCursor()
	hydratedDatasetState.app, hydratedDatasetState.snapshot = app, retainedHydrationSnapshot(live)
	datasetMyGen = generation
	app.Log().Warn("household restored from retained quarantine copy", "key", choice.Source, "workspace", live.workspace)
	return true
}

// Cancellation never authorizes a late queued repair: the same context follows
// the job through encryption and into its strict transaction.
func awaitHydrationCommit(ctx context.Context, done <-chan error) error {
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		return ctx.Err()
	}
}

func loadSnapshotQuarantine(snapshot durableDatasetSnapshot) {
	for _, key := range browserstore.Keys() {
		if strings.HasPrefix(key, quarantinePrefix) && !strings.HasSuffix(key, ":reason") {
			quarantineAvailable = true
			showQuarantineBanner()
			return
		}
	}
}
