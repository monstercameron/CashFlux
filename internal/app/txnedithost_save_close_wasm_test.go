// SPDX-License-Identifier: MIT

//go:build js && wasm

package app

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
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

func TestTxnEditHostAllowsCloseAfterSlowSaveAndIgnoresLateAnswer(t *testing.T) {
	oldTimeout := saveSlowTimeout
	saveSlowTimeout = 20 * time.Millisecond
	t.Cleanup(func() { saveSlowTimeout = oldTimeout })

	app := sol1FormApp(t)
	if err := app.PutTransaction(domain.Transaction{
		ID:        "sol1-txn-2",
		AccountID: "sol1-checking",
		Payee:     "Second Store",
		Desc:      "SECOND STORE",
		Date:      time.Date(2026, 6, 15, 0, 0, 0, 0, time.UTC),
		Amount:    money.New(-1500, "USD"),
	}); err != nil {
		t.Fatal(err)
	}
	previous := appstate.Default
	appstate.Default = app
	uistate.SetTxnEdit("")
	t.Cleanup(func() {
		uistate.SetTxnEdit("")
		appstate.Default = previous
	})

	var firstRev uint64
	var completeFirst func(appstate.DurableResult)
	app.SetDurableWriter(func(revision uint64, done func(appstate.DurableResult)) {
		if completeFirst == nil {
			firstRev = revision
			completeFirst = done
		}
	})

	f := render.New(t)
	defer f.Cleanup()
	f.Render(Body(ID("txn-edit-slow-body"),
		uic.CreateElement(DialogHost),
		uic.CreateElement(TxnEditHost),
	))

	uistate.SetTxnEdit("sol1-txn")
	f.Stabilize()
	f.ByID("txn-edit-amount").Input("9.25")
	f.ByID("txn-edit-form").Submit()
	f.Stabilize()
	if completeFirst == nil {
		t.Fatal("edit submit did not start a durable save")
	}

	// Wait past the slow-save threshold so the notice appears and Cancel/Escape reopen.
	time.Sleep(50 * time.Millisecond)
	f.Stabilize()
	if slow := findAppTestID(f, "p", "txn-edit-saving-slow"); slow == nil || !strings.Contains(slow.Text(), uistate.T("txint.savingSlow")) {
		t.Fatalf("expected slow-save notice %q, got %s", uistate.T("txint.savingSlow"), f.Text())
	}

	// Closing now asks the normal discard question and closes on confirmation.
	findAppTestID(f, "button", "txn-edit-cancel").Click()
	f.Stabilize()
	if f.ByID("cf-dialog-msg") == nil || !strings.Contains(f.ByID("cf-dialog-msg").Text(), uistate.T("dialog.discardConfirm")) {
		t.Fatalf("expected discard prompt after slow-save threshold, got %s", f.Text())
	}
	f.ByID("cf-dialog-confirm").Click()
	f.Stabilize()
	if findAppTestID(f, "div", "txn-edit-dialog") != nil {
		t.Fatal("confirming discard after slow save did not close the edit modal")
	}

	// Open a different transaction; when the first write finally settles, it must not
	// close or alter the second transaction's modal.
	uistate.SetTxnEdit("sol1-txn-2")
	f.Stabilize()
	if findAppTestID(f, "div", "txn-edit-dialog") == nil {
		t.Fatal("second edit modal did not open")
	}
	completeFirst(appstate.DurableResult{Revision: firstRev})
	f.Stabilize()
	if findAppTestID(f, "div", "txn-edit-dialog") == nil {
		t.Fatal("late save completion closed the modal open for another transaction")
	}
	if got := f.ByID("txn-edit-amount").Attr("data-cf-value"); got != "15.00" {
		t.Fatalf("second transaction amount = %q, want 15.00", got)
	}
	if !strings.Contains(f.Text(), "SECOND STORE") {
		t.Fatalf("second transaction modal text lost expected transaction: %s", f.Text())
	}
	if findAppTestID(f, "p", "txn-edit-saving-slow") != nil {
		t.Fatal("slow-save notice leaked into the second transaction modal")
	}
}

func TestQuickAddHostAllowsCloseAfterSlowSaveAndIgnoresLateAnswer(t *testing.T) {
	oldTimeout := saveSlowTimeout
	saveSlowTimeout = 20 * time.Millisecond
	t.Cleanup(func() { saveSlowTimeout = oldTimeout })

	app := sol1FormApp(t)
	previous := appstate.Default
	appstate.Default = app
	uistate.SetQuickAdd(false)
	t.Cleanup(func() {
		uistate.SetQuickAdd(false)
		appstate.Default = previous
	})

	var firstRev uint64
	var completeFirst func(appstate.DurableResult)
	app.SetDurableWriter(func(revision uint64, done func(appstate.DurableResult)) {
		if completeFirst == nil {
			firstRev = revision
			completeFirst = done
		}
	})

	f := render.New(t)
	defer f.Cleanup()
	f.Render(Body(ID("quick-add-slow-body"),
		uic.CreateElement(DialogHost),
		uic.CreateElement(QuickAddHost),
	))

	uistate.SetQuickAdd(true)
	f.Stabilize()
	f.ByID("txn-add-amount").Input("18.50")
	f.ByID("txn-add-payee").Input("Market")
	findAppTestID(f, "button", "flip-save").Click()
	f.Stabilize()
	if completeFirst == nil {
		t.Fatal("quick add submit did not start a durable save")
	}

	time.Sleep(50 * time.Millisecond)
	f.Stabilize()
	if slow := findAppTestID(f, "p", "txn-add-saving-slow"); slow == nil || !strings.Contains(slow.Text(), uistate.T("txint.savingSlow")) {
		t.Fatalf("expected quick-add slow-save notice %q, got %s", uistate.T("txint.savingSlow"), f.Text())
	}

	findAppTestID(f, "button", "txn-add-cancel").Click()
	f.Stabilize()
	if f.ByID("cf-dialog-msg") == nil || !strings.Contains(f.ByID("cf-dialog-msg").Text(), uistate.T("dialog.discardConfirm")) {
		t.Fatalf("expected discard prompt in quick add after slow-save threshold, got %s", f.Text())
	}
	f.ByID("cf-dialog-confirm").Click()
	f.Stabilize()
	if findAppTestID(f, "div", "txn-add-dialog") != nil {
		t.Fatal("confirming discard after slow quick-add save did not close the modal")
	}

	// Reopen Quick Add and start a fresh draft; the late answer from the previous save
	// must not close or clear the newly opened modal.
	uistate.SetQuickAdd(true)
	f.Stabilize()
	f.ByID("txn-add-payee").Input("Fresh Draft")
	f.Stabilize()
	completeFirst(appstate.DurableResult{Revision: firstRev})
	f.Stabilize()
	if findAppTestID(f, "div", "txn-add-dialog") == nil {
		t.Fatal("late save completion closed the reopened Quick Add modal")
	}
	if got := f.ByID("txn-add-payee").Attr("value"); got != "Fresh Draft" {
		t.Fatalf("reopened Quick Add payee = %q, want Fresh Draft", got)
	}
}
