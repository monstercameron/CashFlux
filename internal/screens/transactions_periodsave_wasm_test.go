// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/debounce"
	"github.com/monstercameron/CashFlux/internal/txnfilter"
	"github.com/monstercameron/CashFlux/internal/uistate"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	"github.com/monstercameron/GoWebComponents/v8/state"
	"github.com/monstercameron/GoWebComponents/v8/testkit/render"
	"github.com/monstercameron/GoWebComponents/v8/ui"
)

// A chosen period is written at once, so a reload straight afterwards keeps it.
// Other filter edits stay on the autosave's own schedule.
func TestChoosingAPeriodRequestsAnImmediateSave(t *testing.T) {
	saves := 0
	uistate.CapturePersistNow(func() { saves++ })
	defer uistate.CapturePersistNow(nil)
	var atom state.Atom[uistate.TxFilter]
	f := render.New(t)
	f.Render(ui.CreateElement(func(struct{}) ui.Node {
		atom = state.UseAtom("test:txn-period-save", uistate.TxFilter{PeriodPreset: txnfilter.PeriodAllDates})
		return Div()
	}, struct{}{}))

	setTxFilterOn(atom, func(x *uistate.TxFilter) { x.Text = "rent" })
	if saves != 0 {
		t.Fatalf("a search edit requested %d immediate saves, want none", saves)
	}
	setTxFilterOn(atom, func(x *uistate.TxFilter) {
		x.From, x.To, x.PeriodPreset = "2026-06-01", "2026-06-30", txnfilter.MonthPeriodPreset(2026, 6)
	})
	if saves != 1 {
		t.Fatalf("choosing a month requested %d immediate saves, want 1", saves)
	}
}

func TestSteppingMonthsDebouncesPersistAndCoalescesBurst(t *testing.T) {
	saves := 0
	uistate.CapturePersistNow(func() { saves++ })
	defer uistate.CapturePersistNow(nil)
	var atom state.Atom[uistate.TxFilter]
	f := render.New(t)
	f.Render(ui.CreateElement(func(struct{}) ui.Node {
		atom = state.UseAtom("test:txn-period-step-save", uistate.TxFilter{
			From: "2026-09-01", To: "2026-09-30", PeriodPreset: txnfilter.MonthPeriodPreset(2026, 9),
		})
		return Div()
	}, struct{}{}))

	for m := 8; m >= 4; m-- {
		month := m
		setTxFilterStep(atom, func(x *uistate.TxFilter) {
			x.From = "2026-0" + string(rune('0'+month)) + "-01"
			x.To = "2026-0" + string(rune('0'+month)) + "-28"
			x.PeriodPreset = txnfilter.MonthPeriodPreset(2026, time.Month(month))
		})
	}
	if saves != 0 {
		t.Fatalf("rapid month stepping triggered %d immediate saves, want 0 (debounced)", saves)
	}
	if !debounce.Pending("txn-period:persist") {
		t.Fatal("expected a pending debounced persist after month stepping")
	}
	if !debounce.Flush("txn-period:persist") {
		t.Fatal("expected Flush to cancel the pending debounced persist")
	}
	uistate.RequestPersist()
	if saves != 1 {
		t.Fatalf("coalesced month stepping triggered %d saves, want 1", saves)
	}
}
