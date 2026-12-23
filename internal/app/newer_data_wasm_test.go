// SPDX-License-Identifier: MIT

//go:build js && wasm

package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"syscall/js"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/backup"
	"github.com/monstercameron/CashFlux/internal/browserstore"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/CashFlux/internal/workspace"
	"github.com/monstercameron/GoWebComponents/v8/state"
	"github.com/monstercameron/GoWebComponents/v8/testkit/render"
	"github.com/monstercameron/GoWebComponents/v8/ui"
)

var newerAppHouseholds = []string{"krw", "kwd", "usd", "krw_legacy"}

func readNewerAppFixture(t *testing.T, household, file string) []byte {
	t.Helper()
	path := filepath.Join("..", "..", "testdata", "newer", household, file)
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read fixture %s: %v", path, err)
	}
	return raw
}

func collectText(node js.Value) []string {
	if !node.Truthy() {
		return nil
	}
	var out []string
	if txt := node.Get("textContent"); txt.Type() == js.TypeString && txt.String() != "" && node.Get("children").Length() == 0 {
		out = append(out, node.Get("tagName").String()+": "+txt.String())
	}
	children := node.Get("children")
	for i := 0; i < children.Length(); i++ {
		out = append(out, collectText(children.Index(i))...)
	}
	return out
}

