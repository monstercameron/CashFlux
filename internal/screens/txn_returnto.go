// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"strings"
	"syscall/js"

	"github.com/monstercameron/CashFlux/internal/txnfilter"
	"github.com/monstercameron/CashFlux/internal/uistate"
)

// txnLeaveFor records the breadcrumb for a cross-page correction that starts on
// the ledger, naming the working set the user is stepping away from (C581).
//
// Every departure from the ledger goes through here rather than each caller
// hand-building a label, so "Rules from a row", "Rules from the toolbar" and "the
// undo bar's Activity link" all describe the same thing the same way — and adding
// a new destination is one call, not a new dialect.
func txnLeaveFor(to string) { txnLeaveForRow(to, "") }

// txnLeaveForRow is txnLeaveFor for a trip that started from a particular row, so
// the return lands on that row rather than the top of the list (C605).
func txnLeaveForRow(to, txnID string) {
	uistate.SetReturnTo(uistate.ReturnTo{
		From:  "/transactions",
		To:    to,
		Label: txnWorkingSetLabel(uistate.CurrentTxFilter()),
		TxnID: txnID,
	})
}

// txnLeaveEditorForRules records the way back to the ledger when the editor on
// its way to Rules was opened over the ledger. The editor also opens from other
// pages, where a crumb naming Transactions would point somewhere the user never was.
func txnLeaveEditorForRules(txnID string) {
	location := js.Global().Get("location")
	if location.Truthy() && location.Get("pathname").String() == uistate.RoutePath("/transactions") {
		txnLeaveForRow("/rules", txnID)
	}
}

// txnWorkingSetLabel describes the ledger's current working set in a few words.
//
// The point is to name the thing the user will come back TO, so the crumb reads
// "Back to Transactions, filtered to "coffee"" rather than a bare "Back". The
// search text is the most recognisable handle when there is one — it is what the
// user typed — and a filter count is the honest fallback: listing five chips in a
// breadcrumb would be a worse summary than saying how many there are.
func txnWorkingSetLabel(c txnfilter.Criteria) string {
	if q := strings.TrimSpace(c.Text); q != "" {
		return uistate.T("returnTo.labelSearch", q)
	}
	if n := len(c.PageFilters()); n > 0 {
		return uistate.T("returnTo.labelFiltered", plural(n, "filter"))
	}
	return uistate.T("returnTo.labelPlain")
}
