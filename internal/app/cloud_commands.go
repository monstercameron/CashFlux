// SPDX-License-Identifier: MIT

//go:build js && wasm

package app

import (
	"encoding/json"
	"errors"
	"fmt"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/atrest"
	"github.com/monstercameron/CashFlux/internal/browserstore"
	"github.com/monstercameron/CashFlux/internal/prefs"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/GoWebComponents/v8/state"
)

const cloudSetupKey = "cashflux:cloud:setup"

func cloudSetupPending() bool { return lsGet(cloudSetupKey) != "" }

// cloudCommitBeforeBatch is a test hook fired immediately before each
// SetSecureBatch commit attempt so concurrent second-window writes can be
// simulated deterministically. Always nil in production.
var cloudCommitBeforeBatch func(attempt int)

// cloudCommitPreferences completes only after the v1 preferences-bearing local
// snapshot commits. PersistPrefs alone has no completion/error API. Cloud uses
// this narrow command for enabling/disabling sync, never as a new autosave path.
// The existing generation entitlement and autosave guards apply throughout.
func cloudCommitPreferences(atom state.Atom[prefs.Prefs], next prefs.Prefs, done func(error)) {
	a := appstate.Default
	if a == nil || suspendAutosave || encSaving || autosaveBlocked() || hostedHydrationRequired() || pendingEnvelopeRaw != "" || readDatasetGen() != datasetMyGen {
		done(errors.New("local data is not ready for a durable settings change"))
		return
	}
	raw, err := json.Marshal(next.Normalize())
	if err != nil {
		done(fmt.Errorf("encode cloud preferences: %w", err))
		return
	}
	suspendAutosave = true
	generation := datasetMyGen
	workspace := recordWorkspace()
	initialCursor, cursorErr := a.Store().ChangeCursor()
	appClean := cursorErr == nil && hydratedRecordApp == a && initialCursor == hydratedRecordCursor

	data, err := cloudPreferenceSnapshot(a, string(raw))
	if err != nil {
		suspendAutosave = false
		done(err)
		return
	}
	// Capture the post-snapshot cursor after cloudPreferenceSnapshot restores cashflux:prefs so
	// its temporary write does not trip CheckOutboundClean or ImportJSONWithBlobsAt during rebase.
	baseCursor, baseErr := a.Store().ChangeCursor()
	if baseErr != nil {
		suspendAutosave = false
		done(baseErr)
		return
	}
	finish := func(err error) {
		if err != nil {
			suspendAutosave = false
			done(err)
			return
		}
		atom.Set(next.Normalize())
		uistate.PersistPrefs(next)
		suspendAutosave = false
		done(nil)
	}

	// Off any browser event callback: reading the coherent durable snapshot
	// and verified journal chain awaits IndexedDB.
	go func() {
		currentData := data
		rebasedFromRemoteWindow := false
		var expectedOwner string
		for attempt := 0; attempt < 3; attempt++ {
			if appstate.Default != a || recordWorkspace() != workspace {
				finish(errors.New("the workspace changed before saving cloud preferences"))
				return
			}
			snap, chainKeys, chainExpected, snapErr := verifiedChainForReplacement(generation, workspace)
			if snapErr != nil {
				if errors.Is(snapErr, atrest.ErrRecordChanged) && attempt < 2 {
					nextGen, nextData, rebased, ok := retryCloudCommitFromFreshSnapshot(a, workspace, generation, expectedOwner, string(raw), appClean)
					if ok {
						generation, currentData, rebasedFromRemoteWindow = nextGen, nextData, rebased
						continue
					}
				}
				finish(snapErr)
				return
			}
			if attempt == 0 {
				expectedOwner = snap.Values[datasetOwnerKey]
			} else if snap.Values[datasetOwnerKey] != expectedOwner {
				finish(errors.New("dataset owner changed while saving cloud preferences"))
				return
			}

			payload := currentData
			if datasetEncryptionActive() {
				passcode, lock := activePasscode, lsGet(appLockKey)
				encCh := make(chan struct {
					env []byte
					err error
				}, 1)
				encryptDataset(currentData, passcode, func(envelope []byte, err error) {
					encCh <- struct {
						env []byte
						err error
					}{envelope, err}
				})
				encRes := <-encCh
				if encRes.err != nil {
					finish(fmt.Errorf("encrypt cloud settings: %w", encRes.err))
					return
				}
				if !datasetEncryptionActive() || activePasscode != passcode || lsGet(appLockKey) != lock {
					finish(errors.New("data protection changed while saving cloud preferences"))
					return
				}
				// The lock config is outside the dataset. Commit it before enabling
				// encrypted sync so a reload can always unlock the saved envelope.
				if err := awaitSecureAction(func(cb func(error)) { browserstore.SetDurable(appLockKey, lock, cb) }); err != nil {
					finish(err)
					return
				}
				payload = encRes.env
			}

			if rebasedFromRemoteWindow {
				if err := a.CheckOutboundClean(baseCursor); err != nil {
					finish(fmt.Errorf("local data changed while saving cloud preferences; retry: %w", err))
					return
				}
			}

			values, expected := prepareWorkspaceCommit(map[string]string{datasetStoreKey: string(payload)}, generation)
			applyVerifiedChainTombstones(values, expected, chainKeys, chainExpected)

			if hook := cloudCommitBeforeBatch; hook != nil {
				hook(attempt)
			}

			commitErr := awaitSecureAction(func(cb func(error)) {
				browserstore.SetSecureBatch(values, expected, cb)
			})
			if commitErr == nil {
				datasetMyGen = values[datasetGenKey]
				if rebasedFromRemoteWindow {
					appliedCursor, impErr := a.ImportJSONWithBlobsAt(currentData, baseCursor)
					if impErr != nil {
						finish(fmt.Errorf("adopt rebased cloud preferences: %w", impErr))
						return
					}
					hydratedRecordApp = a
					hydratedRecordCursor = appliedCursor
					hydratedRecordRevision = a.Rev()
				} else if err := a.SetSettingKV("cashflux:prefs", string(raw)); err != nil {
					finish(fmt.Errorf("adopt cloud preferences: %w", err))
					return
				}
				finish(nil)
				return
			}
			if errors.Is(commitErr, atrest.ErrRecordChanged) && attempt < 2 {
				nextGen, nextData, rebased, ok := retryCloudCommitFromFreshSnapshot(a, workspace, generation, expectedOwner, string(raw), appClean)
				if ok {
					generation, currentData, rebasedFromRemoteWindow = nextGen, nextData, rebased
					continue
				}
			}
			finish(fmt.Errorf("persist cloud preferences: %w", commitErr))
			return
		}
		finish(errors.New("another tab changed the dataset"))
	}()
}