// TestNewerDataStartWithSavedCopy exercises booting today's main app when a
// version 3 household written by the new app is already in browser storage
// (both as a real saved.Whole record checkpoint and as plain v3 JSON).
func TestNewerDataStartWithSavedCopy(t *testing.T) {
	layouts := []string{"saved_whole", "plain_json"}
	for _, layout := range layouts {
		for _, hh := range newerAppHouseholds {
			t.Run(layout+"/"+hh, func(t *testing.T) {
				f := jrnlFixture(t)
				_ = f

				global := js.Global()
				oldDoc := global.Get("document")
				doc := newQuarantineTestDocument()
				qs := js.FuncOf(func(js.Value, []js.Value) any { return js.Null() })
				doc.Set("querySelector", qs)
				global.Set("document", doc)
				t.Cleanup(func() { global.Set("document", oldDoc); qs.Release() })

				r := render.New(t)
				var noticeAtom state.Atom[uistate.Notice]
				r.Render(ui.CreateElement(func() ui.Node {
					noticeAtom = uistate.UseNotice()
					return nil
				}))
				r.Stabilize()
				t.Cleanup(r.Cleanup)

				oldHidden := quarantineBannerHidden
				oldResave := resaveDataset
				quarantineBannerHidden = false
				t.Cleanup(func() {
					quarantineBannerHidden = oldHidden
					resaveDataset = oldResave
				})

				// Clean any existing quarantine/recovery keys from earlier subtests.
				for _, k := range browserstore.Keys() {
					if strings.HasPrefix(k, quarantinePrefix) || strings.HasPrefix(k, journalRecoveryPrefix) {
						_ = enc31Wait(t, func(done func(error)) { browserstore.RemoveSecure(k, done) })
					}
				}
				clearQuarantineState()
				quarantineBannerHidden = false

				// Write the real v3 household into browserstore for workspace "default".
				wsReg, _ := json.Marshal(workspace.Registry{}.Add("default", "My Household"))
				var expectedDataset, expectedBackup string
				writes := map[string]string{
					workspacesKey:              string(wsReg),
					datasetOwnerKey:            "",
					datasetHeadKey:             "",
					datasetGenKey:              "",
					datasetCheckpointBackupKey: "",
					seededFlagKey:              "1",
				}
				if layout == "saved_whole" {
					var whole map[string]string
					if err := json.Unmarshal(readNewerAppFixture(t, hh, "saved_whole.json"), &whole); err != nil {
						t.Fatal(err)
					}
					for k, v := range whole {
						writes[k] = v
					}
					expectedDataset = writes[datasetStoreKey]
					expectedBackup = writes[datasetCheckpointBackupKey]
				} else {
					raw := string(readNewerAppFixture(t, hh, "dataset.json"))
					writes[datasetStoreKey] = raw
					expectedDataset = raw
				}
				solp22Batch(t, writes, nil)
				browserstore.Barrier()
				browserstore.Reload(workspacesKey, datasetOwnerKey, datasetStoreKey, datasetHeadKey, datasetGenKey, datasetCheckpointBackupKey, seededFlagKey)

				beforeKeys := map[string]bool{}
				for _, k := range browserstore.Keys() {
					beforeKeys[k] = true
				}

				// Boot a fresh App and run hydrateDataset().
				bootApp := jrnlApp(t)
				appstate.Default = bootApp
				initializeHostedHydration(false)

				done := make(chan struct{}, 1)
				go func() { hydrateDataset(); done <- struct{}{} }()
				bootAwait(t, done)
				browserstore.Barrier()

				// Inspect what keys were added/written in browserstore.
				var addedKeys []string
				var quarantineKey, quarantineReason string
				for _, k := range browserstore.Keys() {
					if !beforeKeys[k] {
						addedKeys = append(addedKeys, k)
					}
					if strings.HasPrefix(k, quarantinePrefix) && !strings.HasSuffix(k, ":reason") {
						quarantineKey = k
					}
					if strings.HasPrefix(k, quarantinePrefix) && strings.HasSuffix(k, ":reason") {
						if r, ok, err := browserstore.GetSecure(k); err == nil && ok {
							quarantineReason = r
						}
					}
				}
				sort.Strings(addedKeys)

				gotDataset, _, _ := browserstore.GetSecure(datasetStoreKey)
				gotBackup, _, _ := browserstore.GetSecure(datasetCheckpointBackupKey)
				datasetUnchanged := gotDataset == expectedDataset
				backupUnchanged := gotBackup == expectedBackup

				// Snapshot quarantine state BEFORE testing autosave / Start fresh.
				preFreshHydrated := hydrationSucceeded
				preFreshQuarantined := datasetQuarantined
				preFreshAutosaveBlocked := autosaveBlocked()
				preFreshAccounts := len(bootApp.Accounts())

				// Verify autosave does not overwrite the v3 bytes even after an in-memory edit.
				save, force := newDatasetAutosave(bootApp, browserstore.SetSecureBatch, nil)
				resaveDataset = force
				_ = bootApp.PutAccount(domain.Account{
					ID: "tmp-acc", Name: "Temp", Class: domain.ClassAsset, Type: domain.TypeChecking,
					Currency: "USD", OpeningBalance: money.New(100, "USD"),
				})
				save()
				browserstore.Barrier()
				gotDatasetAfterAutosave, _, _ := browserstore.GetSecure(datasetStoreKey)
				datasetUnchangedAfterAutosave := gotDatasetAfterAutosave == expectedDataset

				// Check banner text the person actually reads.
				banner := doc.Call("getElementById", "cashflux-quarantine-banner")
				bannerTexts := collectText(banner)
				downloadBytes := quarantinedDownloadBytes()
				downloadContainsOriginal := strings.Contains(string(downloadBytes), `"schemaVersion": 3`) ||
					strings.Contains(string(downloadBytes), `"schemaVersion":3`)

				// Test clicking "Start fresh" to see what happens to usability & stored copies.
				startFreshConfirmed()
				browserstore.Barrier()
				afterFreshNotice := noticeAtom.Get().Text
				afterFreshDataset, _, _ := browserstore.GetSecure(datasetStoreKey)
				afterFreshQuarantineStillPresent := false
				if quarantineKey != "" {
					if qRaw, ok, err := browserstore.GetSecure(quarantineKey); err == nil && ok && qRaw != "" {
						afterFreshQuarantineStillPresent = true
					}
				}
				afterFreshAutosaveBlocked := autosaveBlocked()
				afterFreshEditErr := bootApp.PutAccount(domain.Account{
					ID: "fresh-acc", Name: "Fresh", Class: domain.ClassAsset, Type: domain.TypeChecking,
					Currency: "USD", OpeningBalance: money.New(500, "USD"),
				})

				t.Logf("[START SAVED COPY | %s | %s] refused=%v hydrationSucceeded=%v datasetQuarantined=%v autosaveBlocked=%v "+
					"accountsLoaded=%d originalDatasetUnchanged=%v originalBackupUnchanged=%v unchangedAfterAutosave=%v "+
					"addedKeys=%v quarantineReason=%q downloadHasOriginal=%v bannerShown=%v bannerText=%q "+
					"afterStartFresh: autosaveBlocked=%v datasetOverwrittenWithV2=%v quarantineCopyKept=%v editOK=%v notice=%q",
					layout, hh, !preFreshHydrated, preFreshHydrated, preFreshQuarantined, preFreshAutosaveBlocked,
					preFreshAccounts, datasetUnchanged, backupUnchanged, datasetUnchangedAfterAutosave,
					addedKeys, quarantineReason, downloadContainsOriginal, banner.Truthy(), strings.Join(bannerTexts, " | "),
					afterFreshAutosaveBlocked, afterFreshDataset != expectedDataset, afterFreshQuarantineStillPresent, afterFreshEditErr == nil, afterFreshNotice)
			})
		}
	}
}

