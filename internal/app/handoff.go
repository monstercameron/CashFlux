// SPDX-License-Identifier: MIT

//go:build js && wasm

package app

import (
	"context"
	"errors"
	"syscall/js"
	"time"

	"github.com/monstercameron/CashFlux/internal/backendrpc"
	"github.com/monstercameron/CashFlux/internal/prefs"
	"github.com/monstercameron/CashFlux/internal/uistate"
)

// handoffParam is the query parameter carrying an activation code that was minted
// for this visitor rather than typed by them.
const handoffParam = "activate"

// TryActivationHandoff offers to sign this device in with an activation code from the page URL. It is the
// client half of opening CashFlux from the admin console: the console mints a code in its own signed-in
// session and comes here with it, so that nobody has to type it.
//
// Anybody can send such a link, so the code only leads to a question. Before the person says yes the code
// goes nowhere, no server is asked and nothing is saved. It leaves the address bar as soon as it is read,
// so that it is not in the history of this page, and it works once and for a few minutes.
//
// A device that is signed in ignores the code: a link must never move it to another account.
func TryActivationHandoff() {
	code := handoffCodeFromURL()
	if code == "" {
		return
	}
	stripHandoffParam()
	if signedInForHandoff() {
		return
	}
	go askHandoff(code, currentPageOrigin())
}

// signedInForHandoff asks the session and not the preferences, because a paired device has no token there.
func signedInForHandoff() bool {
	pr := uistate.LoadPrefs().Normalize()
	return uistate.Session(pr.ServerURL, pr.ServerToken).Present()
}

// askHandoff asks whether to sign in to the server at origin, and does it after a yes. The origin is that
// of this page, since the code came with its address.
func askHandoff(code, origin string) {
	for tries := 0; !uistate.DialogReady(); tries++ {
		if tries == 100 {
			logSyncError("activation link", errors.New("the question could not be shown"))
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	lines := []string{uistate.T("authCards.linkAsks"), uistate.T("authCards.linkSyncs")}
	if !uistate.SampleActive() && !householdEmpty() {
		lines = append(lines, uistate.T("authCards.linkHousehold"))
	}
	if before := uistate.LoadPrefs().Normalize().ServerURL; before != "" && normalizedBackendEndpoint(before) != normalizedBackendEndpoint(origin) {
		lines = append(lines, uistate.T("authCards.linkBefore", before))
	}
	uistate.ConfirmModalList(uistate.T("authCards.linkQuestion", origin), lines, uistate.T("authCards.linkYes"), func(ok bool) {
		// Another window may have signed in while the question was open.
		if ok && !signedInForHandoff() {
			go redeemHandoff(code, origin)
		}
	})
}

// redeemHandoff signs this device in with the code, through the same path as every other sign-in, so that
// the tokens, the watch and the first pull behave like after a code typed by hand.
func redeemHandoff(code, origin string) {
	var out backendrpc.TokenPairResponse
	if err := invokeWorkerRPC(context.Background(), origin, "refresh", backendrpc.MethodAuthRedeemPairingCode, backendrpc.RedeemPairingCodeRequest{
		PairingCode:    code,
		DeviceLabel:    customSyncDeviceLabel(),
		IdempotencyKey: newIdempotencyKey(),
	}, &out); err != nil {
		logSyncError("activation handoff redeem failed", err)
		uistate.PostNotice(uistate.T("authCards.linkUsed"), true)
		return
	}
	p := uistate.LoadPrefs().Normalize()
	p.ServerURL = origin
	p.ServerMode = prefs.ServerSelfHosted
	p.ServerToken, p.ServerCSRF = "", ""
	p.BackendDisabled = false
	persistAuthSessionWithCommitThen(p, origin, out, true, commitCapturedAuthPreferences, func(err error) {
		if err != nil {
			logSyncError("activation handoff sign-in could not be saved", err)
			uistate.PostNotice(uistate.T("bv6d1.signInSaveFailed"), true)
			return
		}
		uistate.PostNotice(uistate.T("authCards.activated"), false)
	})
}

// handoffCodeFromURL reads the activation code from the query string, returning ""
// when absent or malformed. Anything that is not a plain code is ignored rather
// than passed to the server.
func handoffCodeFromURL() string {
	loc := js.Global().Get("location")
	if loc.IsUndefined() || loc.IsNull() {
		return ""
	}
	search := loc.Get("search").String()
	if search == "" {
		return ""
	}
	params := js.Global().Get("URLSearchParams").New(search)
	raw := params.Call("get", handoffParam)
	if raw.IsNull() || raw.IsUndefined() {
		return ""
	}
	code, err := normalizePairingCode(raw.String())
	if err != nil {
		return ""
	}
	return code
}

// stripHandoffParam rewrites the address bar without the code, using replaceState
// so it never becomes a history entry the back button can return to.
func stripHandoffParam() {
	loc := js.Global().Get("location")
	history := js.Global().Get("history")
	if loc.IsUndefined() || history.IsUndefined() || history.Get("replaceState").IsUndefined() {
		return
	}
	url := js.Global().Get("URL").New(loc.Get("href").String())
	url.Get("searchParams").Call("delete", handoffParam)
	history.Call("replaceState", js.Null(), "", url.Get("pathname").String()+url.Get("search").String()+url.Get("hash").String())
}

// afterAppSettles runs fn once the browser has painted and gone idle, falling back
// to a short timer where requestIdleCallback is unavailable (Safari).
//
// It exists for work that is genuinely background — reconciling with a sync server
// — but which, run inline with boot, competes for the single thread that the
// browser also needs to finish network handshakes and paint the first frame. The
// double rAF is the standard "after the next paint" idiom: the first callback runs
// before the frame is committed, the second after it.
func afterAppSettles(fn func()) {
	raf := js.Global().Get("requestAnimationFrame")
	idle := js.Global().Get("requestIdleCallback")

	run := js.FuncOf(func(js.Value, []js.Value) any {
		fn()
		return nil
	})

	schedule := func() {
		if !idle.IsUndefined() && idle.Type() == js.TypeFunction {
			// timeout: run anyway if the thread never goes idle, so a permanently
			// busy app still syncs rather than silently never starting.
			js.Global().Call("requestIdleCallback", run, map[string]any{"timeout": 2000})
			return
		}
		js.Global().Call("setTimeout", run, 250)
	}

	if raf.IsUndefined() || raf.Type() != js.TypeFunction {
		js.Global().Call("setTimeout", run, 250)
		return
	}
	var first, second js.Func
	second = js.FuncOf(func(js.Value, []js.Value) any {
		second.Release()
		schedule()
		return nil
	})
	first = js.FuncOf(func(js.Value, []js.Value) any {
		first.Release()
		js.Global().Call("requestAnimationFrame", second)
		return nil
	})
	js.Global().Call("requestAnimationFrame", first)
}