// retryCloudCommitFromFreshSnapshot attempts to rebase a refused cloud
// preference commit onto the latest durable snapshot so records added by
// another window (or an in-flight local autosave) are preserved in the retried
// checkpoint rather than overwritten.
func retryCloudCommitFromFreshSnapshot(a *appstate.App, workspace, priorGen, expectedOwner, rawPrefs string, appClean bool) (nextGen string, nextData []byte, rebasedFromRemote bool, ok bool) {
	fresh, err := readDurableDatasetSnapshot()
	if err != nil || fresh.workspace != workspace {
		return "", nil, false, false
	}
	if fresh.Errors[datasetGenKey] != nil || fresh.Errors[datasetOwnerKey] != nil {
		return "", nil, false, false
	}
	if expectedOwner != "" && fresh.Values[datasetOwnerKey] != expectedOwner {
		return "", nil, false, false
	}
	freshGen := fresh.Values[datasetGenKey]
	if freshGen == "" || freshGen == priorGen {
		return "", nil, false, false
	}
	// Case 1: this same page's in-flight autosave won the CAS.
	if freshGen == datasetMyGen {
		data, err := cloudPreferenceSnapshot(a, rawPrefs)
		if err != nil {
			return "", nil, false, false
		}
		return freshGen, data, false, true
	}
	// Case 2: another window/tab added records in between. Only rebase when this
	// window has no uncommitted edits of its own, so neither window loses work.
	if !appClean {
		return "", nil, false, false
	}
	portable, err := portableFromVerifiedSnapshot(fresh)
	if err != nil {
		return "", nil, false, false
	}
	merged, err := withPrefsInDatasetJSON(fresh, portable, rawPrefs)
	if err != nil {
		return "", nil, false, false
	}
	return freshGen, merged, true, true
}
