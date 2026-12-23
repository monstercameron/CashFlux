// SPDX-License-Identifier: MIT

//go:build js && wasm

package app

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/uistate"
	uic "github.com/monstercameron/GoWebComponents/v8/ui"
)

func TestDataTabUsesSharedHeroCardsAndPreservesContracts(t *testing.T) {
	backupCalls, restoreCalls, wipeCalls, sqliteExportCalls, recoveryCalls := 0, 0, 0, 0, 0
	props := settingsRightProps{
		OnBackupAll:     func() { backupCalls++ },
		OnRestoreAll:    func() { restoreCalls++ },
		OnWipe:          func() { wipeCalls++ },
		OnExportSQLite:  func() { sqliteExportCalls++ },
		OnRecoverSQLite: func() { recoveryCalls++ },
	}
	f := cloudTestFixture(t, uic.CreateElement(settingsDataPane, props))

	if cloudTestID(f, "section", "data-status-card") == nil {
		t.Fatal("Data tab missing StatusHero root (data-status-card)")
	}
	if cloudTestID(f, "span", "last-backup") == nil {
		t.Fatal("Data tab missing last-backup status pill")
	}
	if cloudTestID(f, "button", "export-emergency-pack") == nil {
		t.Fatal("Data tab missing export-emergency-pack button")
	}
	if cloudTestID(f, "section", "checkpoints-section") == nil {
		t.Fatal("Data tab missing checkpoints-section Card")
	}

	clickByLabel := func(label string) {
		t.Helper()
		for _, btn := range f.AllByTag("button") {
			if btn.Text() == label {
				btn.Click()
				f.Stabilize()
				return
			}
		}
		t.Fatalf("button %q not found in redesigned Data tab", label)
	}
	clickByLabel(uistate.T("settings.backupAll"))
	clickByLabel(uistate.T("replace.restoreBtn"))
	clickByLabel(uistate.T("settings.exportSQLite"))
	clickByLabel(uistate.T("settings.recoverSQLite"))
	clickByLabel(uistate.T("settings.wipe"))
	if backupCalls != 1 || restoreCalls != 1 || sqliteExportCalls != 1 || recoveryCalls != 1 || wipeCalls != 1 {
		t.Fatalf("callbacks = (backup:%d, restore:%d, sqlite:%d, recovery:%d, wipe:%d), want 1 each", backupCalls, restoreCalls, sqliteExportCalls, recoveryCalls, wipeCalls)
	}
}
