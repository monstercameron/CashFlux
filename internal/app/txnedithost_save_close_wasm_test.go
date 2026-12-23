// SPDX-License-Identifier: MIT

//go:build js && wasm

package app

import (
	"errors"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/uistate"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	"github.com/monstercameron/GoWebComponents/v8/testkit/render"
	uic "github.com/monstercameron/GoWebComponents/v8/ui"
)

func TestTxnEditHostIgnoresCloseWhileSaving(t *testing.T) {
	app := sol1FormApp(t)
	previous := appstate.Default
	appstate.Default = app
	uistate.SetTxnEdit("")
	t.Cleanup(func() {
		uistate.SetTxnEdit("")
		appstate.Default = previous
	})

	var durableRevision uint64
	var completeDurable func(appstate.DurableResult)
	app.SetDurableWriter(func(revision uint64, done func(appstate.DurableResult)) {
		durableRevision = revision
		completeDurable = done
	})

	f := render.New(t)
	defer f.Cleanup()
	f.Render(Body(ID("txn-edit-save-close-body"),
		uic.CreateElement(DialogHost),
		uic.CreateElement(TxnEditHost),
	))

	uistate.SetTxnEdit("sol1-txn")
	f.Stabilize()
	if findAppTestID(f, "div", "txn-edit-dialog") == nil {
		t.Fatal("edit modal did not open")
	}

	f.ByID("txn-edit-amount").Input("8.50")
	f.ByID("txn-edit-form").Submit()
	if completeDurable == nil {
		t.Fatal("edit submit did not start a durable save")
	}

	surfaces := f.BuildOverlaySurfaces()
	if len(surfaces) != 1 {
		t.Fatalf("overlay surfaces while saving = %d, want 1", len(surfaces))
	}
	// Closing via Escape/backdrop, the header close button, or Cancel while
	// the save is still committing must be harmless and never queue a discard prompt.
	f.HandleOverlayOutsideClick(surfaces[0].SurfaceID)
	findAppTestID(f, "button", "txn-edit-cancel").Click()
	if closeBtn := f.ByRole("button", uistate.T("action.close")); closeBtn != nil {
		closeBtn.Click()
	}
	f.Stabilize()
	if f.ByID("cf-dialog-msg") != nil || strings.Contains(f.Text(), uistate.T("dialog.discardConfirm")) {
		t.Fatalf("closing while saving opened a discard dialog: %s", f.Text())
	}
	if findAppTestID(f, "div", "txn-edit-dialog") == nil {
		t.Fatal("closing while saving dismissed the edit modal before durability")
	}

	// If the save fails, the user is no longer saving and closing a dirty form
	// must ask to discard unsaved changes again.
	completeDurable(appstate.DurableResult{Revision: durableRevision, Err: errors.New("disk full")})
	completeDurable = nil
	f.Stabilize()
	if findAppTestID(f, "div", "txn-edit-dialog") == nil {
		t.Fatal("failed save closed the edit modal")
	}
	f.HandleOverlayOutsideClick(f.BuildOverlaySurfaces()[0].SurfaceID)
	f.Stabilize()
	if f.ByID("cf-dialog-msg") == nil || !strings.Contains(f.ByID("cf-dialog-msg").Text(), uistate.T("dialog.discardConfirm")) {
		t.Fatalf("dirty form after failed save did not prompt to discard: %s", f.Text())
	}
	f.ByID("cf-dialog-cancel").Click()
	f.Stabilize()
	if f.ByID("cf-dialog-msg") != nil {
		t.Fatal("cancelling discard prompt did not dismiss it")
	}

	// Retry save, attempt close during the in-flight save, and finish cleanly.
	f.ByID("txn-edit-form").Submit()
	f.Stabilize()
	if completeDurable == nil {
		t.Fatal("retry submit did not start a durable save")
	}
	f.HandleOverlayOutsideClick(f.BuildOverlaySurfaces()[0].SurfaceID)
	f.Stabilize()
	if f.ByID("cf-dialog-msg") != nil {
		t.Fatal("closing during retry save opened a discard dialog")
	}
	completeDurable(appstate.DurableResult{Revision: durableRevision})
	f.Stabilize()
	if findAppTestID(f, "div", "txn-edit-dialog") != nil {
		t.Fatal("durable save did not close the edit modal")
	}
	if f.ByID("cf-dialog-msg") != nil || strings.Contains(f.Text(), uistate.T("dialog.discardConfirm")) {
		t.Fatalf("discard dialog remained behind after save completed: %s", f.Text())
	}
	if len(f.BuildOverlaySurfaces()) != 0 {
		t.Fatalf("overlay surfaces after save = %d, want 0", len(f.BuildOverlaySurfaces()))
	}
	txn, ok := app.TransactionByID("sol1-txn")
	if !ok || txn.Amount.Amount != -850 {
		t.Fatalf("saved transaction = %+v (ok=%v), want amount -850", txn, ok)
	}
}

func TestQuickAddHostIgnoresCloseWhileSaving(t *testing.T) {
	app := sol1FormApp(t)
	previous := appstate.Default
	appstate.Default = app
	uistate.SetQuickAdd(false)
	t.Cleanup(func() {
		uistate.SetQuickAdd(false)
		appstate.Default = previous
	})

	var durableRevision uint64
	var completeDurable func(appstate.DurableResult)
	app.SetDurableWriter(func(revision uint64, done func(appstate.DurableResult)) {
		durableRevision = revision
		completeDurable = done
	})

	f := render.New(t)
	defer f.Cleanup()
	f.Render(Body(ID("quick-add-save-close-body"),
		uic.CreateElement(DialogHost),
		uic.CreateElement(QuickAddHost),
	))

	uistate.SetQuickAdd(true)
	f.Stabilize()
	if findAppTestID(f, "div", "txn-add-dialog") == nil {
		t.Fatal("quick add modal did not open")
	}

	f.ByID("txn-add-amount").Input("12.34")
	f.ByID("txn-add-payee").Input("Bakery")
	findAppTestID(f, "button", "flip-save").Click()
	if completeDurable == nil {
		t.Fatal("quick add save did not start a durable save")
	}

	f.HandleOverlayOutsideClick(f.BuildOverlaySurfaces()[0].SurfaceID)
	findAppTestID(f, "button", "txn-add-cancel").Click()
	f.Stabilize()
	if f.ByID("cf-dialog-msg") != nil || strings.Contains(f.Text(), uistate.T("dialog.discardConfirm")) {
		t.Fatalf("closing quick add while saving opened a discard dialog: %s", f.Text())
	}
	if findAppTestID(f, "div", "txn-add-dialog") == nil {
		t.Fatal("closing quick add while saving dismissed the modal before durability")
	}

	completeDurable(appstate.DurableResult{Revision: durableRevision})
	f.Stabilize()
	if findAppTestID(f, "div", "txn-add-dialog") != nil {
		t.Fatal("durable quick add save did not close the modal")
	}
	if f.ByID("cf-dialog-msg") != nil || len(f.BuildOverlaySurfaces()) != 0 {
		t.Fatalf("overlay or discard dialog remained after quick add save: surfaces=%d", len(f.BuildOverlaySurfaces()))
	}
}