// TestNewerDataBackupRestore exercises restoring a full backup JSON written by
// the new app (schemaVersion 3 dataset inside a v1 backup envelope) onto an
// active valid v2 household in today's main app.
func TestNewerDataBackupRestore(t *testing.T) {
	for _, hh := range newerAppHouseholds {
		t.Run(hh, func(t *testing.T) {
			isolateDurableGlobals(t)
			solp22Journal(t)

			r := render.New(t)
			var noticeAtom state.Atom[uistate.Notice]
			r.Render(ui.CreateElement(func() ui.Node {
				noticeAtom = uistate.UseNotice()
				return nil
			}))
			r.Stabilize()
			t.Cleanup(r.Cleanup)

			oldLoc := js.Global().Get("location")
			reloads := make(chan struct{}, 4)
			reloadFn := js.FuncOf(func(js.Value, []js.Value) any {
				reloads <- struct{}{}
				return nil
			})
			loc := js.Global().Get("Object").New()
			loc.Set("reload", reloadFn)
			js.Global().Set("location", loc)
			t.Cleanup(func() { js.Global().Set("location", oldLoc); reloadFn.Release() })

			beforeDataset, _, _ := browserstore.GetSecure(datasetStoreKey)
			beforeAppJSON, _ := appstate.Default.ExportJSONRedacted()
			beforeKeys := map[string]string{}
			for _, k := range browserstore.Keys() {
				if v, ok, err := browserstore.GetSecure(k); err == nil && ok {
					beforeKeys[k] = v
				}
			}

			rawBackup := readNewerAppFixture(t, hh, "backup.json")
			env, unmarshalErr := backup.UnmarshalEnvelope(rawBackup)
			confirmText := ""
			if unmarshalErr == nil {
				confirmText = restoreConfirmMessage(env)
				applyBackup(env)
			}

			reloaded := false
			select {
			case <-reloads:
				reloaded = true
			case <-time.After(150 * time.Millisecond):
			}
			browserstore.Barrier()

			afterDataset, _, _ := browserstore.GetSecure(datasetStoreKey)
			afterAppJSON, _ := appstate.Default.ExportJSONRedacted()
			var changedKeys []string
			for _, k := range browserstore.Keys() {
				if v, ok, err := browserstore.GetSecure(k); err == nil && ok {
					if prev, existed := beforeKeys[k]; !existed || prev != v {
						changedKeys = append(changedKeys, k)
					}
				}
			}
			sort.Strings(changedKeys)

			notice := noticeAtom.Get()
			// Verify app is still usable after refusal.
			editErr := appstate.Default.PutTransaction(domain.Transaction{
				ID: "v2-after-restore-refusal", AccountID: appstate.Default.Accounts()[0].ID,
				Date: time.Now().UTC(), Amount: money.New(-100, "USD"), Payee: "After Refusal", Desc: "Still works",
			})

			t.Logf("[BACKUP RESTORE | %s] unmarshalErr=%v reloaded=%v suspendAutosave=%v "+
				"durableDatasetUnchanged=%v inMemoryUnchanged=%v changedStorageKeys=%v stillUsable=%v "+
				"confirmModalReads=%q toastReads=%q toastIsErr=%v",
				hh, unmarshalErr, reloaded, suspendAutosave,
				beforeDataset == afterDataset, string(beforeAppJSON) == string(afterAppJSON),
				changedKeys, editErr == nil,
				confirmText, notice.Text, notice.Err)
		})
	}
}
