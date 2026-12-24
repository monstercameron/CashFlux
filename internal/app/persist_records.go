// SPDX-License-Identifier: MIT

//go:build js && wasm

package app

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/atrest"
	"github.com/monstercameron/CashFlux/internal/browserstore"
	"github.com/monstercameron/CashFlux/internal/history"
	"github.com/monstercameron/CashFlux/internal/id"
	"github.com/monstercameron/CashFlux/internal/saved"
	"github.com/monstercameron/CashFlux/internal/store"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/CashFlux/internal/undosnap"
)

const datasetHeadKey = saved.HeadKey

// onAutosaveIdle runs fn immediately when no dataset autosave is in flight, or
// once the current in-flight autosave settles. Workspace replacement waits for
// it (with suspendAutosave already set) so an in-flight autosave from this same
// tab cannot advance cashflux:dataset:gen under commitThenReload's CAS check.
var onAutosaveIdle func(func())

// The form in which a household lies on the device is defined once, in internal/saved, for this app and
// the new one. These are the parts of it that other files here use on their own.

type recordRecovery = saved.RecoveryCopy

func encodeRecordCheckpointGeneration(dataset []byte, generation string) string {
	return saved.Checkpoint(dataset, generation)
}

func checkpointHash(raw string) string { return saved.Hash(raw) }

func datasetRecoveryCopy(raw, workspace string, keys []string, read func(string) (string, bool, error)) string {
	return saved.CopyForRecovery(raw, workspace, keys, read)
}

// Artifact record changes contain metadata while the file itself is stored in
// the blob store. A committed snapshot lets the v2 cipher prepare both.
func syncNeedsArtifactSnapshot(changes []store.RecordChange) bool {
	for _, change := range changes {
		if change.Table == "artifacts" {
			return true
		}
	}
	return false
}

func datasetSaveGenerationError(workspaceMatches, generationMatches bool) error {
	if workspaceMatches && !generationMatches {
		return appstate.ErrStaleDataset
	}
	return errors.New("the workspace changed before saving could finish")
}

func recordWorkspace() string {
	if active := workspaceRegistryMemo.decoded(lsGet(workspacesKey)).ActiveID; active != "" {
		return active
	}
	return defaultWSID
}

var hydratedRecordApp *appstate.App
var hydratedRecordCursor, hydratedRecordRevision uint64

func replayDurableDatasetRecords(app *appstate.App, _ string) error {
	snapshot, err := readDurableDatasetSnapshot()
	if err != nil {
		return err
	}
	return hydrateDurableDataset(app, snapshot)
}

type durableWaiter struct {
	revision uint64
	cursor   uint64
	done     func(appstate.DurableResult)
}

func datasetPersistencePaused() bool {
	return suspendAutosave || syncApplyPaused || hostedHydrationRequired() || pendingEnvelopeRaw != "" || autosaveBlocked()
}

func bootFinancialJobsPaused() bool {
	return datasetPersistencePaused() || (hostedDocument() && hostedSessionKey() == "")
}

