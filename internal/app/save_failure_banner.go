// SPDX-License-Identifier: MIT

//go:build js && wasm

package app

import (
	"fmt"
	"sync/atomic"
	"syscall/js"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/browserstore"
	"github.com/monstercameron/CashFlux/internal/id"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/GoWebComponents/v8/css"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	"github.com/monstercameron/GoWebComponents/v8/state"
	"github.com/monstercameron/GoWebComponents/v8/ui"
)

// durableNoticeApp identifies the page whose durable writer has been installed.
// Before boot installs it there is no financial UI whose success can be promised.
var durableNoticeApp *appstate.App

var (
	staleDatasetBlocked     bool
	staleRecoveryReady      bool
	staleDatasetRecoveryKey string
	staleDatasetNotice      state.Atom[int]
	staleDatasetNoticeRev   int
	staleDatasetNoticeLive  bool
)

func resetStaleDatasetState() {
	staleDatasetBlocked, staleRecoveryReady = false, false
	staleDatasetRecoveryKey = ""
	staleDatasetNoticeRev++
	if staleDatasetNoticeLive {
		staleDatasetNotice.Set(staleDatasetNoticeRev)
	}
}

// preserveStaleDatasetEdits stores the stale tab's live data under a unique,
// encrypted recovery key before presenting Reload. It never replaces the
// generation-owned dataset or another recovery copy.
func preserveStaleDatasetEdits(app *appstate.App, workspace string, owners ...string) {
	if staleDatasetBlocked {
		return
	}
	staleDatasetBlocked = true
	suspendAutosave = true
	makeStaleDatasetReadOnly()
	staleDatasetNoticeRev++
	if staleDatasetNoticeLive {
		staleDatasetNotice.Set(staleDatasetNoticeRev)
	}
	data, err := app.ExportJSON()
	if err != nil {
		app.Log().Error("stale tab edits could not be prepared for recovery", "err", err)
		return
	}
	owner := browserstore.GetString(datasetOwnerKey)
	if len(owners) > 0 {
		owner = owners[0]
	}
	staleDatasetRecoveryKey = fmt.Sprintf("cashflux:stale-recovery:%s:%s:%s", checkpointHash(workspace), checkpointHash(owner), id.New())
	browserstore.RetainRecovery(staleDatasetRecoveryKey, string(data), "", describeRecoveryPayload, liveRecoveryVersions(), func(key string, err error) {
		if err != nil {
			app.Log().Error("stale tab recovery copy could not be saved", "err", err)
			return
		}
		staleDatasetRecoveryKey = key
		staleRecoveryReady = true
		staleDatasetNoticeRev++
		if staleDatasetNoticeLive {
			staleDatasetNotice.Set(staleDatasetNoticeRev)
		}
	})
}

func makeStaleDatasetReadOnly() {
	doc := js.Global().Get("document")
	if !doc.Truthy() {
		return
	}
	controls := doc.Call("querySelectorAll", "button, input, select, textarea")
	for i := 0; i < controls.Get("length").Int(); i++ {
		control := controls.Index(i)
		if control.Call("closest", ".stale-dataset-banner").Truthy() {
			continue
		}
		control.Set("disabled", true)
	}
}

// SaveFailureBanner stays mounted with the global feedback surface. Individual
// writers clear their own failure only after strict durable success.
func SaveFailureBanner() ui.Node {
	failed := uistate.UsePersistFailures()
	notice := state.UseAtom("app:stale-dataset", staleDatasetNoticeRev)
	staleDatasetNotice, staleDatasetNoticeLive = notice, true
	ui.UseEffect(func() func() {
		return func() { staleDatasetNoticeLive = false }
	}, "stale-notice-lifecycle")
	if staleDatasetBlocked {
		return ui.CreateElement(staleDatasetBanner)
	}
	if !failed {
		return nil
	}
	return ui.CreateElement(retrySaveBanner)
}

func staleDatasetBanner() ui.Node {
	state.UseAtom("app:stale-dataset", staleDatasetNoticeRev)
	download := ui.UseEvent(func() { downloadStaleRecovery() })
	reload := ui.UseEvent(func() { js.Global().Get("location").Call("reload") })
	message := "tc4n9.staleSaving"
	if staleRecoveryReady {
		message = "tc4n9.staleReady"
	}
	return Div(
		Div(Attr("aria-hidden", "true"), Attr("style", "position:fixed;inset:0;z-index:calc(var(--z-banner, 9000) - 1);background:transparent;cursor:not-allowed")),
		Div(css.Class("toast toast-err"), Attr("data-testid", "stale-dataset-banner"), Attr("role", "alert"),
			Attr("style", "position:fixed;top:1rem;bottom:auto;z-index:var(--z-banner, 9000);max-width:calc(100vw - 2rem)"),
			Span(uistate.T(message)),
			Button(Type("button"), Disabled(!staleRecoveryReady), css.Class("btn"), Attr("data-testid", "download-stale-recovery"), OnClick(download), uistate.T("tc4n9.download")),
			Button(Type("button"), Disabled(!staleRecoveryReady), css.Class("btn"), Attr("data-testid", "reload-stale-dataset"), OnClick(reload), uistate.T("tc4n9.reload")),
		),
	)
}

