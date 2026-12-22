// SPDX-License-Identifier: MIT

//go:build js && wasm

package uistate

import (
	"strings"

	"github.com/monstercameron/CashFlux/internal/reconcile"
)

// Reconcile drafts (QA R3 CF-02, "save incomplete reconciliation"): a per-
// account statement balance + closing date the user typed but did not finish
// reconciling. Stored in the SQLite-backed KV (rides the dataset export), one
// key per account, so an interrupted reconciliation can resume later — and the
// "continue where I left off" surface can list it.

// LoadReconcileDraft returns the saved draft for the account and whether one
// exists.
func LoadReconcileDraft(accountID string) (balance, dateISO string, ok bool) {
	raw := KVGet(reconcile.DraftKey(accountID))
	if raw == "" {
		return "", "", false
	}
	balance, dateISO, _ = strings.Cut(raw, "|")
	return balance, dateISO, balance != "" || dateISO != ""
}
