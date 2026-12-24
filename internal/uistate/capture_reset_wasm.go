// SPDX-License-Identifier: MIT

//go:build js && wasm

package uistate

import "maps"

// ResetCaptured clears process-global captured UI atoms and callback hooks so
// an orphaned render.Fixture from an earlier test cannot intercept updates or
// re-render and overwrite a later test's captured notice/prefs atoms. Call the
// returned function in t.Cleanup to restore the previous state.
func ResetCaptured() func() {
	oldNotice, oldNoticeLive := capturedNotice, noticeCaptured
	oldUndoSeq, oldUndoFn := boundUndoSeq, boundUndoFn
	oldPrefs, oldPrefsLive := capturedPrefs, prefsCaptured
	oldDataRev, oldDataRevLive := capturedDataRev, dataRevCaptured
	oldSettings, oldSettingsLive := capturedSettings, settingsCaptured
	oldAuthRev, oldAuthRevLive := capturedAuthRev, authRevCaptured
	oldDialog, oldDialogLive := dialogAtom, dialogReady
	oldPersistNow := persistNow
	oldPersistFailures := maps.Clone(persistFailures)
	oldPersistVersion := persistFailureVersion
	oldPersistAtom, oldPersistLive := persistFailureAtom, persistFailureCaptured
	oldRecoveryNext := persistRecoveryNext
	oldRecoveryObservers := maps.Clone(persistRecoveryObservers)

	noticeCaptured = false
	boundUndoSeq, boundUndoFn = 0, nil
	prefsCaptured = false
	dataRevCaptured = false
	settingsCaptured = false
	authRevCaptured = false
	dialogReady = false
	persistNow = nil
	persistFailures = map[string]func(){}
	persistFailureVersion = 0
	persistFailureCaptured = false
	persistRecoveryObservers = map[uint64]func(){}

	return func() {
		capturedNotice, noticeCaptured = oldNotice, oldNoticeLive
		boundUndoSeq, boundUndoFn = oldUndoSeq, oldUndoFn
		capturedPrefs, prefsCaptured = oldPrefs, oldPrefsLive
		capturedDataRev, dataRevCaptured = oldDataRev, oldDataRevLive
		capturedSettings, settingsCaptured = oldSettings, oldSettingsLive
		capturedAuthRev, authRevCaptured = oldAuthRev, oldAuthRevLive
		dialogAtom, dialogReady = oldDialog, oldDialogLive
		persistNow = oldPersistNow
		persistFailures = oldPersistFailures
		persistFailureVersion = oldPersistVersion
		persistFailureAtom, persistFailureCaptured = oldPersistAtom, oldPersistLive
		persistRecoveryNext = oldRecoveryNext
		persistRecoveryObservers = oldRecoveryObservers
	}
}