func newRecordAutosave(app *appstate.App, commit func(map[string]string, map[string]string, func(error)), push func([]byte, time.Time)) (func(), func()) {
	resetStaleDatasetState()
	durableNoticeApp = app
	workspace := recordWorkspace()
	var stored map[string]string
	read := browserstore.GetSecure
	if hydratedDatasetState.app == app {
		stored, read = hydratedDatasetState.snapshot.Values, hydratedDatasetState.snapshot.Read
	} else {
		stored = map[string]string{
			datasetGenKey:   readDatasetGen(),
			datasetOwnerKey: browserstore.GetString(datasetOwnerKey),
		}
		if browserstore.ReadError(datasetStoreKey) == nil {
			stored[datasetStoreKey] = browserstore.GetString(datasetStoreKey)
		}
		if browserstore.ReadError(datasetHeadKey) == nil {
			stored[datasetHeadKey] = browserstore.GetString(datasetHeadKey)
		}
	}
	base, journalErr := saved.BaseOf(workspace, stored, read)
	if journalErr != nil {
		app.Log().Error("load journal compaction state", "err", journalErr)
	}
	mirror, snapshotErr := sharedDatasetSnapshot(app)
	var mirrorErr error
	savedCursor, err := app.Store().ChangeCursor()
	if err != nil {
		app.Log().Error("initialize change persistence", "err", err)
	}
	savedRevision := hydratedRecordRevision
	initialized := hadLocalDataset && hydratedRecordApp == app && base.Wrapped
	if initialized {
		savedCursor = hydratedRecordCursor
	}
	// Up to told the other devices know every change: it came from them, or it was kept for them.
	told, toldKnown := savedCursor, initialized
	forceVersion, savedForce := uint64(0), uint64(0)
	inFlight := false
	var waiters []durableWaiter
	var idleWaiters []func()
	drainIdle := func() {
		if len(idleWaiters) == 0 {
			return
		}
		pending := idleWaiters
		idleWaiters = nil
		for _, fn := range pending {
			fn()
		}
	}
	onAutosaveIdle = func(fn func()) {
		if !inFlight || appstate.Default != app {
			fn()
			return
		}
		idleWaiters = append(idleWaiters, fn)
	}
	datasetMyGen = base.Generation
	paused := datasetPersistencePaused
	pausedErr := errors.New("saving is paused; keep this page open until recovery finishes")
	var save func()
	completeWaiters := func(revision, cursor uint64, err error) {
		if appstate.Default == app && recordWorkspace() == workspace {
			if err != nil {
				if errors.Is(err, appstate.ErrStaleDataset) {
					uistate.ClearPersistFailure("dataset")
					preserveStaleDatasetEdits(app, workspace, base.Owner)
				} else {
					uistate.ReportPersistFailure("dataset", func() { save() })
				}
			} else {
				uistate.ClearPersistFailure("dataset")
			}
		}
		pending := waiters
		waiters = nil
		for _, waiter := range pending {
			if (waiter.revision <= revision && waiter.cursor <= cursor) || err != nil {
				waiter.done(appstate.DurableResult{Revision: revision, Err: err})
			} else {
				waiters = append(waiters, waiter)
			}
		}
	}
	refuse := func(err error) { completeWaiters(app.Rev(), 0, err) }
	save = func() {
		defer func() {
			if recovered := recover(); recovered != nil {
				inFlight = false
				app.Log().Error("save could not finish", "err", recovered)
				refuse(fmt.Errorf("protected saving could not finish: %v", recovered))
				drainIdle()
			}
		}()
		if inFlight {
			return
		}
		if staleDatasetBlocked {
			refuse(appstate.ErrStaleDataset)
			return
		}
		if appstate.Default != app || recordWorkspace() != workspace {
			refuse(errors.New("the workspace changed before saving could finish"))
			return
		}
		// A durable replacement publishes its cache before its completion
		// goroutine adopts the generation. While it owns the pause, that window
		// must not be mistaken for a foreign writer and made permanently stale.
		if paused() {
			// While hosted hydration is loading the account's server data, the
			// financial shell is unmounted and there are no user edits to save.
			// Do not flash "Changes aren't saved yet" on idle boot/ticker ticks.
			if hostedHydrationRequired() && len(waiters) == 0 {
				return
			}
			refuse(pausedErr)
			return
		}
		if err := browserstore.ReadError(datasetStoreKey); err != nil {
			refuse(err)
			return
		}
		if err := browserstore.ReadError(datasetHeadKey); err != nil {
			refuse(err)
			return
		}
		// Only an explicit full replacement adopted by this hydrated App may
		// rebase its writer. Another App's generation is never our entitlement.
		observed := browserstore.GetString(datasetStoreKey)
		if lastAcceptedOwnerClaim.app == app && lastAcceptedOwnerClaim.workspace == workspace && browserstore.GetString(datasetOwnerKey) == lastAcceptedOwnerClaim.value {
			base.Owner = lastAcceptedOwnerClaim.value
		}
		if datasetMyGen != base.Generation && hydratedRecordApp == app && datasetMyGen == readDatasetGen() {
			base, initialized = base.Replaced(observed, datasetMyGen), false
			toldKnown = appliedRecords.app == app && appliedRecords.generation == datasetMyGen
			told = appliedRecords.cursor
			mirrorErr = nil
		}
		if readDatasetGen() != base.Generation || observed != base.Checkpoint || browserstore.GetString(datasetHeadKey) != base.Head {
			refuse(appstate.ErrStaleDataset)
			return
		}
		if snapshotErr != nil {
			refuse(errors.New("the saved dataset could not be prepared"))
			return
		}
		// If an earlier incremental mirror update failed, force a clean full
		// checkpoint rebuild rather than permanently bricking autosave.
		if mirrorErr != nil {
			initialized = false
			mirrorErr = nil
		}
		if initialized && savedRevision == app.Rev() && forceVersion == savedForce {
			cursor, err := app.Store().ChangeCursor()
			if err != nil {
				refuse(err)
				return
			}
			if cursor == savedCursor {
				completeWaiters(savedRevision, savedCursor, nil)
				return
			}
		}
		if recordWorkspace() != workspace || readDatasetGen() != base.Generation {
			refuse(datasetSaveGenerationError(recordWorkspace() == workspace, readDatasetGen() == base.Generation))
			return
		}
		inFlight = true
		// Starting a goroutine alone does not yield the browser. A timer boundary
		// lets pending-state paint precede capture, encryption and IndexedDB work.
		time.AfterFunc(time.Millisecond, func() {
			defer func() {
				if recovered := recover(); recovered != nil {
					inFlight = false
					app.Log().Error("save could not finish", "err", recovered)
					refuse(fmt.Errorf("protected saving could not finish: %v", recovered))
					drainIdle()
				}
			}()
			if appstate.Default != app || recordWorkspace() != workspace {
				inFlight = false
				refuse(errors.New("the workspace changed before saving could finish"))
				drainIdle()
				return
			}
			if paused() {
				inFlight = false
				if hostedHydrationRequired() && len(waiters) == 0 {
					drainIdle()
					return
				}
				refuse(pausedErr)
				drainIdle()
				return
			}
			captureUndoPoint()
			targetCursor, err := app.Store().ChangeCursor()
			targetRevision, targetForce := app.Rev(), forceVersion
			fail := func(err error) {
				inFlight = false
				app.Log().Error("changes remain unsaved", "err", err)
				completeWaiters(targetRevision, targetCursor, err)
				drainIdle()
			}
			if err != nil {
				fail(err)
				return
			}
			if initialized && targetCursor == savedCursor && targetForce == savedForce {
				savedRevision = targetRevision
				inFlight = false
				completeWaiters(targetRevision, targetCursor, nil)
				drainIdle()
				return
			}
			capture := func(from uint64) (changes []store.RecordChange, err error) {
				for from < targetCursor {
					page, err := app.Store().CaptureChanges(from, targetCursor, 64)
					if err != nil {
						return nil, err
					}
					changes = append(changes, page.Changes...)

					from = page.Through
					if from < targetCursor {
						time.Sleep(time.Millisecond)
					}
				}
				return store.CoalesceChanges(changes), nil
			}
			var next saved.Save
			var captured []store.RecordChange
			var fullDataset []byte
			nextGeneration := id.New()
			full := base.NeedsWhole(initialized, forceVersion != savedForce)
			if full {
				data, err := localDatasetExport(app)
				if err != nil {
					fail(err)
					return
				}
				fullDataset = data
				next = base.Whole(data, nextGeneration)
			} else {
				if captured, err = capture(savedCursor); err != nil {
					fail(err)
					return
				}
				if next, err = base.Changes(captured, nextGeneration, func() { time.Sleep(time.Millisecond) }); err != nil {
					fail(err)
					return
				}
			}
			if paused() {
				fail(pausedErr)
				return
			}
			if appstate.Default != app || recordWorkspace() != workspace || readDatasetGen() != base.Generation {
				fail(datasetSaveGenerationError(recordWorkspace() == workspace, readDatasetGen() == base.Generation))
				return
			}

			if !full && len(captured) == 0 {
				savedCursor, savedRevision = targetCursor, targetRevision
				publishDurableUndo(targetCursor)
				inFlight = false
				completeWaiters(targetRevision, targetCursor, nil)
				drainIdle()
				if app.Rev() != savedRevision || forceVersion != savedForce || len(waiters) > 0 {
					save()
				}
				return
			}
			if persistPerfObserve != nil {
				persistPerfObserve("durable-write")
			}
			// The household is written whole for reasons of its own. The other devices need only what
			// is new, unless nobody knows what that is.
			news, whole := captured, false
			if full {
				var unknown error
				if whole = !toldKnown || targetForce != savedForce; !whole {
					news, unknown = capture(told)
					whole = unknown != nil
				}
			}
			release, kept := keepUnsent(workspace, base.Owner, next.Values, news, whole || syncNeedsArtifactSnapshot(news))
			defer func() {
				if recovered := recover(); recovered != nil {
					release()
					panic(recovered)
				}
			}()
			commit(next.Values, next.Expected, func(err error) {
				release()
				if err != nil {
					if errors.Is(err, atrest.ErrRecordChanged) {
						err = fmt.Errorf("saved data changed in another instance: %w", appstate.ErrStaleDataset)
					}
					fail(err)
					return
				}
				if appstate.Default != app || recordWorkspace() != workspace {
					fail(errors.New("the workspace changed before saving could finish"))
					return
				}
				if full {
					mirror, mirrorErr = undosnap.ToSnapshot(fullDataset)
				} else {
					_, mirrorErr = applyCapturedRecords(mirror, captured)
				}
				base, savedCursor, savedRevision, savedForce = next.Next, targetCursor, targetRevision, targetForce
				initialized, hadLocalDataset, datasetMyGen = true, true, nextGeneration
				told, toldKnown = targetCursor, true
				// A fresh or intentionally empty household gains the same local
				// writer authority as an imported checkpoint only after its first
				// save commits. App Lock can then adopt its own replacement without
				// mistaking it for another page's write.
				hydratedRecordApp = app
				hydratedRecordCursor, hydratedRecordRevision = targetCursor, targetRevision
				publishDurableUndo(targetCursor)
				// The changes of a household with an owner were written with it. Those of any other
				// are queued here, before the RequestDurable waiters go on, so that neither a
				// LockSecureThen nor a fast reload can come before it.
				if kept {
					requestV2Sync()
				} else if onLocalDatasetCommitted != nil {
					syncFull, syncChanges, syncDataset := full, captured, fullDataset
					if !syncFull && syncNeedsArtifactSnapshot(captured) {
						if mirrorErr != nil {
							forceVersion++
							fail(fmt.Errorf("prepare committed attachment snapshot: %w", mirrorErr))
							return
						}
						var syncErr error
						syncDataset, syncErr = undosnap.ToJSON(mirror)
						if syncErr != nil {
							forceVersion++
							fail(fmt.Errorf("prepare committed attachment snapshot: %w", syncErr))
							return
						}
						syncFull, syncChanges = true, nil
					}
					if err := onLocalDatasetCommitted(workspace, syncFull, syncChanges, syncDataset); err != nil {
						forceVersion++ // retry from a complete committed snapshot
						fail(fmt.Errorf("queue committed changes for sync: %w", err))
						return
					}
				}
				if pruneThrough := min(undoCaptureCursor, targetCursor); pruneThrough > 0 {
					if err := app.Store().PruneChanges(pruneThrough); err != nil {
						app.Log().Warn("release captured changes", "err", err)
					}
				}
				inFlight = false
				completeWaiters(targetRevision, targetCursor, nil)
				drainIdle()
				// The legacy sync protocol still needs a portable full JSON snapshot.
				// Assemble from committed records, never from newer live SQL rows.
				if push != nil {
					scheduleCommittedDatasetPush(mirror, nextGeneration, push)
				}
				if app.Rev() != savedRevision || forceVersion != savedForce || len(waiters) > 0 {
					save()
				}
			})
		})
	}
	app.SetDurableWriter(func(revision uint64, done func(appstate.DurableResult)) {
		cursor, err := app.Store().ChangeCursor()
		if err != nil {
			uistate.ReportPersistFailure("dataset", func() { save() })
			done(appstate.DurableResult{Revision: revision, Err: err})
			return
		}
		waiters = append(waiters, durableWaiter{revision: revision, cursor: cursor, done: done})
		save()
	})
	return save, func() { forceVersion++; save() }
}

