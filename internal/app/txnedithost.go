// SPDX-License-Identifier: MIT

//go:build js && wasm

package app

import (
	"syscall/js"
	"time"

	"github.com/monstercameron/CashFlux/internal/screens"
	uiw "github.com/monstercameron/CashFlux/internal/ui"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/GoWebComponents/v8/css"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	uic "github.com/monstercameron/GoWebComponents/v8/ui"
)

// saveSlowTimeout is how long a durable save may stay in flight before the edit
// and Quick Add modals show a slow-save notice and re-enable Cancel/Escape.
var saveSlowTimeout = 10 * time.Second

// TxnEditHost mounts the transaction editor at the shell root. Overlay owns
// modal focus, Escape, scroll locking and return to the description or pencil.
func TxnEditHost() uic.Node {
	edit := uistate.UseTxnEdit()
	id := edit.Get()
	savedScroll := uic.UseRef(-1.0)
	// #59 (mobile pass, applies everywhere): opening a row's edit modal must not
	// lose the list's scroll position. Capture the scroll pane's offset when the
	// modal opens and re-assert it after close — the close-time focus restore
	// scrolls the focused row into view, which yanked the pane hundreds of
	// pixels from where the user was. The effect runs on the open/closed
	// transition (hook is unconditional; the early return below only gates
	// rendering).
	openKey := "closed"
	if id != "" {
		openKey = "open"
	}
	uic.UseEffect(func() func() {
		doc := js.Global().Get("document")
		if !doc.Truthy() {
			return nil
		}
		sc := doc.Call("querySelector", "main.cf-scroll")
		if !sc.Truthy() {
			return nil
		}
		if id != "" {
			savedScroll.Set(sc.Get("scrollTop").Float())
			return nil
		}
		if savedScroll.Get() >= 0 {
			top := savedScroll.Get()
			savedScroll.Set(-1)
			sc.Set("scrollTop", top)
			// Focus restoration lands a beat later and scrolls again; one
			// delayed re-assert wins without fighting user scrolling.
			var cb js.Func
			cb = js.FuncOf(func(js.Value, []js.Value) any {
				if d2 := js.Global().Get("document"); d2.Truthy() {
					if s2 := d2.Call("querySelector", "main.cf-scroll"); s2.Truthy() {
						s2.Set("scrollTop", top)
					}
				}
				return nil
			})
			timer := js.Global().Call("setTimeout", cb, 120)
			return func() {
				js.Global().Call("clearTimeout", timer)
				cb.Release()
			}
		}
		return nil
	}, openKey)
	dirtyRef := uic.UseRef(false)
	savingRef := uic.UseRef(false)
	savingState := uic.UseState(false)
	slowRef := uic.UseRef(false)
	slowState := uic.UseState(false)
	prevIDRef := uic.UseRef("")
	sessionRef := uic.UseRef(uint64(0))
	if prevIDRef.Get() != id {
		prevIDRef.Set(id)
		sessionRef.Set(sessionRef.Get() + 1)
	}
	uic.UseEffect(func() func() {
		dirtyRef.Set(false)
		setFormDirty("txn-edit", false)
		savingRef.Set(false)
		savingState.Set(false)
		slowRef.Set(false)
		slowState.Set(false)
		return func() { setFormDirty("txn-edit", false) }
	}, id)
	saving := savingState.Get()
	uic.UseEffect(func() func() {
		if id == "" || !saving {
			slowRef.Set(false)
			slowState.Set(false)
			return nil
		}
		timer := time.AfterFunc(saveSlowTimeout, func() {
			if savingRef.Get() {
				slowRef.Set(true)
				slowState.Set(true)
			}
		})
		return func() { timer.Stop() }
	}, id, saving)
	setSaving := func(v bool) {
		savingRef.Set(v)
		savingState.Set(v)
		if !v {
			slowRef.Set(false)
			slowState.Set(false)
		}
	}
	close := func() {
		sessionRef.Set(sessionRef.Get() + 1)
		dirtyRef.Set(false)
		setFormDirty("txn-edit", false)
		savingRef.Set(false)
		savingState.Set(false)
		slowRef.Set(false)
		slowState.Set(false)
		uistate.SetTxnEdit("")
	}
	guardedClose := func() {
		if savingRef.Get() && !slowRef.Get() {
			return
		}
		if !dirtyRef.Get() && !slowRef.Get() {
			close()
			return
		}
		uistate.ConfirmModalLabeled(uistate.T("dialog.discardConfirm"), uistate.T("dialog.discardBtn"), true, func(ok bool) {
			if ok {
				close()
			}
		})
	}
	session := sessionRef.Get()
	isSessionCurrent := func() bool { return sessionRef.Get() == session }
	onDone := func() {
		if isSessionCurrent() {
			close()
		}
	}
	onDirty := func(v bool) {
		if isSessionCurrent() {
			dirtyRef.Set(v)
			setFormDirty("txn-edit", v)
		}
	}
	onSaving := func(v bool) {
		if isSessionCurrent() {
			setSaving(v)
		}
	}
	return uic.CreateElement(txnEditOverlay, txnEditOverlayProps{
		Open:    id != "",
		Saving:  saving,
		Slow:    slowState.Get(),
		Body:    uic.CreateElement(screens.TransactionEditForm, screens.TransactionEditFormProps{TxnID: id, OnDone: onDone, OnDirtyChange: onDirty, OnSavingChange: onSaving, SessionActive: isSessionCurrent, Saving: saving}),
		Delete:  uic.CreateElement(screens.TxnEditDeleteFooter, screens.TransactionEditFormProps{TxnID: id, OnDone: onDone, OnSavingChange: onSaving, SessionActive: isSessionCurrent, Saving: saving}),
		OnClose: guardedClose,
	})
}

type txnEditOverlayProps struct {
	Open, Saving, Slow bool
	Body, Delete       uic.Node
	OnClose            func()
}

// txnEditOverlay is the Edit transaction panel. It is the standard flip panel at the medium size,
// with the form in the scrolling region and the Delete, Cancel and Save bar pinned beneath it,
// the same layout the Accounts editors use.
func txnEditOverlay(props txnEditOverlayProps) uic.Node {
	cancel := uic.UseEvent(func() {
		if props.OnClose != nil {
			props.OnClose()
		}
	})
	if !props.Open {
		return Fragment()
	}
	return uiw.FlipPanel(uiw.FlipPanelProps{
		Title: uistate.T("transactions.editTitle"), Width: uiw.FlipMediumW, Height: uiw.FlipMediumH,
		NoFooter: true, FlushBody: true, OnClose: props.OnClose,
		Back: Div(css.Class("txn-edit-panel"), Attr("data-testid", "txn-edit-dialog"),
			Div(css.Class("modal-scroll"), props.Body,
				If(props.Slow, P(css.Class("txn-form-help"), Attr("role", "status"), Attr("data-testid", "txn-edit-saving-slow"), uistate.T("txint.savingSlow")))),
			Div(css.Class("modal-foot"), props.Delete,
				Div(css.Class("txn-form-footer-actions"),
					Button(css.Class("btn"), Type("button"), Disabled(props.Saving && !props.Slow), Attr("data-testid", "txn-edit-cancel"), OnClick(cancel), uistate.T("action.cancel")),
					Button(css.Class("btn btn-primary"), Type("submit"), Disabled(props.Saving), Attr("form", "txn-edit-form"),
						Attr("data-testid", "txn-edit-save"), uistate.T("action.save")))),
		),
	})
}
