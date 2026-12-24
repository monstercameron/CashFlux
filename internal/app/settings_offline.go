// SPDX-License-Identifier: MIT

//go:build js && wasm

package app

import (
	"encoding/json"
	"sync/atomic"
	"syscall/js"

	"github.com/monstercameron/CashFlux/internal/buildinfo"
	"github.com/monstercameron/CashFlux/internal/ui"
	"github.com/monstercameron/CashFlux/internal/uistate"
	uic "github.com/monstercameron/GoWebComponents/v8/ui"
)

const lastingAskedKey = "cashflux:lasting-asked"

type deviceOfflineState struct {
	ready   bool
	lasting string // "on", "off", "refused", "none"
	offline string // "yes", "notYet", "never"
	busy    bool
}

// settingsDeviceOfflineRow shows one plain sentence telling whether the browser
// promised lasting storage and whether this build is ready to start offline.
func settingsDeviceOfflineRow(_ struct{}) uic.Node {
	st := uic.UseState(deviceOfflineState{})
	aliveRef := uic.UseRef((*atomic.Bool)(nil))
	if aliveRef.Get() == nil {
		aliveRef.Set(&atomic.Bool{})
	}
	refresh := func(alive *atomic.Bool) {
		go func() {
			lasting := probeLastingStorage(false)
			offline := probeOfflineReady()
			if !alive.Load() {
				return
			}
			st.Set(deviceOfflineState{ready: true, lasting: lasting, offline: offline})
		}()
	}
	uic.UseEffect(func() func() {
		alive := aliveRef.Get()
		alive.Store(true)
		refresh(alive)
		doc := js.Global().Get("document")
		var onVis js.Func
		if doc.Truthy() {
			onVis = js.FuncOf(func(js.Value, []js.Value) any {
				if doc.Get("visibilityState").String() == "visible" {
					refresh(alive)
				}
				return nil
			})
			doc.Call("addEventListener", "visibilitychange", onVis)
		}
		return func() {
			alive.Store(false)
			if doc.Truthy() && onVis.Truthy() {
				doc.Call("removeEventListener", "visibilitychange", onVis)
				onVis.Release()
			}
		}
	}, "device-offline")

	cur := st.Get()
	desc := uistate.T("data1.deviceChecking")
	var action uic.Node
	if cur.ready {
		lk, ok := deviceOfflineKeys(cur.lasting, cur.offline)
		desc = uistate.T("data1.deviceSentence", uistate.T(lk), uistate.T(ok))
		if cur.lasting == "off" || cur.lasting == "refused" {
			labelKey := "data1.deviceAsk"
			if cur.lasting == "refused" {
				labelKey = "data1.deviceAskAgain"
			}
			action = ui.ActionButton(ui.ActionButtonProps{
				Label:    uistate.T(labelKey),
				Kind:     ui.ActionQuiet,
				Class:    "btn-sm",
				TestID:   "data-ask-lasting",
				Disabled: cur.busy,
				OnClick: func() {
					curNow := st.Get()
					curNow.busy = true
					st.Set(curNow)
					alive := aliveRef.Get()
					go func() {
						got := probeLastingStorage(true)
						offline := probeOfflineReady()
						switch got {
						case "on":
							uistate.PostNotice(uistate.T("data1.deviceYes"), false)
						case "refused":
							uistate.PostNotice(uistate.T("data1.deviceNo"), true)
						default:
							uistate.PostNotice(uistate.T("data1.deviceFailed"), true)
						}
						if alive.Load() {
							st.Set(deviceOfflineState{ready: true, lasting: got, offline: offline})
						}
					}()
				},
			})
		}
	}
	return ui.SettingRow(ui.SettingRowProps{
		Title:       uistate.T("data1.deviceTitle"),
		Description: desc,
		Action:      action,
	})
}

func awaitJSPromise(p js.Value) (js.Value, bool) {
	ch := make(chan struct {
		v  js.Value
		ok bool
	}, 1)
	var onOK, onErr js.Func
	onOK = js.FuncOf(func(_ js.Value, args []js.Value) any {
		defer onOK.Release()
		defer onErr.Release()
		var v js.Value
		if len(args) > 0 {
			v = args[0]
		}
		ch <- struct {
			v  js.Value
			ok bool
		}{v: v, ok: true}
		return nil
	})
	onErr = js.FuncOf(func(js.Value, []js.Value) any {
		defer onOK.Release()
		defer onErr.Release()
		ch <- struct {
			v  js.Value
			ok bool
		}{}
		return nil
	})
	p.Call("then", onOK, onErr)
	res := <-ch
	return res.v, res.ok
}

func probeLastingStorage(ask bool) string {
	nav := js.Global().Get("navigator")
	if !nav.Truthy() {
		return "none"
	}
	storage := nav.Get("storage")
	if !storage.Truthy() || storage.Get("persisted").Type() != js.TypeFunction || storage.Get("persist").Type() != js.TypeFunction {
		return "none"
	}
	agreed, ok := awaitJSPromise(storage.Call("persisted"))
	if !ok {
		return "none"
	}
	if agreed.Truthy() {
		return "on"
	}
	if !ask {
		if lsGet(lastingAskedKey) == "1" {
			return "refused"
		}
		return "off"
	}
	agreed, ok = awaitJSPromise(storage.Call("persist"))
	if !ok {
		return "none"
	}
	lsSet(lastingAskedKey, "1")
	if agreed.Truthy() {
		return "on"
	}
	return "refused"
}

func probeOfflineReady() string {
	if buildinfo.IsDev() {
		return "never"
	}
	caches := js.Global().Get("caches")
	if !caches.Truthy() || caches.Get("has").Type() != js.TypeFunction || caches.Get("open").Type() != js.TypeFunction {
		return "never"
	}
	running := buildinfo.Running()
	cacheName := "cashflux-fav1-" + buildinfo.Sanitize(running)
	has, ok := awaitJSPromise(caches.Call("has", cacheName))
	if !ok || !has.Truthy() {
		return "notYet"
	}
	c, ok := awaitJSPromise(caches.Call("open", cacheName))
	if !ok || !c.Truthy() {
		return "notYet"
	}
	resp, ok := awaitJSPromise(c.Call("match", "./__cashflux_complete__.json"))
	if !ok || !resp.Truthy() {
		return "notYet"
	}
	raw, ok := awaitJSPromise(resp.Call("text"))
	if !ok || raw.Type() != js.TypeString {
		return "notYet"
	}
	var marker struct {
		BuildID  string `json:"buildId"`
		Complete bool   `json:"complete"`
	}
	if err := json.Unmarshal([]byte(raw.String()), &marker); err != nil {
		return "notYet"
	}
	if marker.Complete && marker.BuildID == running {
		return "yes"
	}
	return "notYet"
}