var committedPushJob uint64

// onLocalDatasetCommitted is wired by the v2 sync adapter so committed record
// transitions enter the durable v2 outbox synchronously at the IndexedDB commit
// boundary with zero 10ms window where a fast reload could lose dirty state.
var onLocalDatasetCommitted func(workspace string, full bool, changes []store.RecordChange, fullDataset []byte) error

func scheduleCommittedDatasetPush(snapshot history.Snapshot, generation string, push func([]byte, time.Time)) {
	committedPushJob++
	job := committedPushJob
	workspace := recordWorkspace()
	owner := signedInUserID()
	serverURL := normalizedDatasetServerURL(uistate.LoadPrefs().Normalize().ServerURL)
	inMemoryCurrent := func() bool {
		return job == committedPushJob && !suspendAutosave && !syncApplyPaused && recordWorkspace() == workspace && datasetMyGen == generation && signedInUserID() == owner && normalizedDatasetServerURL(uistate.LoadPrefs().Normalize().ServerURL) == serverURL
	}
	time.AfterFunc(10*time.Millisecond, func() {
		defer func() {
			if recovered := recover(); recovered != nil {
				if app := appstate.Default; app != nil {
					app.Log().Warn("committed sync snapshot could not be prepared", "err", recovered)
				}
			}
		}()
		if !inMemoryCurrent() {
			return
		}
		server := currentDatasetServerID()
		current := func() bool {
			return inMemoryCurrent() && currentDatasetServerID() == server
		}
		if !current() {
			return
		}
		data, err := encodeSnapshotSliced(snapshot, func() bool {
			time.Sleep(time.Millisecond)
			return current()
		})
		if err != nil || !current() {
			return
		}
		push(data, time.Now().UTC())
	})
}

