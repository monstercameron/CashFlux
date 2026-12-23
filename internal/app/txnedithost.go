// SPDX-License-Identifier: MIT

//go:build js && wasm

package app

import (
	"syscall/js"

	"github.com/monstercameron/CashFlux/internal/screens"
	uiw "github.com/monstercameron/CashFlux/internal/ui"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/GoWebComponents/v8/css"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	uic "github.com/monstercameron/GoWebComponents/v8/ui"
)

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
		sc := js.Global().Get("document").Call("querySelector", "main.cf-scroll")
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
				if s2 := js.Global().Get("document").Call("querySelector", "main.cf-scroll"); s2.Truthy() {
					s2.Set("scrollTop", top)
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
	uic.UseEffect(func() func() {
		dirtyRef.Set(false)
		savingRef.Set(false)
		savingState.Set(false)
		return nil
	}, id)
	setSaving := func(v bool) {
		savingRef.Set(v)
		savingState.Set(v)
	}
	close := func() {
		dirtyRef.Set(false)
		savingRef.Set(false)
		savingState.Set(false)
		uistate.SetTxnEdit("")
	}
	guardedClose := func() {
		if savingRef.Get() {
			return
		}
		if !dirtyRef.Get() {
			close()
			return
		}
		uistate.ConfirmModalLabeled(uistate.T("dialog.discardConfirm"), uistate.T("dialog.discardBtn"), true, func(ok bool) {
			if ok {
				close()
			}
		})
	}
	saving := savingState.Get()
	return uic.CreateElement(txnEditOverlay, txnEditOverlayProps{
		Open:    id != "",
		Saving:  saving,
		Body:    uic.CreateElement(screens.TransactionEditForm, screens.TransactionEditFormProps{TxnID: id, OnDone: close, OnDirtyChange: func(v bool) { dirtyRef.Set(v) }, OnSavingChange: setSaving, Saving: saving}),
		Delete:  uic.CreateElement(screens.TxnEditDeleteFooter, screens.TransactionEditFormProps{TxnID: id, OnDone: close, OnSavingChange: setSaving, Saving: saving}),
		OnClose: guardedClose,
	})
}

type txnEditOverlayProps struct {
	Open, Saving bool
	Body, Delete uic.Node
	OnClose      func()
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
			Div(css.Class("modal-scroll"), props.Body),
			Div(css.Class("modal-foot"), props.Delete,
				Div(css.Class("txn-form-footer-actions"),
					Button(css.Class("btn"), Type("button"), Disabled(props.Saving), Attr("data-testid", "txn-edit-cancel"), OnClick(cancel), uistate.T("action.cancel")),
					Button(css.Class("btn btn-primary"), Type("submit"), Disabled(props.Saving), Attr("form", "txn-edit-form"),
						Attr("data-testid", "txn-edit-save"), uistate.T("action.save")))),
		),
	})
}
