// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"testing"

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