// encodeSnapshotSliced assembles the legacy portable format without a SQLite
// export, whole-ledger decode, or one monolithic JSON encoder call. Every 32
// rows return control to the browser. Cancellation prevents mixed revisions.
func encodeSnapshotSliced(snapshot history.Snapshot, yield func() bool) ([]byte, error) {
	var out bytes.Buffer
	out.WriteByte('{')
	collections := make([]string, 0, len(snapshot))
	for collection := range snapshot {
		collections = append(collections, collection)
	}
	sort.Strings(collections)
	written, work := 0, 0
	for _, collection := range collections {
		name := strings.TrimPrefix(collection, "_meta:")
		if written > 0 {
			out.WriteByte(',')
		}
		key, _ := json.Marshal(name)
		out.Write(key)
		out.WriteByte(':')
		rows := snapshot[collection]
		if strings.HasPrefix(collection, "_meta:") {
			value := rows[name]
			if value == nil {
				out.WriteString("null")
			} else {
				out.Write(value)
			}
		} else {
			ids := make([]string, 0, len(rows))
			for id := range rows {
				ids = append(ids, id)
			}
			sort.Strings(ids)
			out.WriteByte('[')
			for i, id := range ids {
				if i > 0 {
					out.WriteByte(',')
				}
				out.Write(rows[id])
				work++
				if work%32 == 0 && !yield() {
					return nil, errors.New("snapshot publication superseded")
				}
			}
			out.WriteByte(']')
		}
		written++
	}
	out.WriteByte('}')
	return out.Bytes(), nil
}

// Portable workspace copies remain full datasets, including their committed
// journal. They must not copy only the older checkpoint beneath that journal.
func portableDatasetForBundle(checkpoint string) (string, error) {
	if app := appstate.Default; app != nil && hydrationSucceeded && pendingEnvelopeRaw == "" {
		data, err := app.ExportJSONRedacted()
		return string(data), err
	}
	snapshot, err := readDurableDatasetSnapshot()
	if err != nil {
		return "", err
	}
	whole := snapshot.saved()
	whole.Open = nil // an envelope of an early version goes into the bundle as it is
	return whole.Portable()
}
