// SPDX-License-Identifier: MIT

//go:build js && wasm

package uistate

import (
	"syscall/js"

	"github.com/monstercameron/CashFlux/internal/reportview"
	"github.com/monstercameron/GoWebComponents/v8/state"
)

// ReportTabSummary and ReportTabFull are the canonical tab slugs for the
// /reports hub ("/reports/summary" and "/reports/full").
const (
	ReportTabSummary = "summary"
	ReportTabFull    = "full"
)

// UseReportTab returns the shared atom selecting the active Reports hub tab,
// seeding its initial value from location.pathname when loaded directly on
// /reports/full or /reports/summary to avoid a redundant cold-boot re-render.
func UseReportTab() state.Atom[string] {
	initial := ReportTabSummary
	if loc := js.Global().Get("location"); loc.Truthy() {
		if tab, ok := reportview.ParseReportTabPath(LogicalPath(loc.Get("pathname").String())); ok {
			initial = tab
		}
	}
	return state.UseAtom("reports:tab", initial)
}
