// SPDX-License-Identifier: MIT

//go:build js && wasm

package app

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/uistate"
)

// isolateCapturedGlobals clears every package-level captured atom and feedback
// hook in internal/app and internal/uistate so an orphaned render.Fixture left
// by an earlier test cannot intercept updates or rebind capturedNotice /
// capturedPrefs back to a dead runtime.
func isolateCapturedGlobals(t *testing.T) {
	t.Helper()
	oldStaleNotice, oldStaleLive := staleDatasetNotice, staleDatasetNoticeLive
	oldHostedRev, oldHostedRevLive := capturedHostedHydrationRev, hostedHydrationRevCaptured
	oldSyncAct, oldSyncActLive := capturedSyncActivity, syncActivityCaptured
	oldSyncRev, oldSyncRevLive := capturedSyncRev, syncStatusCaptured
	oldAuthPrefs, oldAuthPrefsLive := authPrefsAtom, authPrefsAtomCaptured
	oldSettingsTab, oldSettingsTabLive := capturedSettingsTab, settingsTabCaptured
	oldUpgrade, oldUpgradeLive := capturedUpgrade, upgradeSheetCapture
	oldNoticeApp := durableNoticeApp
	restoreUI := uistate.ResetCaptured()

	staleDatasetNoticeLive = false
	hostedHydrationRevCaptured = false
	syncActivityCaptured = false
	syncStatusCaptured = false
	authPrefsAtomCaptured = false
	settingsTabCaptured = false
	upgradeSheetCapture = false
	durableNoticeApp = nil

	t.Cleanup(func() {
		restoreUI()
		staleDatasetNotice, staleDatasetNoticeLive = oldStaleNotice, oldStaleLive
		capturedHostedHydrationRev, hostedHydrationRevCaptured = oldHostedRev, oldHostedRevLive
		capturedSyncActivity, syncActivityCaptured = oldSyncAct, oldSyncActLive
		capturedSyncRev, syncStatusCaptured = oldSyncRev, oldSyncRevLive
		authPrefsAtom, authPrefsAtomCaptured = oldAuthPrefs, oldAuthPrefsLive
		capturedSettingsTab, settingsTabCaptured = oldSettingsTab, oldSettingsTabLive
		capturedUpgrade, upgradeSheetCapture = oldUpgrade, oldUpgradeLive
		durableNoticeApp = oldNoticeApp
	})
}

// isolateDurableGlobals clears the package-level persistence flags that an earlier
// test can leave set: the autosave and sync pauses, the quarantine state, the
// pending envelope, the hosted hydration gate, and captured UI atom hooks. Each
// value is restored when the test ends, so no test depends on the one that ran
// before it.
func isolateDurableGlobals(t *testing.T) {
	t.Helper()
	isolateCapturedGlobals(t)
	oldSuspend, oldSync, oldPending := suspendAutosave, syncApplyPaused, pendingEnvelopeRaw
	oldQuarantined, oldQuarantinePending := datasetQuarantined, quarantinePending
	oldRaw, oldAvailable := quarantineRaw, quarantineAvailable
	oldHosted := currentHostedHydration()
	oldAutosaveIdle := onAutosaveIdle

	suspendAutosave, syncApplyPaused, pendingEnvelopeRaw = false, false, ""
	datasetQuarantined, quarantinePending = false, false
	quarantineRaw, quarantineAvailable = "", false
	setHostedHydration(hostedHydrationStatus{})
	onAutosaveIdle = nil

	t.Cleanup(func() {
		suspendAutosave, syncApplyPaused, pendingEnvelopeRaw = oldSuspend, oldSync, oldPending
		datasetQuarantined, quarantinePending = oldQuarantined, oldQuarantinePending
		quarantineRaw, quarantineAvailable = oldRaw, oldAvailable
		setHostedHydration(oldHosted)
		onAutosaveIdle = oldAutosaveIdle
	})
}