type legacyProtectionCheckState struct {
	key    string
	reqID  uint64
	ready  bool
	needed bool
}

func retrySaveBanner() ui.Node {
	_ = state.UseAtom(syncRevAtomID, 0).Get()
	retry := ui.UseEvent(func() { uistate.RetryPersistFailures() })
	protect := ui.UseEvent(func() { showAppLockSetup(nil) })

	wsID := activeWorkspaceID()
	userID := signedInUserID()
	endpoint := normalizedDatasetServerURL(uistate.LoadPrefs().Normalize().ServerURL)
	meta := loadSyncMeta(wsID)
	candidate := !datasetEncryptionActive() && meta.LegacyPlaintext && meta.Owner == userID && meta.Server != "" && endpoint != ""
	cachedID, hasCachedID := "", false
	if candidate {
		cachedID, hasCachedID = cachedDatasetServerID(endpoint)
	}
	checkKey := ""
	if candidate && !hasCachedID {
		checkKey = fmt.Sprintf("%s|%s|%s|%s", wsID, userID, endpoint, meta.Server)
	}

	asyncState := ui.UseState(legacyProtectionCheckState{})
	reqSeqRef := ui.UseRef((*atomic.Uint64)(nil))
	if reqSeqRef.Get() == nil {
		reqSeqRef.Set(&atomic.Uint64{})
	}
	ui.UseEffect(func() func() {
		if checkKey == "" {
			return nil
		}
		seq := reqSeqRef.Get()
		reqID := seq.Add(1)
		cancelled := false
		targetKey := checkKey
		var queue uistate.RenderQueue
		go func() {
			needed := legacyWorkspaceNeedsProtection() && !datasetEncryptionActive()
			if cancelled || seq.Load() != reqID {
				return
			}
			queue.Post(func() {
				if cancelled || seq.Load() != reqID {
					return
				}
				asyncState.Set(legacyProtectionCheckState{
					key:    targetKey,
					reqID:  reqID,
					ready:  true,
					needed: needed,
				})
			})
		}()
		return func() {
			cancelled = true
			seq.Add(1)
			queue.Close()
		}
	}, checkKey)

	needsProtection := false
	if candidate {
		if hasCachedID {
			needsProtection = meta.Server == cachedID
		} else if st := asyncState.Get(); st.ready && st.key == checkKey {
			needsProtection = st.needed
		}
	}

	message, button, testID := "bv6d.unsaved", "bv6d.retry", "retry-unsaved-changes"
	action := retry
	if needsProtection {
		message, button, testID = "migration.syncNeeded", "migration.enableLock", "protect-server-copy"
		action = protect
	}
	return Div(css.Class("toast toast-err"), Attr("data-testid", "unsaved-changes"),
		Attr("role", "alert"), Attr("aria-live", "assertive"),
		Attr("style", "position:fixed;top:1rem;bottom:auto;z-index:var(--z-banner, 9000);max-width:calc(100vw - 2rem)"),
		Span(uistate.T(message)),
		Button(Type("button"), css.Class("btn"), Attr("data-testid", testID),
			OnClick(action), uistate.T(button)))
}

func downloadStaleRecovery() { go downloadStaleRecoveryAsync() }

func downloadStaleRecoveryAsync() {
	if staleDatasetRecoveryKey == "" {
		return
	}
	raw, exists, err := browserstore.GetSecure(staleDatasetRecoveryKey)
	if err != nil || !exists || raw == "" {
		return
	}
	if clean := stripConnectionPrefs(map[string]string{datasetStoreKey: raw})[datasetStoreKey]; clean != "" {
		raw = clean // earlier versions saved the copy as it was
	}
	blob := js.Global().Get("Blob").New([]any{raw}, map[string]any{"type": "application/json"})
	url := js.Global().Get("URL").Call("createObjectURL", blob).String()
	anchor := js.Global().Get("document").Call("createElement", "a")
	anchor.Set("href", url)
	anchor.Set("download", "cashflux-unsaved-recovery.json")
	anchor.Call("click")
	js.Global().Get("URL").Call("revokeObjectURL", url)
}

func withSaveFailureBanner(notice ui.Node) ui.Node {
	return Div(ui.CreateElement(SaveFailureBanner), notice)
}

func requestNoticeDurable(app *appstate.App, done func(error)) {
	uistate.RequestPreferenceDurable(func(err error) {
		if err != nil {
			done(err)
			return
		}
		app.RequestDurable(func(result appstate.DurableResult) { done(result.Err) })
	})
}
